package agen

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/testdb"
	"github.com/go-chi/chi/v5"
)

// Rentang ujroh publik (K23): min dan max dari jadwal tayang yang ikut program; jadwal tanpa nominal,
// tidak tayang, atau sudah berangkat tidak dihitung.
func TestRentangUjrohDariJadwalTayang(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	s1, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{KomisiLangsung: rp(750_000), BonusPembinaan: rp(200_000), BerangkatTanggal: "2099-01-01"})
	// Jadwal lain brand ini ikut brand (tanpa kategori); bawaan brand fixture 0 = tidak ikut program.
	testdb.Exec(t, tx, `UPDATE schedules SET category_id=NULL WHERE brand_id=? AND id<>?`, brand, s1)
	testdb.Exec(t, tx, `UPDATE schedules SET status='published' WHERE id=?`, s1)

	u, err := rentangUjroh(ctx, tx, brand)
	must(t, "rentang", err)
	if u.JumlahJadwal != 1 || u.KomisiLangsung == nil || u.KomisiLangsung.Min != 750_000 || u.KomisiLangsung.Max != 750_000 ||
		u.BonusPembinaan == nil || u.BonusPembinaan.Max != 200_000 {
		t.Fatalf("satu jadwal: %+v", u)
	}

	// Jadwal kedua dengan nominal lebih besar memperlebar rentang; tanpa pembinaan tidak mengubah rentang pembinaan.
	var s2 int64
	if err := tx.QueryRow(`SELECT id FROM schedules WHERE brand_id=? AND id<>? ORDER BY id LIMIT 1`, brand, s1).Scan(&s2); err != nil {
		t.Skip("butuh minimal dua jadwal di brand fixture")
	}
	testdb.Exec(t, tx, `UPDATE schedules SET status='published', berangkat_tanggal='2099-02-01' WHERE id=?`, s2)
	testdb.Ketentuan(t, tx, s2, nil, rp(1_500_000), nil)
	u, err = rentangUjroh(ctx, tx, brand)
	must(t, "rentang 2", err)
	if u.JumlahJadwal != 2 || u.KomisiLangsung.Min != 750_000 || u.KomisiLangsung.Max != 1_500_000 || u.BonusPembinaan.Min != 200_000 || u.BonusPembinaan.Max != 200_000 {
		t.Fatalf("dua jadwal: %+v", u)
	}

	// Bawaan brand (audit Paket T-01): jadwal tayang yang kosong ikut brand, jadwal 0 tidak dihitung.
	testdb.UbahKetentuan(t, tx, s1, "nominal_komisi_langsung=NULL, nominal_bonus_pembinaan=NULL")
	testdb.Exec(t, tx, `UPDATE brands SET ujroh_closing=400000, ujroh_pembinaan=50000 WHERE id=?`, brand)
	u, err = rentangUjroh(ctx, tx, brand)
	must(t, "rentang bawaan brand", err)
	if u.KomisiLangsung == nil || u.KomisiLangsung.Min != 400_000 || u.BonusPembinaan == nil || u.BonusPembinaan.Min != 50_000 {
		t.Fatalf("jadwal kosong harus ikut brand: %+v", u)
	}
	testdb.UbahKetentuan(t, tx, s1, "nominal_komisi_langsung=0, nominal_bonus_pembinaan=0")
	u, err = rentangUjroh(ctx, tx, brand)
	must(t, "rentang jadwal nol", err)
	if u.KomisiLangsung != nil && u.KomisiLangsung.Min == 0 {
		t.Fatalf("jadwal 0 tidak boleh masuk rentang: %+v", u)
	}
	testdb.Exec(t, tx, `UPDATE brands SET ujroh_closing=0, ujroh_pembinaan=0 WHERE id=?`, brand)

	// Tidak tayang atau sudah berangkat: tidak dihitung, rentang kosong.
	testdb.Exec(t, tx, `UPDATE schedules SET status='draft' WHERE brand_id=?`, brand)
	u, err = rentangUjroh(ctx, tx, brand)
	must(t, "rentang 3", err)
	if u.JumlahJadwal != 0 || u.KomisiLangsung != nil || u.BonusPembinaan != nil {
		t.Fatalf("tanpa jadwal tayang: %+v", u)
	}
	if _, err := rentangUjroh(ctx, tx, brand+999_999); err != ErrNotFound {
		t.Fatalf("brand tidak ada: %v", err)
	}
}

// mediaMilikAkun: foto dan bukti transfer harus hasil unggahan akun itu sendiri.
func TestMediaMilikAkun(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-01-01"})
	a := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Pengunggah"})
	lain := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Lain"})
	url := "/api/admin/media/dokumen-jamaah/aaaaaaaa-2222-3333-4444-555555555555.jpg"
	testdb.Exec(t, tx, `INSERT INTO media_uploads(path, brand_id, customer_account_id) VALUES (?,?,?)`, url, brand, a)
	for _, c := range []struct {
		akun int64
		url  string
		want bool
	}{{a, url, true}, {lain, url, false}, {a, url + "x", false}} {
		got, err := mediaMilikAkun(ctx, tx, c.akun, c.url)
		must(t, "cek", err)
		if got != c.want {
			t.Fatalf("mediaMilikAkun(%d,%s) = %v, want %v", c.akun, c.url, got, c.want)
		}
	}
}

// Akses portal: status terbuka untuk akun mana pun, fitur agen hanya untuk agen aktif (nonaktif ditolak, layar A4).
func TestPortalAgenAksesHanyaAgenAktif(t *testing.T) {
	db := testdb.DB(t)
	var brandID int64
	must(t, "brand", db.QueryRow(`SELECT id FROM brands ORDER BY id LIMIT 1`).Scan(&brandID))
	u := time.Now().UnixNano()
	buat := func(k, status string, n int) int64 {
		email := fmt.Sprintf("portal-%s-%d@example.com", k, u)
		res, err := db.Exec(`INSERT INTO customer_accounts (brand_id, nama_lengkap, email, email_normal, no_hp, password_hash, status_agen)
			VALUES (?,?,?,?,?,'x',?)`, brandID, "Portal "+k, email, email, fmt.Sprintf("0855%02d%06d", n, u%1000000), status)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM customer_accounts WHERE id=?`, id) })
		return id
	}
	aktif, nonaktif, biasa := buat("aktif", "aktif", 1), buat("nonaktif", "nonaktif", 2), buat("biasa", "tidak_aktif", 3)

	h := NewHandler(NewRepository(db))
	router := func(akun int64) http.Handler {
		r := chi.NewRouter()
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				next.ServeHTTP(w, req.WithContext(identity.WithCustomer(req.Context(), akun, brandID)))
			})
		})
		r.Get("/", h.GetStatus)
		r.Post("/pengajuan", h.Ajukan)
		r.Put("/data-diri", h.IsiDataDiri)
		r.Group(func(r chi.Router) {
			r.Use(h.RequireAgenAktif)
			r.Get("/dashboard", h.Dashboard)
			r.Get("/komisi", h.RiwayatKomisiPortal)
			r.Get("/pencairan", h.GetPencairan)
			r.Post("/pencairan", h.AjukanPencairan)
		})
		return r
	}
	do := func(akun int64, method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		router(akun).ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
		return rec
	}

	// Pencairan menunggu data diri lengkap.
	if rec := do(aktif, "POST", "/pencairan", `{"nominal":100000}`); rec.Code != 400 || !strings.Contains(rec.Body.String(), "Lengkapi data diri agen.") {
		t.Fatalf("pencairan tanpa data diri = %d %s, want 400 Lengkapi data diri agen.", rec.Code, rec.Body)
	}

	for _, c := range []struct {
		akun int64
		path string
		want int
	}{
		{aktif, "/", 200}, {biasa, "/", 200}, {nonaktif, "/", 200},
		{aktif, "/dashboard", 200}, {aktif, "/komisi", 200}, {aktif, "/pencairan", 200},
		{nonaktif, "/dashboard", 403}, {nonaktif, "/pencairan", 403},
		{biasa, "/dashboard", 403}, {biasa, "/komisi", 403},
	} {
		if rec := do(c.akun, "GET", c.path, ""); rec.Code != c.want {
			t.Fatalf("akun %d GET %s = %d %s, want %d", c.akun, c.path, rec.Code, rec.Body, c.want)
		}
	}

	// Data diri belum bisa dilengkapi sebelum mengajukan.
	dataDiri, _ := json.Marshal(map[string]any{"nik": "9999999999990601", "jenis_kelamin": "P", "tanggal_lahir": "1990-05-12"})
	if rec := do(biasa, "PUT", "/data-diri", string(dataDiri)); rec.Code != 400 {
		t.Fatalf("data diri sebelum mengajukan = %d %s, want 400", rec.Code, rec.Body)
	}

	// Isian yang terisi tetap diperiksa: NIK salah dan usia di bawah 17 tahun ditolak.
	for nama, extra := range map[string]map[string]any{
		"NIK pendek":        {"nik": "123"},
		"di bawah 17 tahun": {"jenis_kelamin": "L", "tanggal_lahir": "2020-01-01"},
	} {
		m := map[string]any{"domisili": "Bekasi", "setuju_syarat_ketentuan": true}
		for k, v := range extra {
			m[k] = v
		}
		b, _ := json.Marshal(m)
		if rec := do(biasa, "POST", "/pengajuan", string(b)); rec.Code != 400 {
			t.Fatalf("ajukan %s = %d %s, want 400", nama, rec.Code, rec.Body)
		}
	}

	// NIK, jenis kelamin, dan tanggal lahir boleh kosong saat mengajukan.
	body, _ := json.Marshal(map[string]any{"domisili": "Bekasi", "setuju_syarat_ketentuan": true})
	rec := do(biasa, "POST", "/pengajuan", string(body))
	if rec.Code != 200 {
		t.Fatalf("ajukan tanpa data diri = %d %s, want 200", rec.Code, rec.Body)
	}
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM pembayaran_pendaftaran_agen WHERE akun_id=?`, biasa) })
	var st StatusPortal
	must(t, "status", json.Unmarshal(rec.Body.Bytes(), &st))
	if st.StatusAgen != "pengajuan" || st.DataDiriLengkap || st.NIKMasked != "" {
		t.Fatalf("status setelah ajukan = %+v, want pengajuan dan data diri belum lengkap", st)
	}

	// Lengkapi data diri: wajib ketiganya; NIK hanya sekali.
	tanpaTanggal, _ := json.Marshal(map[string]any{"nik": "9999999999990601", "jenis_kelamin": "P"})
	if rec := do(biasa, "PUT", "/data-diri", string(tanpaTanggal)); rec.Code != 400 {
		t.Fatalf("data diri tanpa tanggal lahir = %d %s, want 400", rec.Code, rec.Body)
	}
	rec = do(biasa, "PUT", "/data-diri", string(dataDiri))
	if rec.Code != 200 {
		t.Fatalf("data diri = %d %s, want 200", rec.Code, rec.Body)
	}
	st = StatusPortal{}
	must(t, "status", json.Unmarshal(rec.Body.Bytes(), &st))
	if !st.DataDiriLengkap || st.NIKMasked != "••••••••••••0601" || st.JenisKelamin == nil || *st.JenisKelamin != "P" ||
		st.TanggalLahir == nil || *st.TanggalLahir != "1990-05-12" {
		t.Fatalf("status setelah data diri = %+v", st)
	}
	lain, _ := json.Marshal(map[string]any{"nik": "9999999999990602", "jenis_kelamin": "P", "tanggal_lahir": "1990-05-12"})
	if rec := do(biasa, "PUT", "/data-diri", string(lain)); rec.Code != 400 || !strings.Contains(rec.Body.String(), "sudah tercatat") {
		t.Fatalf("ganti NIK = %d %s, want 400 sudah tercatat", rec.Code, rec.Body)
	}
	// NIK yang sama (atau kosong) boleh: hanya jenis kelamin dan tanggal lahir yang diperbarui.
	ubah, _ := json.Marshal(map[string]any{"jenis_kelamin": "L", "tanggal_lahir": "1991-01-02"})
	if rec := do(biasa, "PUT", "/data-diri", string(ubah)); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"1991-01-02"`) {
		t.Fatalf("ubah biodata = %d %s, want 200", rec.Code, rec.Body)
	}
}

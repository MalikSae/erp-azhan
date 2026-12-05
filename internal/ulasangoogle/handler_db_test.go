package ulasangoogle

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/testdb"
)

const jwtUji = "rahasia-jwt-uji-minimal-32-karakter-0123456789"

func panggil(t *testing.T, h http.HandlerFunc, method, pola, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	r := chi.NewRouter()
	r.MethodFunc(method, pola, h)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func brandUji(t *testing.T, tx *sql.Tx) int64 {
	t.Helper()
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-06-01"})
	// Brand fixture dipakai bersama: mulai dari kosong di dalam transaksi uji.
	for _, tabel := range []string{"ulasan_google_item", "ulasan_google_sembunyi", "ulasan_google_brand"} {
		if _, err := tx.Exec(`DELETE FROM `+tabel+` WHERE brand_id = ?`, brand); err != nil {
			t.Fatal(err)
		}
	}
	return brand
}

// halamanPalsu satu jawaban server SerpApi palsu.
type halamanPalsu struct {
	status int
	body   string
}

// serverHalaman menggantikan SerpApi dengan jawaban per next_page_token ("" = halaman pertama) dan menghitung
// panggilan (= pencarian SerpApi terpakai).
func serverHalaman(t *testing.T, halaman map[string]halamanPalsu) *int {
	t.Helper()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		h, ok := halaman[r.URL.Query().Get("next_page_token")]
		if !ok {
			h = halamanPalsu{404, `{"error": "token tidak dikenal"}`}
		}
		w.WriteHeader(h.status)
		_, _ = w.Write([]byte(h.body))
	}))
	lama := alamatSerpApi
	alamatSerpApi = srv.URL
	t.Cleanup(func() { alamatSerpApi = lama; srv.Close() })
	return &n
}

// ulasanJSON ulasan SerpApi palsu bintang 5 dengan tautan unik.
func ulasanJSON(id, tanggal string) string {
	return `{"link": "https://www.google.com/maps/reviews/` + id + `", "rating": 5, "iso_date": "` + tanggal +
		`", "snippet": "Ulasan ` + id + `", "user": {"name": "Penulis ` + id + `"}}`
}

func halamanJSON(pertama bool, berikutnya string, ulasan ...string) string {
	s := `{"reviews": [` + strings.Join(ulasan, ",") + `]`
	if pertama {
		s += `, "place_info": {"rating": 4.8, "reviews": 78}`
	}
	if berikutnya != "" {
		s += `, "serpapi_pagination": {"next_page_token": "` + berikutnya + `"}`
	}
	return s + "}"
}

const (
	polaUG = "/api/admin/brands/{id}/ulasan-google"
	polaPB = "/api/public/v1/ulasan-google"
)

func jalurUG(brand int64) string {
	return "/api/admin/brands/" + strconv.FormatInt(brand, 10) + "/ulasan-google"
}

func jalurPB(brand int64, akhiran string) string {
	return "/api/public/v1/ulasan-google" + akhiran + "?brand_id=" + strconv.FormatInt(brand, 10)
}

// mundurkanAmbil menggeser waktu ambil supaya jeda perbarui manual lewat.
func mundurkanAmbil(t *testing.T, tx *sql.Tx, brand int64) {
	t.Helper()
	if _, err := tx.Exec(`UPDATE ulasan_google_brand SET diambil_at = ?, galat_at = NULL WHERE brand_id = ?`, time.Now().Add(-48*time.Hour), brand); err != nil {
		t.Fatal(err)
	}
}

func TestSimpanKunciTulisSajaDanAmbilLangsung(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	serverPalsu(t, 200, jawabContoh)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	p := jalurUG(brand)

	// Gerbang berurutan: tautan salah, kunci salah, lalu aktif tanpa kunci.
	if rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "https://contoh.com/x", "aktif": false}); rec.Code != 400 || out["error"] != "Tautan Google Maps tidak dikenali. Salin dari tombol Bagikan di Google Maps." {
		t.Fatalf("tempat salah: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x1:0x2", "kunci": "pendek"}); rec.Code != 400 || out["error"] != "Kunci SerpApi tidak valid." {
		t.Fatalf("kunci salah: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x1:0x2", "aktif": true}); rec.Code != 400 || out["error"] != "Isi tautan Google Maps dan kunci SerpApi dulu." {
		t.Fatalf("aktif tanpa kunci: %d %v", rec.Code, out)
	}

	rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x2e69f23d5e21b489:0x12b4228a8a19f6df", "aktif": true, "kunci": kunciUji})
	if rec.Code != 200 || out["kunci_tersimpan"] != true || out["kunci_akhir"] != "8f90" || out["aktif"] != true {
		t.Fatalf("simpan: %d %v", rec.Code, out)
	}
	if strings.Contains(rec.Body.String(), kunciUji) || strings.Contains(rec.Body.String(), "kunci_enc") {
		t.Fatal("respons tidak boleh memuat kunci")
	}
	// Disimpan aktif dengan tempat baru: ulasan langsung diambil (tes: tanpa latar).
	if out["jumlah"] != float64(544) || out["jumlah_tersimpan"] != float64(2) || out["jumlah_tampil"] != float64(2) ||
		out["diambil_at"] == nil || out["galat_terakhir"] != nil || out["sedang_diambil"] != false {
		t.Fatalf("ambil langsung: %v", out)
	}
	var enc []byte
	if err := tx.QueryRow(`SELECT kunci_enc FROM ulasan_google_brand WHERE brand_id = ?`, brand).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), kunciUji) {
		t.Fatal("kunci tersimpan tanpa enkripsi")
	}

	// Simpan ulang dengan tautan yang ditampilkan dashboard, tanpa kunci: tempat, kunci, dan ulasan tetap.
	tautan, _ := out["tautan"].(string)
	if tautan != "https://www.google.com/maps?cid=1347740166908409567" {
		t.Fatalf("tautan tempat tersimpan: %q", tautan)
	}
	rec, out = panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": tautan, "aktif": true})
	if rec.Code != 200 || out["kunci_tersimpan"] != true || out["jumlah_tampil"] != float64(2) || out["tempat_id"] != "0x2e69f23d5e21b489:0x12b4228a8a19f6df" {
		t.Fatalf("simpan ulang: %d %v", rec.Code, out)
	}

	// Publik: rating, jumlah, ulasan tanpa data rahasia.
	rec, out = panggil(t, h.Publik, http.MethodGet, polaPB, jalurPB(brand, ""), nil)
	ul, _ := out["ulasan"].([]any)
	if rec.Code != 200 || out["rating"] != 4.8 || out["jumlah"] != float64(544) || out["jumlah_tampil"] != float64(2) || len(ul) != 2 || strings.Contains(rec.Body.String(), "kunci") {
		t.Fatalf("publik: %d %s", rec.Code, rec.Body.String())
	}

	// Ganti tempat (nonaktif): ulasan tempat lama dibuang, publik kosong.
	rec, out = panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "ChIJibQhXj3yaS4R3_YZioooIhI", "aktif": false})
	if rec.Code != 200 || out["jumlah_tersimpan"] != float64(0) || out["diambil_at"] != nil {
		t.Fatalf("ganti tempat: %d %v", rec.Code, out)
	}
	rec, _ = panggil(t, h.Publik, http.MethodGet, polaPB, jalurPB(brand, ""), nil)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"rating":null,"jumlah":0,"jumlah_tampil":0,"tautan":"","ulasan":[]}` {
		t.Fatalf("publik nonaktif: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPengambilanPertamaSemuaHalamanLaluBerhentiDiTersimpan(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	p := jalurUG(brand)

	// Pertama: semua halaman dibaca sampai token habis (3 pencarian, 5 ulasan).
	n := serverHalaman(t, map[string]halamanPalsu{
		"":   {200, halamanJSON(true, "T2", ulasanJSON("a", "2026-11-05T00:00:00Z"), ulasanJSON("b", "2026-11-04T00:00:00Z"))},
		"T2": {200, halamanJSON(false, "T3", ulasanJSON("c", "2026-11-03T00:00:00Z"), ulasanJSON("d", "2026-11-02T00:00:00Z"))},
		"T3": {200, halamanJSON(false, "", ulasanJSON("e", "2026-11-01T00:00:00Z"))},
	})
	rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x1:0x2", "aktif": true, "kunci": kunciUji})
	if rec.Code != 200 || *n != 3 || out["jumlah_tersimpan"] != float64(5) || out["jumlah"] != float64(78) {
		t.Fatalf("pengambilan pertama: %d panggilan=%d %v", rec.Code, *n, out)
	}

	// Berikutnya: halaman pertama memuat ulasan tersimpan (a) = berhenti; 1 pencarian, 1 ulasan baru.
	mundurkanAmbil(t, tx, brand)
	n = serverHalaman(t, map[string]halamanPalsu{
		"":   {200, halamanJSON(true, "T2", ulasanJSON("baru", "2026-12-01T00:00:00Z"), ulasanJSON("a", "2026-11-05T00:00:00Z"))},
		"T2": {500, `{"error": "tidak boleh dipanggil"}`},
	})
	rec, out = panggil(t, h.Perbarui, http.MethodPost, polaUG+"/perbarui", p+"/perbarui", nil)
	if rec.Code != 200 || *n != 1 || out["jumlah_tersimpan"] != float64(6) || out["galat_terakhir"] != nil {
		t.Fatalf("pengambilan berikutnya: %d panggilan=%d %v", rec.Code, *n, out)
	}

	// Publik: 10 terbaru (di sini 6), terbaru dulu; daftar "Lihat semua" berhalaman.
	rec, out = panggil(t, h.Publik, http.MethodGet, polaPB, jalurPB(brand, ""), nil)
	ul, _ := out["ulasan"].([]any)
	if rec.Code != 200 || len(ul) != 6 || out["jumlah_tampil"] != float64(6) || ul[0].(map[string]any)["nama"] != "Penulis baru" {
		t.Fatalf("publik: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = panggil(t, h.Semua, http.MethodGet, polaPB+"/semua", jalurPB(brand, "/semua")+"&halaman=1", nil)
	ul, _ = out["ulasan"].([]any)
	if rec.Code != 200 || len(ul) != 6 || out["total"] != float64(6) || out["per_halaman"] != float64(20) || ul[5].(map[string]any)["nama"] != "Penulis e" {
		t.Fatalf("semua: %d %s", rec.Code, rec.Body.String())
	}
	rec, out = panggil(t, h.Semua, http.MethodGet, polaPB+"/semua", jalurPB(brand, "/semua")+"&halaman=2", nil)
	if ul, _ := out["ulasan"].([]any); rec.Code != 200 || len(ul) != 0 || out["total"] != float64(6) {
		t.Fatalf("semua halaman 2: %d %s", rec.Code, rec.Body.String())
	}
	if rec, out := panggil(t, h.Semua, http.MethodGet, polaPB+"/semua", jalurPB(brand, "/semua")+"&halaman=0", nil); rec.Code != 400 || out["error"] != "Halaman tidak valid." {
		t.Fatalf("halaman 0: %d %v", rec.Code, out)
	}
}

func TestGagalDiTengahTidakMenyimpanDanJedaPerbarui(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	p := jalurUG(brand)

	// Halaman kedua gagal: tidak ada ulasan yang disimpan, galat dicatat, bagian belum tayang.
	serverHalaman(t, map[string]halamanPalsu{
		"":   {200, halamanJSON(true, "T2", ulasanJSON("a", "2026-11-05T00:00:00Z"))},
		"T2": {429, `{"error": "Your account has run out of searches."}`},
	})
	rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x1:0x2", "aktif": true, "kunci": kunciUji})
	if rec.Code != 200 || out["jumlah_tersimpan"] != float64(0) || out["galat_terakhir"] != "Your account has run out of searches." || out["diambil_at"] != nil {
		t.Fatalf("gagal di tengah: %d %v", rec.Code, out)
	}
	rec, out = panggil(t, h.Publik, http.MethodGet, polaPB, jalurPB(brand, ""), nil)
	if ul, _ := out["ulasan"].([]any); rec.Code != 200 || len(ul) != 0 {
		t.Fatalf("publik setelah gagal: %d %s", rec.Code, rec.Body.String())
	}

	// Perbarui segera setelah gagal: ditolak jeda 5 menit, tanpa memanggil SerpApi.
	if rec, out := panggil(t, h.Perbarui, http.MethodPost, polaUG+"/perbarui", p+"/perbarui", nil); rec.Code != 429 || out["error"] != "Baru saja diperbarui. Coba lagi beberapa menit lagi." {
		t.Fatalf("jeda: %d %v", rec.Code, out)
	}

	// Setelah jeda: berhasil, galat dikosongkan.
	if _, err := tx.Exec(`UPDATE ulasan_google_brand SET galat_at = ? WHERE brand_id = ?`, time.Now().Add(-time.Hour), brand); err != nil {
		t.Fatal(err)
	}
	serverHalaman(t, map[string]halamanPalsu{"": {200, halamanJSON(true, "", ulasanJSON("a", "2026-11-05T00:00:00Z"))}})
	rec, out = panggil(t, h.Perbarui, http.MethodPost, polaUG+"/perbarui", p+"/perbarui", nil)
	if rec.Code != 200 || out["jumlah_tersimpan"] != float64(1) || out["galat_terakhir"] != nil {
		t.Fatalf("perbarui setelah jeda: %d %v", rec.Code, out)
	}

	// Pengambilan yang sedang berjalan menolak perbarui kedua.
	mundurkanAmbil(t, tx, brand)
	sedangDiambil.Store(brand, true)
	defer sedangDiambil.Delete(brand)
	if rec, out := panggil(t, h.Perbarui, http.MethodPost, polaUG+"/perbarui", p+"/perbarui", nil); rec.Code != 409 || out["error"] != "Ulasan sedang diambil." {
		t.Fatalf("sedang diambil: %d %v", rec.Code, out)
	}
	if _, out := panggil(t, h.Get, http.MethodGet, polaUG, p, nil); out["sedang_diambil"] != true {
		t.Fatalf("get sedang diambil: %v", out)
	}
}

func TestGantiTempatSaatPengambilan(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	p := jalurUG(brand)
	serverHalaman(t, map[string]halamanPalsu{"": {200, halamanJSON(true, "", ulasanJSON("a", "2026-11-05T00:00:00Z"))}})
	if rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x1:0x2", "aktif": true, "kunci": kunciUji}); rec.Code != 200 || out["jumlah_tersimpan"] != float64(1) {
		t.Fatalf("simpan: %d %v", rec.Code, out)
	}

	// Ganti tempat ditolak selama pengambilan berjalan; tempat dan ulasan lama tetap.
	sedangDiambil.Store(brand, true)
	rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x3:0x4", "aktif": true})
	sedangDiambil.Delete(brand)
	if rec.Code != 409 || out["error"] != "Ulasan sedang diambil." {
		t.Fatalf("ganti saat diambil: %d %v", rec.Code, out)
	}
	if _, out := panggil(t, h.Get, http.MethodGet, polaUG, p, nil); out["tautan"] != tautanMaps("0x1:0x2") || out["jumlah_tersimpan"] != float64(1) {
		t.Fatalf("setelah ditolak: %v", out)
	}
	// Sakelar tanpa ganti tempat tetap boleh saat pengambilan berjalan.
	sedangDiambil.Store(brand, true)
	rec, out = panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x1:0x2", "aktif": false})
	sedangDiambil.Delete(brand)
	if rec.Code != 200 || out["aktif"] != false {
		t.Fatalf("sakelar saat diambil: %d %v", rec.Code, out)
	}

	// Tempat diganti selagi SerpApi dibaca: hasil tempat lama dibuang, tidak ada yang tersimpan.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := tx.Exec(`UPDATE ulasan_google_brand SET tempat_id = '0x5:0x6' WHERE brand_id = ?`, brand); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(halamanJSON(true, "", ulasanJSON("lama", "2026-12-01T00:00:00Z"))))
	}))
	lama := alamatSerpApi
	alamatSerpApi = srv.URL
	defer func() { alamatSerpApi = lama; srv.Close() }()
	if _, err := tx.Exec(`UPDATE ulasan_google_brand SET aktif = TRUE WHERE brand_id = ?`, brand); err != nil {
		t.Fatal(err)
	}
	if _, err := ambil(t.Context(), tx, brand, time.Now()); err != errTempatBerubah {
		t.Fatalf("ambil: %v", err)
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM ulasan_google_item WHERE brand_id = ? AND nama = 'Penulis lama'`, brand).Scan(&n); err != nil || n != 0 {
		t.Fatalf("ulasan tempat lama tersimpan: %d %v", n, err)
	}
}

func TestPerbaruiTanpaUlasanTersimpanSatuHalaman(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	p := jalurUG(brand)

	// Pertama berhasil tanpa ulasan 4+ (dua halaman kosong).
	n := serverHalaman(t, map[string]halamanPalsu{
		"":   {200, halamanJSON(true, "T2")},
		"T2": {200, halamanJSON(false, "")},
	})
	if rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x1:0x2", "aktif": true, "kunci": kunciUji}); rec.Code != 200 || *n != 2 || out["diambil_at"] == nil || out["jumlah_tersimpan"] != float64(0) {
		t.Fatalf("pertama: %d panggilan=%d %v", rec.Code, *n, out)
	}
	// Perbarui berikutnya: cukup halaman pertama, tidak membaca ulang semua.
	mundurkanAmbil(t, tx, brand)
	n = serverHalaman(t, map[string]halamanPalsu{
		"":   {200, halamanJSON(true, "T2", ulasanJSON("a", "2026-12-01T00:00:00Z"))},
		"T2": {500, `{"error": "tidak boleh dipanggil"}`},
	})
	if rec, out := panggil(t, h.Perbarui, http.MethodPost, polaUG+"/perbarui", p+"/perbarui", nil); rec.Code != 200 || *n != 1 || out["jumlah_tersimpan"] != float64(1) {
		t.Fatalf("perbarui: %d panggilan=%d %v", rec.Code, *n, out)
	}
}

func TestSembunyikanUlasan(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	serverPalsu(t, 200, jawabContoh)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	p := jalurUG(brand)
	if rec, out := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x1:0x2", "aktif": true, "kunci": kunciUji}); rec.Code != 200 || out["jumlah_tersimpan"] != float64(2) {
		t.Fatalf("simpan: %d %v", rec.Code, out)
	}
	rec, out := panggil(t, h.Daftar, http.MethodGet, polaUG+"/ulasan", p+"/ulasan", nil)
	ul, _ := out["ulasan"].([]any)
	if rec.Code != 200 || len(ul) != 2 || out["total"] != float64(2) {
		t.Fatalf("daftar: %d %v", rec.Code, out)
	}
	pertama, _ := ul[0].(map[string]any)
	kunci, _ := pertama["kunci"].(string)
	if len(kunci) != 16 || pertama["tersembunyi"] != false || pertama["nama"] != "Nur Azizah" {
		t.Fatalf("ulasan admin: %v", pertama)
	}

	// Gerbang: kunci kosong, lalu kunci yang tidak tersimpan.
	if rec, out := panggil(t, h.Sembunyi, http.MethodPut, polaUG+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": "", "sembunyi": true}); rec.Code != 400 || out["error"] != "Data tidak valid." {
		t.Fatalf("kunci kosong: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Sembunyi, http.MethodPut, polaUG+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": "0000000000000000", "sembunyi": true}); rec.Code != 404 || out["error"] != "Ulasan tidak ditemukan." {
		t.Fatalf("kunci asing: %d %v", rec.Code, out)
	}

	// Sembunyikan (dua kali tidak galat): jumlah tampil, publik, dan "Lihat semua" berkurang; admin tetap melihatnya.
	for i := 0; i < 2; i++ {
		rec, out = panggil(t, h.Sembunyi, http.MethodPut, polaUG+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": kunci, "sembunyi": true})
		if rec.Code != 200 || out["jumlah_tampil"] != float64(1) || out["jumlah_tersimpan"] != float64(2) {
			t.Fatalf("sembunyi %d: %d %v", i, rec.Code, out)
		}
	}
	_, out = panggil(t, h.Daftar, http.MethodGet, polaUG+"/ulasan", p+"/ulasan", nil)
	if ul, _ := out["ulasan"].([]any); len(ul) != 2 || ul[0].(map[string]any)["tersembunyi"] != true {
		t.Fatalf("daftar setelah sembunyi: %v", out)
	}
	if rec, out := panggil(t, h.Daftar, http.MethodGet, polaUG+"/ulasan", jalurUG(999999999)+"/ulasan", nil); rec.Code != 404 || out["error"] != "Brand tidak ditemukan." {
		t.Fatalf("daftar brand tidak ada: %d %v", rec.Code, out)
	}
	for _, akhiran := range []string{"", "/semua"} {
		rec, out = panggil(t, h.Publik, http.MethodGet, polaPB, jalurPB(brand, ""), nil)
		if akhiran == "/semua" {
			rec, out = panggil(t, h.Semua, http.MethodGet, polaPB+"/semua", jalurPB(brand, "/semua"), nil)
		}
		pub, _ := out["ulasan"].([]any)
		if rec.Code != 200 || len(pub) != 1 || pub[0].(map[string]any)["nama"] == "Nur Azizah" {
			t.Fatalf("publik%s tanpa yang disembunyikan: %d %s", akhiran, rec.Code, rec.Body.String())
		}
	}

	// Diambil ulang dengan ulasan yang sama: tetap tersembunyi.
	mundurkanAmbil(t, tx, brand)
	if rec, out := panggil(t, h.Perbarui, http.MethodPost, polaUG+"/perbarui", p+"/perbarui", nil); rec.Code != 200 || out["jumlah_tampil"] != float64(1) {
		t.Fatalf("ambil ulang: %d %v", rec.Code, out)
	}

	// Tampilkan lagi.
	if rec, out := panggil(t, h.Sembunyi, http.MethodPut, polaUG+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": kunci, "sembunyi": false}); rec.Code != 200 || out["jumlah_tampil"] != float64(2) {
		t.Fatalf("tampilkan: %d %v", rec.Code, out)
	}

	// Ganti tempat: ulasan dan daftar sembunyi dikosongkan.
	panggil(t, h.Sembunyi, http.MethodPut, polaUG+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": kunci, "sembunyi": true})
	if rec, _ := panggil(t, h.Put, http.MethodPut, polaUG, p, map[string]any{"tempat": "0x3:0x4", "aktif": false}); rec.Code != 200 {
		t.Fatalf("ganti tempat: %d", rec.Code)
	}
	var item, sembunyi int
	if err := tx.QueryRow(`SELECT (SELECT COUNT(*) FROM ulasan_google_item WHERE brand_id = ?), (SELECT COUNT(*) FROM ulasan_google_sembunyi WHERE brand_id = ?)`, brand, brand).Scan(&item, &sembunyi); err != nil || item != 0 || sembunyi != 0 {
		t.Fatalf("tersisa ulasan=%d sembunyi=%d (%v)", item, sembunyi, err)
	}
}

func TestKunciUlasanStabil(t *testing.T) {
	a := kunciUlasan(Ulasan{Nama: "A", Tanggal: "2026-01-01", Tautan: "https://www.google.com/maps/reviews/data=x"})
	if a != kunciUlasan(Ulasan{Nama: "B", Tanggal: "2025-01-01", Tautan: "https://www.google.com/maps/reviews/data=x"}) {
		t.Fatal("tautan sama harus kunci sama")
	}
	if kunciUlasan(Ulasan{Nama: "A", Tanggal: "1"}) == kunciUlasan(Ulasan{Nama: "A", Tanggal: "2"}) {
		t.Fatal("tanpa tautan: nama|tanggal berbeda harus kunci berbeda")
	}
}

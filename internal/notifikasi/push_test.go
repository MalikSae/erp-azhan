package notifikasi

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

func wib(s string) time.Time {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, ZonaWIB)
	if err != nil {
		panic(err)
	}
	return t
}

func TestJadwalKirim(t *testing.T) {
	for _, c := range []struct {
		dibuat, jenis, mau string
	}{
		{"2030-01-10 20:59", JenisPembayaranDiterima, "2030-01-10 20:59"},
		{"2030-01-10 21:00", JenisPembayaranDiterima, "2030-01-11 06:00"},
		{"2030-01-10 23:30", JenisPengumuman, "2030-01-11 06:00"},
		{"2030-01-11 00:00", JenisPengumuman, "2030-01-11 06:00"},
		{"2030-01-11 05:59", JenisBerangkat, "2030-01-11 06:00"},
		{"2030-01-11 06:00", JenisBerangkat, "2030-01-11 06:00"},
		{"2030-01-10 23:30", JenisHoldSeat, "2030-01-10 23:30"},
		{"2030-01-10 23:30", JenisProspekHold, "2030-01-10 23:30"},
		{"2030-01-11 02:00", JenisTabunganPengingat, "2030-01-11 02:00"},
	} {
		if got := JadwalKirim(wib(c.dibuat), c.jenis); !got.Equal(wib(c.mau)) {
			t.Errorf("%s %s: %s, mau %s", c.dibuat, c.jenis, got.In(ZonaWIB).Format("2006-01-02 15:04"), c.mau)
		}
	}
	// Basi: lebih dari 30 menit dari jadwal kirim.
	if basi(wib("2030-01-10 23:00"), JenisPengumuman, wib("2030-01-11 06:30")) {
		t.Error("06:30 untuk jadwal 06:00 belum basi")
	}
	if !basi(wib("2030-01-10 23:00"), JenisPengumuman, wib("2030-01-11 06:31")) {
		t.Error("06:31 untuk jadwal 06:00 harus basi")
	}
	if mulai, ok := awalJamTenang(wib("2030-01-11 03:00")); !ok || !mulai.Equal(wib("2030-01-10 21:00")) {
		t.Errorf("awal jam tenang 03:00: %v %v", mulai, ok)
	}
	if _, ok := awalJamTenang(wib("2030-01-11 12:00")); ok {
		t.Error("12:00 bukan jam tenang")
	}
}

// expoTiruan meniru Expo: catat pesan per request, jawab sesuai fungsi jawab.
type expoTiruan struct {
	mu       sync.Mutex
	request  [][]pesanExpo
	status   int // 0 = 200
	matiKe   map[string]bool
	terima   map[string]terimaExpo
	auth     []string
	srv      *httptest.Server
	urutanID int
}

func newExpoTiruan(t *testing.T) *expoTiruan {
	e := &expoTiruan{matiKe: map[string]bool{}, terima: map[string]terimaExpo{}}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.auth = append(e.auth, r.Header.Get("Authorization"))
		if e.status != 0 {
			w.WriteHeader(e.status)
			return
		}
		if r.URL.Path == "/terima" {
			_ = json.NewEncoder(w).Encode(map[string]any{"data": e.terima})
			return
		}
		var pesan []pesanExpo
		_ = json.NewDecoder(r.Body).Decode(&pesan)
		e.request = append(e.request, pesan)
		var tiket []tiketExpo
		for _, p := range pesan {
			if e.matiKe[p.To] {
				tiket = append(tiket, tiketExpo{Status: "error", Message: "tidak terdaftar", Details: detailExpo{Error: galatTokenMati}})
				continue
			}
			e.urutanID++
			tiket = append(tiket, tiketExpo{Status: "ok", ID: fmt.Sprintf("tiket-%d-%d", time.Now().UnixNano(), e.urutanID)})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": tiket})
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *expoTiruan) pesan() []pesanExpo {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []pesanExpo
	for _, r := range e.request {
		out = append(out, r...)
	}
	return out
}

func (e *expoTiruan) reset() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.request = nil
	e.status = 0
}

func akunBrand(t *testing.T, db *sql.DB, brand int64) int64 {
	t.Helper()
	u := strconv.FormatInt(time.Now().UnixNano(), 10)
	email := "pushw-" + u + "@uji.test"
	res, err := db.Exec(`INSERT INTO customer_accounts (brand_id, nama_lengkap, email, email_normal, no_hp, password_hash, status_agen)
		VALUES (?,?,?,?,?,?, 'tidak_aktif')`, brand, "Push Worker Uji", email, email, "0879"+u[len(u)-9:], "x")
	if err != nil {
		t.Fatal(err)
	}
	akun, _ := res.LastInsertId()
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM notifikasi WHERE akun_id = ?`, akun)
		_, _ = db.Exec(`DELETE FROM perangkat_push WHERE akun_id = ?`, akun)
		_, _ = db.Exec(`DELETE FROM customer_accounts WHERE id = ?`, akun)
	})
	return akun
}

func tokenUji(t *testing.T, db *sql.DB, akun int64, nama string) string {
	t.Helper()
	tok := fmt.Sprintf("ExponentPushToken[w%d%s]", akun, nama)
	if _, err := db.Exec(`INSERT INTO perangkat_push (akun_id, token, platform) VALUES (?,?, 'android')`, akun, tok); err != nil {
		t.Fatal(err)
	}
	return tok
}

func notifUji(t *testing.T, db *sql.DB, akun int64, jenis, judul string, dibuat time.Time) int64 {
	t.Helper()
	res, err := db.Exec(`INSERT INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id, dibuat_at) VALUES (?,?,?,?,?,?,?)`,
		akun, jenis, judul, "Rp5.000.000 · Umroh Uji", RefBooking, 77, dibuat)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	return id
}

func sudahDiproses(t *testing.T, db *sql.DB, id int64) bool {
	t.Helper()
	var at sql.NullTime
	if err := db.QueryRow(`SELECT push_at FROM notifikasi WHERE id = ?`, id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at.Valid
}

func hitung(t *testing.T, db *sql.DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func pengirimUji(db *sql.DB, e *expoTiruan, now *time.Time, akun ...int64) *Pengirim {
	k := newKlienExpo("token-rahasia-uji")
	k.urlKirim, k.urlTerima = e.srv.URL+"/kirim", e.srv.URL+"/terima"
	return &Pengirim{db: db, expo: k, now: func() time.Time { return *now }, saringAkun: akun}
}

func TestPushKirim(t *testing.T) {
	db := testdb.DB(t)
	ctx := context.Background()
	var brand int64
	if err := db.QueryRow(`SELECT id FROM brands ORDER BY id LIMIT 1`).Scan(&brand); err != nil {
		t.Fatal(err)
	}
	e := newExpoTiruan(t)
	a := akunBrand(t, db, brand)
	tanpaToken := akunBrand(t, db, brand)
	tokA1, tokA2 := tokenUji(t, db, a, "satu"), tokenUji(t, db, a, "dua")

	now := wib("2030-01-10 10:00")
	p := pengirimUji(db, e, &now, a, tanpaToken)

	segar := notifUji(t, db, a, JenisPembayaranDiterima, "Pembayaran diterima", now.Add(-time.Minute))
	lama := notifUji(t, db, a, JenisPembayaranDiterima, "Lama", now.Add(-2*time.Hour))
	jauh := notifUji(t, db, a, JenisPembayaranDiterima, "Jauh", now.Add(-48*time.Hour))
	sepi := notifUji(t, db, tanpaToken, JenisBookingLunas, "Booking lunas", now.Add(-time.Minute))

	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	ps := e.pesan()
	if len(ps) != 2 {
		t.Fatalf("pesan terkirim %d, mau 2 (satu notifikasi ke dua token): %+v", len(ps), ps)
	}
	ke := map[string]bool{}
	for _, m := range ps {
		ke[m.To] = true
		if m.Title != "Pembayaran diterima" || m.Body != "Rp5.000.000 · Umroh Uji" || m.ChannelID != "umum" || m.Sound != "default" {
			t.Errorf("isi pesan: %+v", m)
		}
		if m.Badge != 3 { // segar, lama, jauh: tiga notifikasi akun a belum dibaca
			t.Errorf("badge %d, mau 3", m.Badge)
		}
		if fmt.Sprint(m.Data["notifikasi_id"]) != strconv.FormatInt(segar, 10) || m.Data["ref_tipe"] != RefBooking ||
			fmt.Sprint(m.Data["ref_id"]) != "77" || m.Data["jenis"] != JenisPembayaranDiterima {
			t.Errorf("data pesan: %+v", m.Data)
		}
	}
	if !ke[tokA1] || !ke[tokA2] {
		t.Errorf("token tujuan: %v", ke)
	}
	if e.auth[0] != "Bearer token-rahasia-uji" {
		t.Errorf("header Authorization: %q", e.auth[0])
	}
	for nama, id := range map[string]int64{"segar": segar, "basi": lama, "di luar jendela": jauh, "tanpa token": sepi} {
		if !sudahDiproses(t, db, id) {
			t.Errorf("%s: push_at masih NULL", nama)
		}
	}
	if n := hitung(t, db, `SELECT COUNT(*) FROM push_tiket WHERE notifikasi_id = ?`, segar); n != 2 {
		t.Errorf("tiket tersimpan %d, mau 2", n)
	}

	// Putaran berikutnya tidak mengirim ulang.
	e.reset()
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(e.pesan()); n != 0 {
		t.Errorf("kirim ulang %d pesan", n)
	}

	// Galat sementara (5xx): klaim dilepas, dicoba lagi putaran berikutnya.
	ulang := notifUji(t, db, a, JenisDokumenDitolak, "Dokumen ditolak", now.Add(-time.Minute))
	e.reset()
	e.status = http.StatusBadGateway
	if err := p.KirimPutaran(ctx); err == nil {
		t.Error("galat 502 tidak dilaporkan")
	}
	if sudahDiproses(t, db, ulang) {
		t.Error("galat sementara: push_at tidak dilepas")
	}
	e.reset()
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(e.pesan()); n != 2 || !sudahDiproses(t, db, ulang) {
		t.Errorf("percobaan ulang: %d pesan, diproses=%v", n, sudahDiproses(t, db, ulang))
	}

	// Token dilaporkan tidak terdaftar saat kirim: token dihapus, token lain tetap.
	e.reset()
	e.matiKe[tokA2] = true
	notifUji(t, db, a, JenisDokumenDiverifikasi, "Dokumen diverifikasi", now.Add(-time.Minute))
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	if hitung(t, db, `SELECT COUNT(*) FROM perangkat_push WHERE token = ?`, tokA2) != 0 ||
		hitung(t, db, `SELECT COUNT(*) FROM perangkat_push WHERE token = ?`, tokA1) != 1 {
		t.Error("token mati tidak dihapus, atau token sehat ikut terhapus")
	}
}

func TestPushJamTenang(t *testing.T) {
	db := testdb.DB(t)
	ctx := context.Background()
	var brand int64
	if err := db.QueryRow(`SELECT id FROM brands ORDER BY id LIMIT 1`).Scan(&brand); err != nil {
		t.Fatal(err)
	}
	e := newExpoTiruan(t)
	a := akunBrand(t, db, brand)
	tokenUji(t, db, a, "x")

	now := wib("2030-01-10 23:00")
	p := pengirimUji(db, e, &now, a)
	biasa := notifUji(t, db, a, JenisPengumuman, "Pengumuman", wib("2030-01-10 22:40"))
	hold := notifUji(t, db, a, JenisHoldSeat, "Hold seat berakhir", wib("2030-01-10 22:40"))
	tabungan := notifUji(t, db, a, JenisTabunganPengingat, "Waktunya menabung", wib("2030-01-10 22:50"))
	sebelum := notifUji(t, db, a, JenisPembayaranDiterima, "Sebelum jam tenang", wib("2030-01-10 20:45"))

	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	judul := map[string]bool{}
	for _, m := range e.pesan() {
		judul[m.Title] = true
	}
	if !judul["Hold seat berakhir"] || !judul["Waktunya menabung"] || judul["Pengumuman"] || len(judul) != 2 {
		t.Errorf("terkirim saat jam tenang: %v", judul)
	}
	if sudahDiproses(t, db, biasa) {
		t.Error("pengumuman jam tenang diklaim")
	}
	if !sudahDiproses(t, db, hold) || !sudahDiproses(t, db, tabungan) {
		t.Error("pengecualian jam tenang belum diproses")
	}
	// Dibuat 20.45, jadwal 20.45: pukul 23.00 sudah basi, tidak dikirim tetapi diproses.
	if !sudahDiproses(t, db, sebelum) {
		t.Error("notifikasi basi sebelum jam tenang belum diproses")
	}

	// 06.05: pengumuman yang ditahan dikirim.
	e.reset()
	now = wib("2030-01-11 06:05")
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	if ps := e.pesan(); len(ps) != 1 || ps[0].Title != "Pengumuman" || !sudahDiproses(t, db, biasa) {
		t.Errorf("pukul 06.05: %+v", ps)
	}

	// Ditahan lalu API mati sampai 06.40: basi, tidak dikirim.
	e.reset()
	now = wib("2030-01-11 23:00")
	telat := notifUji(t, db, a, JenisPengumuman, "Telat", wib("2030-01-11 22:00"))
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	now = wib("2030-01-12 06:40")
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(e.pesan()); n != 0 || !sudahDiproses(t, db, telat) {
		t.Errorf("push basi dikirim: %d pesan, diproses=%v", n, sudahDiproses(t, db, telat))
	}
}

func TestPushPerBrand(t *testing.T) {
	db := testdb.DB(t)
	ctx := context.Background()
	rows, err := db.Query(`SELECT id FROM brands ORDER BY id LIMIT 2`)
	if err != nil {
		t.Fatal(err)
	}
	var brand []int64
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		brand = append(brand, id)
	}
	rows.Close()
	if len(brand) < 2 {
		t.Skip("butuh dua brand")
	}
	e := newExpoTiruan(t)
	a, b := akunBrand(t, db, brand[0]), akunBrand(t, db, brand[1])
	tokenUji(t, db, a, "x")
	tokenUji(t, db, b, "x")
	now := wib("2030-01-10 10:00")
	p := pengirimUji(db, e, &now, a, b)
	notifUji(t, db, a, JenisBookingLunas, "Booking lunas", now.Add(-time.Minute))
	notifUji(t, db, b, JenisBookingLunas, "Booking lunas", now.Add(-time.Minute))
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.request) != 2 || len(e.request[0]) != 1 || len(e.request[1]) != 1 {
		t.Errorf("request per brand: %d request", len(e.request))
	}
}

// Beberapa instance API menjalankan putaran bersamaan: tiap notifikasi hanya dikirim sekali (FOR UPDATE SKIP LOCKED + klaim).
// SKIP LOCKED boleh melewati baris yang sedang terkunci instance lain; baris itu terkirim di putaran berikutnya.
// Karena itu putaran diulang sampai antrean habis sebelum menghitung.
func TestPushKlaimParalel(t *testing.T) {
	db := testdb.DB(t)
	ctx := context.Background()
	var brand int64
	if err := db.QueryRow(`SELECT id FROM brands ORDER BY id LIMIT 1`).Scan(&brand); err != nil {
		t.Fatal(err)
	}
	e := newExpoTiruan(t)
	a := akunBrand(t, db, brand)
	tokenUji(t, db, a, "x")
	now := wib("2030-01-10 10:00")
	for i := 0; i < 30; i++ {
		notifUji(t, db, a, JenisBookingLunas, fmt.Sprint("Booking ", i), now.Add(-time.Minute))
	}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := pengirimUji(db, e, &now, a).KirimPutaran(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for i := 0; i < 5; i++ {
		sebelum := len(e.pesan())
		if err := pengirimUji(db, e, &now, a).KirimPutaran(ctx); err != nil {
			t.Fatal(err)
		}
		if len(e.pesan()) == sebelum {
			break
		}
	}
	judul := map[string]int{}
	for _, m := range e.pesan() {
		judul[m.Title]++
	}
	if len(judul) != 30 {
		t.Errorf("notifikasi terkirim %d, mau 30", len(judul))
	}
	for j, n := range judul {
		if n != 1 {
			t.Errorf("%s terkirim %d kali", j, n)
		}
	}
}

func TestPushTandaTerima(t *testing.T) {
	db := testdb.DB(t)
	ctx := context.Background()
	var brand int64
	if err := db.QueryRow(`SELECT id FROM brands ORDER BY id LIMIT 1`).Scan(&brand); err != nil {
		t.Fatal(err)
	}
	e := newExpoTiruan(t)
	a := akunBrand(t, db, brand)
	sehat, mati := tokenUji(t, db, a, "sehat"), tokenUji(t, db, a, "mati")
	now := wib("2030-01-10 10:00")
	p := pengirimUji(db, e, &now, a)
	n := notifUji(t, db, a, JenisBookingLunas, "Booking lunas", now.Add(-time.Minute))
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	// Tiket terlalu baru belum dicek.
	if err := p.CekTandaTerima(ctx); err != nil {
		t.Fatal(err)
	}
	if hitung(t, db, `SELECT COUNT(*) FROM push_tiket WHERE notifikasi_id = ?`, n) != 2 {
		t.Fatal("tiket baru ikut dicek")
	}
	// Buat tiket "lama" sesuai jam uji, lalu jawab: satu ok, satu token mati.
	_, _ = db.Exec(`UPDATE push_tiket SET dibuat_at = ? WHERE notifikasi_id = ?`, now.Add(-20*time.Minute), n)
	rows, err := db.Query(`SELECT t.tiket, pp.token FROM push_tiket t JOIN perangkat_push pp ON pp.id = t.perangkat_id WHERE t.notifikasi_id = ?`, n)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tk, tok string
		_ = rows.Scan(&tk, &tok)
		if tok == mati {
			e.terima[tk] = terimaExpo{Status: "error", Details: detailExpo{Error: galatTokenMati}}
		} else {
			e.terima[tk] = terimaExpo{Status: "ok"}
		}
	}
	rows.Close()
	if err := p.CekTandaTerima(ctx); err != nil {
		t.Fatal(err)
	}
	if hitung(t, db, `SELECT COUNT(*) FROM perangkat_push WHERE token = ?`, mati) != 0 {
		t.Error("token mati dari tanda terima tidak dihapus")
	}
	if hitung(t, db, `SELECT COUNT(*) FROM perangkat_push WHERE token = ?`, sehat) != 1 {
		t.Error("token sehat terhapus")
	}
	if c := hitung(t, db, `SELECT COUNT(*) FROM push_tiket WHERE notifikasi_id = ?`, n); c != 0 {
		t.Errorf("tiket tersisa %d setelah dijawab", c)
	}

	// Tiket yang tidak pernah dijawab dibuang setelah 24 jam.
	e.terima = map[string]terimaExpo{}
	n2 := notifUji(t, db, a, JenisBookingLunas, "Booking lunas 2", now.Add(-time.Minute))
	if err := p.KirimPutaran(ctx); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`UPDATE push_tiket SET dibuat_at = ? WHERE notifikasi_id = ?`, now.Add(-25*time.Hour), n2)
	if err := p.CekTandaTerima(ctx); err != nil {
		t.Fatal(err)
	}
	if c := hitung(t, db, `SELECT COUNT(*) FROM push_tiket WHERE notifikasi_id = ?`, n2); c != 0 {
		t.Errorf("tiket kedaluwarsa tersisa %d", c)
	}
}

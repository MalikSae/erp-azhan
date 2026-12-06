package metacapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

const tokenUji = "EAABtokenUjiRahasia1234567890"

func aktifkanBrand(t *testing.T, tx *sql.Tx, brandID int64, aktif bool) {
	t.Helper()
	t.Setenv("JWT_SECRET", kunciUji)
	enc, err := enkripsi(tokenUji)
	if err != nil {
		t.Fatal(err)
	}
	testdb.Exec(t, tx, `INSERT INTO meta_capi_brand (brand_id, pixel_id, token_enc, token_akhir, aktif) VALUES (?, '123456789012', ?, '7890', ?)
		ON DUPLICATE KEY UPDATE aktif = VALUES(aktif), token_enc = VALUES(token_enc)`, brandID, enc, aktif)
}

func jumlah(t *testing.T, tx *sql.Tx, q string, args ...any) int {
	t.Helper()
	var n int
	if err := tx.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

type skenario struct {
	brand, akun, booking int64
	email                string
}

func siapkan(t *testing.T, tx *sql.Tx) skenario {
	t.Helper()
	var s skenario
	var jadwal int64
	jadwal, s.brand = testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-05-01"})
	s.akun = testdb.NewAkun(t, tx, s.brand, testdb.AkunOpts{Nama: "Pemesan CAPI"})
	jid := testdb.NewJamaah(t, tx, s.brand, testdb.JamaahOpts{Nama: "Jamaah CAPI"})
	s.booking, _ = testdb.NewBookingPax(t, tx, jadwal, "baru", 30000000, testdb.Pax{JamaahID: jid})
	testdb.Exec(t, tx, `UPDATE bookings SET customer_account_id = ? WHERE id = ?`, s.akun, s.booking)
	if err := tx.QueryRow(`SELECT email FROM customer_accounts WHERE id = ?`, s.akun).Scan(&s.email); err != nil {
		t.Fatal(err)
	}
	return s
}

var setuju = &Atribusi{Persetujuan: true, Sumber: "web", FBP: "fb.1.1700000000.42", URL: "https://hana.contoh.id/paket/umroh/a", UserAgent: "Mozilla/5.0 Uji"}

func TestAntreanLeadPurchase(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	s := siapkan(t, tx)
	now := time.Now()

	// Brand belum aktif: tidak ada apa pun yang disimpan.
	AntrekanLead(ctx, tx, s.booking, setuju, "203.0.113.5", "node", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE booking_id = ?`, s.booking); n != 0 {
		t.Fatalf("brand nonaktif: %d event", n)
	}
	aktifkanBrand(t, tx, s.brand, true)

	// Persetujuan bukan syarat lagi (keputusan 2026-12-06): atribusi tanpa persetujuan tetap tercatat.
	AntrekanLead(ctx, tx, s.booking, &Atribusi{Persetujuan: false, Sumber: "web", FBP: "fb.1.1700000000.42", UserAgent: "Mozilla/5.0 Uji", URL: "https://hana.contoh.id/paket/umroh/a"}, "203.0.113.5", "node", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_atribusi WHERE booking_id = ? AND persetujuan_pemasaran = 0`, s.booking); n != 1 {
		t.Fatalf("tanpa persetujuan: %d atribusi, mau 1", n)
	}

	AntrekanLead(ctx, tx, s.booking, setuju, "203.0.113.5", "node", now)
	AntrekanLead(ctx, tx, s.booking, setuju, "203.0.113.5", "node", now) // ulang: tidak ganda
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE booking_id = ? AND event_name = 'Lead'`, s.booking); n != 1 {
		t.Fatalf("Lead: %d event, mau 1", n)
	}
	var payload string
	if err := tx.QueryRow(`SELECT payload FROM meta_capi_event WHERE booking_id = ? AND event_name = 'Lead'`, s.booking).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(payload, s.email) {
		t.Fatal("email mentah tidak boleh tersimpan di payload")
	}
	var e event
	if err := json.Unmarshal([]byte(payload), &e); err != nil {
		t.Fatal(err)
	}
	if e.ActionSource != "website" || e.UserData.Em[0] != hashEmail(s.email) || e.UserData.FBP != "fb.1.1700000000.42" ||
		e.UserData.ClientIPAddress != "203.0.113.5" || e.UserData.ClientUserAgent != "Mozilla/5.0 Uji" || e.EventID != "booking-"+itoa(s.booking)+"-lead" {
		t.Fatalf("payload Lead: %+v", e)
	}

	// Masuk dp pertama kali: Purchase senilai total harga; dp -> lunas tidak menambah event.
	AntrekanStatusBooking(ctx, tx, s.booking, "baru", "dp", now)
	AntrekanStatusBooking(ctx, tx, s.booking, "dp", "lunas", now)
	AntrekanStatusBooking(ctx, tx, s.booking, "baru", "dp", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE booking_id = ? AND event_name = 'Purchase'`, s.booking); n != 1 {
		t.Fatalf("Purchase: %d event, mau 1", n)
	}
	if err := tx.QueryRow(`SELECT payload FROM meta_capi_event WHERE booking_id = ? AND event_name = 'Purchase'`, s.booking).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	e = event{}
	_ = json.Unmarshal([]byte(payload), &e)
	if e.ActionSource != "system_generated" || e.CustomData["value"] != float64(30000000) || e.CustomData["currency"] != "IDR" || e.UserData.FBP == "" {
		t.Fatalf("payload Purchase: %+v", e)
	}
}

func TestPurchaseTanpaAtribusiDanRollback(t *testing.T) {
	db, tx := testdb.Tx(t)
	_ = db
	ctx := context.Background()
	s := siapkan(t, tx)
	aktifkanBrand(t, tx, s.brand, true)
	// Booking admin (tanpa atribusi persetujuan): tidak ada Purchase.
	AntrekanStatusBooking(ctx, tx, s.booking, "baru", "dp", time.Now())
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE booking_id = ?`, s.booking); n != 0 {
		t.Fatalf("booking tanpa atribusi: %d event", n)
	}
	// Rollback savepoint: event yang diantrekan ikut hilang.
	testdb.Exec(t, tx, `SAVEPOINT sp_capi`)
	AntrekanLead(ctx, tx, s.booking, setuju, "203.0.113.5", "", time.Now())
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE booking_id = ?`, s.booking); n != 1 {
		t.Fatalf("sebelum rollback: %d", n)
	}
	testdb.Exec(t, tx, `ROLLBACK TO SAVEPOINT sp_capi`)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE booking_id = ?`, s.booking); n != 0 {
		t.Fatalf("sesudah rollback: %d event tersisa", n)
	}
}

func TestAntreanDaftar(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	s := siapkan(t, tx)
	aktifkanBrand(t, tx, s.brand, true)
	AntrekanDaftar(ctx, tx, s.akun, &Atribusi{Persetujuan: true, Sumber: "app"}, "198.51.100.7", "okhttp/4", time.Now())
	var payload string
	if err := tx.QueryRow(`SELECT payload FROM meta_capi_event WHERE akun_id = ? AND event_name = 'CompleteRegistration'`, s.akun).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var e event
	_ = json.Unmarshal([]byte(payload), &e)
	if e.ActionSource != "app" || e.UserData.ClientUserAgent != "okhttp/4" || len(e.UserData.Ph) != 1 {
		t.Fatalf("payload daftar: %+v", e)
	}
}

func TestWorkerKirimDanCobaLagi(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	s := siapkan(t, tx)
	aktifkanBrand(t, tx, s.brand, true)
	now := time.Now()
	AntrekanLead(ctx, tx, s.booking, setuju, "203.0.113.5", "", now)

	var mu sync.Mutex
	status := http.StatusInternalServerError
	var diterima []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		diterima = append(diterima, r.URL.Path+" "+string(b))
		w.WriteHeader(status)
		if status == http.StatusOK {
			_, _ = w.Write([]byte(`{"events_received":1}`))
		} else {
			_, _ = w.Write([]byte(`{"error":{"message":"gagal untuk ` + tokenUji + `"}}`))
		}
	}))
	defer srv.Close()
	lama := alamatGraph
	alamatGraph = srv.URL
	defer func() { alamatGraph = lama }()

	// 5xx: tetap antre dengan percobaan 1 dan jadwal coba lagi; token tidak bocor ke galat.
	if err := KirimAntrean(ctx, tx, now); err != nil {
		t.Fatal(err)
	}
	var st, galat string
	var coba int
	if err := tx.QueryRow(`SELECT status, percobaan, COALESCE(galat_terakhir,'') FROM meta_capi_event WHERE booking_id = ?`, s.booking).Scan(&st, &coba, &galat); err != nil {
		t.Fatal(err)
	}
	if st != "antre" || coba != 1 || strings.Contains(galat, tokenUji) {
		t.Fatalf("setelah 500: status=%s percobaan=%d galat=%q", st, coba, galat)
	}
	if !strings.Contains(diterima[0], "/123456789012/events") || !strings.Contains(diterima[0], `"event_name":"Lead"`) {
		t.Fatalf("permintaan: %s", diterima[0])
	}

	// Waktu coba lagi tercapai, Meta menerima: terkirim.
	status = http.StatusOK
	if err := KirimAntrean(ctx, tx, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(`SELECT status FROM meta_capi_event WHERE booking_id = ?`, s.booking).Scan(&st); err != nil {
		t.Fatal(err)
	}
	if st != "terkirim" {
		t.Fatalf("status %s, mau terkirim", st)
	}

	// 400 (mis. token salah): langsung gagal tanpa coba lagi.
	AntrekanStatusBooking(ctx, tx, s.booking, "baru", "dp", now)
	status = http.StatusBadRequest
	if err := KirimAntrean(ctx, tx, now.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(`SELECT status, COALESCE(galat_terakhir,'') FROM meta_capi_event WHERE booking_id = ? AND event_name = 'Purchase'`, s.booking).Scan(&st, &galat); err != nil {
		t.Fatal(err)
	}
	if st != "gagal" || strings.Contains(galat, tokenUji) || !strings.Contains(galat, "***") {
		t.Fatalf("setelah 400: status=%s galat=%q", st, galat)
	}

	// Brand dimatikan: event baru ditahan (tidak dikirim, tetap antre).
	aktifkanBrand(t, tx, s.brand, false)
	testdb.Exec(t, tx, `UPDATE meta_capi_brand SET aktif = 1 WHERE brand_id = ?`, s.brand)
	AntrekanDaftar(ctx, tx, s.akun, setuju, "203.0.113.5", "", now)
	testdb.Exec(t, tx, `UPDATE meta_capi_brand SET aktif = 0 WHERE brand_id = ?`, s.brand)
	n := len(diterima)
	if err := KirimAntrean(ctx, tx, now.Add(4*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(diterima) != n {
		t.Fatal("brand nonaktif tidak boleh mengirim")
	}
	if c := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ? AND event_name = 'CompleteRegistration' AND status = 'antre'`, s.akun); c != 1 {
		t.Fatalf("event brand nonaktif harus tetap antre: %d", c)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

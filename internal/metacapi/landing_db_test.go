package metacapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

const tokenLanding = "EAABtokenLandingAgen0987654321"

// landingUji membuat landing page fixture dengan Pixel ID sendiri; denganToken mengisi token CAPI-nya.
func landingUji(t *testing.T, tx *sql.Tx, brandID int64, denganToken bool) int64 {
	t.Helper()
	t.Setenv("JWT_SECRET", kunciUji)
	res, err := tx.Exec(`INSERT INTO landing_pages (brand_id, nama, slug, kategori, status) VALUES (?, 'Landing Uji CAPI', ?, 'promo', 'tayang')`,
		brandID, "landing-uji-capi-"+itoa(time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	in := SimpanLanding{PixelID: "998877665544"}
	if denganToken {
		token := tokenLanding
		in.Token = &token
	}
	if err := SimpanKonfigLanding(context.Background(), tx, id, brandID, 0, in); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestSimpanKonfigLanding(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	s := siapkan(t, tx)
	id := landingUji(t, tx, s.brand, true)

	k, err := BacaKonfigLanding(ctx, tx, id)
	if err != nil || k.PixelID != "998877665544" || !k.TokenTersimpan || k.TokenAkhir != "4321" {
		t.Fatalf("konfig: %+v, %v", k, err)
	}
	var enc []byte
	if err := tx.QueryRow(`SELECT token_enc FROM meta_capi_landing_page WHERE landing_page_id = ?`, id).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), tokenLanding) {
		t.Fatal("token tersimpan tanpa enkripsi")
	}

	var g *GalatIsian
	if err := SimpanKonfigLanding(ctx, tx, id, s.brand, 0, SimpanLanding{PixelID: "12ab"}); !errors.As(err, &g) || g.Pesan != "Pixel ID harus 8 sampai 20 angka." {
		t.Fatalf("pixel salah: %v", err)
	}
	pendek := "abc"
	if err := SimpanKonfigLanding(ctx, tx, id, s.brand, 0, SimpanLanding{PixelID: "998877665544", Token: &pendek}); !errors.As(err, &g) {
		t.Fatalf("token salah: %v", err)
	}
	// Token tersimpan tanpa Pixel ID ditolak; token tidak diisi ulang = tetap.
	if err := SimpanKonfigLanding(ctx, tx, id, s.brand, 0, SimpanLanding{}); !errors.As(err, &g) || g.Pesan != "Isi Pixel ID." {
		t.Fatalf("pixel kosong dengan token: %v", err)
	}
	if err := SimpanKonfigLanding(ctx, tx, id, s.brand, 0, SimpanLanding{PixelID: "112233445566"}); err != nil {
		t.Fatal(err)
	}
	if k, _ = BacaKonfigLanding(ctx, tx, id); k.PixelID != "112233445566" || !k.TokenTersimpan {
		t.Fatalf("setelah ganti pixel: %+v", k)
	}
	// Hapus token lalu kosongkan Pixel ID: baris hilang.
	if err := SimpanKonfigLanding(ctx, tx, id, s.brand, 0, SimpanLanding{PixelID: "112233445566", HapusToken: true}); err != nil {
		t.Fatal(err)
	}
	if k, _ = BacaKonfigLanding(ctx, tx, id); k.TokenTersimpan || k.TokenAkhir != "" {
		t.Fatalf("setelah hapus token: %+v", k)
	}
	if landingAktif(ctx, tx, s.brand, id) {
		t.Fatal("landing tanpa token tidak boleh aktif")
	}
	if err := SimpanKonfigLanding(ctx, tx, id, s.brand, 0, SimpanLanding{}); err != nil {
		t.Fatal(err)
	}
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_landing_page WHERE landing_page_id = ?`, id); n != 0 {
		t.Fatalf("baris konfig tersisa: %d", n)
	}
}

func TestEventKeDuaDataset(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	s := siapkan(t, tx)
	now := time.Now()
	id := landingUji(t, tx, s.brand, true)
	dariLanding := *setuju
	dariLanding.LandingPageID = id

	// Brand tanpa CAPI aktif: hanya dataset landing page yang menerima.
	AntrekanLanding(ctx, tx, s.brand, id, EventPageView, "pv-aaaaaaaa", &dariLanding, "203.0.113.5", "node", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE event_id LIKE ?`, "lp"+itoa(id)+"-pv-aaaaaaaa%"); n != 1 {
		t.Fatalf("PageView brand nonaktif: %d baris, mau 1", n)
	}

	aktifkanBrand(t, tx, s.brand, true)
	AntrekanLanding(ctx, tx, s.brand, id, EventLead, "klik-bbbbbbbb", &dariLanding, "203.0.113.5", "node", now)
	AntrekanLanding(ctx, tx, s.brand, id, EventLead, "klik-bbbbbbbb", &dariLanding, "203.0.113.5", "node", now) // ulang: tidak ganda
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE event_id = ? AND landing_page_id IS NULL`, "lp"+itoa(id)+"-klik-bbbbbbbb"); n != 1 {
		t.Fatalf("klik ke brand: %d", n)
	}
	var payload string
	if err := tx.QueryRow(`SELECT payload FROM meta_capi_event WHERE event_id = ? AND landing_page_id = ?`, "lp"+itoa(id)+"-klik-bbbbbbbb#lp", id).Scan(&payload); err != nil {
		t.Fatalf("klik ke landing page: %v", err)
	}
	var e event
	_ = json.Unmarshal([]byte(payload), &e)
	// event_id di payload sama dengan yang dikirim browser pixel (deduplikasi), tanpa awalan atau akhiran.
	if e.EventID != "klik-bbbbbbbb" || e.EventName != "Lead" || e.ActionSource != "website" || e.UserData.FBP != "fb.1.1700000000.42" ||
		e.UserData.ClientIPAddress != "203.0.113.5" || e.UserData.ClientUserAgent != "Mozilla/5.0 Uji" || len(e.UserData.Em) != 0 {
		t.Fatalf("payload klik: %+v", e)
	}
	// Event tak dikenal, event_id rusak, dan sumber app ditolak diam-diam.
	AntrekanLanding(ctx, tx, s.brand, id, "Purchase", "pv-cccccccc", &dariLanding, "", "", now)
	AntrekanLanding(ctx, tx, s.brand, id, EventPageView, "x", &dariLanding, "", "", now)
	AntrekanLanding(ctx, tx, s.brand, id, EventPageView, "pv-dddddddd", &Atribusi{Persetujuan: true, Sumber: "app"}, "", "", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE event_id LIKE ? OR event_id LIKE ?`, "%pv-cccccccc%", "%pv-dddddddd%"); n != 0 {
		t.Fatalf("event tidak sah tersimpan: %d", n)
	}

	// Daftar akun dan booking setelah membuka landing page: brand dan landing page sama-sama menerima.
	AntrekanDaftar(ctx, tx, s.akun, &dariLanding, "203.0.113.5", "node", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ? AND event_name = 'CompleteRegistration'`, s.akun); n != 2 {
		t.Fatalf("CompleteRegistration: %d baris, mau 2", n)
	}
	AntrekanLead(ctx, tx, s.booking, &dariLanding, "203.0.113.5", "node", now)
	AntrekanStatusBooking(ctx, tx, s.booking, "baru", "dp", now)
	for _, nama := range []string{"Lead", "Purchase"} {
		if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE booking_id = ? AND event_name = ? AND landing_page_id = ?`, s.booking, nama, id); n != 1 {
			t.Fatalf("%s ke landing page: %d", nama, n)
		}
		if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE booking_id = ? AND event_name = ? AND landing_page_id IS NULL`, s.booking, nama); n != 1 {
			t.Fatalf("%s ke brand: %d", nama, n)
		}
	}

	// Landing page brand lain atau tanpa token tidak menerima apa pun.
	tanpaToken := landingUji(t, tx, s.brand, false)
	akunLain := testdb.NewAkun(t, tx, s.brand, testdb.AkunOpts{Nama: "Pendaftar Lain"})
	lain := *setuju
	lain.LandingPageID = tanpaToken
	AntrekanDaftar(ctx, tx, akunLain, &lain, "203.0.113.5", "node", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ?`, akunLain); n != 1 {
		t.Fatalf("landing tanpa token: %d baris, mau 1 (brand saja)", n)
	}
	if landingAktif(ctx, tx, s.brand+999999, id) {
		t.Fatal("landing page dipakai brand lain")
	}
}

func TestWorkerDatasetLanding(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	s := siapkan(t, tx)
	now := time.Now()
	aktifkanBrand(t, tx, s.brand, true)
	id := landingUji(t, tx, s.brand, true)
	dariLanding := *setuju
	dariLanding.LandingPageID = id
	AntrekanLanding(ctx, tx, s.brand, id, EventPageView, "pv-eeeeeeee", &dariLanding, "203.0.113.5", "node", now)

	var mu sync.Mutex
	var diterima []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		diterima = append(diterima, r.URL.Path+"?"+r.URL.RawQuery+" "+string(b))
		_, _ = w.Write([]byte(`{"events_received":1}`))
	}))
	defer srv.Close()
	lama := alamatGraph
	alamatGraph = srv.URL
	defer func() { alamatGraph = lama }()

	if err := KirimAntrean(ctx, tx, now); err != nil {
		t.Fatal(err)
	}
	// Satu permintaan ke dataset brand (token brand), satu ke dataset landing page (token landing page); tidak tertukar.
	var keBrand, keLanding int
	for _, d := range diterima {
		if !strings.Contains(d, "pv-eeeeeeee") {
			continue
		}
		switch {
		case strings.Contains(d, "/123456789012/events") && strings.Contains(d, tokenUji) && !strings.Contains(d, tokenLanding):
			keBrand++
		case strings.Contains(d, "/998877665544/events") && strings.Contains(d, tokenLanding) && !strings.Contains(d, tokenUji):
			keLanding++
		default:
			t.Fatalf("permintaan tidak dikenal: %s", d)
		}
	}
	if keBrand != 1 || keLanding != 1 {
		t.Fatalf("brand=%d landing=%d, mau 1 dan 1", keBrand, keLanding)
	}
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE event_id LIKE ? AND status = 'terkirim'`, "lp"+itoa(id)+"-pv-eeeeeeee%"); n != 2 {
		t.Fatalf("terkirim: %d, mau 2", n)
	}

	// Token landing page dihapus setelah event diantrekan: event ditahan, bukan dikirim dengan token brand.
	AntrekanLanding(ctx, tx, s.brand, id, EventLead, "klik-ffffffff", &dariLanding, "203.0.113.5", "node", now)
	if err := SimpanKonfigLanding(ctx, tx, id, s.brand, 0, SimpanLanding{PixelID: "998877665544", HapusToken: true}); err != nil {
		t.Fatal(err)
	}
	n := len(diterima)
	if err := KirimAntrean(ctx, tx, now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, d := range diterima[n:] {
		if strings.Contains(d, "/998877665544/") {
			t.Fatalf("dataset landing tanpa token tetap dikirimi: %s", d)
		}
	}
	if c := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE event_id = ? AND status = 'antre'`, "lp"+itoa(id)+"-klik-ffffffff#lp"); c != 1 {
		t.Fatalf("event landing tanpa token harus tetap antre: %d", c)
	}
}

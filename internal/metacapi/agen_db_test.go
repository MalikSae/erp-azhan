package metacapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

func TestHashNamaKota(t *testing.T) {
	if d, b := pisahNama("  Siti  Nur Aisyah "); d != "Siti" || b != "Aisyah" {
		t.Fatalf("pisahNama = %q %q", d, b)
	}
	if d, b := pisahNama("Budi"); d != "Budi" || b != "" {
		t.Fatalf("pisahNama satu kata = %q %q", d, b)
	}
	if hashKota("Kota Bandung") != hashSHA256("bandung") || hashKota("Kab. Bogor") != hashSHA256("bogor") ||
		hashKota("Kabupaten Bandung Barat") != hashSHA256("bandungbarat") || hashKota("") != "" {
		t.Fatal("hashKota tidak sesuai")
	}
}

// Event agen hanya ke pixel landing page Rekrutmen Agen; tanpa landing page tidak ada event; Purchase sekali.
func TestEventAgenKePixelLanding(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	s := siapkan(t, tx)
	now := time.Now()
	aktifkanBrand(t, tx, s.brand, true) // brand aktif pun tidak menerima event agen
	testdb.Exec(t, tx, `UPDATE brands SET biaya_pendaftaran_agen = 1500000 WHERE id = ?`, s.brand)
	testdb.Exec(t, tx, `UPDATE customer_accounts SET nama_lengkap = 'Siti Aisyah', domisili = 'Kota Bandung' WHERE id = ?`, s.akun)

	// Tanpa landing page: atribusi tersimpan, tidak ada event.
	tanpaLanding := *setuju
	tanpaLanding.Persetujuan = false
	AntrekanPengajuanAgen(ctx, tx, s.akun, &tanpaLanding, "203.0.113.5", "node", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ?`, s.akun); n != 0 {
		t.Fatalf("tanpa landing page: %d event", n)
	}
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_atribusi WHERE akun_id = ?`, s.akun); n != 1 {
		t.Fatalf("atribusi akun: %d, mau 1", n)
	}

	// Landing page promo: bukan Rekrutmen Agen, tidak menerima.
	promo := landingUji(t, tx, s.brand, true)
	dariPromo := tanpaLanding
	dariPromo.LandingPageID = promo
	AntrekanPengajuanAgen(ctx, tx, s.akun, &dariPromo, "203.0.113.5", "node", now)
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ?`, s.akun); n != 0 {
		t.Fatalf("landing promo: %d event", n)
	}

	// Landing page Rekrutmen Agen: InitiateCheckout ke pixel landing saja.
	rekrutmen := landingUji(t, tx, s.brand, true)
	testdb.Exec(t, tx, `UPDATE landing_pages SET kategori = 'rekrutmen_agen' WHERE id = ?`, rekrutmen)
	dariRekrutmen := tanpaLanding
	dariRekrutmen.LandingPageID = rekrutmen
	AntrekanPengajuanAgen(ctx, tx, s.akun, &dariRekrutmen, "203.0.113.5", "node", now)
	px := idPixel(t, tx, rekrutmen, "998877665544")
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ? AND event_name = 'InitiateCheckout' AND landing_pixel_id = ?`, s.akun, px); n != 1 {
		t.Fatalf("InitiateCheckout ke pixel landing: %d, mau 1", n)
	}
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ? AND landing_pixel_id IS NULL`, s.akun); n != 0 {
		t.Fatalf("event agen ke dataset brand: %d", n)
	}
	var payload string
	if err := tx.QueryRow(`SELECT payload FROM meta_capi_event WHERE akun_id = ? AND event_name = 'InitiateCheckout'`, s.akun).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var e event
	_ = json.Unmarshal([]byte(payload), &e)
	if e.CustomData["value"] != float64(1500000) || e.CustomData["content_category"] != "agen" || e.UserData.Em[0] != hashEmail(s.email) ||
		e.UserData.Fn[0] != hashSHA256("siti") || e.UserData.Ln[0] != hashSHA256("aisyah") || e.UserData.Ct[0] != hashSHA256("bandung") ||
		e.UserData.FBP != "fb.1.1700000000.42" || e.ActionSource != "website" {
		t.Fatalf("payload InitiateCheckout: %+v", e)
	}

	// Aktif: Purchase sekali ke landing page terakhir (dari atribusi tersimpan), walau dipanggil ulang.
	AntrekanAgenAktif(ctx, tx, s.akun, now)
	AntrekanAgenAktif(ctx, tx, s.akun, now.Add(time.Hour))
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ? AND event_name = 'Purchase' AND landing_pixel_id = ?`, s.akun, px); n != 1 {
		t.Fatalf("Purchase agen: %d, mau 1", n)
	}
	if err := tx.QueryRow(`SELECT payload FROM meta_capi_event WHERE akun_id = ? AND event_name = 'Purchase'`, s.akun).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	e = event{}
	_ = json.Unmarshal([]byte(payload), &e)
	if e.ActionSource != "system_generated" || e.CustomData["value"] != float64(1500000) || e.CustomData["currency"] != "IDR" {
		t.Fatalf("payload Purchase agen: %+v", e)
	}

	// Pengajuan baru tanpa landing page mempertahankan landing page sebelumnya.
	AntrekanPengajuanAgen(ctx, tx, s.akun, &tanpaLanding, "203.0.113.5", "node", now.Add(2*time.Second))
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_atribusi WHERE akun_id = ? AND landing_page_id = ?`, s.akun, rekrutmen); n != 1 {
		t.Fatalf("landing page sebelumnya hilang: %d", n)
	}

	// Lebih dari 30 hari: landing page lama tidak lagi dipakai (last-touch 30 hari).
	sebelum := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ? AND event_name = 'InitiateCheckout'`, s.akun)
	testdb.Exec(t, tx, `UPDATE meta_atribusi SET dibuat_at = NOW() - INTERVAL 31 DAY WHERE akun_id = ?`, s.akun)
	AntrekanPengajuanAgen(ctx, tx, s.akun, &tanpaLanding, "203.0.113.5", "node", now.Add(3*time.Second))
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_atribusi WHERE akun_id = ? AND landing_page_id IS NULL`, s.akun); n != 1 {
		t.Fatal("landing page lebih dari 30 hari masih dipakai")
	}
	if n := jumlah(t, tx, `SELECT COUNT(*) FROM meta_capi_event WHERE akun_id = ? AND event_name = 'InitiateCheckout'`, s.akun); n != sebelum {
		t.Fatalf("InitiateCheckout tanpa landing page dalam 30 hari: %d, mau tetap %d", n, sebelum)
	}
}

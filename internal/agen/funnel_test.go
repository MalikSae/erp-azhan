package agen

import (
	"context"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

func TestRentangFunnel(t *testing.T) {
	now := time.Date(2026, 12, 6, 20, 0, 0, 0, zonaWIB)
	if d, s, err := rentangFunnel("", "", now); err != nil || d != "2026-11-07" || s != "2026-12-06" {
		t.Fatalf("bawaan: %s %s %v", d, s, err)
	}
	for _, c := range [][2]string{{"2026-12-06", "2026-12-01"}, {"2025-01-01", "2026-12-06"}, {"x", ""}} {
		if _, _, err := rentangFunnel(c[0], c[1], now); err != ErrPeriodeTidakValid {
			t.Fatalf("%v: %v", c, err)
		}
	}
}

// Satu pengunjung per langkah per hari; sumber landing > agen > langsung; laporan menghitung per sumber.
func TestCatatFunnelDanLaporan(t *testing.T) {
	f := setup(t, 1500000)
	ctx := context.Background()
	now := time.Now()
	hari := now.In(zonaWIB).Format("2006-01-02")

	agen := testdb.NewAkun(t, f.tx, f.brandID, testdb.AkunOpts{Nama: "Agen", StatusAgen: "aktif"})
	var kode string
	if err := f.tx.QueryRow(`SELECT kode_referral FROM customer_accounts WHERE id = ?`, agen).Scan(&kode); err != nil {
		t.Fatal(err)
	}
	res, err := f.tx.Exec(`INSERT INTO landing_pages (brand_id, nama, slug, kategori, status) VALUES (?, 'Rekrutmen Uji', ?, 'rekrutmen_agen', 'tayang')`,
		f.brandID, "rekrutmen-uji-"+time.Now().Format("150405.000000"))
	if err != nil {
		t.Fatal(err)
	}
	landing, _ := res.LastInsertId()
	res, err = f.tx.Exec(`INSERT INTO landing_pages (brand_id, nama, slug, kategori, status) VALUES (?, 'Promo Uji', ?, 'promo', 'tayang')`,
		f.brandID, "promo-uji-"+time.Now().Format("150405.000000"))
	if err != nil {
		t.Fatal(err)
	}
	promo, _ := res.LastInsertId()

	awal, err := laporanFunnel(ctx, f.tx, &f.brandID, hari, hari) // brand fixture bisa sudah berisi data dev hari ini
	if err != nil {
		t.Fatal(err)
	}
	catat := func(req FunnelRequest, pengunjung string, mauBaru bool) {
		t.Helper()
		req.BrandID = f.brandID
		baru, err := catatFunnel(ctx, f.tx, req, pengunjung, now)
		if err != nil || baru != mauBaru {
			t.Fatalf("%+v %s: baru=%v err=%v, mau %v", req, pengunjung, baru, err, mauBaru)
		}
	}
	catat(FunnelRequest{Langkah: "halaman", LandingPageID: landing, KodeAgen: kode, UTMSource: "fb"}, "p1", true)
	catat(FunnelRequest{Langkah: "halaman", LandingPageID: landing}, "p1", false) // hari yang sama
	catat(FunnelRequest{Langkah: "form", LandingPageID: landing}, "p1", true)
	catat(FunnelRequest{Langkah: "halaman", KodeAgen: kode}, "p2", true)
	catat(FunnelRequest{Langkah: "halaman", LandingPageID: promo, KodeAgen: "ZZZ999"}, "p3", true) // promo + kode asing → langsung
	catat(FunnelRequest{Langkah: "lain"}, "p4", false)
	if _, err := catatFunnel(ctx, f.tx, FunnelRequest{BrandID: 999999999, Langkah: "halaman"}, "p5", now); err != nil {
		t.Fatalf("brand tidak ada: %v", err)
	}

	cek := func(pengunjung, sumber string, mauLanding bool, mauKode bool) {
		t.Helper()
		var s string
		var lp, kd any
		if err := f.tx.QueryRow(`SELECT sumber, landing_page_id, kode_agen FROM agen_funnel_langkah
			WHERE brand_id = ? AND tanggal = ? AND langkah = 'halaman' AND pengunjung = ?`, f.brandID, hari, pengunjung).Scan(&s, &lp, &kd); err != nil {
			t.Fatalf("%s: %v", pengunjung, err)
		}
		if s != sumber || (lp != nil) != mauLanding || (kd != nil) != mauKode {
			t.Fatalf("%s: sumber=%s landing=%v kode=%v", pengunjung, s, lp, kd)
		}
	}
	cek("p1", "landing", true, true)
	cek("p2", "agen", false, true)
	cek("p3", "langsung", false, false)

	l, err := laporanFunnel(ctx, f.tx, &f.brandID, hari, hari)
	if err != nil {
		t.Fatal(err)
	}
	h, a := l.Langkah[0], awal.Langkah[0]
	if h.Langkah != "halaman" || h.Total-a.Total != 3 || h.Landing-a.Landing != 1 || h.Agen-a.Agen != 1 || h.Langsung-a.Langsung != 1 ||
		l.Langkah[1].Total-awal.Langkah[1].Total != 1 {
		t.Fatalf("langkah: %+v, awal %+v", l.Langkah, awal.Langkah)
	}
	ketemu := false
	for _, x := range l.Landing {
		if x.LandingPageID == landing {
			ketemu = x.Halaman == 1 && x.Kirim == 0
		}
		if x.LandingPageID == promo {
			t.Fatal("landing promo masuk laporan")
		}
	}
	if !ketemu {
		t.Fatalf("landing: %+v", l.Landing)
	}
	if l.Pengajuan.Masuk != awal.Pengajuan.Masuk {
		t.Fatalf("pengajuan berubah: %+v", l.Pengajuan)
	}
	utm := false
	for _, x := range l.UTM {
		utm = utm || (x.Source == "fb" && x.Halaman == 1)
	}
	if !utm {
		t.Fatalf("utm: %+v", l.UTM)
	}

	// Tahap bawah per sumber: landing page dari atribusi akun > upline > langsung; aktif dihitung per landing page.
	pengajuan := func(nama string, keputusan string) int64 {
		t.Helper()
		akun := testdb.NewAkun(t, f.tx, f.brandID, testdb.AkunOpts{Nama: nama})
		if _, err := f.tx.Exec(`INSERT INTO pembayaran_pendaftaran_agen (akun_id, brand_id, nominal_tagihan, status, keputusan_agen)
			VALUES (?, ?, 1500000, 'dibebaskan', ?)`, akun, f.brandID, keputusan); err != nil {
			t.Fatal(err)
		}
		return akun
	}
	dariLanding := pengajuan("Dari Landing", "disetujui")
	if _, err := f.tx.Exec(`INSERT INTO meta_atribusi (akun_id, landing_page_id, sumber) VALUES (?, ?, 'web')`, dariLanding, landing); err != nil {
		t.Fatal(err)
	}
	dariAgen := pengajuan("Dari Agen", "menunggu")
	if _, err := f.tx.Exec(`UPDATE customer_accounts SET upline_akun_id = ? WHERE id = ?`, agen, dariAgen); err != nil {
		t.Fatal(err)
	}
	dariPromo := pengajuan("Dari Promo", "disetujui")
	if _, err := f.tx.Exec(`INSERT INTO meta_atribusi (akun_id, landing_page_id, sumber) VALUES (?, ?, 'web')`, dariPromo, promo); err != nil {
		t.Fatal(err)
	}

	l2, err := laporanFunnel(ctx, f.tx, &f.brandID, hari, hari)
	if err != nil {
		t.Fatal(err)
	}
	ms, ma := l2.Pengajuan.MasukSumber, l.Pengajuan.MasukSumber
	as, aa := l2.Pengajuan.AktifSumber, l.Pengajuan.AktifSumber
	if ms.Landing-ma.Landing != 1 || ms.Agen-ma.Agen != 1 || ms.Langsung-ma.Langsung != 1 ||
		as.Landing-aa.Landing != 1 || as.Langsung-aa.Langsung != 1 || as.Agen != aa.Agen {
		t.Fatalf("sumber pengajuan: masuk %+v→%+v, aktif %+v→%+v", ma, ms, aa, as)
	}
	aktifLanding := -1
	for _, x := range l2.Landing {
		if x.LandingPageID == landing {
			aktifLanding = x.Aktif
		}
		if x.LandingPageID == promo {
			t.Fatal("landing promo masuk laporan")
		}
	}
	if aktifLanding != 1 {
		t.Fatalf("aktif per landing page: %+v", l2.Landing)
	}
}

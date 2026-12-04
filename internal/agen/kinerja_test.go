package agen

import (
	"context"
	"testing"
	"time"

	"erp-azhan/api/internal/komisi"
	"erp-azhan/api/internal/shared"
	"erp-azhan/api/internal/testdb"
)

// Dashboard (A3), riwayat (A6/B3), dan detail (B2a) membaca ledger yang
// sama: komisi booking yang belum berangkat tertahan, cashback jadi kredit.
func TestKinerjaAgen(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	sched, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{
		KomisiLangsung: rp(1_000_000), BonusPembinaan: rp(300_000), BerangkatTanggal: "2099-01-01",
	})
	adam := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Adam", StatusAgen: "aktif"})
	nuh := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Nuh", StatusAgen: "aktif", Upline: adam})
	umar := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Umar", Upline: nuh})
	biasa := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Biasa"})

	b, _ := testdb.NewBookingPax(t, tx, sched, "dp", 1000, testdb.Pax{JamaahID: umar})
	must(t, "snapshot", komisi.SnapshotNominal(ctx, tx, b))
	testdb.Exec(t, tx, `UPDATE bookings SET status='lunas' WHERE id=?`, b)
	must(t, "komisi", komisi.ProcessBookingLunas(ctx, tx, b))

	d, err := getDashboardAgen(ctx, tx, nuh)
	must(t, "dashboard", err)
	// Komisi langsung tersedia sejak tercatat (ADR 0008).
	if d.Tertahan != 0 || d.Tersedia != 1_000_000 || d.JumlahClosing != 1 || d.JumlahDownline != 0 {
		t.Fatalf("dashboard Nuh = %+v", d)
	}
	if len(d.KomisiTerbaru) != 1 || d.KomisiTerbaru[0].Ketersediaan != "tersedia" || d.KomisiTerbaru[0].Jenis != "langsung" {
		t.Fatalf("komisi terbaru Nuh = %+v", d.KomisiTerbaru)
	}

	// Berangkat sudah lewat: bonus pembinaan jadi tersedia.
	testdb.Exec(t, tx, `UPDATE schedules SET berangkat_tanggal='2000-01-01' WHERE id=?`, sched)
	items, err := listKomisi(ctx, tx, KomisiFilter{PenerimaID: adam})
	must(t, "riwayat Adam", err)
	if len(items) != 1 || items[0].Jenis != "pembinaan" || items[0].Ketersediaan != "tersedia" || items[0].SumberNama != "Umar (uji)" {
		t.Fatalf("riwayat Adam = %+v", items)
	}

	// Detail agen: brand scope + jaringan.
	det, err := getDetailAgen(ctx, tx, adam, &brand)
	must(t, "detail", err)
	if det.JumlahDownline != 1 || det.JumlahClosing != 0 || det.Total.Pembinaan != 300_000 || det.Saldo.Tersedia != 300_000 {
		t.Fatalf("detail Adam = %+v", det)
	}
	lain := brand + 999_999
	if _, err := getDetailAgen(ctx, tx, adam, &lain); err != ErrNotFound {
		t.Fatalf("detail brand lain: %v, want ErrNotFound", err)
	}
	if _, err := getDetailAgen(ctx, tx, biasa, nil); err != ErrNotFound {
		t.Fatalf("detail akun bukan agen: %v, want ErrNotFound", err)
	}

	// Dashboard hanya untuk agen aktif (A4: nonaktif tertutup).
	testdb.Exec(t, tx, `UPDATE customer_accounts SET status_agen='nonaktif' WHERE id=?`, nuh)
	if _, err := getDashboardAgen(ctx, tx, nuh); err != ErrBukanAgenAktif {
		t.Fatalf("dashboard nonaktif: %v", err)
	}

	// Daftar agen B2: aktif & nonaktif, scope brand.
	list, err := listAgen(ctx, tx, &brand, "(uji)", RentangAgen{})
	must(t, "list agen", err)
	found := map[int64]string{}
	for _, a := range list {
		found[a.AkunID] = a.StatusAgen
	}
	if found[adam] != "aktif" || found[nuh] != "nonaktif" || found[biasa] != "" {
		t.Fatalf("daftar agen = %v", found)
	}
	for _, a := range list {
		if a.AkunID == nuh && (a.JumlahClosing != 1 || a.TotalKomisi != 1_000_000) {
			t.Fatalf("metrik Nuh = %+v", a)
		}
		if a.AkunID == adam && (a.JumlahClosing != 0 || a.TotalKomisi != 300_000) {
			t.Fatalf("metrik Adam = %+v", a)
		}
		// Pax closing dihitung dari komisi langsung; upline ikut dikirim.
		if a.AkunID == nuh && (a.PaxClosing != 1 || a.UplineID == nil || *a.UplineID != adam || a.UplineNama == nil) {
			t.Fatalf("pax closing atau upline Nuh = %+v", a)
		}
		if a.AkunID == adam && (a.PaxClosing != 0 || a.UplineID != nil) {
			t.Fatalf("pax closing atau upline Adam = %+v", a)
		}
	}

	// Rentang waktu membatasi pax closing dan komisi; jumlah jamaah terikat tetap sepanjang waktu.
	lampau, err := listAgen(ctx, tx, &brand, "(uji)", RentangAgen{Dari: "2000-01-01", Sampai: "2000-12-31"})
	must(t, "list agen rentang lampau", err)
	for _, a := range lampau {
		if a.AkunID == nuh && (a.PaxClosing != 0 || a.TotalKomisi != 0 || a.JumlahClosing != 1) {
			t.Fatalf("rentang lampau Nuh = %+v", a)
		}
	}
	// Tanggal di zona bisnis (sama dengan NOW() di MySQL), bukan zona mesin: runner CI memakai UTC,
	// sehingga pukul 00.00 sampai 07.00 WIB "hari ini" UTC masih tanggal kemarin.
	hariIni := time.Now().In(shared.LoadConfig().Location()).Format("2006-01-02")
	kini, err := listAgen(ctx, tx, &brand, "(uji)", RentangAgen{Dari: hariIni, Sampai: hariIni})
	must(t, "list agen rentang hari ini", err)
	for _, a := range kini {
		if a.AkunID == nuh && (a.PaxClosing != 1 || a.TotalKomisi != 1_000_000) {
			t.Fatalf("rentang hari ini Nuh = %+v", a)
		}
	}
	if _, err := listAgen(ctx, tx, &brand, "", RentangAgen{Dari: "2026-12-31", Sampai: "2026-01-01"}); err != ErrPeriodeTidakValid {
		t.Fatalf("rentang terbalik: %v, want ErrPeriodeTidakValid", err)
	}
	if _, err := listAgen(ctx, tx, &brand, "", RentangAgen{Dari: "2026-01-01"}); err != ErrPeriodeTidakValid {
		t.Fatalf("rentang setengah: %v, want ErrPeriodeTidakValid", err)
	}
}

// Peringkat per periode: urut total komisi (tanpa cashback), closing dihitung
// dari komisi langsung/repeat order, periode mengacu waktu komisi tercatat.
func TestPeringkatAgen(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	sched, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{
		KomisiLangsung: rp(1_000_000), BonusPembinaan: rp(300_000), BerangkatTanggal: "2099-01-01",
	})
	adam := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Adam", StatusAgen: "aktif"})
	nuh := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Nuh", StatusAgen: "aktif", Upline: adam})
	umar := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Umar", Upline: nuh})
	ali := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Ali", Upline: nuh})

	b, _ := testdb.NewBookingPax(t, tx, sched, "dp", 1000, testdb.Pax{JamaahID: umar}, testdb.Pax{JamaahID: ali})
	must(t, "snapshot", komisi.SnapshotNominal(ctx, tx, b))
	testdb.Exec(t, tx, `UPDATE bookings SET status='lunas' WHERE id=?`, b)
	must(t, "komisi", komisi.ProcessBookingLunas(ctx, tx, b))

	var hariIni string
	if err := tx.QueryRowContext(ctx, `SELECT DATE_FORMAT(CURRENT_DATE, '%Y-%m-%d')`).Scan(&hariIni); err != nil {
		t.Fatal(err)
	}
	items, err := peringkatAgen(ctx, tx, &brand, hariIni, hariIni)
	must(t, "peringkat", err)
	if len(items) != 2 {
		t.Fatalf("peringkat = %+v", items)
	}
	if p := items[0]; p.AkunID != nuh || p.Peringkat != 1 || p.PaxClosing != 2 || p.BookingClosing != 1 || p.Langsung != 2_000_000 || p.TotalKomisi != 2_000_000 {
		t.Fatalf("peringkat 1 = %+v", p)
	}
	if p := items[1]; p.AkunID != adam || p.Peringkat != 2 || p.PaxClosing != 0 || p.Pembinaan != 600_000 || p.TotalKomisi != 600_000 {
		t.Fatalf("peringkat 2 = %+v", p)
	}

	// Periode di luar tanggal komisi tercatat: kosong.
	if items, err := peringkatAgen(ctx, tx, &brand, "2000-01-01", "2000-12-31"); err != nil || len(items) != 0 {
		t.Fatalf("periode lampau = %+v, %v", items, err)
	}
	for _, p := range [][2]string{{"", hariIni}, {"2026-13-01", hariIni}, {"2026-02-01", "2026-01-01"}} {
		if _, err := peringkatAgen(ctx, tx, &brand, p[0], p[1]); err != ErrPeriodeTidakValid {
			t.Fatalf("periode %v: %v, want ErrPeriodeTidakValid", p, err)
		}
	}
}

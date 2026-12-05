package agen

import (
	"context"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

// Spek komisi agen K5, K7, K9: potensi komisi jamaah belum lunas, lama proses pencairan brand, dan aktivitas binaan.
func TestPotensiPencairanBinaan(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	now := time.Now()
	jadwal, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-06-01"})
	agen := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "AgenPotensiQzp", StatusAgen: "aktif"})

	buat := func(nama, status string, dibuatAgen bool, tenggat string) (int64, int64) {
		t.Helper()
		j := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: nama, Upline: agen})
		b, pax := testdb.NewBookingPax(t, tx, jadwal, status, 30_000_000, testdb.Pax{JamaahID: j})
		testdb.Exec(t, tx, `UPDATE bookings SET snapshot_komisi_langsung=500000, snapshot_komisi_pelunasan=1000000, tenggat_pelunasan=? WHERE id=?`, tenggat, b)
		if dibuatAgen {
			testdb.Exec(t, tx, `UPDATE bookings SET dibuat_oleh_agen_akun_id=? WHERE id=?`, agen, b)
		}
		return b, pax[0]
	}
	bDP, paxDP := buat("PotensiDpQzp", "dp", false, "2099-05-01")
	testdb.AddPayment(t, tx, bDP, 1_500_000, "confirmed")
	testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal)
		SELECT ?, ?, jamaah_id, booking_id, id, 'langsung', 500000 FROM booking_pax WHERE id = ?`, brand, agen, paxDP)
	bBaru, _ := buat("PotensiBaruQzp", "baru", true, "2099-04-01")
	buat("PotensiTersembunyiQzp", "baru", false, "2099-04-01")
	buat("PotensiLunasQzp", "lunas", false, "2099-04-01")

	p, err := listPotensiKomisi(ctx, tx, agen, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != 2 {
		t.Fatalf("potensi: %+v", p)
	}
	if p[0].BookingID != bBaru || p[0].Status != "belum_dp" || p[0].KomisiPotensi != 1_500_000 || p[0].SisaBayar != 30_000_000 ||
		p[0].TenggatLunas == nil || *p[0].TenggatLunas != "2099-04-01" {
		t.Errorf("potensi belum DP: %+v", p[0])
	}
	if p[1].BookingID != bDP || p[1].Status != "dp" || p[1].KomisiPotensi != 1_000_000 || p[1].SisaBayar != 28_500_000 {
		t.Errorf("potensi DP: %+v", p[1])
	}

	// Lama proses pencairan dari brand agen.
	testdb.Exec(t, tx, `UPDATE brands SET pencairan_hari_proses = 3 WHERE id = ?`, brand)
	pc, err := getPencairanPortal(ctx, tx, agen)
	if err != nil {
		t.Fatal(err)
	}
	if pc.HariProses == nil || *pc.HariProses != 3 {
		t.Errorf("hari proses: %v", pc.HariProses)
	}

	// Binaan: aktivitas terakhir = DP/lunas terakhir jamaahnya; bonus bulan ini hanya baris aktif bulan berjalan.
	binaan := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "BinaanPotensiQzp", StatusAgen: "aktif", Upline: agen})
	jb := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "JamaahBinaanPotensiQzp", Upline: binaan})
	bb, paxB := testdb.NewBookingPax(t, tx, jadwal, "lunas", 30_000_000, testdb.Pax{JamaahID: jb})
	testdb.Exec(t, tx, `UPDATE bookings SET pertama_dp_at='2099-01-05 10:00:00', pertama_lunas_at='2099-02-01 10:00:00' WHERE id=?`, bb)
	jb2 := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "JamaahBinaanDuaQzp", Upline: binaan})
	bb2, paxB2 := testdb.NewBookingPax(t, tx, jadwal, "lunas", 30_000_000, testdb.Pax{JamaahID: jb2})
	testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal)
		VALUES (?,?,?,?,?,'pembinaan',150000)`, brand, agen, jb, bb, paxB[0])
	testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal, dibatalkan_at)
		VALUES (?,?,?,?,?,'pembinaan',90000,NOW())`, brand, agen, jb2, bb2, paxB2[0])
	testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal, created_at)
		VALUES (?,?,?,?,?,'pembinaan',70000,'2020-01-01 10:00:00')`, brand, agen, jb2, bb2, paxB2[0])

	daftar, err := listAgenBinaan(ctx, tx, agen, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(daftar) != 1 {
		t.Fatalf("binaan: %+v", daftar)
	}
	b := daftar[0]
	if b.AktivitasTerakhir == nil || *b.AktivitasTerakhir != "2099-02-01" || b.BonusBulanIni != 150000 {
		t.Errorf("binaan: aktivitas %v, bonus %.0f", b.AktivitasTerakhir, b.BonusBulanIni)
	}
}

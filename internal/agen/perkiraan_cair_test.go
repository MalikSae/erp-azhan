package agen

import (
	"context"
	"testing"

	"erp-azhan/api/internal/komisi"
	"erp-azhan/api/internal/testdb"
)

// Perkiraan cair: komisi tertahan dikelompokkan menurut bulan tersedianya (berangkat + 3 hari); komisi langsung
// yang sudah tersedia, komisi batal, dan yang tersedia setelah bulan depan tidak ikut.
func TestPerkiraanCair(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	jadwal, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-06-01"})
	agen := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "AgenPerkiraanQzp", StatusAgen: "aktif"})
	j := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "JamaahPerkiraanQzp", Upline: agen})
	j2 := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "JamaahPerkiraanDuaQzp", Upline: agen})
	b, pax := testdb.NewBookingPax(t, tx, jadwal, "dp", 1000, testdb.Pax{JamaahID: j}, testdb.Pax{JamaahID: j2})
	testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal)
		VALUES (?,?,?,?,?,'langsung',500000)`, brand, agen, j, b, pax[0])
	testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal)
		VALUES (?,?,?,?,?,'pembinaan',100000)`, brand, agen, j, b, pax[0])
	testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal, dibatalkan_at)
		VALUES (?,?,?,?,?,'pembinaan',70000,NOW())`, brand, agen, j2, b, pax[1])

	var bulanIni, bulanDepan, luar, lalu string
	var hariTerakhir bool
	if err := tx.QueryRowContext(ctx, `SELECT
		DATE_FORMAT(LAST_DAY(CURRENT_DATE) - INTERVAL 3 DAY, '%Y-%m-%d'),
		DATE_FORMAT(LAST_DAY(CURRENT_DATE) - INTERVAL 2 DAY, '%Y-%m-%d'),
		DATE_FORMAT(LAST_DAY(CURRENT_DATE + INTERVAL 1 MONTH) - INTERVAL 2 DAY, '%Y-%m-%d'),
		DATE_FORMAT(CURRENT_DATE - INTERVAL 10 DAY, '%Y-%m-%d'),
		CURRENT_DATE = LAST_DAY(CURRENT_DATE)`).Scan(&bulanIni, &bulanDepan, &luar, &lalu, &hariTerakhir); err != nil {
		t.Fatal(err)
	}
	cek := func(berangkat string, mau komisi.PerkiraanCair) {
		t.Helper()
		testdb.Exec(t, tx, `UPDATE schedules SET berangkat_tanggal = ? WHERE id = ?`, berangkat, jadwal)
		p, err := komisi.HitungPerkiraanCair(ctx, tx, agen)
		if err != nil {
			t.Fatal(err)
		}
		if p != mau {
			t.Errorf("berangkat %s: %+v, mau %+v", berangkat, p, mau)
		}
	}
	if !hariTerakhir {
		cek(bulanIni, komisi.PerkiraanCair{BulanIni: 100000})
	}
	cek(bulanDepan, komisi.PerkiraanCair{BulanDepan: 100000})
	cek(luar, komisi.PerkiraanCair{})
	cek(lalu, komisi.PerkiraanCair{})

	d, err := getDashboardAgen(ctx, tx, agen)
	if err != nil {
		t.Fatal(err)
	}
	if d.PerkiraanCair != (komisi.PerkiraanCair{}) || d.Saldo.Total != d.Tersedia+d.Tertahan {
		t.Errorf("dashboard: perkiraan %+v, total %.0f", d.PerkiraanCair, d.Saldo.Total)
	}
}

func TestLabelSebabBatal(t *testing.T) {
	for sebab, mau := range map[string]string{
		komisi.SebabVoid: "Pembayaran dibatalkan", komisi.SebabGantiKaitan: "Agen jamaah diganti", "": "Booking berubah", "lain": "Booking berubah",
	} {
		if got := komisi.LabelSebabBatal(sebab); got != mau {
			t.Errorf("%q: %q, mau %q", sebab, got, mau)
		}
	}
}

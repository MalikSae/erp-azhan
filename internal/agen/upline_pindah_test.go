package agen

import (
	"context"
	"testing"

	"erp-azhan/api/internal/komisi"
	"erp-azhan/api/internal/testdb"
)

// Skenario bisnis upline (keputusan 3 Desember 2026): A mengajak B, B closing C, lalu admin memindahkan B ke
// bawah D dan B closing E. Komisi langsung selalu ke B (upline jamaah). Bonus pembinaan C tetap milik A; bonus
// pembinaan E ke D. Booking C2 yang DP saat B masih di bawah A tetapi lunas setelah pindah: pembinaan ke D,
// karena penerima ditentukan saat lunas.
func TestUplinePindahPembinaanIkutUplineBaru(t *testing.T) {
	ctx := context.Background()
	f := setup(t, 500_000)
	sched, _ := testdb.Schedule(t, f.tx, testdb.ScheduleOpts{
		KomisiLangsung: testdb.Nominal(1_000_000), BonusPembinaan: testdb.Nominal(300_000), BerangkatTanggal: "2099-01-01",
	})
	a := testdb.NewAkun(t, f.tx, f.brandID, testdb.AkunOpts{Nama: "A", StatusAgen: "aktif"})
	d := testdb.NewAkun(t, f.tx, f.brandID, testdb.AkunOpts{Nama: "D", StatusAgen: "aktif"})
	b := testdb.NewAkun(t, f.tx, f.brandID, testdb.AkunOpts{Nama: "B", StatusAgen: "aktif", Upline: a})

	lunas := func(booking int64) {
		t.Helper()
		must(t, "snapshot", komisi.SnapshotNominal(ctx, f.tx, booking))
		testdb.Exec(t, f.tx, `UPDATE bookings SET status='lunas' WHERE id=?`, booking)
		must(t, "komisi", komisi.ProcessBookingLunas(ctx, f.tx, booking))
	}
	penerima := func(booking int64, jenis string) int64 {
		t.Helper()
		var id int64
		must(t, "ledger "+jenis, f.tx.QueryRow(`SELECT akun_penerima_id FROM transaksi_komisi
			WHERE booking_id=? AND jenis=? AND dibatalkan_at IS NULL`, booking, jenis).Scan(&id))
		return id
	}
	booking := func(nama string) int64 {
		t.Helper()
		j := testdb.NewJamaah(t, f.tx, f.brandID, testdb.JamaahOpts{Nama: nama, Upline: b})
		id, _ := testdb.NewBookingPax(t, f.tx, sched, "dp", 1000, testdb.Pax{JamaahID: j})
		return id
	}

	bkC := booking("C")
	lunas(bkC)
	bkC2 := booking("C2")

	must(t, "pindah B ke D", gantiAgenAkunTx(ctx, f.tx, nil, b, f.adminID, GantiAgenAkunRequest{AgenAkunID: &d, Alasan: "pindah jaringan"}))

	bkE := booking("E")
	lunas(bkE)
	lunas(bkC2)

	for _, c := range []struct {
		nama           string
		booking        int64
		langsung, bina int64
	}{
		{"C", bkC, b, a},
		{"E", bkE, b, d},
		{"C2", bkC2, b, d},
	} {
		if got := penerima(c.booking, komisi.JenisLangsung); got != c.langsung {
			t.Errorf("%s: komisi langsung ke %d, want B (%d)", c.nama, got, c.langsung)
		}
		if got := penerima(c.booking, komisi.JenisPembinaan); got != c.bina {
			t.Errorf("%s: bonus pembinaan ke %d, want %d", c.nama, got, c.bina)
		}
	}
}

// Akun biasa juga punya upline. Jumlah downline hanya menghitung akun berstatus agen.
func TestDownlineHanyaAkunAgen(t *testing.T) {
	_, tx := testdb.Tx(t)
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-01-01"})
	agen := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "AgenInduk", StatusAgen: "aktif"})
	testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "BinaanAktif", StatusAgen: "aktif", Upline: agen})
	testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "BinaanNonaktif", StatusAgen: "nonaktif", Upline: agen})
	testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Pelanggan", Upline: agen})
	testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "CalonAgen", StatusAgen: "pengajuan", Upline: agen})

	downline, _, err := jaringan(context.Background(), tx, agen)
	must(t, "jaringan", err)
	if downline != 2 {
		t.Fatalf("downline = %d, want 2 (pelanggan dan calon agen tidak dihitung)", downline)
	}
}

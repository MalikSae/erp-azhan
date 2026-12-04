package payment

import (
	"context"
	"database/sql"
	"testing"

	"erp-azhan/api/internal/komisi"
	"erp-azhan/api/internal/testdb"
)

func rp(v float64) *float64 { return &v }

// ADR 0008: komisi langsung tercatat saat DP (penerima saat itu, langsung tersedia); komisi pelunasan dan bonus
// pembinaan saat lunas (penerima saat lunas). Turun dari lunas membatalkan pelunasan dan pembinaan; turun di bawah DP
// membatalkan komisi langsung.
func TestKomisiPerTahapBayar(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	jadwal, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{
		KomisiLangsung: rp(1_000_000), KomisiPelunasan: rp(500_000), BonusPembinaan: rp(300_000), BerangkatTanggal: "2099-01-01",
	})
	adam := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Adam", StatusAgen: "aktif"})
	nuh := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Nuh", StatusAgen: "aktif"})
	ali := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Ali", StatusAgen: "aktif", Upline: adam})
	umar := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Umar", Upline: nuh})

	b, _ := testdb.NewBookingPax(t, tx, jadwal, "baru", 30_000_000, testdb.Pax{JamaahID: umar})
	testdb.Exec(t, tx, `UPDATE bookings SET dp_per_pax=1500000 WHERE id=?`, b)
	if err := komisi.SnapshotNominal(ctx, tx, b); err != nil {
		t.Fatal(err)
	}
	sync := func(c context.Context, mau string) {
		t.Helper()
		if err := SyncBookingStatusTx(c, tx, b); err != nil {
			t.Fatal(err)
		}
		if got := testdb.Status(t, tx, b); got != mau {
			t.Fatalf("status %s, mau %s", got, mau)
		}
	}
	type baris struct {
		jenis    string
		penerima int64
	}
	aktif := func() map[baris]float64 {
		t.Helper()
		rows, err := tx.Query(`SELECT jenis, akun_penerima_id, nominal FROM transaksi_komisi WHERE booking_id=? AND dibatalkan_at IS NULL`, b)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[baris]float64{}
		for rows.Next() {
			var k baris
			var n float64
			if err := rows.Scan(&k.jenis, &k.penerima, &n); err != nil {
				t.Fatal(err)
			}
			out[k] = n
		}
		return out
	}
	cek := func(label string, mau map[baris]float64) {
		t.Helper()
		got := aktif()
		if len(got) != len(mau) {
			t.Fatalf("%s: komisi aktif %v, mau %v", label, got, mau)
		}
		for k, v := range mau {
			if got[k] != v {
				t.Fatalf("%s: komisi aktif %v, mau %v", label, got, mau)
			}
		}
	}

	// DP: komisi langsung ke upline saat itu, langsung tersedia walau berangkat masih jauh.
	dp := testdb.AddPayment(t, tx, b, 1_500_000, "confirmed")
	sync(ctx, "dp")
	cek("DP", map[baris]float64{{komisi.JenisLangsung, nuh}: 1_000_000})
	if s, err := komisi.HitungSaldo(ctx, tx, nuh); err != nil || s.Tersedia != 1_000_000 || s.Tertahan != 0 {
		t.Fatalf("saldo Nuh setelah DP: %+v err=%v", s, err)
	}
	var notif int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM notifikasi WHERE akun_id=? AND jenis='komisi_tersedia'`, nuh).Scan(&notif); err != nil || notif != 1 {
		t.Fatalf("notifikasi komisi tersedia Nuh = %d err=%v, mau 1", notif, err)
	}

	// Upline diganti sebelum lunas: komisi langsung tetap milik Nuh; pelunasan ke Ali, pembinaan ke upline Ali.
	testdb.Exec(t, tx, `UPDATE jamaah SET upline_akun_id=? WHERE id=?`, ali, umar)
	pelunasan := testdb.AddPayment(t, tx, b, 28_500_000, "confirmed")
	sync(ctx, "lunas")
	cek("lunas", map[baris]float64{
		{komisi.JenisLangsung, nuh}: 1_000_000, {komisi.JenisPelunasan, ali}: 500_000, {komisi.JenisPembinaan, adam}: 300_000,
	})
	if s, _ := komisi.HitungSaldo(ctx, tx, ali); s.Tersedia != 0 || s.Tertahan != 500_000 {
		t.Fatalf("saldo Ali: komisi pelunasan tertahan sampai H+3, dapat %+v", s)
	}

	// Turun dari lunas ke DP: pelunasan dan pembinaan batal, komisi langsung tetap.
	testdb.Exec(t, tx, `UPDATE payments SET status='void' WHERE id=?`, pelunasan)
	sync(komisi.DenganSebabBatal(ctx, komisi.SebabVoid), "dp")
	cek("turun ke DP", map[baris]float64{{komisi.JenisLangsung, nuh}: 1_000_000})

	// Turun di bawah DP karena total naik (DP per pax naik, setara ganti kamar): komisi langsung tetap
	// (keputusan 2026-12-04). Hanya void yang membatalkannya.
	testdb.Exec(t, tx, `UPDATE bookings SET dp_per_pax=2000000 WHERE id=?`, b)
	sync(komisi.DenganSebabBatal(ctx, komisi.SebabGantiKamar), "baru")
	cek("total naik di bawah DP", map[baris]float64{{komisi.JenisLangsung, nuh}: 1_000_000})
	testdb.Exec(t, tx, `UPDATE bookings SET dp_per_pax=1500000 WHERE id=?`, b)
	sync(ctx, "dp")
	cek("DP lagi tanpa komisi ganda", map[baris]float64{{komisi.JenisLangsung, nuh}: 1_000_000})

	// Turun di bawah DP karena void: komisi langsung ikut batal.
	testdb.Exec(t, tx, `UPDATE payments SET status='void' WHERE id=?`, dp)
	sync(komisi.DenganSebabBatal(ctx, komisi.SebabVoid), "baru")
	cek("turun di bawah DP", map[baris]float64{})


	// Langsung lunas: ketiganya tercatat sekaligus, penerima saat itu (Ali).
	testdb.AddPayment(t, tx, b, 30_000_000, "confirmed")
	sync(ctx, "lunas")
	cek("langsung lunas", map[baris]float64{
		{komisi.JenisLangsung, ali}: 1_000_000, {komisi.JenisPelunasan, ali}: 500_000, {komisi.JenisPembinaan, adam}: 300_000,
	})
}

// Booking batal setelah DP mempertahankan komisi langsung; void pembayaran yang membuat sisa di bawah DP membatalkannya.
func TestVoidBookingBatalKomisiLangsung(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	jadwal, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{KomisiLangsung: rp(1_000_000), BerangkatTanggal: "2099-01-01"})
	nuh := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Nuh", StatusAgen: "aktif"})
	umar := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Umar", Upline: nuh})
	b, _ := testdb.NewBookingPax(t, tx, jadwal, "baru", 30_000_000, testdb.Pax{JamaahID: umar})
	testdb.Exec(t, tx, `UPDATE bookings SET dp_per_pax=1500000 WHERE id=?`, b)
	if err := komisi.SnapshotNominal(ctx, tx, b); err != nil {
		t.Fatal(err)
	}
	satu := testdb.AddPayment(t, tx, b, 1_000_000, "confirmed")
	testdb.AddPayment(t, tx, b, 1_000_000, "confirmed")
	if err := SyncBookingStatusTx(ctx, tx, b); err != nil {
		t.Fatal(err)
	}
	testdb.Exec(t, tx, `UPDATE bookings SET status='batal' WHERE id=?`, b)
	langsungAktif := func() int {
		t.Helper()
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM transaksi_komisi WHERE booking_id=? AND jenis='langsung' AND dibatalkan_at IS NULL`, b).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := langsungAktif(); n != 1 {
		t.Fatalf("komisi langsung booking batal = %d, mau 1", n)
	}
	// Sisa 1.000.000 masih di bawah DP 1.500.000: void ini membatalkan komisi langsung.
	if err := voidTx(ctx, tx, satu, "salah nominal", 0); err != nil {
		t.Fatal(err)
	}
	if n := langsungAktif(); n != 0 {
		t.Fatalf("komisi langsung setelah void di bawah DP = %d, mau 0", n)
	}
	var sebab sql.NullString
	if err := tx.QueryRow(`SELECT sebab_batal FROM transaksi_komisi WHERE booking_id=? AND jenis='langsung'`, b).Scan(&sebab); err != nil || sebab.String != komisi.SebabVoid {
		t.Fatalf("sebab batal = %v err=%v", sebab, err)
	}
}

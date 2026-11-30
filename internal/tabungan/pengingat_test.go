package tabungan

import (
	"context"
	"testing"
	"time"

	"erp-azhan/api/internal/notifikasi"
	"erp-azhan/api/internal/testdb"
)

func TestKirimPengingat(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-03-01"})
	target := func(nama string, aktif bool, tanggal, jam int, total int64) int64 {
		akun := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: nama})
		testdb.Exec(t, tx, `INSERT INTO tabungan_target (akun_id, jenis, bulan_berangkat, jumlah_dewasa, tipe_kamar, target_total,
			pengingat_aktif, pengingat_tanggal, pengingat_jam) VALUES (?, 'perkiraan', '2030-08', 1, 'Quad', ?, ?, ?, ?)`,
			akun, total, aktif, tanggal, jam)
		return akun
	}
	jatuh := target("PengingatJatuhQzp", true, 10, 9, 20_000_000)
	testdb.Exec(t, tx, `INSERT INTO tabungan_catatan (akun_id, jumlah, tanggal) VALUES (?, 5000000, '2030-01-01')`, jatuh)
	belumJam := target("PengingatSoreQzp", true, 10, 19, 20_000_000)
	mati := target("PengingatMatiQzp", false, 10, 9, 20_000_000)
	hariLain := target("PengingatHariLainQzp", true, 11, 9, 20_000_000)
	tercapai := target("PengingatTercapaiQzp", true, 10, 9, 1_000_000)
	testdb.Exec(t, tx, `INSERT INTO tabungan_catatan (akun_id, jumlah, tanggal) VALUES (?, 1000000, '2030-01-01')`, tercapai)
	dihapus := target("PengingatDihapusQzp", true, 10, 9, 20_000_000)
	testdb.Exec(t, tx, `UPDATE customer_accounts SET dihapus_at = NOW() WHERE id = ?`, dihapus)

	now := time.Date(2030, 1, 10, 10, 30, 0, 0, notifikasi.ZonaWIB)
	for i := 0; i < 2; i++ { // putaran kedua tidak dobel (kunci per bulan)
		if err := KirimPengingat(ctx, tx, now); err != nil {
			t.Fatal(err)
		}
	}
	jumlah := func(akun int64) (n int, judul, isi, ref string) {
		t.Helper()
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(MAX(judul),''), COALESCE(MAX(isi),''), COALESCE(MAX(ref_tipe),'')
			FROM notifikasi WHERE akun_id = ? AND jenis = ?`, akun, notifikasi.JenisTabunganPengingat).Scan(&n, &judul, &isi, &ref); err != nil {
			t.Fatal(err)
		}
		return
	}
	if n, judul, isi, ref := jumlah(jatuh); n != 1 || judul != "Waktunya menabung" || isi != "Sisa Rp15.000.000" || ref != notifikasi.RefTabungan {
		t.Errorf("pengingat jatuh tempo: n=%d %q %q %q", n, judul, isi, ref)
	}
	for nama, akun := range map[string]int64{"belum jam": belumJam, "mati": mati, "hari lain": hariLain, "tercapai": tercapai, "dihapus": dihapus} {
		if n, _, _, _ := jumlah(akun); n != 0 {
			t.Errorf("%s: %d pengingat, mau 0", nama, n)
		}
	}
	// Bulan berikutnya terkirim lagi.
	if err := KirimPengingat(ctx, tx, now.AddDate(0, 1, 0)); err != nil {
		t.Fatal(err)
	}
	if n, _, _, _ := jumlah(jatuh); n != 2 {
		t.Errorf("bulan berikutnya: %d pengingat, mau 2", n)
	}
}

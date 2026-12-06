package payment

import (
	"context"
	"database/sql"
	"testing"

	"erp-azhan/api/internal/agen"
	"erp-azhan/api/internal/testdb"
)

// Pengajuan agen yang menunggu tagihan aktif otomatis saat booking akunnya naik ke minimal DP (aturan akun jamaah,
// keputusan 14 November 2026); sebelumnya aturan itu hanya diperiksa saat mengajukan.
func TestPengajuanAgenAktifSaatBookingDP(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	lama := SetelahNaikDP
	SetelahNaikDP = agen.AktifkanAkunJamaahDariBookingTx
	t.Cleanup(func() { SetelahNaikDP = lama })

	sched, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-01-01"})
	testdb.Exec(t, tx, `UPDATE brands SET biaya_pendaftaran_agen = 1500000, mou_agen = NULL WHERE id = ?`, brand)

	ajukan := func(akun int64) {
		t.Helper()
		if err := agen.AjukanTx(ctx, tx, akun, agen.AjukanRequest{Domisili: "Kota Bekasi", SetujuSyaratKetentuan: true}); err != nil {
			t.Fatalf("ajukan %d: %v", akun, err)
		}
	}
	keadaan := func(akun int64) (status, bayar string, otomatis bool, kode sql.NullString) {
		t.Helper()
		if err := tx.QueryRow(`SELECT c.status_agen, COALESCE(p.status, ''), COALESCE(p.disetujui_otomatis, 0), c.kode_referral
			FROM customer_accounts c
			LEFT JOIN pembayaran_pendaftaran_agen p ON p.id = (SELECT MAX(id) FROM pembayaran_pendaftaran_agen WHERE akun_id = c.id)
			WHERE c.id = ?`, akun).Scan(&status, &bayar, &otomatis, &kode); err != nil {
			t.Fatalf("baca akun %d: %v", akun, err)
		}
		return
	}
	bookingAkun := func(akun, jamaah int64) int64 {
		t.Helper()
		b, _ := testdb.NewBookingPax(t, tx, sched, "baru", 1000, testdb.Pax{JamaahID: jamaah})
		testdb.Exec(t, tx, `UPDATE bookings SET customer_account_id = ? WHERE id = ?`, akun, b)
		return b
	}
	lunasi := func(b int64) {
		t.Helper()
		testdb.AddPayment(t, tx, b, 1000, "confirmed")
		if err := SyncBookingStatusTx(ctx, tx, b); err != nil {
			t.Fatalf("sinkron booking %d: %v", b, err)
		}
		if st := testdb.Status(t, tx, b); st != "lunas" {
			t.Fatalf("status booking %d = %s, want lunas", b, st)
		}
	}

	// 1. Pemesan dengan pengajuan menunggu: aktif, tagihan dibebaskan otomatis, kode referral terbit.
	pemesan := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Pemesan"})
	ajukan(pemesan)
	if st, by, _, _ := keadaan(pemesan); st != "pengajuan" || by != "menunggu_verifikasi" {
		t.Fatalf("sebelum DP = %s/%s, want pengajuan/menunggu_verifikasi", st, by)
	}
	lunasi(bookingAkun(pemesan, testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Jamaah Pemesan"})))
	if st, by, oto, kode := keadaan(pemesan); st != "aktif" || by != "dibebaskan" || !oto || kode.String == "" {
		t.Fatalf("setelah DP = %s/%s otomatis=%v kode=%q, want aktif/dibebaskan otomatis=true kode terisi", st, by, oto, kode.String)
	}

	// 2. Akun tanpa pengajuan tidak berubah.
	biasa := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Biasa"})
	lunasi(bookingAkun(biasa, testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Jamaah Biasa"})))
	if st, by, _, _ := keadaan(biasa); st != "tidak_aktif" || by != "" {
		t.Fatalf("tanpa pengajuan = %s/%q, want tidak_aktif tanpa tagihan", st, by)
	}

	// 3. Pengajuan yang sudah ditolak (status kembali tidak_aktif) tidak berubah.
	ditolak := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Ditolak"})
	ajukan(ditolak)
	testdb.Exec(t, tx, `UPDATE customer_accounts SET status_agen = 'tidak_aktif' WHERE id = ?`, ditolak)
	testdb.Exec(t, tx, `UPDATE pembayaran_pendaftaran_agen SET keputusan_agen = 'ditolak' WHERE akun_id = ?`, ditolak)
	lunasi(bookingAkun(ditolak, testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Jamaah Ditolak"})))
	if st, by, _, _ := keadaan(ditolak); st != "tidak_aktif" || by != "menunggu_verifikasi" {
		t.Fatalf("ditolak = %s/%s, want tidak_aktif/menunggu_verifikasi", st, by)
	}

	// 4. Akun tertaut ke jamaah tanpa_agen tetap lewat admin walau booking jamaahnya (milik orang lain) mencapai DP.
	tanpaAgen := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Tanpa Agen", TanpaAgen: true, NIK: "9999999999990711"})
	tertautTanpa := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Tertaut Tanpa Agen"})
	testdb.Exec(t, tx, `UPDATE customer_accounts SET jamaah_id = ? WHERE id = ?`, tanpaAgen, tertautTanpa)
	ajukan(tertautTanpa)
	b4, _ := testdb.NewBookingPax(t, tx, sched, "baru", 1000, testdb.Pax{JamaahID: tanpaAgen})
	lunasi(b4)
	if st, by, _, _ := keadaan(tertautTanpa); st != "pengajuan" || by != "menunggu_verifikasi" {
		t.Fatalf("tertaut tanpa_agen = %s/%s, want tetap pengajuan/menunggu_verifikasi", st, by)
	}

	// 5. Akun tertaut ke jamaah terikat_agen dengan upline sama: aktif saat booking jamaahnya mencapai DP.
	upline := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Upline", StatusAgen: "aktif"})
	terikat := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "Terikat", Upline: upline, NIK: "9999999999990712"})
	tertaut := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Tertaut", Upline: upline})
	testdb.Exec(t, tx, `UPDATE customer_accounts SET jamaah_id = ? WHERE id = ?`, terikat, tertaut)
	ajukan(tertaut)
	if st, _, _, _ := keadaan(tertaut); st != "pengajuan" {
		t.Fatalf("tertaut sebelum DP = %s, want pengajuan", st)
	}
	b5, _ := testdb.NewBookingPax(t, tx, sched, "baru", 1000, testdb.Pax{JamaahID: terikat})
	lunasi(b5)
	if st, by, oto, _ := keadaan(tertaut); st != "aktif" || by != "dibebaskan" || !oto {
		t.Fatalf("tertaut terikat_agen = %s/%s otomatis=%v, want aktif/dibebaskan otomatis", st, by, oto)
	}

	// Idempoten: sinkron ulang booking yang sudah lunas tidak mengubah apa pun dan tidak galat.
	if err := SyncBookingStatusTx(ctx, tx, b5); err != nil {
		t.Fatalf("sinkron ulang: %v", err)
	}
}

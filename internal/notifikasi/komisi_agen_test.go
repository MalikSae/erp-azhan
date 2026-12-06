package notifikasi

import (
	"context"
	"strings"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

// Spek komisi agen K5: pengingat H-7 tenggat pelunasan ke agen (upline jamaah), tidak dobel, dan tidak untuk agen
// yang juga pemesan booking.
func TestPengingatPelunasanJamaahAgen(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	hari := time.Now().In(ZonaWIB).Format("2006-01-02")
	jadwal, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-03-01"})
	agen := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "AgenLunasJamaahQzp", StatusAgen: "aktif"})
	pemesan := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "PemesanLunasQzp"})

	buat := func(nama string, akun int64, tenggat string) {
		t.Helper()
		j := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: nama, Upline: agen})
		b, _ := testdb.NewBookingPax(t, tx, jadwal, "dp", 30_000_000, testdb.Pax{JamaahID: j})
		testdb.Exec(t, tx, `UPDATE bookings SET customer_account_id=?, tenggat_pelunasan=`+tenggat+` WHERE id=?`, akun, b)
		testdb.AddPayment(t, tx, b, 1_500_000, "confirmed")
	}
	buat("JamaahHtujuhQzp", pemesan, "DATE_ADD(CURDATE(), INTERVAL 7 DAY)")
	buat("JamaahHdelapanQzp", pemesan, "DATE_ADD(CURDATE(), INTERVAL 8 DAY)")
	buat("JamaahAgenSendiriQzp", agen, "DATE_ADD(CURDATE(), INTERVAL 7 DAY)")

	for i := 0; i < 2; i++ {
		if err := pelunasanJamaah(ctx, tx, hari); err != nil {
			t.Fatal(err)
		}
	}
	d := daftarJenis(t, tx, agen)[JenisPelunasanJamaah]
	if len(d) != 1 || d[0].Judul != "Pelunasan jamaah H-7" || !strings.HasPrefix(d[0].Isi, "JamaahHtujuhQzp") ||
		!strings.HasSuffix(d[0].Isi, " · Sisa Rp28.500.000") {
		t.Errorf("pengingat agen: %+v", d)
	}
	if n := len(daftarJenis(t, tx, pemesan)[JenisPelunasanJamaah]); n != 0 {
		t.Errorf("pemesan tidak boleh dapat pengingat agen: %d", n)
	}
}

// K6: komisi pelunasan dan bonus pembinaan yang tercatat dikabarkan sekali dengan tanggal cair; komisi langsung tidak.
func TestNotifikasiKomisiMasuk(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	jadwal, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-03-01"})
	agen := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "AgenMasukQzp", StatusAgen: "aktif"})
	upline := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "UplineMasukQzp", StatusAgen: "aktif"})
	j := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "JamaahMasukQzp", Upline: agen})
	b, pax := testdb.NewBookingPax(t, tx, jadwal, "lunas", 30_000_000, testdb.Pax{JamaahID: j})
	for _, k := range []struct {
		akun    int64
		jenis   string
		nominal int
	}{{agen, "langsung", 500000}, {agen, "pelunasan", 1000000}, {upline, "pembinaan", 150000}} {
		testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal)
			VALUES (?,?,?,?,?,?,?)`, brand, k.akun, j, b, pax[0], k.jenis, k.nominal)
	}
	KomisiMasuk(ctx, tx, b)
	KomisiMasuk(ctx, tx, b)

	if d := daftarJenis(t, tx, agen)[JenisKomisiMasuk]; len(d) != 1 || d[0].Judul != "Komisi masuk" || d[0].Isi != "Rp1.000.000 · Cair 4 Mar" {
		t.Errorf("komisi masuk agen: %+v", d)
	}
	if d := daftarJenis(t, tx, upline)[JenisKomisiMasuk]; len(d) != 1 || d[0].Isi != "Rp150.000 · Cair 4 Mar" {
		t.Errorf("komisi masuk upline: %+v", d)
	}
}

// K7: pencairan yang disetujui dengan bukti transfer berjudul "Komisi ditransfer".
func TestNotifikasiPencairanDitransfer(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-03-01"})
	agen := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "AgenTransferQzp", StatusAgen: "aktif"})
	res, err := tx.ExecContext(ctx, `INSERT INTO pengajuan_pencairan (brand_id, akun_agen_id, nominal_diajukan, status, rekening_bank, rekening_nomor,
		rekening_atas_nama, bukti_transfer_keluar_url) VALUES (?,?,750000,'disetujui','BCA','123','Agen','/uploads/payment-proofs/x.jpg')`, brand, agen)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := res.LastInsertId()
	Pencairan(ctx, tx, id, true)
	if d := daftarJenis(t, tx, agen)[JenisPencairanDiproses]; len(d) != 1 || d[0].Judul != "Komisi ditransfer" || d[0].Isi != "Rp750.000" {
		t.Errorf("pencairan: %+v", d)
	}
}

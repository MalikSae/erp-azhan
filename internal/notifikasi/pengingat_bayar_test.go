package notifikasi

import (
	"context"
	"strings"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

// ADR 0008: pengingat H-7/H-1 sebelum tenggat Booking Seat (booking dp) dan tenggat pelunasan (dp/booking_seat).
func TestPengingatTenggatBayar(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	hari := time.Now().In(ZonaWIB).Format("2006-01-02")
	jadwal, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-03-01"})

	buat := func(nama, status, set string, bayar float64) int64 {
		t.Helper()
		akun := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: nama})
		j := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: nama})
		b, _ := testdb.NewBookingPax(t, tx, jadwal, status, 30_000_000, testdb.Pax{JamaahID: j})
		testdb.Exec(t, tx, `UPDATE bookings SET customer_account_id=?, booking_seat_per_pax=5000000, `+set+` WHERE id=?`, akun, b)
		testdb.AddPayment(t, tx, b, bayar, "confirmed")
		return akun
	}
	seatH7 := buat("SeatHtujuhQzp", "dp", "tenggat_booking_seat=DATE_ADD(CURDATE(), INTERVAL 7 DAY), tenggat_pelunasan=DATE_ADD(CURDATE(), INTERVAL 40 DAY)", 1_500_000)
	lunasBesok := buat("LunasBesokQzp", "booking_seat", "tenggat_booking_seat=CURDATE(), tenggat_pelunasan=DATE_ADD(CURDATE(), INTERVAL 1 DAY)", 5_000_000)
	seatMelebihi := buat("SeatLebihQzp", "dp", "booking_seat_per_pax=40000000, tenggat_booking_seat=DATE_ADD(CURDATE(), INTERVAL 7 DAY), tenggat_pelunasan=DATE_ADD(CURDATE(), INTERVAL 40 DAY)", 1_500_000)

	for i := 0; i < 2; i++ {
		if err := pelunasan(ctx, tx, hari); err != nil {
			t.Fatal(err)
		}
	}
	cek := func(label string, akun int64, judul, isi string) {
		t.Helper()
		d := daftarJenis(t, tx, akun)[JenisPelunasan]
		if judul == "" {
			if len(d) != 0 {
				t.Errorf("%s: tidak boleh ada pengingat, dapat %+v", label, d)
			}
			return
		}
		if len(d) != 1 || d[0].Judul != judul || !strings.HasPrefix(d[0].Isi, isi) {
			t.Errorf("%s: dapat %+v, mau %q %q", label, d, judul, isi)
		}
	}
	cek("Booking Seat H-7", seatH7, "Booking Seat H-7", "Kurang Rp3.500.000 · ")
	cek("pelunasan besok untuk booking_seat", lunasBesok, "Pelunasan besok", "Sisa Rp25.000.000 · ")
	cek("Booking Seat melebihi total dilewati", seatMelebihi, "", "")
}

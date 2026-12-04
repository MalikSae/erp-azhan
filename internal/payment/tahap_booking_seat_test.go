package payment

import (
	"context"
	"testing"

	"erp-azhan/api/internal/testdb"
)

// ADR 0008: status naik baru -> dp -> booking_seat -> lunas mengikuti pembayaran terkonfirmasi, memakai snapshot
// Booking Seat per pax; seat dipegang sejak DP.
func TestSyncTahapBookingSeat(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	b := testdb.NewBooking(t, tx, testdb.BookingOpts{Status: "baru", TotalHarga: 30_000_000, MinimalDP: 1_500_000})
	testdb.Exec(t, tx, `UPDATE bookings SET dp_per_pax=1500000, booking_seat_per_pax=5000000 WHERE id=?`, b.ID)

	langkah := []struct {
		bayar float64
		mau   string
	}{
		{1_000_000, "baru"},
		{500_000, "dp"},
		{3_499_999, "dp"},
		{1, "booking_seat"},
		{25_000_000, "lunas"},
	}
	for _, l := range langkah {
		testdb.AddPayment(t, tx, b.ID, l.bayar, "confirmed")
		if err := SyncBookingStatusTx(ctx, tx, b.ID); err != nil {
			t.Fatal(err)
		}
		if got := testdb.Status(t, tx, b.ID); got != l.mau {
			t.Fatalf("setelah bayar %.0f: status %s, mau %s", l.bayar, got, l.mau)
		}
		if l.mau == "dp" {
			var blok bool
			if err := tx.QueryRow(`SELECT is_seat_blocked FROM bookings WHERE id=?`, b.ID).Scan(&blok); err != nil || !blok {
				t.Fatalf("DP harus memegang seat: blok=%v err=%v", blok, err)
			}
		}
	}
}

// Booking dibuat pada/sesudah tenggat Booking Seat: pembayaran pertama wajib Booking Seat. Sesudah tenggat
// pelunasan: wajib lunas.
func TestSyncBookingTerlambat(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	cek := func(label, set string, bayar float64, mau string) {
		t.Helper()
		b := testdb.NewBooking(t, tx, testdb.BookingOpts{Status: "baru", TotalHarga: 30_000_000, MinimalDP: 1_500_000})
		testdb.Exec(t, tx, `UPDATE bookings SET dp_per_pax=1500000, booking_seat_per_pax=5000000, `+set+` WHERE id=?`, b.ID)
		testdb.AddPayment(t, tx, b.ID, bayar, "confirmed")
		if err := SyncBookingStatusTx(ctx, tx, b.ID); err != nil {
			t.Fatal(err)
		}
		if got := testdb.Status(t, tx, b.ID); got != mau {
			t.Fatalf("%s: status %s, mau %s", label, got, mau)
		}
	}
	jauh := "tenggat_booking_seat=DATE_ADD(CURDATE(), INTERVAL 30 DAY), tenggat_pelunasan=DATE_ADD(CURDATE(), INTERVAL 60 DAY)"
	lewatSeat := "tenggat_booking_seat=CURDATE(), tenggat_pelunasan=DATE_ADD(CURDATE(), INTERVAL 20 DAY)"
	lewatLunas := "tenggat_booking_seat=CURDATE(), tenggat_pelunasan=CURDATE()"
	cek("tepat waktu, bayar DP", jauh, 1_500_000, "dp")
	cek("lewat tenggat Booking Seat, bayar DP", lewatSeat, 1_500_000, "baru")
	cek("lewat tenggat Booking Seat, bayar Booking Seat", lewatSeat, 5_000_000, "booking_seat")
	cek("lewat tenggat pelunasan, bayar Booking Seat", lewatLunas, 5_000_000, "baru")
	cek("lewat tenggat pelunasan, bayar lunas", lewatLunas, 30_000_000, "lunas")
	cek("lewat tenggat Booking Seat, Booking Seat melebihi total: DP tetap berlaku",
		lewatSeat+", booking_seat_per_pax=40000000", 1_500_000, "dp")
}

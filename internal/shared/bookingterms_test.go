package shared_test

import (
	"context"
	"testing"

	"erp-azhan/api/internal/shared"
	"erp-azhan/api/internal/testdb"
)

// ADR 0008: Booking Seat dan tenggat dibekukan ke booking; nilai kategori menang atas brand, tenggat tidak
// pernah sebelum hari ini.
func TestSnapshotKetentuanBayar(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	b := testdb.NewBooking(t, tx, testdb.BookingOpts{Status: "baru", TotalHarga: 30_000_000})
	testdb.Exec(t, tx, `UPDATE brands br JOIN schedules s ON s.brand_id = br.id
		SET br.minimal_booking_seat = 5000000, br.batas_booking_seat_hari = 60, br.batas_pelunasan_hari = 30 WHERE s.id = ?`, b.ScheduleID)
	testdb.Exec(t, tx, `UPDATE package_categories pc JOIN schedules s ON s.category_id = pc.id
		SET pc.minimal_booking_seat = NULL, pc.batas_booking_seat_hari = NULL, pc.batas_pelunasan_hari = NULL WHERE s.id = ?`, b.ScheduleID)

	cek := func(label, berangkat string, mauSeat float64, mauTenggatSeat, mauTenggatLunas string) {
		t.Helper()
		testdb.Exec(t, tx, `UPDATE schedules SET berangkat_tanggal = `+berangkat+` WHERE id = ?`, b.ScheduleID)
		if err := shared.SnapshotKetentuanBayar(ctx, tx, b.ID); err != nil {
			t.Fatal(err)
		}
		var seat float64
		var tenggatSeat, tenggatLunas, mauSeatTgl, mauLunasTgl string
		if err := tx.QueryRow(`SELECT booking_seat_per_pax, DATE_FORMAT(tenggat_booking_seat, '%Y-%m-%d'),
			DATE_FORMAT(tenggat_pelunasan, '%Y-%m-%d'), DATE_FORMAT(`+mauTenggatSeat+`, '%Y-%m-%d'),
			DATE_FORMAT(`+mauTenggatLunas+`, '%Y-%m-%d') FROM bookings WHERE id = ?`, b.ID).
			Scan(&seat, &tenggatSeat, &tenggatLunas, &mauSeatTgl, &mauLunasTgl); err != nil {
			t.Fatal(err)
		}
		if seat != mauSeat || tenggatSeat != mauSeatTgl || tenggatLunas != mauLunasTgl {
			t.Fatalf("%s: seat %v tenggat seat %s lunas %s; mau %v %s %s", label, seat, tenggatSeat, tenggatLunas,
				mauSeat, mauSeatTgl, mauLunasTgl)
		}
	}

	cek("nilai brand", "DATE_ADD(CURDATE(), INTERVAL 100 DAY)", 5_000_000,
		"DATE_ADD(CURDATE(), INTERVAL 40 DAY)", "DATE_ADD(CURDATE(), INTERVAL 70 DAY)")
	cek("booking terlambat: tenggat hari ini", "DATE_ADD(CURDATE(), INTERVAL 20 DAY)", 5_000_000,
		"CURDATE()", "CURDATE()")

	testdb.Exec(t, tx, `UPDATE package_categories pc JOIN schedules s ON s.category_id = pc.id
		SET pc.minimal_booking_seat = 7000000, pc.batas_booking_seat_hari = 45, pc.batas_pelunasan_hari = 21 WHERE s.id = ?`, b.ScheduleID)
	cek("nilai kategori menang", "DATE_ADD(CURDATE(), INTERVAL 100 DAY)", 7_000_000,
		"DATE_ADD(CURDATE(), INTERVAL 55 DAY)", "DATE_ADD(CURDATE(), INTERVAL 79 DAY)")
}

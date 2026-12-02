package payment

import (
	"context"
	"testing"

	"erp-azhan/api/internal/testdb"
)

// MP-02: DP per pax yang tersimpan saat booking dibuat tidak terpengaruh
// perubahan minimal_dp paket setelahnya.
func TestSyncMemakaiSnapshotDPBooking(t *testing.T) {
	db, tx := testdb.Tx(t)
	repo := NewRepository(db)
	b := testdb.NewBooking(t, tx, testdb.BookingOpts{Status: "dp", TotalHarga: 20000000, MinimalDP: 5000000, Blocked: true})
	testdb.Exec(t, tx, `UPDATE bookings SET dp_per_pax=5000000 WHERE id=?`, b.ID)
	testdb.AddPayment(t, tx, b.ID, 5000000, "confirmed")

	// DP paket dinaikkan setelah booking dibuat.
	testdb.UbahKetentuan(t, tx, b.ScheduleID, "minimal_dp=8000000")
	if err := repo.syncBookingStatusTx(context.Background(), tx, b.ID); err != nil {
		t.Fatal(err)
	}
	if got := testdb.Status(t, tx, b.ID); got != "dp" {
		t.Fatalf("snapshot DP 5 jt, dibayar 5 jt: status=%s, want dp", got)
	}

	// Tanpa snapshot (booking lama sebelum 070) tetap membaca nilai paket.
	testdb.Exec(t, tx, `UPDATE bookings SET dp_per_pax=NULL WHERE id=?`, b.ID)
	if err := repo.syncBookingStatusTx(context.Background(), tx, b.ID); err != nil {
		t.Fatal(err)
	}
	if got := testdb.Status(t, tx, b.ID); got != "baru" {
		t.Fatalf("tanpa snapshot, DP paket 8 jt: status=%s, want baru", got)
	}
}

package shared

import (
	"context"
	"database/sql"
	"fmt"
	"math"
)

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type execer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

// SnapshotKetentuanBayar membekukan ketentuan tahap Booking Seat ke booking saat booking resmi dibuat (booking admin,
// finalisasi draft, self-booking), ADR 0008: nominal Booking Seat per pax dan tanggal tenggat Booking Seat dan
// pelunasan. Nilai kategori paket menang atas nilai brand. Tenggat = tanggal berangkat dikurangi batas hari, tidak
// pernah lebih awal dari hari ini (CURDATE memakai zona bisnis, lihat Config.DSN).
func SnapshotKetentuanBayar(ctx context.Context, tx execer, bookingID int64) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE bookings b
		JOIN schedules s ON s.id = b.schedule_id
		JOIN brands br ON br.id = s.brand_id
		LEFT JOIN package_categories pc ON pc.id = s.category_id
		SET b.booking_seat_per_pax = COALESCE(pc.minimal_booking_seat, br.minimal_booking_seat),
		    b.tenggat_booking_seat = GREATEST(CURDATE(), DATE_SUB(s.berangkat_tanggal,
		        INTERVAL COALESCE(pc.batas_booking_seat_hari, br.batas_booking_seat_hari) DAY)),
		    b.tenggat_pelunasan = GREATEST(CURDATE(), DATE_SUB(s.berangkat_tanggal,
		        INTERVAL COALESCE(pc.batas_pelunasan_hari, br.batas_pelunasan_hari) DAY))
		WHERE b.id = ?`, bookingID)
	if err != nil {
		return fmt.Errorf("shared: snapshot ketentuan bayar booking %d: %w", bookingID, err)
	}
	return nil
}

// RequiredBookingDP uses checkout snapshots, and current terms only for legacy
// administrative bookings which do not yet have a checkout record.
func RequiredBookingDP(ctx context.Context, q rowQuerier, bookingID int64, total float64) (float64, error) {
	var dp float64
	var full bool
	var count int
	// Urutan: snapshot checkout self-booking, snapshot DP booking (MP-02), lalu nilai
	// kategori paket/brand saat ini hanya untuk booking lama tanpa snapshot.
	err := q.QueryRowContext(ctx, `SELECT COALESCE(c.dp_per_pax,b.dp_per_pax,pc.minimal_dp,br.minimal_dp,0),COALESCE(c.full_payment,FALSE),
 (SELECT COUNT(*) FROM booking_pax p WHERE p.booking_id=b.id AND p.counts_for_seat=TRUE AND p.pax_status='aktif')
 FROM bookings b JOIN schedules s ON s.id=b.schedule_id JOIN brands br ON br.id=s.brand_id
 LEFT JOIN package_categories pc ON pc.id=s.category_id LEFT JOIN booking_checkout c ON c.booking_id=b.id WHERE b.id=?`, bookingID).Scan(&dp, &full, &count)
	if err != nil {
		return 0, err
	}
	if full {
		return total, nil
	}
	return math.Max(0, math.Min(total, dp*float64(count))), nil
}

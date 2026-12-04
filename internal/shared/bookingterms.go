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

// TahapBayar: nominal wajib per tahap untuk satu booking (total, bukan per pax), ADR 0008.
// DP = pembayaran pertama minimal; BookingSeat = batas masuk status booking_seat. Keduanya dibatasi total.
type TahapBayar struct {
	DP          float64
	BookingSeat float64
}

// TahapBayarBooking menghitung nominal wajib DP dan Booking Seat booking dari snapshot (checkout self-booking, lalu
// snapshot booking), dan nilai kategori/brand saat ini hanya untuk booking lama tanpa snapshot. Booking yang dibuat
// pada atau setelah tenggat Booking Seat wajib Booking Seat di pembayaran pertama; pada atau setelah tenggat
// pelunasan (atau checkout wajib lunas) wajib lunas.
func TahapBayarBooking(ctx context.Context, q rowQuerier, bookingID int64, total float64) (TahapBayar, error) {
	var dp, seat float64
	var full, lewatSeat, lewatLunas bool
	var count int
	err := q.QueryRowContext(ctx, `SELECT COALESCE(c.dp_per_pax,b.dp_per_pax,pc.minimal_dp,br.minimal_dp,0),
 COALESCE(b.booking_seat_per_pax,pc.minimal_booking_seat,br.minimal_booking_seat,0),
 COALESCE(c.full_payment,FALSE),
 COALESCE(b.tenggat_booking_seat <= DATE(b.created_at),FALSE),
 COALESCE(COALESCE(b.tenggat_pelunasan,DATE(c.due_at)) <= DATE(b.created_at),FALSE),
 (SELECT COUNT(*) FROM booking_pax p WHERE p.booking_id=b.id AND p.counts_for_seat=TRUE AND p.pax_status='aktif')
 FROM bookings b JOIN schedules s ON s.id=b.schedule_id JOIN brands br ON br.id=s.brand_id
 LEFT JOIN package_categories pc ON pc.id=s.category_id LEFT JOIN booking_checkout c ON c.booking_id=b.id WHERE b.id=?`, bookingID).
		Scan(&dp, &seat, &full, &lewatSeat, &lewatLunas, &count)
	if err != nil {
		return TahapBayar{}, err
	}
	return HitungTahapBayar(dp, seat, count, total, lewatSeat, full || lewatLunas), nil
}

// HitungTahapBayar: aturan nominal tahap dari nilai per pax (ADR 0008), satu-satunya tempat rumus ini di Go.
// pax = jamaah pemakai seat; lewatSeat = booking dibuat pada atau setelah tenggat Booking Seat; wajibLunas = checkout
// wajib lunas atau booking dibuat pada atau setelah tenggat pelunasan.
func HitungTahapBayar(dpPerPax, seatPerPax float64, pax int, total float64, lewatSeat, wajibLunas bool) TahapBayar {
	if wajibLunas {
		return TahapBayar{DP: total, BookingSeat: total}
	}
	batas := func(v float64) float64 { return math.Max(0, math.Min(total, v*float64(pax))) }
	t := TahapBayar{DP: batas(dpPerPax), BookingSeat: batas(seatPerPax)}
	// Booking Seat tidak pernah di bawah DP: status booking_seat selalu berarti DP sudah tercapai.
	if t.BookingSeat < t.DP {
		t.BookingSeat = t.DP
	}
	// Tahap Booking Seat yang sama dengan total dilewati, jadi aturan terlambat tidak berlaku.
	if lewatSeat && t.BookingSeat < total {
		t.DP = t.BookingSeat
	}
	return t
}

// SQLPaxSeatBooking: jumlah jamaah pemakai seat yang aktif pada booking beralias b.
const SQLPaxSeatBooking = `(SELECT COUNT(*) FROM booking_pax p WHERE p.booking_id = b.id AND p.counts_for_seat = TRUE AND p.pax_status = 'aktif')`

// SQLBookingSeatBooking: nominal Booking Seat booking beralias b dari snapshot, versi SQL HitungTahapBayar:
// maks(Booking Seat, DP) per pax dikali jamaah pemakai seat, dibatasi total.
const SQLBookingSeatBooking = `LEAST(COALESCE(b.total_harga, 0), GREATEST(COALESCE(b.booking_seat_per_pax, 0), COALESCE(b.dp_per_pax, 0)) * ` + SQLPaxSeatBooking + `)`


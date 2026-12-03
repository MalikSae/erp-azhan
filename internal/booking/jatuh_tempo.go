package booking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"erp-azhan/api/internal/shared"
)

// errBelumJatuhTempo: guard pembatalan otomatis menemukan booking tidak lagi memenuhi syarat (tahapnya sudah
// tercapai, tenggat bergeser, atau pembayaran yang menunggu verifikasi sudah memenuhi tahap). Bukan galat: booking
// dilewati.
var errBelumJatuhTempo = errors.New("booking tidak memenuhi syarat batal jatuh tempo")

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// sqlTenggatLunas: tenggat pelunasan booking (snapshot migrasi 173), atau tenggat checkout untuk self-booking lama.
const sqlTenggatLunas = `COALESCE(b.tenggat_pelunasan, DATE(c.due_at))`

// kandidatJatuhTempo: self-booking yang tenggatnya sudah lewat (ADR 0008): status dp lewat tenggat Booking Seat, atau
// dp/booking_seat lewat tenggat pelunasan. Hari tenggat itu sendiri masih termasuk. Booking yang pernah lunas
// (pertama_lunas_at terisi) tidak dibatalkan otomatis: ia turun karena penyesuaian harga atau pembayaran yang
// dibatalkan admin, bukan karena pelanggan lalai membayar; admin yang memutuskan.
func kandidatJatuhTempo(ctx context.Context, q querier, hari string) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT b.id FROM bookings b
		JOIN booking_checkout c ON c.booking_id = b.id
		WHERE b.pertama_lunas_at IS NULL
		  AND ((b.status = 'dp' AND b.tenggat_booking_seat < ?)
		    OR (b.status IN ('dp','booking_seat') AND `+sqlTenggatLunas+` < ?))
		ORDER BY b.id`, hari, hari)
	if err != nil {
		return nil, fmt.Errorf("booking.kandidatJatuhTempo: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// lewatTenggatTx memeriksa satu booking yang barisnya sudah dikunci. Pembayaran yang menunggu verifikasi ikut
// dihitung: bila diterima memenuhi tahapnya, booking dilewati (admin memverifikasi, atau menolak lalu booking
// dibatalkan pada putaran berikutnya). Tahap Booking Seat yang sama dengan total dilewati: hanya tenggat pelunasan.
func lewatTenggatTx(ctx context.Context, tx *sql.Tx, bookingID int64, hari string) (bool, error) {
	var status string
	var lewatSeat, lewatLunas, pernahLunas bool
	var total, masuk float64
	err := tx.QueryRowContext(ctx, `
		SELECT b.status, COALESCE(b.tenggat_booking_seat < ?, FALSE), COALESCE(`+sqlTenggatLunas+` < ?, FALSE),
		       b.pertama_lunas_at IS NOT NULL, COALESCE(b.total_harga, 0),
		       COALESCE((SELECT SUM(p.jumlah) FROM payments p WHERE p.booking_id = b.id AND p.status IN ('confirmed','pending')), 0)
		FROM bookings b JOIN booking_checkout c ON c.booking_id = b.id
		WHERE b.id = ?`, hari, hari, bookingID).Scan(&status, &lewatSeat, &lewatLunas, &pernahLunas, &total, &masuk)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && pernahLunas) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if (status == "dp" || status == "booking_seat") && lewatLunas && masuk < total {
		return true, nil
	}
	if status != "dp" || !lewatSeat {
		return false, nil
	}
	wajib, err := shared.TahapBayarBooking(ctx, tx, bookingID, total)
	if err != nil {
		return false, err
	}
	return wajib.BookingSeat < total && masuk < wajib.BookingSeat, nil
}

// batalkanJatuhTempoTx membatalkan satu booking di transaksi tx (pemanggil yang commit). false = dilewati.
// Syarat diperiksa ulang setelah baris booking dikunci, jadi pembayaran atau verifikasi yang masuk di antara
// pencarian kandidat dan pembatalan tidak bisa terlewat.
func batalkanJatuhTempoTx(ctx context.Context, tx *sql.Tx, bookingID int64, hari string) (bool, error) {
	guard := func(ctx context.Context, tx *sql.Tx) error {
		layak, err := lewatTenggatTx(ctx, tx, bookingID, hari)
		if err == nil && !layak {
			return errBelumJatuhTempo
		}
		return err
	}
	if err := updateBookingStatusTx(ctx, tx, bookingID, "batal", guard); err != nil {
		if errors.Is(err, errBelumJatuhTempo) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// BatalkanLewatTenggat membatalkan self-booking yang melewati tenggat Booking Seat (status dp) atau tenggat
// pelunasan (status dp/booking_seat), ADR 0008. Hari tenggat masih termasuk: booking dibatalkan mulai hari
// berikutnya. Pembatalan melepas seat seperti pembatalan admin; pembayaran yang sudah masuk tidak disentuh, urusan
// keuangannya ditangani manual. Booking admin tidak dibatalkan otomatis (antrean admin, lihat SQLLewatTenggatAdmin).
// Mengembalikan id yang dibatalkan.
func (r *Repository) BatalkanLewatTenggat(ctx context.Context, now time.Time) ([]int64, error) {
	hari := now.Format("2006-01-02")
	kandidat, err := kandidatJatuhTempo(ctx, r.db, hari)
	if err != nil {
		return nil, err
	}
	var dibatalkan []int64
	for _, id := range kandidat {
		ok, err := r.batalkanSatu(ctx, id, hari)
		if err != nil {
			log.Printf("[WARN] batal jatuh tempo booking %d: %v", id, err)
			continue
		}
		if ok {
			dibatalkan = append(dibatalkan, id)
		}
	}
	return dibatalkan, nil
}

// SQLLewatTenggatAdmin: kondisi booking admin (tanpa checkout) yang tenggatnya lewat hari ini dan belum memenuhi
// tahapnya. Booking admin tidak dibatalkan otomatis; admin mendapat antrean di lonceng (ADR 0008). Tahap Booking Seat
// memakai nominal snapshot per pax yang memakai seat, dibatasi total.
const SQLLewatTenggatAdmin = `b.pertama_lunas_at IS NULL
	AND NOT EXISTS (SELECT 1 FROM booking_checkout c WHERE c.booking_id = b.id)
	AND ((b.status IN ('dp','booking_seat') AND b.tenggat_pelunasan < CURDATE())
	  OR (b.status = 'dp' AND b.tenggat_booking_seat < CURDATE()
	      AND b.booking_seat_per_pax * (SELECT COUNT(*) FROM booking_pax p WHERE p.booking_id = b.id
	            AND p.counts_for_seat = TRUE AND p.pax_status = 'aktif') < COALESCE(b.total_harga, 0)))`

func (r *Repository) batalkanSatu(ctx context.Context, bookingID int64, hari string) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	ok, err := batalkanJatuhTempoTx(ctx, tx, bookingID, hari)
	if err != nil || !ok {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

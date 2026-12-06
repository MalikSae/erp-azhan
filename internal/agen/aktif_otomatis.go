package agen

import (
	"context"
	"database/sql"
	"fmt"
)

// AktifkanAkunJamaahDariBookingTx menerapkan aturan akun jamaah (aktif tanpa biaya, keputusan 14 November 2026)
// pada pengajuan yang sudah menunggu ketika booking naik ke minimal DP (dp, booking_seat, lunas). Tanpa ini aturan
// itu hanya diperiksa saat mengajukan, sehingga pemohon yang DP belakangan tetap menunggu tagihan.
//
// Dipanggil di transaksi yang sama dengan perubahan status booking. Calon akun: pemesan booking dan akun yang
// tertaut ke jamaah pax aktif (bukan bayi) di booking itu. Idempoten: hanya akun berstatus pengajuan dengan
// tagihan siklus terakhir yang belum terverifikasi atau dibebaskan, dan lolos akunJamaah.
func AktifkanAkunJamaahDariBookingTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT c.id FROM customer_accounts c
		JOIN bookings b ON b.customer_account_id = c.id
		WHERE b.id = ? AND c.status_agen = 'pengajuan'
		UNION
		SELECT c.id FROM booking_pax bp
		JOIN customer_accounts c ON c.jamaah_id = bp.jamaah_id
		WHERE bp.booking_id = ? AND bp.pax_status = 'aktif' AND bp.pax_type <> 'infant' AND c.status_agen = 'pengajuan'
		ORDER BY id`, bookingID, bookingID)
	if err != nil {
		return fmt.Errorf("agen.AktifkanAkunJamaah calon: %w", err)
	}
	var calon []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("agen.AktifkanAkunJamaah scan: %w", err)
		}
		calon = append(calon, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range calon {
		if err := aktifkanAkunJamaahTx(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

func aktifkanAkunJamaahTx(ctx context.Context, tx *sql.Tx, akunID int64) error {
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT status_agen FROM customer_accounts WHERE id = ? FOR UPDATE`, akunID).Scan(&status); err != nil {
		return fmt.Errorf("agen.AktifkanAkunJamaah kunci akun: %w", err)
	}
	if status != StatusAgenPengajuan {
		return nil
	}
	var ppaID int64
	var bayar string
	err := tx.QueryRowContext(ctx, `
		SELECT id, status FROM pembayaran_pendaftaran_agen WHERE akun_id = ? ORDER BY id DESC LIMIT 1 FOR UPDATE`, akunID).
		Scan(&ppaID, &bayar)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("agen.AktifkanAkunJamaah kunci tagihan: %w", err)
	}
	if pembayaranFinal(bayar) {
		return nil
	}
	jamaah, err := akunJamaah(ctx, tx, akunID)
	if err != nil || !jamaah {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE pembayaran_pendaftaran_agen SET status = 'dibebaskan', catatan_admin = ?, disetujui_otomatis = TRUE
		WHERE id = ?`, catatanOtomatisJamaah, ppaID); err != nil {
		return fmt.Errorf("agen.AktifkanAkunJamaah bebaskan tagihan: %w", err)
	}
	return setujuiTx(ctx, tx, akunID, nil, 0)
}

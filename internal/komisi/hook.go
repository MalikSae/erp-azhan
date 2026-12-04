// Package komisi menampung logika komisi Agen Umroh ("Syiar").
// Lihat agen-azhan.md Bagian 4, 5, dan 7.4–7.7.
package komisi

import (
	"context"
	"database/sql"
	"fmt"
)

// OnBookingLunas adalah satu-satunya titik yang dipanggil setiap kali status
// booking berubah menjadi 'lunas' (komisi pelunasan, bonus pembinaan, dan komisi langsung bila belum ada), di dalam transaksi yang sama dengan
// perubahan status. Pemanggil saat ini:
//   - payment.SyncBookingStatusTx (pembayaran dikonfirmasi, ditolak, atau dibatalkan lewat void)
//   - booking.recalculateTotalTx (add-on/diskon berubah)
//
// Booking bisa mundur dari 'lunas' ke 'dp' lalu naik lagi, jadi fungsi ini bisa
// terpanggil lebih dari sekali untuk booking yang sama. Saat mundur, OnBookingTurunDariLunas
// (batal.go) menandai batal komisi pelunasan dan bonus pembinaan booking itu, sehingga lunas berikutnya mencatat baris baru
// dengan penerima saat itu (K25). Pemanggilan ulang tanpa mundur lebih dulu tidak menambah
// baris: UNIQUE(booking_pax_id, jenis, aktif) hanya mengizinkan satu baris aktif per pax dan jenis.
//
// Berupa variabel agar test bisa memverifikasi pemanggilannya. Jangan diganti
// di kode produksi.
var OnBookingLunas = ProcessBookingLunas

// OnBookingDP dipanggil saat status booking naik dari 'baru' ke minimal DP (dp, booking_seat, lunas), di transaksi
// yang sama dengan perubahan status, sebelum OnBookingLunas bila booking langsung lunas. Berupa variabel agar test
// bisa memverifikasi pemanggilannya. Jangan diganti di kode produksi.
var OnBookingDP = ProcessBookingDP

// Nominal efektif komisi satu paket: nilai kategori paket bila diisi (termasuk 0 = sengaja tanpa komisi),
// selain itu komisi bawaan brand. Paket tanpa kategori ikut brand. Bawaan brand kosong (tersimpan 0) berarti
// brand belum ikut program, sehingga hasilnya NULL (migrasi 170).
// Dipakai dengan alias tabel br (brands) dan pc (package_categories); sambungkan pc lewat SQLJoinKategori.
const (
	SQLKomisiLangsungEfektif = `COALESCE(pc.nominal_komisi_langsung, NULLIF(br.ujroh_closing, 0))`
	SQLBonusPembinaanEfektif = `COALESCE(pc.nominal_bonus_pembinaan, NULLIF(br.ujroh_pembinaan, 0))`
	// SQLKomisiPelunasanEfektif: komisi pelunasan (migrasi 173, ADR 0008), urutan nilai sama.
	SQLKomisiPelunasanEfektif = `COALESCE(pc.nominal_komisi_pelunasan, NULLIF(br.ujroh_pelunasan, 0))`
	// SQLJoinKategori menyambung kategori paket s (schedules) sebagai pc.
	SQLJoinKategori = ` LEFT JOIN package_categories pc ON pc.id = s.category_id`
)

// SnapshotNominal menyalin nominal efektif komisi jadwal ke booking (keputusan D9).
// Dipanggil saat booking resmi dibuat (bukan draft) di semua jalur: booking
// admin, finalisasi draft, dan self-booking. Perubahan nominal jadwal atau
// bawaan brand setelahnya tidak mengubah booking yang sudah ada.
func SnapshotNominal(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE bookings b
		JOIN schedules s ON s.id = b.schedule_id
		JOIN brands br ON br.id = s.brand_id`+SQLJoinKategori+`
		SET b.snapshot_komisi_langsung = `+SQLKomisiLangsungEfektif+`,
		    b.snapshot_komisi_pelunasan = `+SQLKomisiPelunasanEfektif+`,
		    b.snapshot_bonus_pembinaan = `+SQLBonusPembinaanEfektif+`
		WHERE b.id = ?`, bookingID)
	if err != nil {
		return fmt.Errorf("komisi: snapshot nominal booking %d: %w", bookingID, err)
	}
	return nil
}

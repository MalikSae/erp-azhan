package shared

// Nilai awal tahap bayar brand (ADR 0008, SPEK-SKEMA-DP-KOMISI-2026-12-03): dipakai bila brand tidak mengisinya.
const (
	DPAwal               = 1_500_000
	BookingSeatAwal      = 5_000_000
	BatasBookingSeatAwal = 60
	BatasPelunasanAwal   = 30
)

// NilaiTahapBayar: nilai efektif tahap bayar per pax (brand, atau kategori yang menimpa brand), ADR 0008.
type NilaiTahapBayar struct {
	DP                   float64
	BookingSeat          float64
	BatasBookingSeatHari int
	BatasPelunasanHari   int
}

// SeatTidakDiAtasDP: Booking Seat harus lebih besar dari DP.
func (n NilaiTahapBayar) SeatTidakDiAtasDP() bool { return n.BookingSeat <= n.DP }

// BatasTerbalik: batas Booking Seat harus lebih awal (lebih banyak hari sebelum berangkat) dari batas pelunasan.
func (n NilaiTahapBayar) BatasTerbalik() bool { return n.BatasBookingSeatHari <= n.BatasPelunasanHari }

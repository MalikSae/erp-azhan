package shared

// SudahDP: status booking yang sudah mencapai DP dan memegang seat tetap (dp, booking_seat, lunas), ADR 0008.
// Satu-satunya daftar status ini di kode Go; di SQL ditulis langsung (ADR 0001).
func SudahDP(status string) bool {
	return status == "dp" || status == "booking_seat" || status == "lunas"
}

package shared

import "testing"

// Keputusan 11 November 2026 (C3) dan ADR 0008: seat tetap hanya untuk booking yang sudah mencapai DP.
func TestSudahDP(t *testing.T) {
	for status, mau := range map[string]bool{"draft": false, "baru": false, "dp": true, "booking_seat": true, "lunas": true, "batal": false} {
		if got := SudahDP(status); got != mau {
			t.Errorf("SudahDP(%q) = %v, mau %v", status, got, mau)
		}
	}
}

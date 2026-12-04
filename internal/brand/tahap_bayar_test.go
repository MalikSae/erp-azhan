package brand

import (
	"net/http/httptest"
	"strings"
	"testing"
)


// ADR 0008: Booking Seat brand di atas DP, batas Booking Seat lebih awal dari batas pelunasan; kosong = 5 jt, 60 hari.
func TestValidasiTahapBayar(t *testing.T) {
	for _, tc := range []struct {
		label                string
		dp, seat             float64
		pelunasan, batasSeat int
		mau                  string
		mauSeat              float64
		mauBatas             int
	}{
		{"kosong pakai bawaan", 1_500_000, 0, 30, 0, "", 5_000_000, 60},
		{"Booking Seat sama dengan DP", 5_000_000, 5_000_000, 30, 60, "Booking Seat harus lebih besar dari DP.", 0, 0},
		{"batas di luar rentang", 1_500_000, 5_000_000, 30, 400, "Batas Booking Seat harus antara 1 dan 365.", 0, 0},
		{"batas Booking Seat setelah pelunasan", 1_500_000, 5_000_000, 30, 30, "Batas Booking Seat harus lebih awal dari batas pelunasan.", 0, 0},
	} {
		w := httptest.NewRecorder()
		seat, batas := tc.seat, tc.batasSeat
		ok := validasiTahapBayar(w, tc.dp, &seat, tc.pelunasan, &batas)
		if tc.mau == "" {
			if !ok || seat != tc.mauSeat || batas != tc.mauBatas {
				t.Fatalf("%s: ok=%v seat=%v batas=%d body=%s", tc.label, ok, seat, batas, w.Body.String())
			}
			continue
		}
		if ok || w.Code != 400 || !strings.Contains(w.Body.String(), tc.mau) {
			t.Fatalf("%s: ok=%v code=%d body=%s", tc.label, ok, w.Code, w.Body.String())
		}
	}
}


package brand

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"erp-azhan/api/internal/testdb"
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

// Nilai brand baru tidak boleh membuat kategori brand ini melanggar urutan tahap bayar (ADR 0008).
func TestTahapBayarKategoriBentrok(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-01-01"})
	testdb.Exec(t, tx, `INSERT INTO package_categories (name, slug, minimal_booking_seat, batas_pelunasan_hari) VALUES ('Uji Tahap', 'uji-tahap-bayar', 4000000, 40)`)
	testdb.Exec(t, tx, `INSERT INTO category_brands (category_id, brand_id) SELECT id, ? FROM package_categories WHERE slug='uji-tahap-bayar'`, brand)
	for _, tc := range []struct {
		label string
		req   UpdateBrandRequest
		mau   string
	}{
		{"aman", UpdateBrandRequest{MinimalDP: 1_500_000, MinimalBookingSeat: 5_000_000, BatasBookingSeatHari: 60, BatasPelunasanHari: 30}, ""},
		{"DP brand menyamai Booking Seat kategori", UpdateBrandRequest{MinimalDP: 4_000_000, MinimalBookingSeat: 5_000_000, BatasBookingSeatHari: 60, BatasPelunasanHari: 30}, "Booking Seat kategori harus lebih besar dari DP."},
		{"batas Booking Seat brand di bawah pelunasan kategori", UpdateBrandRequest{MinimalDP: 1_500_000, MinimalBookingSeat: 5_000_000, BatasBookingSeatHari: 35, BatasPelunasanHari: 30}, "Batas Booking Seat kategori harus lebih awal dari batas pelunasan."},
	} {
		got, err := tahapBayarKategoriBentrok(ctx, tx, uint64(brand), tc.req)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.mau {
			t.Fatalf("%s: dapat %q, mau %q", tc.label, got, tc.mau)
		}
	}
}

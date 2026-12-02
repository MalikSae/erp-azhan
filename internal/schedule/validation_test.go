package schedule

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"erp-azhan/api/internal/testdb"
	"github.com/go-chi/chi/v5"
)

// Sisa seat setelah ubah kuota = kuota baru − seat dipegang booking (tanpa seat di luar booking).
func TestCapacityChangePreservesAllocatedSeats(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		dipegang, next, want int
		invalid              bool
	}{
		{"content edit after booking", 1, 45, 44, false},
		{"increase capacity", 10, 50, 40, false},
		{"reduce to allocation", 10, 10, 0, false},
		{"below allocation", 10, 9, 0, true},
		{"zero capacity", 0, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := remainingAfterCapacityChange(tc.dipegang, tc.next)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("got %d, %v; want %d invalid=%v", got, err, tc.want, tc.invalid)
			}
		})
	}
}

// Harga kamar paket tidak boleh di bawah DP yang berlaku (DP kategori atau brand, migrasi 170).
func TestHargaDiBawahDP(t *testing.T) {
	for _, tc := range []struct {
		dp      float64
		invalid bool
	}{{0, false}, {5_000_000, false}, {20_000_000, false}, {20_000_001, true}} {
		if pesan := pesanHargaDiBawahDP(tc.dp, 20_000_000, 22_000_000, 25_000_000); (pesan != "") != tc.invalid {
			t.Fatalf("DP %v: %q", tc.dp, pesan)
		}
	}
	if pesan := pesanHargaDiBawahDP(20_000_001, 20_000_000); pesan != "Harga kamar tidak boleh di bawah DP minimal Rp 20.000.001." {
		t.Fatalf("pesan = %q", pesan)
	}
}

func TestPublicDetailRequiresBrand(t *testing.T) {
	router := chi.NewRouter()
	router.Get("/api/schedules/{id}", NewHandler(nil).GetSchedulePublic)
	for _, suffix := range []string{"", "?brand=0", "?brand=-1", "?brand=abc"} {
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/schedules/43"+suffix, nil))
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("%s: %d", suffix, rr.Code)
		}
	}
}

func TestPublicScheduleEffectiveDPProjection(t *testing.T) {
	_, tx := testdb.Tx(t)
	var id, brandID int64
	if err := tx.QueryRow(`SELECT id, brand_id FROM schedules ORDER BY id LIMIT 1`).Scan(&id, &brandID); err != nil {
		t.Fatal(err)
	}
	testdb.Exec(t, tx, `UPDATE brands SET minimal_dp=7000000, ujroh_closing=500000 WHERE id=?`, brandID)
	for _, tc := range []struct {
		override any
		want     float64
	}{{nil, 7000000}, {0, 0}, {5000000, 5000000}, {"tanpa kategori", 7000000}} {
		if tc.override == "tanpa kategori" {
			testdb.Exec(t, tx, `UPDATE schedules SET category_id=NULL WHERE id=?`, id)
		} else {
			testdb.UbahKetentuan(t, tx, id, "minimal_dp=?, nominal_komisi_langsung=NULL", tc.override)
		}
		rows, err := tx.Query(selectFull+` WHERE s.id=?`, id)
		if err != nil {
			t.Fatal(err)
		}
		if !rows.Next() {
			rows.Close()
			t.Fatal("schedule missing")
		}
		schedule, err := scanRow(rows)
		rows.Close()
		if err != nil {
			t.Fatal(err)
		}
		if got := schedule.ToPublic().EffectiveMinimalDP; got != tc.want {
			t.Fatalf("override %v: got %v want %v", tc.override, got, tc.want)
		}
		// Komisi kategori kosong ikut bawaan brand.
		if k := schedule.EffectiveKomisiLangsung; k == nil || *k != 500000 {
			t.Fatalf("override %v: komisi efektif %v, mau 500000", tc.override, k)
		}
	}
}

// Uses the project's opt-in rollback fixture; no schedule edits are committed.
func TestPrepareUpdateKeepsLatestSeatsAndBookingBrand(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	booking := testdb.NewBooking(t, tx, testdb.BookingOpts{Status: "baru", TotalHarga: 20_000_000, Blocked: true})
	var brand int64
	if err := tx.QueryRow(`SELECT brand_id FROM schedules WHERE id=?`, booking.ScheduleID).Scan(&brand); err != nil {
		t.Fatal(err)
	}
	testdb.Exec(t, tx, `UPDATE schedules SET seat_total=45, seat_sisa=44 WHERE id=?`, booking.ScheduleID)
	oldTotal := 45
	// Tanggal berangkat disamakan dengan yang tersimpan: test ini bukan tentang ubah tanggal.
	var berangkat string
	if err := tx.QueryRow(`SELECT DATE_FORMAT(berangkat_tanggal, '%Y-%m-%d') FROM schedules WHERE id=?`, booking.ScheduleID).Scan(&berangkat); err != nil {
		t.Fatal(err)
	}
	inp := ScheduleInput{SeatTotal: 45, SeatSisa: 45, ExpectedSeatTotal: &oldTotal, BerangkatTanggal: berangkat}
	if err := prepareScheduleUpdate(ctx, tx, booking.ScheduleID, &inp, &brand, brand); err != nil {
		t.Fatal(err)
	}
	if inp.SeatSisa != 44 {
		t.Fatalf("stale form restored seats: %d", inp.SeatSisa)
	}
	if err := prepareScheduleUpdate(ctx, tx, booking.ScheduleID, &inp, nil, brand+1); !errors.Is(err, ErrConflict) {
		t.Fatalf("brand with bookings: %v", err)
	}
	otherBrand := brand + 1
	if err := prepareScheduleUpdate(ctx, tx, booking.ScheduleID, &inp, &otherBrand, brand); !errors.Is(err, ErrNotFound) {
		t.Fatalf("tenant guard: %v", err)
	}
	oldTotal = 40
	if err := prepareScheduleUpdate(ctx, tx, booking.ScheduleID, &inp, nil, brand); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale capacity: %v", err)
	}
}

func TestValidateJam(t *testing.T) {
	for _, tc := range []struct {
		jam     string
		invalid bool
	}{{"", false}, {"07:30", false}, {"07:30:00", false}, {"23:59", false}, {"24:00", true}, {"25:99", true}, {"7.30", true}, {"abc", true}} {
		if err := validateJam("berangkat_jam", tc.jam); (err != nil) != tc.invalid {
			t.Errorf("jam %q: err=%v invalid=%v", tc.jam, err, tc.invalid)
		}
	}
}

func TestValidateMaxLen(t *testing.T) {
	if err := validateMaxLen("kode", strings.Repeat("A", maxKodePenerbangan), maxKodePenerbangan); err != nil {
		t.Errorf("tepat di batas harus lolos: %v", err)
	}
	if err := validateMaxLen("kode", strings.Repeat("A", maxKodePenerbangan+1), maxKodePenerbangan); err == nil {
		t.Error("melebihi batas harus ditolak")
	}
}

func TestNormalizeKota(t *testing.T) {
	for in, want := range map[string]string{"Makkah": "makkah", " MEKKAH ": "makkah", "mekkah": "makkah", "Madinah": "madinah"} {
		if got := normalizeKota(in); got != want {
			t.Errorf("normalizeKota(%q)=%q want %q", in, got, want)
		}
	}
}

func TestSeatSisaForCreate(t *testing.T) {
	five, ten := 5, 10
	for _, tc := range []struct {
		name      string
		total     int
		requested *int
		want      int
		invalid   bool
	}{
		{"tidak dikirim: penuh", 10, nil, 10, false},
		{"sama dengan total: boleh", 10, &ten, 10, false},
		{"lebih kecil dari total: ditolak", 10, &five, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := seatSisaForCreate(tc.total, tc.requested)
			if (err != nil) != tc.invalid || got != tc.want {
				t.Fatalf("got %d, %v; want %d invalid=%v", got, err, tc.want, tc.invalid)
			}
		})
	}
}

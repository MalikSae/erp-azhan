package category

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"erp-azhan/api/internal/shared"
	"erp-azhan/api/internal/testdb"
)


func nominal(v float64) *float64 { return &v }
func hari(v int) *int            { return &v }

// DP dan komisi kategori (migrasi 170): kosong boleh, 0 boleh, negatif dan pecahan ditolak.
func TestPesanKetentuanTidakSah(t *testing.T) {
	for _, tc := range []struct {
		k   KetentuanPaket
		mau string
	}{
		{KetentuanPaket{}, ""},
		{KetentuanPaket{MinimalDP: nominal(5_000_000), NominalKomisiLangsung: nominal(0), NominalBonusPembinaan: nominal(100_000)}, ""},
		{KetentuanPaket{MinimalDP: nominal(-1)}, "DP minimal tidak boleh kurang dari 0."},
		{KetentuanPaket{NominalKomisiLangsung: nominal(-500)}, "Komisi agen tidak boleh kurang dari 0."},
		{KetentuanPaket{NominalBonusPembinaan: nominal(100.5)}, "Bonus pembinaan harus bilangan bulat rupiah."},
		{KetentuanPaket{MinimalBookingSeat: nominal(-1)}, "Booking Seat tidak boleh kurang dari 0."},
		{KetentuanPaket{NominalKomisiPelunasan: nominal(0.5)}, "Komisi pelunasan harus bilangan bulat rupiah."},
		{KetentuanPaket{BatasBookingSeatHari: hari(0)}, "Batas Booking Seat harus antara 1 dan 365."},
		{KetentuanPaket{BatasPelunasanHari: hari(366)}, "Batas pelunasan harus antara 1 dan 365."},
		{KetentuanPaket{BatasBookingSeatHari: hari(60), BatasPelunasanHari: hari(30)}, ""},
	} {
		if got := pesanKetentuanTidakSah(tc.k); got != tc.mau {
			t.Fatalf("%+v: dapat %q, mau %q", tc.k, got, tc.mau)
		}
	}
}

// Komisi agen tidak untuk publik: field DP dan komisi tidak muncul bila tidak diisi repository (daftar publik).
func TestKetentuanTidakTerkirimDiDaftarPublik(t *testing.T) {
	publik, _ := json.Marshal(CategoryListItem{Name: "Reguler"})
	if strings.Contains(string(publik), "komisi") || strings.Contains(string(publik), "minimal_dp") {
		t.Fatalf("daftar publik membawa ketentuan: %s", publik)
	}
	admin, _ := json.Marshal(CategoryListItem{Name: "Reguler", KetentuanPaket: KetentuanPaket{NominalKomisiLangsung: nominal(0)}})
	if !strings.Contains(string(admin), `"nominal_komisi_langsung":0`) {
		t.Fatalf("komisi 0 harus tetap terkirim di admin: %s", admin)
	}
}

// DP kategori tidak boleh melebihi harga kamar termurah paketnya; perubahan DP dan komisi dicatat sekali per simpan.
func TestDPKategoriDanLogKetentuan(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	sched, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-01-01"})
	testdb.Exec(t, tx, `UPDATE schedules SET harga_quad=20000000, harga_triple=22000000, harga_double=25000000 WHERE id=?`, sched)
	var kat int64
	if err := tx.QueryRow(`SELECT category_id FROM schedules WHERE id=?`, sched).Scan(&kat); err != nil {
		t.Fatal(err)
	}

	cek := func(label string, dp *float64, dpBrand float64, mau int) {
		t.Helper()
		testdb.Exec(t, tx, `UPDATE brands SET minimal_dp=? WHERE id=?`, dpBrand, brand)
		n, err := paketDiBawahDPTx(ctx, tx, kat, dp)
		if err != nil {
			t.Fatal(err)
		}
		if n != mau {
			t.Fatalf("%s: %d paket di bawah DP, mau %d", label, n, mau)
		}
	}
	cek("DP kategori pas kamar termurah", nominal(20_000_000), 0, 0)
	cek("DP kategori melebihi kamar termurah", nominal(20_000_001), 0, 1)
	// DP kategori dikosongkan: paket beralih ke DP brand, jadi DP brand yang dicek.
	cek("kosong, DP brand aman", nil, 5_000_000, 0)
	cek("kosong, DP brand melebihi kamar termurah", nil, 20_000_001, 1)
	cek("DP kategori menang atas DP brand", nominal(5_000_000), 20_000_001, 0)

	hitungLog := func() int {
		t.Helper()
		var n int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM package_category_ketentuan_log WHERE category_id=?`, kat).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	lama := KetentuanPaket{MinimalDP: nominal(0)}
	if err := catatKetentuanTx(ctx, tx, kat, lama, KetentuanPaket{MinimalDP: nominal(0)}, 0); err != nil {
		t.Fatal(err)
	}
	if n := hitungLog(); n != 0 {
		t.Fatalf("simpan tanpa perubahan tercatat %d kali", n)
	}
	baru := KetentuanPaket{MinimalDP: nominal(0), NominalKomisiLangsung: nominal(500_000)}
	if err := catatKetentuanTx(ctx, tx, kat, lama, baru, 0); err != nil {
		t.Fatal(err)
	}
	var langsungLama, langsungBaru *float64
	if err := tx.QueryRow(`SELECT komisi_langsung_lama, komisi_langsung_baru FROM package_category_ketentuan_log WHERE category_id=?`, kat).
		Scan(&langsungLama, &langsungBaru); err != nil {
		t.Fatal(err)
	}
	if langsungLama != nil || langsungBaru == nil || *langsungBaru != 500_000 {
		t.Fatalf("log komisi: lama %v baru %v", langsungLama, langsungBaru)
	}
}

// ADR 0008: nilai efektif per brand (kategori, atau brand bila kosong) harus Booking Seat > DP dan batas Booking
// Seat > batas pelunasan.
func TestTahapBayarBentrok(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-01-01"})
	testdb.Exec(t, tx, `UPDATE brands SET minimal_dp=1500000, minimal_booking_seat=5000000,
		batas_booking_seat_hari=60, batas_pelunasan_hari=30 WHERE id=?`, brand)
	brands := []int64{brand}
	for _, tc := range []struct {
		label string
		k     KetentuanPaket
		mau   string
	}{
		{"kosong ikut brand", KetentuanPaket{}, ""},
		{"Booking Seat kategori di bawah DP brand", KetentuanPaket{MinimalBookingSeat: nominal(1_000_000)}, "Booking Seat harus lebih besar dari DP."},
		{"DP kategori menyamai Booking Seat brand", KetentuanPaket{MinimalDP: nominal(5_000_000)}, "Booking Seat harus lebih besar dari DP."},
		{"DP dan Booking Seat kategori sah", KetentuanPaket{MinimalDP: nominal(6_000_000), MinimalBookingSeat: nominal(8_000_000)}, ""},
		{"batas pelunasan kategori melewati batas Booking Seat brand", KetentuanPaket{BatasPelunasanHari: hari(60)}, "Batas Booking Seat harus lebih awal dari batas pelunasan."},
		{"batas kategori sah", KetentuanPaket{BatasBookingSeatHari: hari(90), BatasPelunasanHari: hari(45)}, ""},
	} {
		got, err := tahapBayarBentrokTx(ctx, tx, tc.k, brands)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.mau {
			t.Fatalf("%s: dapat %q, mau %q", tc.label, got, tc.mau)
		}
	}
	if got, _ := tahapBayarBentrokTx(ctx, tx, KetentuanPaket{MinimalDP: nominal(5_000_000), MinimalBookingSeat: nominal(5_000_000)}, nil); got != "Booking Seat harus lebih besar dari DP." {
		t.Fatalf("tanpa brand: dapat %q", got)
	}
}

// Nilai brand baru tidak boleh membuat kategori brand itu melanggar urutan tahap bayar (ADR 0008). Dipanggil modul
// brand.
func TestTahapBayarBentrokBrand(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	_, brandID := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-01-01"})
	testdb.Exec(t, tx, `INSERT INTO package_categories (name, slug, minimal_booking_seat, batas_pelunasan_hari) VALUES ('Uji Tahap', 'uji-tahap-bayar', 4000000, 40)`)
	testdb.Exec(t, tx, `INSERT INTO category_brands (category_id, brand_id) SELECT id, ? FROM package_categories WHERE slug='uji-tahap-bayar'`, brandID)
	for _, tc := range []struct {

		label string
		nilai shared.NilaiTahapBayar
		mau   string
	}{
		{"aman", shared.NilaiTahapBayar{DP: 1_500_000, BookingSeat: 5_000_000, BatasBookingSeatHari: 60, BatasPelunasanHari: 30}, ""},
		{"DP brand menyamai Booking Seat kategori", shared.NilaiTahapBayar{DP: 4_000_000, BookingSeat: 5_000_000, BatasBookingSeatHari: 60, BatasPelunasanHari: 30}, "Booking Seat kategori harus lebih besar dari DP."},
		{"batas Booking Seat brand di bawah pelunasan kategori", shared.NilaiTahapBayar{DP: 1_500_000, BookingSeat: 5_000_000, BatasBookingSeatHari: 35, BatasPelunasanHari: 30}, "Batas Booking Seat kategori harus lebih awal dari batas pelunasan."},
	} {
		got, err := tahapBayarBentrokBrand(ctx, tx, uint64(brandID), tc.nilai)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.mau {
			t.Fatalf("%s: dapat %q, mau %q", tc.label, got, tc.mau)
		}
	}
}

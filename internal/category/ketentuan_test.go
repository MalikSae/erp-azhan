package category

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"erp-azhan/api/internal/testdb"
)

func nominal(v float64) *float64 { return &v }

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

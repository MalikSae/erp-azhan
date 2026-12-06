package landingpage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"erp-azhan/api/internal/metacapi"
	"erp-azhan/api/internal/testdb"
)

const gambarUji = "/uploads/landing-page/11111111-2222-3333-4444-555555555555.png"

func pesanGalat(err error) string {
	var v *ErrValidasi
	var k *ErrKonflik
	switch {
	case errors.As(err, &v):
		return v.Pesan
	case errors.As(err, &k):
		return k.Pesan
	case err == nil:
		return ""
	}
	return err.Error()
}

func inputSah() Input {
	return Input{
		Nama: "Promo Akhir Tahun", Kategori: KategoriPromo, Section: []Section{{GambarURL: gambarUji}},
		Tombol: Tombol{Teks: "Daftar sekarang", URL: "/paket", Warna: "#ff6a00"},
	}
}

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Promo Akhir Tahun":  "promo-akhir-tahun",
		"  Jadi Agen (2027)": "jadi-agen-2027",
		"!!!":                "",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, mau %q", in, got, want)
		}
	}
	for slug, want := range map[string]bool{"promo-1": true, "Promo": false, "a--b": false, "-a": false, "": false, "a/b": false} {
		if got := SlugSah(slug); got != want {
			t.Errorf("SlugSah(%q) = %v, mau %v", slug, got, want)
		}
	}
}

func TestValidasiBerurutan(t *testing.T) {
	agen := int64(7)
	kasus := []struct {
		ubah func(*Input)
		mau  string
	}{
		{func(i *Input) {}, ""},
		{func(i *Input) { i.Nama = " " }, "Judul wajib diisi."},
		{func(i *Input) { i.Nama, i.Kategori = "", "x" }, "Judul wajib diisi."}, // gate pertama saja
		{func(i *Input) { i.Kategori = "lainnya" }, "Pilih kategori."},
		{func(i *Input) { i.Status = "arsip" }, "Status tidak valid."},
		{func(i *Input) { i.Section = nil }, "Tambah minimal satu section."},
		{func(i *Input) { i.Section = make([]Section, MaksSection+1) }, "Maksimal 20 section."},
		{func(i *Input) { i.Section[0].GambarURL = "/uploads/layanan/x.png" }, "Unggah ulang gambar."},
		{func(i *Input) { i.Section[0].GambarURL = "https://lain.contoh/x.png" }, "Unggah ulang gambar."},
		{func(i *Input) { i.Tombol.Warna = "merah" }, "Warna tombol tidak valid."},
		{func(i *Input) { i.Tombol.WarnaTeks = "#12" }, "Warna teks tombol tidak valid."},
		{func(i *Input) { i.Tombol.WarnaLatar = "#GGGGGG" }, "Warna latar tidak valid."},
		{func(i *Input) { i.Tombol.Teks = strings.Repeat("a", 41) }, "Teks tombol maksimal 40 karakter."},
		{func(i *Input) { i.Tombol.URL = "" }, "URL tombol wajib diisi."},
		{func(i *Input) { i.Tombol.URL = "http://tidak-aman.contoh" }, "URL tombol harus diawali / atau https://."},
		{func(i *Input) { i.Tombol.URL = "javascript:alert(1)" }, "URL tombol harus diawali / atau https://."},
		{func(i *Input) { i.Tombol.URL = "//lain.contoh/x" }, "URL tombol harus diawali / atau https://."},
		{func(i *Input) { i.Tombol.URL = "https://wa.me/6281234567890" }, ""},
		{func(i *Input) { i.Kategori, i.JadiDefault, i.AgenAkunID = KategoriRekrutmen, true, &agen },
			"Landing page default tidak bisa dikaitkan ke agen."},
	}
	for n, k := range kasus {
		in := inputSah()
		k.ubah(&in)
		if got := pesanGalat(in.validasi()); got != k.mau {
			t.Errorf("kasus %d: galat %q, mau %q", n, got, k.mau)
		}
	}
	// Rekrutmen Agen: tujuan tombol selalu form daftar agen, isian admin diabaikan.
	rek := inputSah()
	rek.Kategori, rek.Tombol.URL = KategoriRekrutmen, "https://wa.me/6281234567890"
	if err := rek.validasi(); err != nil || rek.Tombol.URL != URLDaftarAgen {
		t.Errorf("rekrutmen: url %q, galat %v", rek.Tombol.URL, err)
	}
	rek.Tombol.URL = ""
	if err := rek.validasi(); err != nil || rek.Tombol.URL != URLDaftarAgen {
		t.Errorf("rekrutmen tanpa url: url %q, galat %v", rek.Tombol.URL, err)
	}

	// Rapikan: slug dari nama, status draf, warna bawaan dan huruf besar, tombol kosong membuang URL.
	in := inputSah()
	in.Tombol = Tombol{URL: "/paket"}
	if err := in.validasi(); err != nil {
		t.Fatal(err)
	}
	if in.Slug != "promo-akhir-tahun" || in.Status != StatusDraf || in.Tombol.URL != "" || in.Tombol.Warna != warnaTombolBawaan {
		t.Errorf("rapikan: %+v", in)
	}
	// Bukan Rekrutmen Agen: default dan agen dikosongkan.
	in = inputSah()
	in.JadiDefault, in.AgenAkunID = true, &agen
	if err := in.validasi(); err != nil || in.JadiDefault || in.AgenAkunID != nil {
		t.Errorf("kategori promo: default=%v agen=%v err=%v", in.JadiDefault, in.AgenAkunID, err)
	}
}

// dirGambar menyiapkan folder unggahan berisi satu gambar section 600 x 900.
func dirGambar(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, KategoriUnggah), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, KategoriUnggah, filepath.Base(gambarUji)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 600, 900))); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBacaGambar(t *testing.T) {
	dir := dirGambar(t)
	lebar, tinggi, err := BacaGambar(dir, gambarUji)
	if err != nil || lebar != 600 || tinggi != 900 {
		t.Fatalf("BacaGambar = %d x %d, %v", lebar, tinggi, err)
	}
	if _, _, err := BacaGambar(dir, "/uploads/landing-page/99999999-2222-3333-4444-555555555555.png"); pesanGalat(err) != "Gambar tidak ditemukan. Unggah ulang." {
		t.Errorf("berkas hilang: %v", err)
	}
	if _, _, err := BacaGambar(dir, "/uploads/landing-page/../x.png"); pesanGalat(err) != "Unggah ulang gambar." {
		t.Errorf("path keluar folder: %v", err)
	}
}

func rekrutmen(nama string) Input {
	return Input{Nama: nama, Kategori: KategoriRekrutmen, Status: StatusTayang, Section: []Section{{GambarURL: gambarUji}},
		Tombol: Tombol{Teks: "Daftar jadi agen", URL: "/jadi-agen/daftar"}}
}

func brandUji(t *testing.T, tx *sql.Tx) int64 {
	t.Helper()
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-05-01"})
	// Data dev bisa sudah punya default; tes ini mulai dari brand tanpa default (ikut di-rollback).
	testdb.Exec(t, tx, `UPDATE landing_pages SET jadi_default = NULL WHERE brand_id = ?`, brand)
	return brand
}

func TestSatuDefaultPerBrand(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	dir := dirGambar(t)
	brand := brandUji(t, tx)

	a := rekrutmen("Rekrutmen Pusat")
	a.BrandID, a.JadiDefault = brand, true
	idA, err := buat(ctx, tx, dir, 0, a)
	if err != nil {
		t.Fatalf("default pertama: %v", err)
	}

	// Default kedua ditolak; tidak ada baris yang tersimpan dan default lama tidak berpindah.
	b := rekrutmen("Rekrutmen Kedua")
	b.BrandID, b.JadiDefault = brand, true
	_, err = buat(ctx, tx, dir, 0, b)
	var kon *ErrKonflik
	if !errors.As(err, &kon) || kon.Pesan != "Default sudah dipakai Rekrutmen Pusat. Lepas centangnya dulu." {
		t.Fatalf("default kedua: %v", err)
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM landing_pages WHERE brand_id = ? AND slug = 'rekrutmen-kedua'`, brand).Scan(&n); err != nil || n != 0 {
		t.Fatalf("baris parsial default kedua: %d, %v", n, err)
	}

	// Lewat ubah juga ditolak.
	b.JadiDefault = false
	idB, err := buat(ctx, tx, dir, 0, b)
	if err != nil {
		t.Fatal(err)
	}
	b.JadiDefault = true
	if err := ubah(ctx, tx, dir, idB, nil, 0, b); !errors.As(err, &kon) {
		t.Fatalf("ubah jadi default kedua: %v", err)
	}
	// Indeks unik menolak walau pengecekan aplikasi dilewati.
	if _, err := tx.Exec(`UPDATE landing_pages SET jadi_default = 1 WHERE id = ?`, idB); err == nil {
		t.Fatal("indeks unik default tidak menolak")
	}
	// Menyimpan ulang default yang sama tetap boleh.
	if err := ubah(ctx, tx, dir, idA, nil, 0, a); err != nil {
		t.Fatalf("simpan ulang default: %v", err)
	}
	// Setelah default lama dilepas, yang kedua boleh.
	a.JadiDefault = false
	if err := ubah(ctx, tx, dir, idA, nil, 0, a); err != nil {
		t.Fatal(err)
	}
	if err := ubah(ctx, tx, dir, idB, nil, 0, b); err != nil {
		t.Fatalf("default setelah dilepas: %v", err)
	}
	p, err := AmbilDefault(ctx, tx, brand)
	if err != nil || p.ID != idB || !p.JadiDefault {
		t.Fatalf("AmbilDefault = %+v, %v", p, err)
	}
	// Default berstatus Draf tidak menggantikan /jadi-agen.
	b.Status = StatusDraf
	if err := ubah(ctx, tx, dir, idB, nil, 0, b); err != nil {
		t.Fatal(err)
	}
	if _, err := AmbilDefault(ctx, tx, brand); !errors.Is(err, ErrTidakAda) {
		t.Fatalf("default draf: %v", err)
	}
}

func TestAgenSectionDanPublik(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", strings.Repeat("k", 48))
	ctx := context.Background()
	dir := dirGambar(t)
	brand := brandUji(t, tx)
	agenAktif := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Agen Landing", StatusAgen: "aktif"})
	bukanAgen := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Bukan Agen"})
	var kode string
	if err := tx.QueryRow(`SELECT kode_referral FROM customer_accounts WHERE id = ?`, agenAktif).Scan(&kode); err != nil {
		t.Fatal(err)
	}

	in := rekrutmen("Rekrutmen Agen Landing")
	in.BrandID, in.AgenAkunID = brand, &bukanAgen
	if _, err := buat(ctx, tx, dir, 0, in); pesanGalat(err) != "Pilih agen aktif." {
		t.Fatalf("agen tidak aktif: %v", err)
	}
	token := "EAABtokenLandingRahasia1234567890"
	in.AgenAkunID = &agenAktif
	in.Section = []Section{{GambarURL: gambarUji}, {GambarURL: gambarUji}}
	in.Meta = metacapi.SimpanLanding{Pixel: []metacapi.SimpanPixel{{PixelID: "123456789012", Token: &token}, {PixelID: "555566667777"}}}
	id, err := buat(ctx, tx, dir, 0, in)
	if err != nil {
		t.Fatal(err)
	}

	l, err := Ambil(ctx, tx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Section) != 2 || l.Section[0].Lebar != 600 || l.Section[0].Tinggi != 900 || l.Agen == nil || l.Agen.ID != agenAktif ||
		len(l.Meta.Pixel) != 2 || !l.Meta.Pixel[0].TokenTersimpan || l.Meta.Pixel[0].TokenAkhir != "7890" || l.Meta.Pixel[0].PixelID != "123456789012" ||
		l.Meta.Pixel[1].PixelID != "555566667777" || l.Meta.Pixel[1].TokenTersimpan {
		t.Fatalf("detail admin: %+v", l)
	}
	// Admin brand lain tidak melihatnya.
	lain := brand + 999999
	if _, err := Ambil(ctx, tx, id, &lain); !errors.Is(err, ErrTidakAda) {
		t.Fatalf("scope brand lain: %v", err)
	}

	// Publik: kode agen dan Pixel ID ada; token tidak pernah keluar, dalam bentuk apa pun.
	p, err := AmbilPublik(ctx, tx, brand, "rekrutmen-agen-landing")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(p)
	if p.KodeAgen != kode || strings.Join(p.PixelIDs, ",") != "123456789012,555566667777" || p.Tombol == nil || len(p.Section) != 2 {
		t.Fatalf("publik: %s", raw)
	}
	for _, rahasia := range []string{token, "token"} {
		if strings.Contains(string(raw), rahasia) {
			t.Fatalf("publik memuat %q: %s", rahasia, raw)
		}
	}
	rawAdmin, _ := json.Marshal(l)
	if strings.Contains(string(rawAdmin), token) {
		t.Fatal("detail admin memuat token")
	}

	// Section diganti seluruhnya; token dibiarkan bila tidak diisi ulang.
	in.Section = []Section{{GambarURL: gambarUji}}
	in.Meta = metacapi.SimpanLanding{Pixel: []metacapi.SimpanPixel{{ID: l.Meta.Pixel[0].ID, PixelID: "123456789012"}}}
	if err := ubah(ctx, tx, dir, id, nil, 0, in); err != nil {
		t.Fatal(err)
	}
	l, _ = Ambil(ctx, tx, id, nil)
	if len(l.Section) != 1 || len(l.Meta.Pixel) != 1 || !l.Meta.Pixel[0].TokenTersimpan {
		t.Fatalf("setelah ubah: section=%d pixel=%+v", len(l.Section), l.Meta.Pixel)
	}

	// Agen dinonaktifkan: kode tidak lagi keluar di publik, landing page tetap bisa disimpan.
	testdb.Exec(t, tx, `UPDATE customer_accounts SET status_agen = 'nonaktif' WHERE id = ?`, agenAktif)
	if err := ubah(ctx, tx, dir, id, nil, 0, in); err != nil {
		t.Fatalf("simpan dengan agen lama nonaktif: %v", err)
	}
	if p, _ = AmbilPublik(ctx, tx, brand, "rekrutmen-agen-landing"); p == nil || p.KodeAgen != "" {
		t.Fatalf("kode agen nonaktif masih keluar: %+v", p)
	}

	// Draf tidak tampil di publik; slug kembar ditolak.
	in.Status = StatusDraf
	if err := ubah(ctx, tx, dir, id, nil, 0, in); err != nil {
		t.Fatal(err)
	}
	if _, err := AmbilPublik(ctx, tx, brand, "rekrutmen-agen-landing"); !errors.Is(err, ErrTidakAda) {
		t.Fatalf("draf di publik: %v", err)
	}
	kembar := rekrutmen("Rekrutmen Agen Landing")
	kembar.BrandID = brand
	if _, err := buat(ctx, tx, dir, 0, kembar); pesanGalat(err) != "Slug sudah dipakai landing page lain." {
		t.Fatalf("slug kembar: %v", err)
	}

	// Event CAPI: hanya landing page Tayang milik brand.
	if got, _ := idTayang(ctx, tx, brand, id); got != 0 {
		t.Fatalf("idTayang draf = %d", got)
	}
	in.Status = StatusTayang
	if err := ubah(ctx, tx, dir, id, nil, 0, in); err != nil {
		t.Fatal(err)
	}
	if got, _ := idTayang(ctx, tx, brand, id); got != id {
		t.Fatalf("idTayang = %d, mau %d", got, id)
	}
	metacapi.AntrekanLanding(ctx, tx, brand, id, metacapi.EventPageView, "pv-12345678", &metacapi.Atribusi{Persetujuan: true, Sumber: "web",
		FBP: "fb.1.1700000000.42", URL: "https://hana.contoh.id/landing/rekrutmen-agen-landing"}, "203.0.113.9", "Mozilla/5.0 Uji", time.Now())
	if err := tx.QueryRow(`SELECT COUNT(*) FROM meta_capi_event WHERE landing_page_id = ? AND event_name = 'PageView'`, id).Scan(new(int)); err != nil {
		t.Fatal(err)
	}

	// Hapus: section dan pengaturan Meta ikut terhapus.
	if err := Hapus(ctx, tx, id, nil); err != nil {
		t.Fatal(err)
	}
	var sisa int
	if err := tx.QueryRow(`SELECT (SELECT COUNT(*) FROM landing_page_section WHERE landing_page_id = ?) +
		(SELECT COUNT(*) FROM meta_capi_landing_page WHERE landing_page_id = ?) + (SELECT COUNT(*) FROM meta_capi_event WHERE landing_page_id = ?)`,
		id, id, id).Scan(&sisa); err != nil || sisa != 0 {
		t.Fatalf("sisa setelah hapus: %d, %v", sisa, err)
	}
	if err := Hapus(ctx, tx, id, nil); !errors.Is(err, ErrTidakAda) {
		t.Fatalf("hapus kedua: %v", err)
	}
}

package layanan

import (
	"context"
	"database/sql"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"erp-azhan/api/internal/komisi"
	"erp-azhan/api/internal/testdb"
)

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"City Tour Thaif":       "city-tour-thaif",
		"  Badal Umroh (Pria) ": "badal-umroh-pria",
		"Kereta Cepat — Makkah": "kereta-cepat-makkah",
		"!!!":                   "",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, mau %q", in, got, want)
		}
	}
}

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

func TestValidasiInputBerurutan(t *testing.T) {
	sah := func() Input {
		ins := "Nama yang dibadalkan"
		return Input{Nama: "Badal Umroh", GambarURL: "/uploads/layanan/x.jpg", Deskripsi: "Badal oleh mutawif.", Harga: 2500000,
			InstruksiCatatan: &ins, CatatanWajib: true}
	}
	kasus := []struct {
		ubah func(*Input)
		mau  string
	}{
		{func(i *Input) {}, ""},
		{func(i *Input) { i.Nama = "  " }, "Nama layanan wajib diisi."},
		{func(i *Input) { i.Nama, i.Harga = "", 0 }, "Nama layanan wajib diisi."}, // gate pertama saja
		{func(i *Input) { i.Deskripsi = "" }, "Deskripsi wajib diisi."},
		{func(i *Input) { i.Deskripsi = "<p></p>" }, "Deskripsi wajib diisi."}, // editor kosong
		{func(i *Input) { i.Harga = 0 }, "Harga harus lebih dari 0."},
		{func(i *Input) { i.Harga = 1000.5 }, "Harga harus bilangan bulat rupiah."},
		{func(i *Input) { s := int64(-1); i.Stok = &s }, "Stok tidak valid."},
		{func(i *Input) { k := 2500000.0; i.KomisiAgen = &k }, "Komisi agen harus di bawah harga."},
		{func(i *Input) { i.Status = "arsip" }, "Status tidak valid."},
	}
	for _, k := range kasus {
		in := sah()
		k.ubah(&in)
		if got := pesanGalat(in.validasi()); got != k.mau {
			t.Errorf("galat %q, mau %q", got, k.mau)
		}
	}
	in := sah()
	in.InstruksiCatatan = nil
	_ = in.validasi()
	if in.CatatanWajib || in.Slug != "badal-umroh" || in.Status != StatusDraf {
		t.Errorf("rapikan: wajib=%v slug=%q status=%q", in.CatatanWajib, in.Slug, in.Status)
	}
}

func tulisPNG(t *testing.T, dir string, w, h int) string {
	t.Helper()
	nama := "0b9f8f9e-1111-4222-8333-444455556666.png"
	if err := os.MkdirAll(filepath.Join(dir, KategoriGambar), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, KategoriGambar, nama))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return "/uploads/layanan/" + nama
}

func TestDeskripsiDisanitasi(t *testing.T) {
	in := Input{Nama: "Badal Umroh", GambarURL: "/uploads/layanan/x.jpg", Harga: 2500000, Status: StatusDraf,
		Deskripsi: `<p onclick="x()"><strong>Tebal</strong> <em>miring</em> <u>garis</u></p><script>alert(1)</script>`}
	if err := in.validasi(); err != nil {
		t.Fatalf("validasi: %v", err)
	}
	mau := "<p><strong>Tebal</strong> <em>miring</em> <u>garis</u></p>"
	if in.Deskripsi != mau {
		t.Fatalf("deskripsi = %q, mau %q", in.Deskripsi, mau)
	}
}

func TestCekGambar(t *testing.T) {
	dir := t.TempDir()
	if err := CekGambar(dir, tulisPNG(t, dir, 1200, 900)); err != nil {
		t.Errorf("1200x900: %v", err)
	}
	for _, uk := range [][2]int{{1200, 600}, {400, 300}} {
		if got := pesanGalat(CekGambar(dir, tulisPNG(t, dir, uk[0], uk[1]))); got != "Gambar harus rasio 4:3, lebar minimal 800 px." {
			t.Errorf("%v: %q", uk, got)
		}
	}
	if got := pesanGalat(CekGambar(dir, "https://contoh.id/a.jpg")); got != "Unggah gambar layanan." {
		t.Errorf("URL luar: %q", got)
	}
}

func TestValidasiSelesai(t *testing.T) {
	for _, k := range []struct {
		in  InputSelesai
		mau string
	}{
		{InputSelesai{}, ""},
		{InputSelesai{HasilJenis: HasilTautan, HasilURL: "https://drive.google.com/x"}, ""},
		{InputSelesai{HasilJenis: HasilTautan, HasilURL: "http://x.id"}, "Tautan harus diawali https://."},
		{InputSelesai{HasilJenis: "video", HasilURL: "https://x.id"}, "Jenis hasil tidak valid."},
	} {
		in := k.in
		if got := pesanGalat(in.validasi()); got != k.mau {
			t.Errorf("%+v: %q, mau %q", k.in, got, k.mau)
		}
	}
}

// ─── Integrasi ───────────────────────────────────────────────────────────────

type dunia struct {
	db                    *sql.DB
	brand, layanan        int64
	upline, agen, pembeli int64
	periode               string
	nomorAwal             sql.NullInt64
}

func siapkan(t *testing.T) *dunia {
	db := testdb.DB(t)
	ctx := context.Background()
	d := &dunia{db: db, periode: periode(time.Now())}
	if err := db.QueryRow(`SELECT id FROM brands WHERE kode_brand IS NOT NULL AND kode_brand <> '' ORDER BY id LIMIT 1`).Scan(&d.brand); err != nil {
		t.Fatalf("brand: %v", err)
	}
	_ = db.QueryRow(`SELECT nomor FROM pesanan_layanan_nomor WHERE brand_id=? AND periode=?`, d.brand, d.periode).Scan(&d.nomorAwal)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	d.upline = testdb.NewAkun(t, tx, d.brand, testdb.AkunOpts{Nama: "Upline layanan", StatusAgen: "aktif"})
	d.agen = testdb.NewAkun(t, tx, d.brand, testdb.AkunOpts{Nama: "Agen layanan", StatusAgen: "aktif", Upline: d.upline})
	d.pembeli = testdb.NewAkun(t, tx, d.brand, testdb.AkunOpts{Nama: "Pembeli layanan", Upline: d.agen})
	res, err := tx.Exec(`INSERT INTO layanan (brand_id, nama, slug, gambar_url, deskripsi, harga, stok, instruksi_catatan, catatan_wajib,
		komisi_agen, status, tampil_katalog) VALUES (?, ?, ?, '/uploads/layanan/uji.jpg', 'Uji.', 300000, 2, 'Nama yang dibadalkan', TRUE, 50000, 'tayang', TRUE)`,
		d.brand, "Badal Uji "+strconv.FormatInt(time.Now().UnixNano(), 36), "badal-uji-"+strconv.FormatInt(time.Now().UnixNano(), 36))
	if err != nil {
		t.Fatal(err)
	}
	d.layanan, _ = res.LastInsertId()
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		akun := []any{d.upline, d.agen, d.pembeli}
		_, _ = db.Exec(`DELETE FROM notifikasi WHERE akun_id IN (?,?,?)`, akun...)
		_, _ = db.Exec(`DELETE FROM pesanan_layanan WHERE layanan_id = ?`, d.layanan)
		_, _ = db.Exec(`DELETE FROM layanan WHERE id = ?`, d.layanan)
		_, _ = db.Exec(`UPDATE customer_accounts SET upline_akun_id = NULL WHERE id IN (?,?,?)`, akun...)
		_, _ = db.Exec(`DELETE FROM customer_accounts WHERE id IN (?,?,?)`, akun...)
		if d.nomorAwal.Valid {
			_, _ = db.Exec(`UPDATE pesanan_layanan_nomor SET nomor=? WHERE brand_id=? AND periode=?`, d.nomorAwal.Int64, d.brand, d.periode)
		} else {
			_, _ = db.Exec(`DELETE FROM pesanan_layanan_nomor WHERE brand_id=? AND periode=?`, d.brand, d.periode)
		}
	})
	return d
}

func (d *dunia) stok(t *testing.T) sql.NullInt64 {
	t.Helper()
	var s sql.NullInt64
	if err := d.db.QueryRow(`SELECT stok FROM layanan WHERE id=?`, d.layanan).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (d *dunia) pesanan(t *testing.T, id int64) Pesanan {
	t.Helper()
	p, err := AmbilPesanan(context.Background(), d.db, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func saldo(t *testing.T, db *sql.DB, akun int64) komisi.Saldo {
	t.Helper()
	s, err := komisi.HitungSaldo(context.Background(), db, akun)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestAlurPesananLayanan(t *testing.T) {
	d := siapkan(t)
	ctx := context.Background()
	now := time.Now()
	catatan := "Fulan bin Fulan"

	// Gate stok dan catatan wajib; gagal tanpa data parsial.
	_, err := BuatMandiri(ctx, d.db, d.pembeli, d.brand, InputPesanan{LayananID: d.layanan, Jumlah: 3, Catatan: &catatan}, now)
	t.Logf("jumlah 3 dari stok 2: %q", pesanGalat(err))
	if pesanGalat(err) != "Sisa stok 2." {
		t.Fatalf("mau Sisa stok 2., dapat %v", err)
	}
	_, err = BuatMandiri(ctx, d.db, d.pembeli, d.brand, InputPesanan{LayananID: d.layanan, Jumlah: 1}, now)
	t.Logf("tanpa catatan: %q", pesanGalat(err))
	if pesanGalat(err) != "Catatan wajib diisi." {
		t.Fatalf("mau Catatan wajib diisi., dapat %v", err)
	}
	if _, err := BuatMandiri(ctx, d.db, d.pembeli, d.brand+1000, InputPesanan{LayananID: d.layanan, Jumlah: 1, Catatan: &catatan}, now); !errors.Is(err, ErrTidakAda) {
		t.Fatalf("brand lain: mau ErrTidakAda, dapat %v", err)
	}
	var sisa int
	_ = d.db.QueryRow(`SELECT COUNT(*) FROM pesanan_layanan WHERE layanan_id=?`, d.layanan).Scan(&sisa)
	if s := d.stok(t); s.Int64 != 2 || sisa != 0 {
		t.Fatalf("data parsial: stok=%d pesanan=%d", s.Int64, sisa)
	}

	// Pesanan dibuat: stok berkurang, harga dan komisi dikunci, batas bayar 24 jam.
	id, err := BuatMandiri(ctx, d.db, d.pembeli, d.brand, InputPesanan{LayananID: d.layanan, Jumlah: 2, Catatan: &catatan}, now)
	if err != nil {
		t.Fatal(err)
	}
	p := d.pesanan(t, id)
	t.Logf("pesanan: kode=%s status=%s total=%.0f komisi/unit=%v batas=%v stok=%d", p.Kode, p.Status, p.Total, *p.KomisiPerUnit, p.BatasBayar, d.stok(t).Int64)
	if !regexp.MustCompile(`^[A-Z]{2,}-L\d{4}\d{4,}$`).MatchString(p.Kode) || p.Status != PesananMenunggu || p.Total != 600000 ||
		p.BatasBayar == nil || d.stok(t).Int64 != 0 {
		t.Fatalf("pesanan tidak sesuai: %+v", p)
	}
	_, _ = d.db.Exec(`UPDATE layanan SET harga = 999000, komisi_agen = 1000 WHERE id=?`, d.layanan)
	if p2 := d.pesanan(t, id); p2.Harga != 300000 || *p2.KomisiPerUnit != 50000 {
		t.Fatalf("salinan berubah: %+v", p2)
	}

	// Stok 0: hilang dari katalog, halaman langsung tetap ada dengan label Habis.
	kat, _ := Katalog(ctx, d.db, d.brand)
	for _, k := range kat {
		if k.ID == d.layanan {
			t.Fatal("layanan habis masih di katalog")
		}
	}
	pub, _, err := DetailPublik(ctx, d.db, d.brand, d.pesanan(t, id).LayananSlug)
	t.Logf("detail publik saat habis: habis=%v sisa=%v", pub.Habis, *pub.SisaStok)
	if err != nil || !pub.Habis {
		t.Fatalf("detail publik: %v %+v", err, pub)
	}

	// Verifikasi: tanpa bukti ditolak; tolak wajib alasan; tolak mengosongkan bukti.
	err = Verifikasi(ctx, d.db, id, nil, 0, true, "", now)
	t.Logf("verifikasi tanpa bukti: %q", pesanGalat(err))
	if pesanGalat(err) != "Belum ada bukti transfer." {
		t.Fatalf("dapat %v", err)
	}
	if err := KirimBukti(ctx, d.db, id, d.agen, "/api/admin/media/dokumen-jamaah/x.jpg", now); !errors.Is(err, ErrPesananTidakAda) {
		t.Fatalf("bukti dari akun lain: %v", err)
	}
	if err := KirimBukti(ctx, d.db, id, d.pembeli, "/api/admin/media/dokumen-jamaah/a.jpg", now); err != nil {
		t.Fatal(err)
	}
	if got := pesanGalat(BatalAkun(ctx, d.db, id, d.pembeli, now)); got != "Bukti sudah dikirim." {
		t.Fatalf("pembeli batal setelah kirim bukti: %q", got)
	}
	if got := pesanGalat(Verifikasi(ctx, d.db, id, nil, 0, false, " ", now)); got != "Alasan penolakan wajib diisi." {
		t.Fatalf("tolak tanpa alasan: %q", got)
	}
	if err := Verifikasi(ctx, d.db, id, nil, 0, false, "Nominal tidak sesuai", now); err != nil {
		t.Fatal(err)
	}
	p = d.pesanan(t, id)
	t.Logf("setelah tolak: status=%s bukti=%v alasan=%q", p.Status, p.BuktiURL, *p.BuktiDitolakAlasan)
	if p.BuktiURL != nil || p.Status != PesananMenunggu {
		t.Fatalf("tolak: %+v", p)
	}

	// Terima: diproses, komisi ke upline aktif akun pembeli, masuk saldo tertahan.
	sebelum := saldo(t, d.db, d.agen)
	_ = KirimBukti(ctx, d.db, id, d.pembeli, "/api/admin/media/dokumen-jamaah/b.jpg", now)
	if err := Verifikasi(ctx, d.db, id, nil, 0, true, "", now); err != nil {
		t.Fatal(err)
	}
	p = d.pesanan(t, id)
	tengah := saldo(t, d.db, d.agen)
	t.Logf("diproses: status=%s komisi_akun=%v (agen=%d) nominal=%v; saldo agen tertahan %.0f -> %.0f, tersedia %.0f -> %.0f",
		p.Status, *p.KomisiAkunID, d.agen, *p.KomisiNominal, sebelum.Tertahan, tengah.Tertahan, sebelum.Tersedia, tengah.Tersedia)
	if p.Status != PesananDiproses || p.KomisiAkunID == nil || *p.KomisiAkunID != d.agen || *p.KomisiNominal != 100000 ||
		tengah.Tertahan-sebelum.Tertahan != 100000 || tengah.Tersedia != sebelum.Tersedia {
		t.Fatalf("diproses tidak sesuai: %+v", p)
	}
	if err := BatalAkun(ctx, d.db, id, d.pembeli, now); pesanGalat(err) != "Pesanan tidak bisa dibatalkan." {
		t.Fatalf("pembeli batal saat diproses: %v", err)
	}

	// Selesai: komisi tersedia.
	if err := Selesaikan(ctx, d.db, id, nil, InputSelesai{HasilJenis: HasilTautan, HasilURL: "https://drive.google.com/uji"}, now); err != nil {
		t.Fatal(err)
	}
	akhir := saldo(t, d.db, d.agen)
	t.Logf("selesai: tertahan %.0f -> %.0f, tersedia %.0f -> %.0f", tengah.Tertahan, akhir.Tertahan, tengah.Tersedia, akhir.Tersedia)
	if akhir.Tersedia-sebelum.Tersedia != 100000 || akhir.Tertahan != sebelum.Tertahan {
		t.Fatalf("saldo setelah selesai salah")
	}
	// Komisi pesanan layanan ikut total peraihan sejak diproses sampai selesai.
	if tengah.TotalPeraihan-sebelum.TotalPeraihan != 100000 || akhir.TotalPeraihan != tengah.TotalPeraihan {
		t.Fatalf("total peraihan layanan: %.0f -> %.0f -> %.0f", sebelum.TotalPeraihan, tengah.TotalPeraihan, akhir.TotalPeraihan)
	}
	var notif []string
	rows, _ := d.db.Query(`SELECT judul FROM notifikasi WHERE akun_id=? AND ref_tipe='pesanan_layanan' AND ref_id=? ORDER BY id`, d.pembeli, id)
	for rows.Next() {
		var j string
		_ = rows.Scan(&j)
		notif = append(notif, j)
	}
	rows.Close()
	t.Logf("notifikasi pembeli: %q", notif)
	if len(notif) != 2 || notif[0] != "Pesanan diproses" || notif[1] != "Pesanan selesai" {
		t.Fatalf("notifikasi: %q", notif)
	}

	// Layanan yang pernah dipesan tidak bisa dihapus.
	if got := pesanGalat(Hapus(ctx, d.db, d.layanan, nil)); got != "Layanan sudah pernah dipesan. Ubah status ke Draf." {
		t.Fatalf("hapus: %q", got)
	}
}

func TestBatalStokDanKomisi(t *testing.T) {
	d := siapkan(t)
	ctx := context.Background()
	now := time.Now()
	catatan := "Uji"
	_, _ = d.db.Exec(`UPDATE layanan SET stok = 5 WHERE id=?`, d.layanan)

	// Batal otomatis: lewat batas tanpa bukti, stok kembali.
	id, err := BuatMandiri(ctx, d.db, d.pembeli, d.brand, InputPesanan{LayananID: d.layanan, Jumlah: 2, Catatan: &catatan}, now)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = d.db.Exec(`UPDATE pesanan_layanan SET batas_bayar = ? WHERE id=?`, now.Add(-time.Minute).UTC(), id)
	n, err := BatalkanLewatBatas(ctx, d.db, now)
	p := d.pesanan(t, id)
	t.Logf("batal otomatis: n>=%d status=%s alasan=%v stok=%d", n, p.Status, *p.BatalAlasan, d.stok(t).Int64)
	if err != nil || p.Status != PesananBatal || d.stok(t).Int64 != 5 {
		t.Fatalf("batal otomatis gagal: %v %+v", err, p)
	}

	// Pesanan admin langsung dibayar, lalu dibatalkan admin: komisi gugur, stok kembali.
	sebelum := saldo(t, d.db, d.agen)
	id2, err := BuatAdmin(ctx, d.db, nil, 0, InputPesanan{AkunID: d.pembeli, LayananID: d.layanan, Jumlah: 1, Catatan: &catatan, Dibayar: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	p = d.pesanan(t, id2)
	tengah := saldo(t, d.db, d.agen)
	if p.Status != PesananDiproses || p.BatasBayar != nil || tengah.Tertahan-sebelum.Tertahan != 50000 {
		t.Fatalf("pesanan admin: %+v tertahan %.0f->%.0f", p, sebelum.Tertahan, tengah.Tertahan)
	}
	if got := pesanGalat(BatalAdmin(ctx, d.db, id2, nil, 0, "", now)); got != "Alasan pembatalan wajib diisi." {
		t.Fatalf("batal tanpa alasan: %q", got)
	}
	if err := BatalAdmin(ctx, d.db, id2, nil, 0, "Jadwal penuh", now); err != nil {
		t.Fatal(err)
	}
	akhir := saldo(t, d.db, d.agen)
	t.Logf("batal admin: tertahan %.0f -> %.0f -> %.0f, stok=%d", sebelum.Tertahan, tengah.Tertahan, akhir.Tertahan, d.stok(t).Int64)
	if akhir.Tertahan != sebelum.Tertahan || d.stok(t).Int64 != 5 {
		t.Fatal("komisi atau stok tidak kembali")
	}
	if akhir.TotalPeraihan != sebelum.TotalPeraihan {
		t.Fatalf("komisi layanan batal masih di total peraihan: %.0f -> %.0f", sebelum.TotalPeraihan, akhir.TotalPeraihan)
	}

	// Agen membeli sendiri: komisi ke upline agen, bukan ke dirinya.
	id3, err := BuatAdmin(ctx, d.db, nil, 0, InputPesanan{AkunID: d.agen, LayananID: d.layanan, Jumlah: 1, Catatan: &catatan, Dibayar: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	p = d.pesanan(t, id3)
	t.Logf("agen beli sendiri: komisi_akun=%v (upline=%d, agen=%d)", *p.KomisiAkunID, d.upline, d.agen)
	if p.KomisiAkunID == nil || *p.KomisiAkunID != d.upline {
		t.Fatalf("penerima komisi: %+v", p.KomisiAkunID)
	}

	// Brand admin lain tidak bisa melihat atau mengubah.
	lain := d.brand + 1000
	if _, err := AmbilPesanan(ctx, d.db, id3, &lain); !errors.Is(err, ErrPesananTidakAda) {
		t.Fatalf("scope brand: %v", err)
	}
}

// Layanan Draft tidak bisa dipesan, termasuk lewat admin; jumlah tanpa batas selain stok dan batas kolom total.
func TestPesananDraftDanBatasTotal(t *testing.T) {
	d := siapkan(t)
	ctx := context.Background()
	now := time.Now()
	catatan := "Fulan"
	if _, err := d.db.Exec(`UPDATE layanan SET status='draf' WHERE id=?`, d.layanan); err != nil {
		t.Fatal(err)
	}
	if _, err := BuatAdmin(ctx, d.db, nil, 0, InputPesanan{AkunID: d.pembeli, LayananID: d.layanan, Jumlah: 1, Catatan: &catatan}, now); !errors.Is(err, ErrTidakAda) {
		t.Fatalf("admin pesan layanan Draft: %v", err)
	}
	if _, err := d.db.Exec(`UPDATE layanan SET status='tayang', stok=NULL, harga=99999999999 WHERE id=?`, d.layanan); err != nil {
		t.Fatal(err)
	}
	if got := pesanGalat2(BuatAdmin(ctx, d.db, nil, 0, InputPesanan{AkunID: d.pembeli, LayananID: d.layanan, Jumlah: 5000, Catatan: &catatan}, now)); got != "Total terlalu besar." {
		t.Fatalf("total melebihi kolom: %q", got)
	}
	id, err := BuatAdmin(ctx, d.db, nil, 0, InputPesanan{AkunID: d.pembeli, LayananID: d.layanan, Jumlah: 1000, Catatan: &catatan}, now)
	if err != nil {
		t.Fatalf("jumlah 1000 tanpa stok harus boleh: %v", err)
	}
	t.Logf("pesanan %d jumlah 1000 dibuat", id)
}

func pesanGalat2(_ int64, err error) string { return pesanGalat(err) }

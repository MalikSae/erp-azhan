// Package layanan: produk Azhan selain paket umroh (visa, badal, city tour, dan sejenisnya) beserta pesanannya.
// Format sengaja netral: satu harga, stok opsional, satu kolom catatan. Spek: docs/spek/SPEK-LAYANAN-2026-12-05.md,
// skema: migrations/180_layanan.sql.
package layanan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // dekoder header gambar layanan
	_ "image/png"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"erp-azhan/api/internal/shared"

	"github.com/go-sql-driver/mysql"
	_ "golang.org/x/image/webp"
)

var (
	ErrTidakAda        = errors.New("Layanan tidak ditemukan.")
	ErrPesananTidakAda = errors.New("Pesanan tidak ditemukan.")
)

// ErrValidasi membawa pesan yang aman ditampilkan.
type ErrValidasi struct{ Pesan string }

func (e *ErrValidasi) Error() string { return e.Pesan }

func galat(pesan string) error { return &ErrValidasi{Pesan: pesan} }

// ErrKonflik: aksi tidak cocok dengan keadaan data saat ini (409).
type ErrKonflik struct{ Pesan string }

func (e *ErrKonflik) Error() string { return e.Pesan }

func konflik(pesan string) error { return &ErrKonflik{Pesan: pesan} }

const (
	StatusDraf   = "draf"
	StatusTayang = "tayang"

	// KategoriGambar: kategori media publik untuk gambar layanan (/uploads/layanan/...).
	KategoriGambar = "layanan"
	// KategoriHasil: kategori media terlindungi untuk hasil pesanan (e-tiket, sertifikat).
	KategoriHasil = "layanan-hasil"

	MaksUkuranGambar = 1 << 20
	LebarMinimal     = 800
	MaksNama         = 150
	MaksSlug         = 160
	MaksInstruksi    = 255
	MaksDeskripsi    = 8000 // HTML tersimpan, tag ikut dihitung
	MaksHarga        = 999_999_999_999
	MaksStok         = 1_000_000
)

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Layanan: satu baris katalog.
type Layanan struct {
	ID               int64     `json:"id"`
	BrandID          int64     `json:"brand_id"`
	BrandNama        string    `json:"brand_nama,omitempty"`
	Nama             string    `json:"nama"`
	Slug             string    `json:"slug"`
	GambarURL        string    `json:"gambar_url"`
	Deskripsi        string    `json:"deskripsi"`
	Harga            float64   `json:"harga"`
	Stok             *int64    `json:"stok"`
	InstruksiCatatan *string   `json:"instruksi_catatan"`
	CatatanWajib     bool      `json:"catatan_wajib"`
	KomisiAgen       *float64  `json:"komisi_agen"`
	Status           string    `json:"status"`
	TampilKatalog    bool      `json:"tampil_katalog"`
	CreatedAt        time.Time `json:"created_at"`
	// Admin saja.
	JumlahPesanan int     `json:"jumlah_pesanan"`
	Tautan        *string `json:"tautan,omitempty"`
}

// Input: isian form layanan.
type Input struct {
	BrandID          int64    `json:"brand_id"`
	Nama             string   `json:"nama"`
	Slug             string   `json:"slug"`
	GambarURL        string   `json:"gambar_url"`
	Deskripsi        string   `json:"deskripsi"`
	Harga            float64  `json:"harga"`
	Stok             *int64   `json:"stok"`
	InstruksiCatatan *string  `json:"instruksi_catatan"`
	CatatanWajib     bool     `json:"catatan_wajib"`
	KomisiAgen       *float64 `json:"komisi_agen"`
	Status           string   `json:"status"`
	TampilKatalog    bool     `json:"tampil_katalog"`
}

var polaSlugBukan = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify: huruf kecil, angka, dan tanda hubung.
func Slugify(s string) string {
	s = polaSlugBukan.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-")
	s = strings.Trim(s, "-")
	if utf8.RuneCountInString(s) > MaksSlug {
		s = strings.Trim(s[:MaksSlug], "-")
	}
	return s
}

func bulat(v float64) bool { return v == float64(int64(v)) }

func teksOpsional(p *string) *string {
	if p == nil {
		return nil
	}
	v := strings.TrimSpace(*p)
	if v == "" {
		return nil
	}
	return &v
}

// validasi merapikan dan memeriksa isian, berurutan, berhenti di gate pertama yang gagal (tanpa berkas gambar).
func (in *Input) validasi() error {
	in.Nama = strings.TrimSpace(in.Nama)
	in.Deskripsi = shared.SanitasiHTML(in.Deskripsi) // HTML terbatas dari editor admin (tebal, miring, daftar)
	in.GambarURL = strings.TrimSpace(in.GambarURL)
	in.InstruksiCatatan = teksOpsional(in.InstruksiCatatan)
	in.Slug = Slugify(in.Slug)
	if in.Slug == "" {
		in.Slug = Slugify(in.Nama)
	}
	switch {
	case in.Nama == "":
		return galat("Nama layanan wajib diisi.")
	case utf8.RuneCountInString(in.Nama) > MaksNama:
		return galat("Nama layanan maksimal 150 karakter.")
	case in.Slug == "":
		return galat("Slug wajib berisi huruf atau angka.")
	case in.GambarURL == "":
		return galat("Unggah gambar layanan.")
	case shared.HTMLKosong(in.Deskripsi):
		return galat("Deskripsi wajib diisi.")
	case utf8.RuneCountInString(in.Deskripsi) > MaksDeskripsi:
		return galat("Deskripsi terlalu panjang.")
	case in.Harga <= 0:
		return galat("Harga harus lebih dari 0.")
	case !bulat(in.Harga):
		return galat("Harga harus bilangan bulat rupiah.")
	case in.Harga > MaksHarga:
		return galat("Harga terlalu besar.")
	case in.Stok != nil && (*in.Stok < 0 || *in.Stok > MaksStok):
		return galat("Stok tidak valid.")
	case in.InstruksiCatatan != nil && utf8.RuneCountInString(*in.InstruksiCatatan) > MaksInstruksi:
		return galat("Instruksi catatan maksimal 255 karakter.")
	}
	if in.KomisiAgen != nil {
		switch k := *in.KomisiAgen; {
		case k <= 0:
			in.KomisiAgen = nil
		case !bulat(k):
			return galat("Komisi agen harus bilangan bulat rupiah.")
		case k >= in.Harga:
			return galat("Komisi agen harus di bawah harga.")
		}
	}
	if in.InstruksiCatatan == nil {
		in.CatatanWajib = false
	}
	if in.Status == "" {
		in.Status = StatusDraf
	}
	if in.Status != StatusDraf && in.Status != StatusTayang {
		return galat("Status tidak valid.")
	}
	return nil
}

var polaGambar = regexp.MustCompile(`^/uploads/layanan/[0-9a-f-]{36}\.(jpg|png|webp)$`)

// CekGambar memeriksa berkas gambar layanan di folder unggahan: maksimal 1 MB, rasio tepat 4:3, lebar minimal 800 px.
func CekGambar(dirUnggah, gambarURL string) error {
	if !polaGambar.MatchString(gambarURL) {
		return galat("Unggah gambar layanan.")
	}
	f, err := os.Open(filepath.Join(dirUnggah, KategoriGambar, filepath.Base(gambarURL)))
	if err != nil {
		return galat("Gambar layanan tidak ditemukan. Unggah ulang.")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() > MaksUkuranGambar {
		return galat("Ukuran gambar maksimal 1 MB.")
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return galat("Gambar harus JPG, PNG, atau WebP.")
	}
	if cfg.Width*3 != cfg.Height*4 || cfg.Width < LebarMinimal {
		return galat("Gambar harus rasio 4:3, lebar minimal 800 px.")
	}
	return nil
}

// galatUnik mengubah pelanggaran unik MySQL (1062) menjadi pesan untuk admin.
func galatUnik(err error) error {
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		if strings.Contains(me.Message, "uq_layanan_brand_slug") {
			return galat("Slug sudah dipakai layanan lain di brand ini.")
		}
		return galat("Nama layanan sudah dipakai di brand ini.")
	}
	return err
}

func nullStok(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullTeks(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

// Buat menyimpan layanan baru. Gambar diperiksa di disk.
func Buat(ctx context.Context, q querier, dirUnggah string, adminID int64, in Input) (int64, error) {
	if err := in.validasi(); err != nil {
		return 0, err
	}
	if err := CekGambar(dirUnggah, in.GambarURL); err != nil {
		return 0, err
	}
	res, err := q.ExecContext(ctx, `INSERT INTO layanan
		(brand_id, nama, slug, gambar_url, deskripsi, harga, stok, instruksi_catatan, catatan_wajib, komisi_agen, status, tampil_katalog, dibuat_oleh)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.BrandID, in.Nama, in.Slug, in.GambarURL, in.Deskripsi, in.Harga, nullStok(in.Stok), nullTeks(in.InstruksiCatatan),
		in.CatatanWajib, nullFloat(in.KomisiAgen), in.Status, in.TampilKatalog, nolNull(adminID))
	if err != nil {
		return 0, galatUnik(err)
	}
	return res.LastInsertId()
}

// Ubah memperbarui layanan. Brand tidak bisa dipindah. scope: brand admin (nil = holding).
func Ubah(ctx context.Context, q querier, dirUnggah string, id int64, scope *int64, in Input) error {
	lama, err := Ambil(ctx, q, id, scope)
	if err != nil {
		return err
	}
	in.BrandID = lama.BrandID
	if in.Slug == "" {
		in.Slug = lama.Slug // slug tidak ikut berubah saat nama diganti
	}
	if err := in.validasi(); err != nil {
		return err
	}
	if in.GambarURL != lama.GambarURL {
		if err := CekGambar(dirUnggah, in.GambarURL); err != nil {
			return err
		}
	}
	_, err = q.ExecContext(ctx, `UPDATE layanan SET nama=?, slug=?, gambar_url=?, deskripsi=?, harga=?, stok=?,
		instruksi_catatan=?, catatan_wajib=?, komisi_agen=?, status=?, tampil_katalog=? WHERE id=?`,
		in.Nama, in.Slug, in.GambarURL, in.Deskripsi, in.Harga, nullStok(in.Stok), nullTeks(in.InstruksiCatatan),
		in.CatatanWajib, nullFloat(in.KomisiAgen), in.Status, in.TampilKatalog, id)
	return galatUnik(err)
}

// Hapus menghapus layanan yang belum pernah dipesan.
func Hapus(ctx context.Context, q querier, id int64, scope *int64) error {
	l, err := Ambil(ctx, q, id, scope)
	if err != nil {
		return err
	}
	if l.JumlahPesanan > 0 {
		return konflik("Layanan sudah pernah dipesan. Ubah status ke Draf.")
	}
	_, err = q.ExecContext(ctx, `DELETE FROM layanan WHERE id = ?`, id)
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1451 {
		return konflik("Layanan sudah pernah dipesan. Ubah status ke Draf.")
	}
	return err
}

const kolomLayanan = `l.id, l.brand_id, b.name, l.nama, l.slug, l.gambar_url, l.deskripsi, l.harga, l.stok, l.instruksi_catatan,
	l.catatan_wajib, l.komisi_agen, l.status, l.tampil_katalog, l.created_at, b.domain,
	(SELECT COUNT(*) FROM pesanan_layanan p WHERE p.layanan_id = l.id)`

func scanLayanan(sc interface{ Scan(...any) error }) (Layanan, error) {
	var l Layanan
	var stok sql.NullInt64
	var instruksi, domain sql.NullString
	var komisi sql.NullFloat64
	err := sc.Scan(&l.ID, &l.BrandID, &l.BrandNama, &l.Nama, &l.Slug, &l.GambarURL, &l.Deskripsi, &l.Harga, &stok, &instruksi,
		&l.CatatanWajib, &komisi, &l.Status, &l.TampilKatalog, &l.CreatedAt, &domain, &l.JumlahPesanan)
	if err != nil {
		return l, err
	}
	if stok.Valid {
		l.Stok = &stok.Int64
	}
	if instruksi.Valid {
		l.InstruksiCatatan = &instruksi.String
	}
	if komisi.Valid {
		l.KomisiAgen = &komisi.Float64
	}
	if d := strings.TrimSpace(domain.String); d != "" {
		t := "https://" + d + "/layanan/" + l.Slug
		l.Tautan = &t
	}
	return l, nil
}

// Ambil satu layanan untuk admin. scope: brand admin (nil = holding).
func Ambil(ctx context.Context, q querier, id int64, scope *int64) (Layanan, error) {
	query := `SELECT ` + kolomLayanan + ` FROM layanan l JOIN brands b ON b.id = l.brand_id WHERE l.id = ?`
	args := []any{id}
	if scope != nil {
		query += ` AND l.brand_id = ?`
		args = append(args, *scope)
	}
	l, err := scanLayanan(q.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrTidakAda
	}
	return l, err
}

// Daftar layanan untuk admin, terbaru dulu. brandID 0 = semua brand (holding).
func Daftar(ctx context.Context, q querier, brandID int64, cari string) ([]Layanan, error) {
	query := `SELECT ` + kolomLayanan + ` FROM layanan l JOIN brands b ON b.id = l.brand_id WHERE 1=1`
	args := []any{}
	if brandID > 0 {
		query += ` AND l.brand_id = ?`
		args = append(args, brandID)
	}
	if c := strings.TrimSpace(cari); c != "" {
		query += ` AND l.nama LIKE ?`
		args = append(args, "%"+c+"%")
	}
	query += ` ORDER BY l.created_at DESC, l.id DESC`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("layanan: daftar: %w", err)
	}
	defer rows.Close()
	out := []Layanan{}
	for rows.Next() {
		l, err := scanLayanan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// ─── Publik ──────────────────────────────────────────────────────────────────

// Publik: layanan untuk web dan app.
type Publik struct {
	ID               int64   `json:"id"`
	Nama             string  `json:"nama"`
	Slug             string  `json:"slug"`
	GambarURL        string  `json:"gambar_url"`
	Deskripsi        string  `json:"deskripsi,omitempty"`
	Harga            float64 `json:"harga"`
	InstruksiCatatan *string `json:"instruksi_catatan,omitempty"`
	CatatanWajib     bool    `json:"catatan_wajib"`
	// SisaStok: nil = tanpa batas. Habis: stok 0.
	SisaStok      *int64 `json:"sisa_stok"`
	Habis         bool   `json:"habis"`
	TampilKatalog bool   `json:"tampil_katalog"`
	// KomisiAgen: hanya untuk agen aktif (diisi pemanggil).
	KomisiAgen *float64 `json:"komisi_agen,omitempty"`
}

// sqlKatalog: layanan yang tampil di katalog (tayang, tampil di katalog, stok tersedia); alias l.
const sqlKatalog = `l.status = 'tayang' AND l.tampil_katalog = TRUE AND (l.stok IS NULL OR l.stok > 0)`

// Katalog: layanan tayang yang tampil di katalog brand, terbaru dulu. Tanpa deskripsi.
func Katalog(ctx context.Context, q querier, brandID int64) ([]Publik, error) {
	rows, err := q.QueryContext(ctx, `SELECT l.id, l.nama, l.slug, l.gambar_url, l.harga, l.stok
		FROM layanan l WHERE l.brand_id = ? AND `+sqlKatalog+` ORDER BY l.created_at DESC, l.id DESC`, brandID)
	if err != nil {
		return nil, fmt.Errorf("layanan: katalog: %w", err)
	}
	defer rows.Close()
	out := []Publik{}
	for rows.Next() {
		p := Publik{TampilKatalog: true}
		var stok sql.NullInt64
		if err := rows.Scan(&p.ID, &p.Nama, &p.Slug, &p.GambarURL, &p.Harga, &stok); err != nil {
			return nil, err
		}
		if stok.Valid {
			p.SisaStok = &stok.Int64
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DetailPublik: layanan tayang menurut slug, termasuk yang tidak tampil di katalog (tautan langsung) dan yang habis.
// Komisi agen dikembalikan terpisah; pemanggil hanya meneruskannya ke agen aktif.
func DetailPublik(ctx context.Context, q querier, brandID int64, slug string) (Publik, *float64, error) {
	var p Publik
	var stok sql.NullInt64
	var instruksi sql.NullString
	var komisi sql.NullFloat64
	err := q.QueryRowContext(ctx, `SELECT l.id, l.nama, l.slug, l.gambar_url, l.deskripsi, l.harga, l.instruksi_catatan,
			l.catatan_wajib, l.stok, l.tampil_katalog, l.komisi_agen
		FROM layanan l WHERE l.brand_id = ? AND l.slug = ? AND l.status = 'tayang'`, brandID, strings.ToLower(strings.TrimSpace(slug))).
		Scan(&p.ID, &p.Nama, &p.Slug, &p.GambarURL, &p.Deskripsi, &p.Harga, &instruksi, &p.CatatanWajib, &stok, &p.TampilKatalog, &komisi)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil, ErrTidakAda
	}
	if err != nil {
		return p, nil, err
	}
	if instruksi.Valid {
		p.InstruksiCatatan = &instruksi.String
	}
	if stok.Valid {
		p.SisaStok = &stok.Int64
		p.Habis = stok.Int64 <= 0
	}
	var k *float64
	if komisi.Valid {
		k = &komisi.Float64
	}
	return p, k, nil
}

func nolNull(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}

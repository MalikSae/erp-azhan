// Package layanan: produk Azhan selain paket umroh (visa, badal, city tour, dan sejenisnya) beserta pesanannya.
// Format sengaja netral: satu harga, stok opsional, satu kolom catatan. Spek: docs/spek/SPEK-LAYANAN-2026-12-05.md,
// skema: migrations/180_layanan.sql.
//
// model.go: tipe, konstanta, validasi, dan fungsi murni. repository.go: query dan transaksi. handler.go: HTTP.
package layanan

import (
	"database/sql"
	"errors"
	"image"
	_ "image/jpeg" // dekoder header gambar layanan
	_ "image/png"
	"net/url"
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

func nolNull(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}

// Status pesanan.
const (
	PesananMenunggu = "menunggu_pembayaran"
	PesananDiproses = "diproses"
	PesananSelesai  = "selesai"
	PesananBatal    = "batal"

	HasilFile   = "file"
	HasilTautan = "tautan"

	// BatasBayar: checkout mandiri batal otomatis bila belum dibayar dalam waktu ini.
	BatasBayar  = 24 * time.Hour
	MaksCatatan = 2000
	MaksAlasan  = 255
	// Tanpa batas jumlah selain stok; batas teknis kolom: jumlah INT UNSIGNED, total DECIMAL(14,0).
	maksJumlahKolom = 4_294_967_295
	MaksTotal       = 99_999_999_999_999
	alasanLewat     = "Lewat batas bayar"
	zonaPeriode     = "Asia/Jakarta"
)

var zonaWIB = func() *time.Location {
	if l, err := time.LoadLocation(zonaPeriode); err == nil {
		return l
	}
	return time.FixedZone("WIB", 7*3600)
}()

// Pesanan: satu pesanan layanan.
type Pesanan struct {
	ID                 int64      `json:"id"`
	Kode               string     `json:"kode"`
	BrandID            int64      `json:"brand_id"`
	BrandNama          string     `json:"brand_nama,omitempty"`
	LayananID          int64      `json:"layanan_id"`
	LayananSlug        string     `json:"layanan_slug"`
	LayananGambar      string     `json:"layanan_gambar"`
	NamaLayanan        string     `json:"nama_layanan"`
	InstruksiCatatan   *string    `json:"instruksi_catatan"`
	Harga              float64    `json:"harga"`
	Jumlah             int        `json:"jumlah"`
	Total              float64    `json:"total"`
	Catatan            *string    `json:"catatan"`
	Status             string     `json:"status"`
	BatasBayar         *time.Time `json:"batas_bayar"`
	BuktiURL           *string    `json:"bukti_url"`
	BuktiAt            *time.Time `json:"bukti_at"`
	BuktiDitolakAlasan *string    `json:"bukti_ditolak_alasan"`
	DiprosesAt         *time.Time `json:"diproses_at"`
	SelesaiAt          *time.Time `json:"selesai_at"`
	HasilJenis         *string    `json:"hasil_jenis"`
	HasilURL           *string    `json:"hasil_url,omitempty"`
	BatalAt            *time.Time `json:"batal_at"`
	BatalAlasan        *string    `json:"batal_alasan"`
	CreatedAt          time.Time  `json:"created_at"`
	// Admin saja.
	AkunID           int64    `json:"akun_id,omitempty"`
	AkunNama         string   `json:"akun_nama,omitempty"`
	AkunNoHP         *string  `json:"akun_no_hp,omitempty"`
	KomisiPerUnit    *float64 `json:"komisi_per_unit,omitempty"`
	KomisiNominal    *float64 `json:"komisi_nominal,omitempty"`
	KomisiAkunID     *int64   `json:"komisi_akun_id,omitempty"`
	KomisiAkunNama   *string  `json:"komisi_akun_nama,omitempty"`
	DicatatOleh      *string  `json:"dicatat_oleh,omitempty"`
	DiverifikasiOleh *string  `json:"diverifikasi_oleh,omitempty"`
	DibatalkanOleh   *string  `json:"dibatalkan_oleh,omitempty"`
}

// InputPesanan: isian pesanan baru.
type InputPesanan struct {
	LayananID int64   `json:"layanan_id"`
	Jumlah    int     `json:"jumlah"`
	Catatan   *string `json:"catatan"`
	// Admin saja.
	AkunID   int64   `json:"akun_id"`
	BuktiURL *string `json:"bukti_url"`
	Dibayar  bool    `json:"dibayar"`
}

// periode: YYMM waktu Indonesia Barat.
func periode(now time.Time) string { return now.In(zonaWIB).Format("0601") }

// layananTerkunci: data layanan yang dibutuhkan pesanan, baris dikunci FOR UPDATE.
type layananTerkunci struct {
	id, brandID  int64
	nama, status string
	harga        float64
	stok         sql.NullInt64
	instruksi    sql.NullString
	catatanWajib bool
	komisi       sql.NullFloat64
}

type pesananTerkunci struct {
	id, brandID, akunID, layananID int64
	kode, nama, status             string
	jumlah                         int
	stokDikurangi                  bool
	bukti                          sql.NullString
	batas                          sql.NullTime
	komisiPerUnit                  sql.NullFloat64
	komisiAkun                     sql.NullInt64
}

// InputSelesai: lampiran hasil opsional, satu berkas (URL unggahan, sudah divalidasi pemanggil) atau satu tautan https.
type InputSelesai struct {
	HasilJenis string `json:"hasil_jenis"`
	HasilURL   string `json:"hasil_url"`
}

func (in *InputSelesai) validasi() error {
	in.HasilJenis = strings.TrimSpace(in.HasilJenis)
	in.HasilURL = strings.TrimSpace(in.HasilURL)
	if in.HasilURL == "" {
		in.HasilJenis = ""
		return nil
	}
	switch in.HasilJenis {
	case HasilFile:
	case HasilTautan:
		u, err := url.Parse(in.HasilURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || len(in.HasilURL) > 500 {
			return galat("Tautan harus diawali https://.")
		}
	default:
		return galat("Jenis hasil tidak valid.")
	}
	return nil
}

// untukAkun membuang data internal (akun, komisi, admin) dari pesanan yang dikirim ke pembeli.
func (p Pesanan) untukAkun() Pesanan {
	p.AkunID, p.AkunNama, p.AkunNoHP = 0, "", nil
	p.KomisiPerUnit, p.KomisiNominal, p.KomisiAkunID, p.KomisiAkunNama = nil, nil, nil, nil
	p.DicatatOleh, p.DiverifikasiOleh, p.DibatalkanOleh = nil, nil, nil
	p.BrandNama = ""
	if p.HasilJenis != nil && *p.HasilJenis == HasilFile {
		p.HasilURL = nil // diunduh lewat endpoint akun
	}
	return p
}

// FilterPesanan: penyaring daftar pesanan admin. BrandID 0 = semua brand.
type FilterPesanan struct {
	BrandID int64
	Status  string
	Cari    string
}

// AkunPilihan: akun pembeli untuk form pesanan admin.
type AkunPilihan struct {
	ID   int64   `json:"id"`
	Nama string  `json:"nama"`
	NoHP *string `json:"no_hp"`
}

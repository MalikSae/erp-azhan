// Package landingpage: Landing Page per brand (spek docs/spek/SPEK-LANDING-PAGE-2026-12-06.md). Halaman disusun dari
// gambar bersusun dan satu tombol di bawah, tampil di web publik /landing/{slug}. Landing page Rekrutmen Agen bisa
// menjadi default (menggantikan /jadi-agen, satu per brand) atau dikaitkan ke satu agen.
package landingpage

import (
	"errors"
	"image"
	_ "image/jpeg" // dekoder header gambar section
	_ "image/png"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	_ "golang.org/x/image/webp"

	"erp-azhan/api/internal/metacapi"
)

var ErrTidakAda = errors.New("Landing page tidak ditemukan.")

// ErrValidasi membawa pesan yang aman ditampilkan ke admin (400).
type ErrValidasi struct{ Pesan string }

func (e *ErrValidasi) Error() string { return e.Pesan }

func galat(pesan string) error { return &ErrValidasi{Pesan: pesan} }

// ErrKonflik: isian sah tetapi bertabrakan dengan data lain (409).
type ErrKonflik struct{ Pesan string }

func (e *ErrKonflik) Error() string { return e.Pesan }

func konflik(pesan string) error { return &ErrKonflik{Pesan: pesan} }

const (
	KategoriPromo     = "promo"
	KategoriRekrutmen = "rekrutmen_agen"
	KategoriInfo      = "info"
	KategoriUmum      = "umum"

	StatusDraf   = "draf"
	StatusTayang = "tayang"

	MaksNama       = 150
	MaksSlug       = 160
	MaksSection    = 20
	MaksTeksTombol = 40
	MaksURLTombol  = 500
	// URLDaftarAgen: tujuan tombol landing page Rekrutmen Agen, tidak bisa diubah admin.
	URLDaftarAgen = "/jadi-agen/daftar"
	// MaksUkuranGambar: 1 MB per section (dashboard mengubah gambar ke WebP selebar maksimal 1200 px).
	MaksUkuranGambar = 1 << 20
	LebarMinimal     = 480
	LebarMaksimal    = 2000
	// KategoriUnggah: kategori media gambar section (publik, /uploads/landing-page/...).
	KategoriUnggah = "landing-page"

	warnaTombolBawaan = "#FF6A00"
	warnaTeksBawaan   = "#FFFFFF"
	warnaLatarBawaan  = "#FFFFFF"
)

var kategoriSah = map[string]bool{KategoriPromo: true, KategoriRekrutmen: true, KategoriInfo: true, KategoriUmum: true}

// Section: satu gambar. Lebar dan tinggi dibaca server dari berkas.
type Section struct {
	GambarURL string `json:"gambar_url"`
	Lebar     int    `json:"lebar"`
	Tinggi    int    `json:"tinggi"`
}

// Tombol di akhir halaman, atau menempel di bawah layar bila Sticky. Tampil bila Teks terisi.
type Tombol struct {
	Teks       string `json:"teks"`
	URL        string `json:"url"`
	Warna      string `json:"warna"`
	WarnaTeks  string `json:"warna_teks"`
	WarnaLatar string `json:"warna_latar"`
	Sticky     bool   `json:"sticky"`
}

// Agen pemilik landing page.
type Agen struct {
	ID    int64   `json:"id"`
	Nama  string  `json:"nama_lengkap"`
	Kode  *string `json:"kode_referral"`
	Aktif bool    `json:"aktif"`
}

// LandingPage: bentuk admin.
type LandingPage struct {
	ID            int64                  `json:"id"`
	BrandID       int64                  `json:"brand_id"`
	BrandNama     string                 `json:"brand_nama"`
	Nama          string                 `json:"nama"`
	Slug          string                 `json:"slug"`
	Kategori      string                 `json:"kategori"`
	Status        string                 `json:"status"`
	JadiDefault   bool                   `json:"jadi_default"`
	Agen          *Agen                  `json:"agen"`
	Tombol        Tombol                 `json:"tombol"`
	Section       []Section              `json:"section"`
	JumlahSection int                    `json:"jumlah_section"`
	Meta          metacapi.KonfigLanding `json:"meta"`
	Tautan        *string                `json:"tautan,omitempty"`
	UpdatedAt     string                 `json:"updated_at"`
}

// Input: isi form landing page.
type Input struct {
	BrandID     int64                  `json:"brand_id"`
	Nama        string                 `json:"nama"`
	Slug        string                 `json:"slug"`
	Kategori    string                 `json:"kategori"`
	Status      string                 `json:"status"`
	JadiDefault bool                   `json:"jadi_default"`
	AgenAkunID  *int64                 `json:"agen_akun_id"`
	Tombol      Tombol                 `json:"tombol"`
	Section     []Section              `json:"section"`
	Meta        metacapi.SimpanLanding `json:"meta"`
}

// Publik: bentuk untuk web. Tanpa token; kode agen hanya selama agen aktif.
type Publik struct {
	ID          int64     `json:"id"`
	Nama        string    `json:"nama"`
	Slug        string    `json:"slug"`
	Kategori    string    `json:"kategori"`
	JadiDefault bool      `json:"jadi_default"`
	Section     []Section `json:"section"`
	Tombol      *Tombol   `json:"tombol"`
	PixelIDs    []string  `json:"pixel_ids"`
	KodeAgen    string    `json:"kode_agen"`
}

var (
	polaSlugBukan = regexp.MustCompile(`[^a-z0-9]+`)
	polaSlug      = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	polaWarna     = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
	polaGambar    = regexp.MustCompile(`^/uploads/landing-page/[0-9a-f-]{36}\.(jpg|png|webp)$`)
	// Path situs sendiri: diawali satu garis miring, tanpa spasi, kutip, atau garis miring terbalik.
	polaPath = regexp.MustCompile(`^/[^/\\\s"'<>` + "`" + `][^\\\s"'<>` + "`" + `]*$`)
)

// Slugify: huruf kecil, angka, dan tanda hubung.
func Slugify(s string) string {
	s = polaSlugBukan.ReplaceAllString(strings.ToLower(strings.TrimSpace(s)), "-")
	s = strings.Trim(s, "-")
	if len(s) > MaksSlug {
		s = strings.Trim(s[:MaksSlug], "-")
	}
	return s
}

// SlugSah dipakai endpoint publik sebelum menyentuh database.
func SlugSah(s string) bool { return len(s) <= MaksSlug && polaSlug.MatchString(s) }

func warna(v, bawaan string) (string, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return bawaan, true
	}
	return strings.ToUpper(v), polaWarna.MatchString(v)
}

// urlTombolSah: path situs ("/jadi-agen/daftar") atau alamat https.
func urlTombolSah(v string) bool {
	if len(v) > MaksURLTombol {
		return false
	}
	if strings.HasPrefix(v, "/") {
		return polaPath.MatchString(v)
	}
	u, err := url.Parse(v)
	return err == nil && u.Scheme == "https" && u.Host != "" && !strings.ContainsAny(v, " \t\r\n\"'<>`\\")
}

// validasi merapikan dan memeriksa isian berurutan, berhenti di gate pertama yang gagal. Berkas gambar, agen, dan
// default diperiksa terpisah (butuh disk dan database).
func (in *Input) validasi() error {
	in.Nama = strings.TrimSpace(in.Nama)
	in.Slug = Slugify(in.Slug)
	if in.Slug == "" {
		in.Slug = Slugify(in.Nama)
	}
	in.Kategori = strings.TrimSpace(in.Kategori)
	if in.Status == "" {
		in.Status = StatusDraf
	}
	in.Tombol.Teks = strings.TrimSpace(in.Tombol.Teks)
	in.Tombol.URL = strings.TrimSpace(in.Tombol.URL)
	switch {
	case in.Nama == "":
		return galat("Judul wajib diisi.")
	case utf8.RuneCountInString(in.Nama) > MaksNama:
		return galat("Judul maksimal 150 karakter.")
	case in.Slug == "":
		return galat("Slug wajib berisi huruf atau angka.")
	case !kategoriSah[in.Kategori]:
		return galat("Pilih kategori.")
	case in.Status != StatusDraf && in.Status != StatusTayang:
		return galat("Status tidak valid.")
	case len(in.Section) == 0:
		return galat("Tambah minimal satu section.")
	case len(in.Section) > MaksSection:
		return galat("Maksimal 20 section.")
	}
	for i := range in.Section {
		in.Section[i].GambarURL = strings.TrimSpace(in.Section[i].GambarURL)
		if !polaGambar.MatchString(in.Section[i].GambarURL) {
			return galat("Unggah ulang gambar.")
		}
	}
	var ok bool
	if in.Tombol.Warna, ok = warna(in.Tombol.Warna, warnaTombolBawaan); !ok {
		return galat("Warna tombol tidak valid.")
	}
	if in.Tombol.WarnaTeks, ok = warna(in.Tombol.WarnaTeks, warnaTeksBawaan); !ok {
		return galat("Warna teks tombol tidak valid.")
	}
	if in.Tombol.WarnaLatar, ok = warna(in.Tombol.WarnaLatar, warnaLatarBawaan); !ok {
		return galat("Warna latar tidak valid.")
	}
	if in.Tombol.Teks == "" {
		in.Tombol.URL = ""
		in.Tombol.Sticky = false
	} else {
		if in.Kategori == KategoriRekrutmen {
			in.Tombol.URL = URLDaftarAgen
		}
		switch {
		case utf8.RuneCountInString(in.Tombol.Teks) > MaksTeksTombol:
			return galat("Teks tombol maksimal 40 karakter.")
		case in.Tombol.URL == "":
			return galat("URL tombol wajib diisi.")
		case !urlTombolSah(in.Tombol.URL):
			return galat("URL tombol harus diawali / atau https://.")
		}
	}
	// Default dan agen hanya untuk Rekrutmen Agen; pindah kategori mengosongkannya (L4).
	if in.Kategori != KategoriRekrutmen {
		in.JadiDefault, in.AgenAkunID = false, nil
	}
	if in.AgenAkunID != nil && *in.AgenAkunID <= 0 {
		in.AgenAkunID = nil
	}
	if in.JadiDefault && in.AgenAkunID != nil {
		return galat("Landing page default tidak bisa dikaitkan ke agen.")
	}
	return nil
}

// BacaGambar memeriksa berkas gambar section di folder unggahan dan mengembalikan ukuran pikselnya.
func BacaGambar(dirUnggah, gambarURL string) (lebar, tinggi int, err error) {
	if !polaGambar.MatchString(gambarURL) {
		return 0, 0, galat("Unggah ulang gambar.")
	}
	f, err := os.Open(filepath.Join(dirUnggah, KategoriUnggah, filepath.Base(gambarURL)))
	if err != nil {
		return 0, 0, galat("Gambar tidak ditemukan. Unggah ulang.")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return 0, 0, err
	}
	if info.Size() > MaksUkuranGambar {
		return 0, 0, galat("Ukuran gambar maksimal 1 MB.")
	}
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return 0, 0, galat("Gambar harus JPG, PNG, atau WebP.")
	}
	if cfg.Width < LebarMinimal || cfg.Height <= 0 {
		return 0, 0, galat("Lebar gambar minimal 480 px.")
	}
	if cfg.Width > LebarMaksimal {
		return 0, 0, galat("Lebar gambar maksimal 2000 px.")
	}
	return cfg.Width, cfg.Height, nil
}

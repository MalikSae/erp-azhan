// Package ulasangoogle mengambil ulasan Google Maps per brand lewat SerpApi (engine google_maps_reviews),
// menyimpannya, dan menyajikannya ke web dan app. Spek: docs/spek/SPEK-ULASAN-GOOGLE-2026-12-05.md.
package ulasangoogle

import (
	"context"
	"database/sql"
	"time"
)

// dbq: *sql.DB atau *sql.Tx.
type dbq interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

const (
	// maksTampil: ulasan terbaru di carousel web dan app.
	maksTampil = 10
	// perHalaman: ulasan per halaman daftar "Lihat semua" (publik dan dashboard).
	perHalaman = 20
	// maksHalamanSerpApi: batas aman halaman per pengambilan (±1.200 ulasan). Pengambilan pertama membaca semua
	// halaman (keputusan pemilik 2026-12-05: habiskan kuota sekali di awal).
	maksHalamanSerpApi = 60
	// ratingMinimal: ulasan di bawah ini tidak disimpan (keputusan pemilik 2026-11-23).
	ratingMinimal = 4
	// infoKunci: label turunan kunci enkripsi. Jangan diubah: kunci tersimpan diturunkan dengan label ini.
	infoKunci = "erp-azhan serpapi key v1"
)

// Ulasan satu ulasan yang tampil di web dan app.
type Ulasan struct {
	Nama    string `json:"nama"`
	Foto    string `json:"foto"`
	Rating  int    `json:"rating"`
	Teks    string `json:"teks"`
	Tanggal string `json:"tanggal"` // ISO 8601 dari Google; kosong bila tidak ada
	Tautan  string `json:"tautan"`
}

// Salinan jawaban publik: ringkasan Google + ulasan terbaru yang tampil (maks 10).
type Salinan struct {
	Rating       *float64 `json:"rating"`
	Jumlah       int      `json:"jumlah"`        // jumlah ulasan di Google (semua bintang)
	JumlahTampil int      `json:"jumlah_tampil"` // ulasan tersimpan yang tampil, untuk "Lihat semua"
	Tautan       string   `json:"tautan"`
	Ulasan       []Ulasan `json:"ulasan"`
}

// DaftarUlasan satu halaman daftar "Lihat semua" (publik).
type DaftarUlasan struct {
	Ulasan     []Ulasan `json:"ulasan"`
	Total      int      `json:"total"`
	Halaman    int      `json:"halaman"`
	PerHalaman int      `json:"per_halaman"`
}

// konfig satu baris ulasan_google_brand.
type konfig struct {
	BrandID       int64
	TempatID      string
	Aktif         bool
	KunciAkhir    string
	kunciEnc      []byte
	Rating        sql.NullFloat64
	Jumlah        int
	Tautan        string
	DiambilAt     sql.NullTime
	GalatTerakhir sql.NullString
	GalatAt       sql.NullTime
}

// konfigView jawaban admin. Kunci tidak pernah dikirim.
type konfigView struct {
	TempatID        string     `json:"tempat_id"`
	Aktif           bool       `json:"aktif"`
	KunciTersimpan  bool       `json:"kunci_tersimpan"`
	KunciAkhir      string     `json:"kunci_akhir"`
	KunciServer     bool       `json:"kunci_server_tersedia"`
	Rating          *float64   `json:"rating"`
	Jumlah          int        `json:"jumlah"`
	JumlahTersimpan int        `json:"jumlah_tersimpan"`
	JumlahTampil    int        `json:"jumlah_tampil"` // tersimpan dikurangi yang disembunyikan
	Tautan          string     `json:"tautan"`
	DiambilAt       *time.Time `json:"diambil_at"`
	GalatTerakhir   *string    `json:"galat_terakhir"`
	GalatAt         *time.Time `json:"galat_at"`
	SedangDiambil   bool       `json:"sedang_diambil"`
}

// ulasanAdmin ulasan tersimpan beserta kuncinya, untuk daftar di dashboard.
type ulasanAdmin struct {
	Ulasan
	Kunci       string `json:"kunci"`
	Tersembunyi bool   `json:"tersembunyi"`
}

// daftarAdmin satu halaman daftar ulasan di dashboard.
type daftarAdmin struct {
	Ulasan     []ulasanAdmin `json:"ulasan"`
	Total      int           `json:"total"`
	Halaman    int           `json:"halaman"`
	PerHalaman int           `json:"per_halaman"`
}

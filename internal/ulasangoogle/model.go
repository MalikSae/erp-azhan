// Package ulasangoogle mengambil ulasan Google Maps per brand lewat SerpApi (engine google_maps_reviews),
// menyimpan salinannya, dan menyajikannya ke web dan app. Spek: docs/spek/SPEK-ULASAN-GOOGLE-2026-12-05.md.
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
	// maksTampil: ulasan bintang 4+ terbaru yang disimpan dan ditampilkan.
	maksTampil = 10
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

// Salinan hasil satu pengambilan.
type Salinan struct {
	Rating *float64 `json:"rating"`
	Jumlah int      `json:"jumlah"`
	Tautan string   `json:"tautan"`
	Ulasan []Ulasan `json:"ulasan"`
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
	UlasanJSON    sql.NullString
	DiambilAt     sql.NullTime
	GalatTerakhir sql.NullString
	GalatAt       sql.NullTime
}

// konfigView jawaban admin. Kunci tidak pernah dikirim.
type konfigView struct {
	TempatID       string     `json:"tempat_id"`
	Aktif          bool       `json:"aktif"`
	KunciTersimpan bool       `json:"kunci_tersimpan"`
	KunciAkhir     string     `json:"kunci_akhir"`
	KunciServer    bool       `json:"kunci_server_tersedia"`
	Rating         *float64   `json:"rating"`
	Jumlah         int        `json:"jumlah"`
	JumlahTampil   int        `json:"jumlah_tampil"`
	Tautan         string     `json:"tautan"`
	DiambilAt      *time.Time `json:"diambil_at"`
	GalatTerakhir  *string    `json:"galat_terakhir"`
	GalatAt        *time.Time `json:"galat_at"`
	// Ulasan di salinan beserta status sembunyi; jumlah_tampil sudah dikurangi yang disembunyikan.
	Ulasan []ulasanAdmin `json:"ulasan"`
}

// ulasanAdmin ulasan di salinan beserta kuncinya, untuk daftar di dashboard.
type ulasanAdmin struct {
	Ulasan
	Kunci       string `json:"kunci"`
	Tersembunyi bool   `json:"tersembunyi"`
}

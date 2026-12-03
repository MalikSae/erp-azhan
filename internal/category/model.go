package category

import (
	"regexp"
	"time"
)

// BrandRef subset brand untuk embed di response Category.
type BrandRef struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	PrimaryColor *string `json:"primary_color,omitempty"`
}

var badgeColorRe = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// ValidSEOTier memeriksa tier SEO (vocab spesifikasi SEO) pada kategori.
func ValidSEOTier(t string) bool {
	switch t {
	case "hemat", "reguler", "comfort", "premium":
		return true
	}
	return false
}

// ValidBadgeColor memeriksa warna badge berformat hex #rrggbb (huruf kecil); string kosong berarti "otomatis".
func ValidBadgeColor(c string) bool {
	return c == "" || badgeColorRe.MatchString(c)
}

// Category merepresentasikan response detail kategori paket.
type Category struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Slug    string  `json:"slug"`
	SEOTier *string `json:"seo_tier"`
	KetentuanPaket
	Description *string    `json:"description"`
	BadgeColor  *string    `json:"badge_color"`
	IsActive    bool       `json:"is_active"`
	Brands      []BrandRef `json:"brands"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// CategoryListItem merepresentasikan data kategori pada tabel list.
type CategoryListItem struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Slug    string  `json:"slug"`
	SEOTier *string `json:"seo_tier"`
	KetentuanPaket
	Description  *string    `json:"description"`
	BadgeColor   *string    `json:"badge_color"`
	IsActive     bool       `json:"is_active"`
	Brands       []BrandRef `json:"brands"`
	PackageCount int        `json:"package_count"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// CreateCategoryRequest payload untuk membuat kategori baru.
type CreateCategoryRequest struct {
	Name    string  `json:"name"`
	Slug    string  `json:"slug"`
	SEOTier *string `json:"seo_tier"`
	KetentuanPaket
	Description *string `json:"description"`
	BadgeColor  *string `json:"badge_color"`
	IsActive    *bool   `json:"is_active"`
	BrandIDs    []int64 `json:"brand_ids"`
}

// UpdateCategoryRequest payload untuk mengubah kategori.
// SlugLowCost: kategori low cost. App Hana mengenali paket low cost dari slug ini (strip Beranda, filter tab
// Paket), jadi kategori ini tidak bisa dihapus, dinonaktifkan, atau diganti slug-nya; namanya bebas diganti.
const SlugLowCost = "hemat"

type UpdateCategoryRequest struct {
	Name    string  `json:"name"`
	Slug    string  `json:"slug"`
	SEOTier *string `json:"seo_tier"`
	KetentuanPaket
	Description *string `json:"description"`
	BadgeColor  *string `json:"badge_color"`
	IsActive    *bool   `json:"is_active"`
	BrandIDs    []int64 `json:"brand_ids"`
}

// KetentuanPaket: DP minimal per jamaah dan nominal komisi agen untuk semua paket di kategori ini
// (migrasi 170). nil = ikut bawaan brand; komisi 0 = sengaja tanpa komisi. Hanya dikirim di endpoint admin:
// daftar kategori publik membiarkannya nil sehingga field-nya tidak muncul.
// Booking Seat, batas hari, dan komisi pelunasan menyusul di migrasi 173 (ADR 0008), aturan kosong sama.
type KetentuanPaket struct {
	MinimalDP              *float64 `json:"minimal_dp,omitempty"`
	MinimalBookingSeat     *float64 `json:"minimal_booking_seat,omitempty"`
	BatasBookingSeatHari   *int     `json:"batas_booking_seat_hari,omitempty"`
	BatasPelunasanHari     *int     `json:"batas_pelunasan_hari,omitempty"`
	NominalKomisiLangsung  *float64 `json:"nominal_komisi_langsung,omitempty"`
	NominalKomisiPelunasan *float64 `json:"nominal_komisi_pelunasan,omitempty"`
	NominalBonusPembinaan  *float64 `json:"nominal_bonus_pembinaan,omitempty"`
}

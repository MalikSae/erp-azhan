package brand

import "time"

// Brand merepresentasikan satu baris di tabel brands.
type Brand struct {
	ID                     uint64    `json:"id"`
	KodeBrand              *string   `json:"kode_brand"`
	JamaahCounter          uint32    `json:"jamaah_counter"`
	Name                   string    `json:"name"`
	Domain                 *string   `json:"domain"`
	WhatsappNumber         *string   `json:"whatsapp_number"`
	Email                  *string   `json:"email"`
	Phone                  *string   `json:"phone"`
	Address                *string   `json:"address"`
	City                   *string   `json:"city"`
	Province               *string   `json:"province"`
	GmapsURL               *string   `json:"gmaps_url"`
	// JamKantor: jam kerja kantor (teks bebas), tampil di layar bayar tunai app.
	JamKantor              *string   `json:"jam_kantor"`
	Legalitas              *string   `json:"legalitas"`
	PPIUNumber             *string   `json:"ppiu_number"`
	PIHKNumber             *string   `json:"pihk_number"`
	Akreditasi             *string   `json:"akreditasi"`
	BankName               *string   `json:"bank_name"`
	BankAccountNumber      *string   `json:"bank_account_number"`
	BankAccountHolder      *string   `json:"bank_account_holder"`
	SocialFacebook         *string   `json:"social_facebook"`
	SocialInstagram        *string   `json:"social_instagram"`
	SocialTiktok           *string   `json:"social_tiktok"`
	SocialYoutube          *string   `json:"social_youtube"`
	LogoURL                *string   `json:"logo_url"`
	IconURL                *string   `json:"icon_url"`
	PrimaryColor           *string   `json:"primary_color"`
	MetaTitle              *string   `json:"meta_title"`
	MetaDescription        *string   `json:"meta_description"`
	OgImageURL             *string   `json:"og_image_url"`
	GoogleVerificationCode *string   `json:"google_verification_code"`
	MinimalDP              float64   `json:"minimal_dp"`
	MinimalBookingSeat     float64   `json:"minimal_booking_seat"`
	BatasPelunasanHari     int       `json:"batas_pelunasan_hari"`
	BatasBookingSeatHari   int       `json:"batas_booking_seat_hari"`
	KetentuanPembatalan    *string   `json:"ketentuan_pembatalan"`
	CashbackAlumni         float64   `json:"cashback_alumni"`
	BiayaPendaftaranAgen   float64   `json:"biaya_pendaftaran_agen"`
	UjrohClosing           float64   `json:"ujroh_closing"`
	UjrohPelunasan         float64   `json:"ujroh_pelunasan"`
	UjrohPembinaan         float64   `json:"ujroh_pembinaan"`
	UjrohRepeatBooking     float64   `json:"ujroh_repeat_booking"`
	SyaratKetentuanAgen    *string   `json:"syarat_ketentuan_agen"`
	// Konten halaman Jadi Agen di app (keputusan 14 November 2026): gambar rekrutmen, benefit (satu per baris),
	// dan draft MoU (HTML terbatas dari editor admin, seperti syarat_ketentuan_agen).
	GambarRekrutmenAgen    *string   `json:"gambar_rekrutmen_agen"`
	BenefitAgen            *string   `json:"benefit_agen"`
	MouAgen                *string   `json:"mou_agen"`
	NoWAAdminTravel        *string   `json:"no_wa_admin_travel"`
	PencairanHariProses    *int      `json:"pencairan_hari_proses"` // hari kerja proses pencairan; nil = tidak tampil ke agen
	CreatedAt              time.Time `json:"created_at"`
}

// CreateBrandRequest adalah payload untuk POST /api/admin/brands.
type CreateBrandRequest struct {
	KodeBrand              *string `json:"kode_brand"`
	Name                   string  `json:"name"`
	Domain                 *string `json:"domain"`
	WhatsappNumber         *string `json:"whatsapp_number"`
	Email                  *string `json:"email"`
	Phone                  *string `json:"phone"`
	Address                *string `json:"address"`
	City                   *string `json:"city"`
	Province               *string `json:"province"`
	GmapsURL               *string `json:"gmaps_url"`
	JamKantor              *string `json:"jam_kantor"`
	Legalitas              *string `json:"legalitas"`
	PPIUNumber             *string `json:"ppiu_number"`
	PIHKNumber             *string `json:"pihk_number"`
	Akreditasi             *string `json:"akreditasi"`
	BankName               *string `json:"bank_name"`
	BankAccountNumber      *string `json:"bank_account_number"`
	BankAccountHolder      *string `json:"bank_account_holder"`
	SocialFacebook         *string `json:"social_facebook"`
	SocialInstagram        *string `json:"social_instagram"`
	SocialTiktok           *string `json:"social_tiktok"`
	SocialYoutube          *string `json:"social_youtube"`
	LogoURL                *string `json:"logo_url"`
	IconURL                *string `json:"icon_url"`
	PrimaryColor           *string `json:"primary_color"`
	MetaTitle              *string `json:"meta_title"`
	MetaDescription        *string `json:"meta_description"`
	OgImageURL             *string `json:"og_image_url"`
	GoogleVerificationCode *string `json:"google_verification_code"`
	MinimalDP              float64 `json:"minimal_dp"`
	MinimalBookingSeat     float64 `json:"minimal_booking_seat"`
	BatasPelunasanHari     int     `json:"batas_pelunasan_hari"`
	BatasBookingSeatHari   int     `json:"batas_booking_seat_hari"`
	KetentuanPembatalan    *string `json:"ketentuan_pembatalan"`
	CashbackAlumni         float64 `json:"cashback_alumni"`
	BiayaPendaftaranAgen   float64 `json:"biaya_pendaftaran_agen"`
	UjrohClosing           float64 `json:"ujroh_closing"`
	UjrohPelunasan         float64 `json:"ujroh_pelunasan"`
	UjrohPembinaan         float64 `json:"ujroh_pembinaan"`
	UjrohRepeatBooking     float64 `json:"ujroh_repeat_booking"`
	SyaratKetentuanAgen    *string `json:"syarat_ketentuan_agen"`
	GambarRekrutmenAgen    *string `json:"gambar_rekrutmen_agen"`
	BenefitAgen            *string `json:"benefit_agen"`
	MouAgen                *string `json:"mou_agen"`
	NoWAAdminTravel        *string `json:"no_wa_admin_travel"`
	PencairanHariProses    *int    `json:"pencairan_hari_proses"` // hari kerja proses pencairan; nil = tidak tampil ke agen
}

// UpdateBrandRequest adalah payload untuk PUT /api/admin/brands/{id}.
type UpdateBrandRequest struct {
	KodeBrand              *string `json:"kode_brand"`
	Name                   string  `json:"name"`
	Domain                 *string `json:"domain"`
	WhatsappNumber         *string `json:"whatsapp_number"`
	Email                  *string `json:"email"`
	Phone                  *string `json:"phone"`
	Address                *string `json:"address"`
	City                   *string `json:"city"`
	Province               *string `json:"province"`
	GmapsURL               *string `json:"gmaps_url"`
	JamKantor              *string `json:"jam_kantor"`
	Legalitas              *string `json:"legalitas"`
	PPIUNumber             *string `json:"ppiu_number"`
	PIHKNumber             *string `json:"pihk_number"`
	Akreditasi             *string `json:"akreditasi"`
	BankName               *string `json:"bank_name"`
	BankAccountNumber      *string `json:"bank_account_number"`
	BankAccountHolder      *string `json:"bank_account_holder"`
	SocialFacebook         *string `json:"social_facebook"`
	SocialInstagram        *string `json:"social_instagram"`
	SocialTiktok           *string `json:"social_tiktok"`
	SocialYoutube          *string `json:"social_youtube"`
	LogoURL                *string `json:"logo_url"`
	IconURL                *string `json:"icon_url"`
	PrimaryColor           *string `json:"primary_color"`
	MetaTitle              *string `json:"meta_title"`
	MetaDescription        *string `json:"meta_description"`
	OgImageURL             *string `json:"og_image_url"`
	GoogleVerificationCode *string `json:"google_verification_code"`
	MinimalDP              float64 `json:"minimal_dp"`
	MinimalBookingSeat     float64 `json:"minimal_booking_seat"`
	BatasPelunasanHari     int     `json:"batas_pelunasan_hari"`
	BatasBookingSeatHari   int     `json:"batas_booking_seat_hari"`
	KetentuanPembatalan    *string `json:"ketentuan_pembatalan"`
	CashbackAlumni         float64 `json:"cashback_alumni"`
	BiayaPendaftaranAgen   float64 `json:"biaya_pendaftaran_agen"`
	UjrohClosing           float64 `json:"ujroh_closing"`
	UjrohPelunasan         float64 `json:"ujroh_pelunasan"`
	UjrohPembinaan         float64 `json:"ujroh_pembinaan"`
	UjrohRepeatBooking     float64 `json:"ujroh_repeat_booking"`
	SyaratKetentuanAgen    *string `json:"syarat_ketentuan_agen"`
	GambarRekrutmenAgen    *string `json:"gambar_rekrutmen_agen"`
	BenefitAgen            *string `json:"benefit_agen"`
	MouAgen                *string `json:"mou_agen"`
	NoWAAdminTravel        *string `json:"no_wa_admin_travel"`
	PencairanHariProses    *int    `json:"pencairan_hari_proses"` // hari kerja proses pencairan; nil = tidak tampil ke agen
}

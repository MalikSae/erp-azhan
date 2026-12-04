package schedule

import (
	"time"

	"erp-azhan/api/internal/benefit"
	"erp-azhan/api/internal/itinerary"
)

// CategoryRef menyimpan data relasi kategori paket.
type CategoryRef struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Slug       string  `json:"slug"`
	BadgeColor *string `json:"badge_color"`
}

// MaskapaiRef menyimpan data relasi maskapai.
type MaskapaiRef struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	LogoURL *string `json:"logo_url"`
}

// HotelRef menyimpan data relasi hotel.
type HotelRef struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	StarRating int     `json:"star_rating"`
	DistanceM  *int    `json:"distance_m"`
	PhotoURL   *string `json:"photo_url"`
	VideoURL   *string `json:"video_url"`
}

// TransitHotel menyimpan hotel transit beserta urutannya.
type TransitHotel struct {
	HotelID    int64   `json:"hotel_id"`
	Urutan     int     `json:"urutan"`
	Nama       string  `json:"nama"`
	Kota       string  `json:"kota"`
	StarRating int     `json:"star_rating"`
	PhotoURL   *string `json:"photo_url"`
	VideoURL   *string `json:"video_url"`
}

// Schedule merepresentasikan baris lengkap tabel schedules di database.
type Schedule struct {
	EffectiveMinimalDP float64 `json:"effective_minimal_dp"`
	// Ketentuan tahap bayar efektif (kategori, lalu brand; ADR 0008), untuk pilihan bayar web dan app.
	EffectiveMinimalBookingSeat   float64      `json:"effective_minimal_booking_seat"`
	EffectiveBatasBookingSeatHari int          `json:"effective_batas_booking_seat_hari"`
	EffectiveBatasPelunasanHari   int          `json:"effective_batas_pelunasan_hari"`
	ID                            int64        `json:"id"`
	BrandID                       int64        `json:"brand_id"`
	CategoryID                    *int64       `json:"category_id"`
	Category                      *CategoryRef `json:"category"`
	JourneyType                   string       `json:"journey_type"`
	JadwalNama                    string       `json:"jadwal_nama"`
	Status                        string       `json:"status"` // draft, published, archived
	Views                         int          `json:"views"`
	IsDirectFlight                bool         `json:"is_direct_flight"`
	SeatTotal                     int          `json:"seat_total"`
	SeatSisa                      int          `json:"seat_sisa"`
	// SeatTampil: angka scarcity yang diisi admin; nil = nonaktif. Hanya label publik.
	SeatTampil *int `json:"seat_tampil"`
	// SeatDipegang: seat yang dipegang booking; hanya diisi pada detail jadwal (form edit menghitung
	// sisa setelah ubah kuota dari angka ini, sama dengan server).
	SeatDipegang *int `json:"seat_dipegang,omitempty"`
	BookingCount int  `json:"booking_count"`
	// KomisiAktif: jumlah baris komisi aktif dari booking jadwal ini. Hanya diisi pada detail jadwal, untuk
	// peringatan saat tanggal berangkat diubah (ketersediaan komisi mengikuti tanggal berangkat).
	KomisiAktif int `json:"komisi_aktif"`
	// ItineraryKhusus: itinerary paket ini salinan pribadi (bukan master). Hanya diisi pada detail admin.
	ItineraryKhusus bool `json:"itinerary_khusus"`
	// BookingAktif: jumlah booking aktif (baru/dp/lunas) jadwal ini. Hanya diisi pada detail jadwal; form
	// memakainya untuk meminta alasan saat tanggal berangkat diubah.
	BookingAktif             int            `json:"booking_aktif"`
	MaskapaiID               *int64         `json:"maskapai_id"`
	Maskapai                 *MaskapaiRef   `json:"maskapai"`
	BerangkatTanggal         string         `json:"berangkat_tanggal"`
	BerangkatJam             string         `json:"berangkat_jam"`
	BerangkatKodePenerbangan string         `json:"berangkat_kode_penerbangan"`
	BerangkatBandaraAsal     string         `json:"berangkat_bandara_asal"`
	BerangkatBandaraTujuan   string         `json:"berangkat_bandara_tujuan"`
	PulangTanggal            string         `json:"pulang_tanggal"`
	PulangJam                string         `json:"pulang_jam"`
	PulangKodePenerbangan    string         `json:"pulang_kode_penerbangan"`
	PulangBandaraAsal        string         `json:"pulang_bandara_asal"`
	PulangBandaraTujuan      string         `json:"pulang_bandara_tujuan"`
	TransitBandara           string         `json:"transit_bandara"`
	HotelMekkahID            *int64         `json:"hotel_mekkah_id"`
	HotelMekkah              HotelRef       `json:"hotel_mekkah"`
	HotelMadinahID           *int64         `json:"hotel_madinah_id"`
	HotelMadinah             HotelRef       `json:"hotel_madinah"`
	TransitHotels            []TransitHotel `json:"transit_hotels"`
	// Benefits: highlight benefit paket, terurut sesuai pilihan admin; [] bila belum diisi.
	Benefits []benefit.Ref `json:"benefits"`
	// LokasiIDs: linked Jelajah Haramain places in admin order (inactive included); [] when none.
	LokasiIDs []int64 `json:"lokasi_ids"`
	// Lokasi: same places with name, city, photo and active flag, so the dashboard needs no haramain.manage.
	Lokasi      []LokasiAdmin `json:"lokasi"`
	HargaQuad   float64       `json:"harga_quad"`
	HargaTriple float64       `json:"harga_triple"`
	HargaDouble float64       `json:"harga_double"`
	HargaInfant *float64      `json:"harga_infant"`
	// MinimalDP dan dua nominal komisi: nilai kategori paket (nil = ikut brand), baca saja sejak migrasi 170.
	MinimalDP             *float64 `json:"minimal_dp"`
	NominalKomisiLangsung *float64 `json:"nominal_komisi_langsung"`
	NominalBonusPembinaan *float64 `json:"nominal_bonus_pembinaan"`
	// Nominal komisi efektif (kategori, lalu bawaan brand); nil = paket tidak ikut program.
	EffectiveKomisiLangsung *float64  `json:"effective_komisi_langsung"`
	EffectiveBonusPembinaan *float64  `json:"effective_bonus_pembinaan"`
	ItineraryID             *int64    `json:"itinerary_id"`
	IncludeItems            []string  `json:"include_items"`
	ExcludeItems            []string  `json:"exclude_items"`
	BrosurURL               string    `json:"brosur_url"`
	BrosurThumbURL          string    `json:"brosur_thumb_url"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

// PublicSchedule adalah response publik — field status TIDAK ditampilkan.
type PublicSchedule struct {
	EffectiveMinimalDP float64 `json:"effective_minimal_dp"`
	// Ketentuan tahap bayar efektif (kategori, lalu brand; ADR 0008), untuk pilihan bayar web dan app.
	EffectiveMinimalBookingSeat   float64      `json:"effective_minimal_booking_seat"`
	EffectiveBatasBookingSeatHari int          `json:"effective_batas_booking_seat_hari"`
	EffectiveBatasPelunasanHari   int          `json:"effective_batas_pelunasan_hari"`
	ID                            int64        `json:"id"`
	BrandID                       int64        `json:"brand_id"`
	CategoryID                    *int64       `json:"category_id"`
	Category                      *CategoryRef `json:"category"`
	JadwalNama                    string       `json:"jadwal_nama"`
	// Views: hitungan internal, tidak dikirim ke publik.
	Views          int  `json:"-"`
	IsDirectFlight bool `json:"is_direct_flight"`
	SeatTotal      int  `json:"seat_total"`
	SeatSisa       int  `json:"seat_sisa"`
	// SeatTampil: angka seat untuk tampilan publik, LEAST(seat_tampil, seat_sisa); sama dengan seat_sisa
	// bila scarcity nonaktif. Hanya label: logika booking tetap memakai seat_sisa.
	SeatTampil int `json:"seat_tampil"`
	// scarcityAktif: angka tampil lebih kecil dari sisa ril; label status menjadi Hampir penuh.
	scarcityAktif            bool
	Maskapai                 *MaskapaiRef   `json:"maskapai"`
	BerangkatTanggal         string         `json:"berangkat_tanggal"`
	BerangkatJam             string         `json:"berangkat_jam"`
	BerangkatKodePenerbangan string         `json:"berangkat_kode_penerbangan"`
	BerangkatBandaraAsal     string         `json:"berangkat_bandara_asal"`
	BerangkatBandaraTujuan   string         `json:"berangkat_bandara_tujuan"`
	PulangTanggal            string         `json:"pulang_tanggal"`
	PulangJam                string         `json:"pulang_jam"`
	PulangKodePenerbangan    string         `json:"pulang_kode_penerbangan"`
	PulangBandaraAsal        string         `json:"pulang_bandara_asal"`
	PulangBandaraTujuan      string         `json:"pulang_bandara_tujuan"`
	TransitBandara           string         `json:"transit_bandara"`
	HotelMekkah              HotelRef       `json:"hotel_mekkah"`
	HotelMadinah             HotelRef       `json:"hotel_madinah"`
	TransitHotels            []TransitHotel `json:"transit_hotels"`
	// Benefits: highlight benefit paket untuk web dan app publik, terurut; [] bila belum diisi.
	Benefits       []benefit.RefPublik `json:"benefits"`
	HargaQuad      float64             `json:"harga_quad"`
	HargaTriple    float64             `json:"harga_triple"`
	HargaDouble    float64             `json:"harga_double"`
	HargaInfant    *float64            `json:"harga_infant"`
	MinimalDP      *float64            `json:"minimal_dp"`
	ItineraryID    *int64              `json:"itinerary_id"`
	IncludeItems   []string            `json:"include_items"`
	ExcludeItems   []string            `json:"exclude_items"`
	BrosurURL      string              `json:"brosur_url"`
	BrosurThumbURL string              `json:"brosur_thumb_url"`
	CreatedAt      time.Time           `json:"created_at"`
	UpdatedAt      time.Time           `json:"updated_at"`
}

// ToPublic mengonversi Schedule admin ke PublicSchedule (tanpa field status).
func (s *Schedule) ToPublic() *PublicSchedule {
	return &PublicSchedule{
		EffectiveMinimalDP:            s.EffectiveMinimalDP,
		EffectiveMinimalBookingSeat:   s.EffectiveMinimalBookingSeat,
		EffectiveBatasBookingSeatHari: s.EffectiveBatasBookingSeatHari,
		EffectiveBatasPelunasanHari:   s.EffectiveBatasPelunasanHari,
		ID:                            s.ID,
		BrandID:                       s.BrandID,
		CategoryID:                    s.CategoryID,
		Category:                      s.Category,
		JadwalNama:                    s.JadwalNama,
		Views:                         s.Views,
		IsDirectFlight:                s.IsDirectFlight,
		SeatTotal:                     s.SeatTotal,
		SeatSisa:                      s.SeatSisa,
		SeatTampil:                    SeatTampilPublik(s.SeatTampil, s.SeatSisa),
		scarcityAktif:                 s.SeatTampil != nil && *s.SeatTampil < s.SeatSisa,
		Maskapai:                      s.Maskapai,
		BerangkatTanggal:              s.BerangkatTanggal,
		BerangkatJam:                  s.BerangkatJam,
		BerangkatKodePenerbangan:      s.BerangkatKodePenerbangan,
		BerangkatBandaraAsal:          s.BerangkatBandaraAsal,
		BerangkatBandaraTujuan:        s.BerangkatBandaraTujuan,
		PulangTanggal:                 s.PulangTanggal,
		PulangJam:                     s.PulangJam,
		PulangKodePenerbangan:         s.PulangKodePenerbangan,
		PulangBandaraAsal:             s.PulangBandaraAsal,
		PulangBandaraTujuan:           s.PulangBandaraTujuan,
		TransitBandara:                s.TransitBandara,
		HotelMekkah:                   s.HotelMekkah,
		HotelMadinah:                  s.HotelMadinah,
		TransitHotels:                 s.TransitHotels,
		Benefits:                      benefit.KePublik(s.Benefits),
		HargaQuad:                     s.HargaQuad,
		HargaTriple:                   s.HargaTriple,
		HargaDouble:                   s.HargaDouble,
		HargaInfant:                   s.HargaInfant,
		MinimalDP:                     s.MinimalDP,
		ItineraryID:                   s.ItineraryID,
		IncludeItems:                  s.IncludeItems,
		ExcludeItems:                  s.ExcludeItems,
		BrosurURL:                     s.BrosurURL,
		BrosurThumbURL:                s.BrosurThumbURL,
		CreatedAt:                     s.CreatedAt,
		UpdatedAt:                     s.UpdatedAt,
	}
}

// ScheduleListItem dipakai di ListSchedulesAdmin — ringkas.
type ScheduleListItem struct {
	ID               int64          `json:"id"`
	BrandID          int64          `json:"brand_id"`
	CategoryID       *int64         `json:"category_id"`
	Category         *CategoryRef   `json:"category"`
	JadwalNama       string         `json:"jadwal_nama"`
	Status           string         `json:"status"`
	Views            int            `json:"views"`
	IsDirectFlight   bool           `json:"is_direct_flight"`
	Maskapai         *MaskapaiRef   `json:"maskapai"`
	BerangkatTanggal string         `json:"berangkat_tanggal"`
	SeatTotal        int            `json:"seat_total"`
	SeatSisa         int            `json:"seat_sisa"`
	BookingCount     int            `json:"booking_count"`
	TransitHotels    []TransitHotel `json:"transit_hotels"`
	HargaQuad        float64        `json:"harga_quad"`
	HargaTriple      float64        `json:"harga_triple"`
	HargaDouble      float64        `json:"harga_double"`
	HargaInfant      *float64       `json:"harga_infant"`
}

// ─── Internal input struct (setelah validasi) ────────────────────────────────

// ScheduleInput adalah parameter yang sudah divalidasi, diteruskan ke repository.
type ScheduleInput struct {
	// AlasanUbahTanggal wajib bila tanggal berangkat diubah pada paket yang punya booking aktif.
	AlasanUbahTanggal string
	// ActorID: admin yang menyimpan, untuk riwayat perubahan tanggal.
	ActorID                  int64
	ExpectedSeatTotal        *int
	BrandID                  int64
	CategoryID               *int64
	Klasifikasi              *KlasifikasiInput // nil = klasifikasi tidak diubah
	JadwalNama               string
	Status                   string // draft, published, archived
	IsDirectFlight           bool
	SeatTotal                int
	SeatSisa                 int // sudah di-resolve (absent = SeatTotal)
	MaskapaiID               int64
	BerangkatTanggal         string
	BerangkatJam             string
	BerangkatKodePenerbangan string
	BerangkatBandaraAsal     string
	BerangkatBandaraTujuan   string
	PulangTanggal            string
	PulangJam                string
	PulangKodePenerbangan    string
	PulangBandaraAsal        string
	PulangBandaraTujuan      string
	TransitBandara           string
	HotelMekkahID            int64
	HotelMadinahID           int64
	TransitHotelIDs          []int64
	// BenefitIDs: nil berarti tautan benefit tidak diubah; daftar (boleh kosong) berarti diganti.
	BenefitIDs *[]int64
	// LokasiIDs: nil = locations unchanged; a list (may be empty) replaces them.
	LokasiIDs   *[]int64
	HargaQuad   float64
	HargaTriple float64
	HargaDouble float64
	HargaInfant *float64
	ItineraryID *int64
	// ItineraryKhusus: nil = tidak diubah; isi = simpan salinan pribadi paket dan tunjuk ke sana.
	ItineraryKhusus *itinerary.KhususRequest
	IncludeItems    []string
	ExcludeItems    []string
	BrosurURL       string
	BrosurThumbURL  string
}

// ─── Request structs ──────────────────────────────────────────────────────────

// CreateScheduleRequest adalah payload untuk POST /api/admin/schedules.
// SeatSisa pakai pointer untuk membedakan "tidak dikirim" (nil) vs "dikirim sebagai 0".
type CreateScheduleRequest struct {
	AlasanUbahTanggal        string  `json:"alasan_ubah_tanggal"` // hanya dipakai saat update
	ExpectedSeatTotal        *int    `json:"expected_seat_total"`
	BrandID                  *int64  `json:"brand_id"` // Opsional bagi admin biasa, Wajib bagi Super Admin
	CategoryID               *int64  `json:"category_id"`
	JourneyType              string  `json:"journey_type"` // kosong = klasifikasi tidak diubah (paket baru: umroh)
	JadwalNama               string  `json:"jadwal_nama"`
	Status                   string  `json:"status"`
	IsDirectFlight           bool    `json:"is_direct_flight"`
	SeatTotal                int     `json:"seat_total"`
	SeatSisa                 *int    `json:"seat_sisa"`
	MaskapaiID               int64   `json:"maskapai_id"`
	BerangkatTanggal         string  `json:"berangkat_tanggal"`
	BerangkatJam             string  `json:"berangkat_jam"`
	BerangkatKodePenerbangan string  `json:"berangkat_kode_penerbangan"`
	BerangkatBandaraAsal     string  `json:"berangkat_bandara_asal"`
	BerangkatBandaraTujuan   string  `json:"berangkat_bandara_tujuan"`
	PulangTanggal            string  `json:"pulang_tanggal"`
	PulangJam                string  `json:"pulang_jam"`
	PulangKodePenerbangan    string  `json:"pulang_kode_penerbangan"`
	PulangBandaraAsal        string  `json:"pulang_bandara_asal"`
	PulangBandaraTujuan      string  `json:"pulang_bandara_tujuan"`
	TransitBandara           string  `json:"transit_bandara"`
	HotelMekkahID            int64   `json:"hotel_mekkah_id"`
	HotelMadinahID           int64   `json:"hotel_madinah_id"`
	TransitHotelIDs          []int64 `json:"transit_hotel_ids"`
	// BenefitIDs: highlight benefit terurut. Kunci tidak dikirim = tautan lama dipertahankan.
	BenefitIDs *[]int64 `json:"benefit_ids"`
	// LokasiIDs: ordered Jelajah Haramain place ids. Absent or null = unchanged on update.
	LokasiIDs   *[]int64 `json:"lokasi_ids"`
	HargaQuad   float64  `json:"harga_quad"`
	HargaTriple float64  `json:"harga_triple"`
	HargaDouble float64  `json:"harga_double"`
	HargaInfant *float64 `json:"harga_infant"`
	ItineraryID *int64   `json:"itinerary_id"`
	// ItineraryKhusus: absent or null = unchanged; object = private itinerary copy of this paket.
	ItineraryKhusus *itinerary.KhususRequest `json:"itinerary_khusus"`
	IncludeItems    []string                 `json:"include_items"`
	ExcludeItems    []string                 `json:"exclude_items"`
	BrosurURL       string                   `json:"brosur_url"`
	BrosurThumbURL  string                   `json:"brosur_thumb_url"`
}

// UpdateScheduleRequest memiliki struktur yang sama persis dengan Create.
type UpdateScheduleRequest = CreateScheduleRequest

// UpdateStatusRequest adalah payload untuk PUT /api/admin/schedules/{id}/status.
type UpdateStatusRequest struct {
	Status string `json:"status"`
}

// SeatAdjustment adalah satu baris riwayat penyesuaian sisa seat manual.
type SeatAdjustment struct {
	ID         int64     `json:"id"`
	Jenis      string    `json:"jenis"` // kuota (sisa sebelum/sesudah ubah kuota) | tampil (0 = nonaktif) | samakan (sisa sebelum/sesudah disamakan)
	SeatBefore int       `json:"seat_before"`
	SeatAfter  int       `json:"seat_after"`
	Reason     string    `json:"reason"`
	AdminEmail *string   `json:"admin_email"`
	CreatedAt  time.Time `json:"created_at"`
}

// SeatOverview merangkum seat sebuah paket. Tidak ada booking di luar sistem, jadi sisa seat yang
// sah selalu SeatSesuaiBooking = seat_total − seat_dialokasikan; SeatCocok false menandai selisih
// (bug atau data lama) yang bisa diperbaiki lewat POST /schedules/{id}/seat/samakan.
type SeatOverview struct {
	SeatTotal         int              `json:"seat_total"`
	SeatSisa          int              `json:"seat_sisa"`
	SeatDialokasikan  int              `json:"seat_dialokasikan"`
	SeatSesuaiBooking int              `json:"seat_sesuai_booking"`
	SeatCocok         bool             `json:"seat_cocok"`
	SeatTampil        *int             `json:"seat_tampil"`
	Adjustments       []SeatAdjustment `json:"adjustments"`
}

// UpdateSeatTampilRequest adalah payload untuk PUT /api/admin/schedules/{id}/seat-tampil.
// SeatTampil nil = scarcity dimatikan.
type UpdateSeatTampilRequest struct {
	SeatTampil *int `json:"seat_tampil"`
}

// SeatTampilPublik mengembalikan angka seat untuk publik: LEAST(seatTampil, seatSisa), atau seatSisa bila nonaktif.
func SeatTampilPublik(seatTampil *int, seatSisa int) int {
	if seatTampil != nil && *seatTampil < seatSisa {
		return *seatTampil
	}
	return seatSisa
}

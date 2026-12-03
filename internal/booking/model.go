package booking

import (
	"time"

	"erp-azhan/api/internal/tahapan"
)

// ─── Response structs ─────────────────────────────────────────────────────────

// BookingDiscount adalah detail diskon pada booking.
type BookingDiscount struct {
	ID        int64     `json:"id"`
	BookingID int64     `json:"booking_id"`
	Nama      string    `json:"nama"`
	Nominal   float64   `json:"nominal"`
	CreatedAt time.Time `json:"created_at"`
}

// BookingLayanan adalah biaya layanan tambahan pada booking (migrasi 165), mis. kereta cepat.
type BookingLayanan struct {
	ID             int64     `json:"id"`
	BookingID      int64     `json:"booking_id"`
	Nama           string    `json:"nama"`
	Nominal        float64   `json:"nominal"`
	DibuatOlehNama string    `json:"dibuat_oleh_nama"`
	CreatedAt      time.Time `json:"created_at"`
}

// BookingPax adalah detail penumpang (pax) pada booking.
type BookingPax struct {
	ID                       int64   `json:"id"`
	BookingID                int64   `json:"booking_id"`
	JamaahID                 int64   `json:"jamaah_id"`
	NamaJamaah               string  `json:"nama_jamaah,omitempty"`
	PaxType                  string  `json:"pax_type"`
	RoomType                 *string `json:"room_type"`
	HargaPax                 float64 `json:"harga_pax"`
	CountsForSeat            bool    `json:"counts_for_seat"`
	PaxStatus                string  `json:"pax_status"`
	// ProgressPaspor: dokumen paspor sudah disetujui admin. PasporTerunggah: berkas paspor ada, apa pun statusnya.
	ProgressPaspor           bool    `json:"progress_paspor"`
	PasporTerunggah          bool    `json:"paspor_terunggah"`
	ProgressVisa             bool    `json:"progress_visa"`
	ProgressSiskopatuh       bool    `json:"progress_siskopatuh"`
	ProgressManasik          bool    `json:"progress_manasik"`
	ProgressVaksinMeningitis bool    `json:"progress_vaksin_meningitis"`
	PerlengkapanStatus       string  `json:"perlengkapan_status"`
	PerlengkapanTanggal      *string `json:"perlengkapan_tanggal"`
	// Log pengajuan dan penerimaan perlengkapan (migrasi 141), waktu "YYYY-MM-DD HH:MM" WIB server.
	PerlengkapanMetode         *string `json:"perlengkapan_metode"`
	PerlengkapanDiajukanAt     *string `json:"perlengkapan_diajukan_at"`
	PerlengkapanDiserahkanAt   *string `json:"perlengkapan_diserahkan_at"`
	PerlengkapanDiserahkanNama *string `json:"perlengkapan_diserahkan_nama"`
	PerlengkapanDiterimaAt     *string `json:"perlengkapan_diterima_at"`
	PerlengkapanDiterimaOleh   *string `json:"perlengkapan_diterima_oleh"`
	// Tahapan umroh pax ini (urutan dan status sama dengan yang dilihat jamaah); diisi di detail booking.
	Tahapan   []tahapan.Tahap `json:"tahapan,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// Booking adalah response lengkap admin — JOIN nama jamaah + jadwal_nama schedule + primary pax.
// Pemesan adalah pemilik akun yang membuat booking. Ikut dibaca dari bookings.pemesan_ikut:
// false = memesankan untuk orang lain, nil = tidak tercatat (booking sebelum migrasi 134).
type Pemesan struct {
	ID int64 `json:"id"`
	// KodeReferral terisi bila pemesan agen (aktif atau nonaktif).
	KodeReferral *string `json:"kode_referral"`
	Nama         string  `json:"nama_lengkap"`
	NoHP         string  `json:"no_hp"`
	Email        string  `json:"email"`
	Ikut         *bool   `json:"ikut_berangkat"`
}

type Booking struct {
	ID                int64    `json:"id"`
	IDBooking         *string  `json:"id_booking"`
	ScheduleID        int64    `json:"schedule_id"`
	BrandID           int64    `json:"brand_id"`
	JadwalNama        string   `json:"jadwal_nama"`
	BerangkatTanggal  *string  `json:"berangkat_tanggal"`
	ItineraryID       *int64   `json:"itinerary_id,omitempty"`
	PicJamaahID       *int64   `json:"pic_jamaah_id"`
	JamaahID          *int64   `json:"jamaah_id"` // alias untuk kompatibilitas endpoint/frontend
	NamaJamaah        *string  `json:"nama_jamaah"`
	RoomType          *string  `json:"room_type"`         // dari primary pax
	PaxCount          int      `json:"pax_count"`         // jumlah pax aktif total
	RegularPaxCount   int      `json:"regular_pax_count"` // jumlah pax reguler
	InfantPaxCount    int      `json:"infant_pax_count"`  // jumlah pax infant
	SeatCount         int      `json:"seat_count"`        // jumlah kursi yang dicadangkan
	HargaDasar        *float64 `json:"harga_dasar"`       // dari primary pax
	Status            string   `json:"status"`
	IsSeatBlocked     bool     `json:"is_seat_blocked"`
	SeatHoldExpiresAt *string  `json:"seat_hold_expires_at,omitempty"`
	TotalHarga        *float64 `json:"total_harga"`
	// TotalDibayar = pembayaran terkonfirmasi; TotalRefund = dana yang sudah
	// dikembalikan. PerluRefund: booking batal dengan dana belum dikembalikan penuh.
	TotalDibayar float64 `json:"total_dibayar"`
	TotalRefund  float64 `json:"total_refund"`
	PerluRefund  bool    `json:"perlu_refund"`
	// Tenggat tahap bayar (ADR 0008, YYYY-MM-DD; kosong pada booking lama tanpa snapshot). LewatTenggat: booking admin
	// yang tenggatnya lewat dan belum memenuhi tahapnya (antrean lonceng, tidak batal otomatis).
	TenggatBookingSeat string `json:"tenggat_booking_seat"`
	TenggatPelunasan   string `json:"tenggat_pelunasan"`
	LewatTenggat       bool   `json:"lewat_tenggat"`
	// ProgressPaspor dihitung dinamis dari dokumen_jamaah: true hanya bila paspor sudah disetujui admin
	ProgressPaspor           bool              `json:"progress_paspor"`
	ProgressVisa             bool              `json:"progress_visa"`
	ProgressTiket            bool              `json:"progress_tiket"`
	ProgressHotel            bool              `json:"progress_hotel"`
	ProgressLandArrangement  bool              `json:"progress_land_arrangement"`
	ProgressManasik          bool              `json:"progress_manasik"`
	ProgressSiskopatuh       bool              `json:"progress_siskopatuh"`
	ProgressVaksinMeningitis bool              `json:"progress_vaksin_meningitis"`
	SiapBerangkat            bool              `json:"siap_berangkat"`
	Pax                      []BookingPax      `json:"pax"`
	Layanan                  []BookingLayanan  `json:"layanan"`
	Discounts                []BookingDiscount `json:"discounts"`
	// Pemesan: akun pelanggan yang memesan lewat situs publik (nil untuk booking dari ERP/agen).
	Pemesan   *Pemesan  `json:"pemesan,omitempty"`
	CreatedBy *int64    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// ─── Request structs ──────────────────────────────────────────────────────────

// CreateBookingPaxItem adalah item pax dalam request pembuatan booking.
type CreateBookingPaxItem struct {
	JamaahID int64   `json:"jamaah_id"`
	PaxType  string  `json:"pax_type"`  // "reguler" | "infant"
	RoomType *string `json:"room_type"` // "Quad" | "Triple" | "Double" | null
}

// CreateBookingRequest adalah payload untuk POST /api/admin/bookings.
type CreateBookingRequest struct {
	ScheduleID  int64                  `json:"schedule_id"`
	PicJamaahID int64                  `json:"pic_jamaah_id"`
	JamaahID    int64                  `json:"jamaah_id,omitempty"` // fallback backward-compatibility
	Pax         []CreateBookingPaxItem `json:"pax"`
}

// CreateDraftBookingRequest adalah payload untuk POST dan PUT /api/admin/bookings/draft.
type CreateDraftBookingRequest struct {
	ScheduleID  int64                  `json:"schedule_id"`
	PicJamaahID *int64                 `json:"pic_jamaah_id"`
	Pax         []CreateBookingPaxItem `json:"pax"`
}

// UpdateBookingStatusRequest adalah payload untuk PUT /api/admin/bookings/{id}/status.
type UpdateBookingStatusRequest struct {
	Status string `json:"status"`
}

type SeatBlockRequest struct {
	ExpiresAt *string `json:"expires_at,omitempty"`
}

// UpdatePaxRoomTypeRequest adalah payload untuk PUT /api/admin/bookings/{id}/pax/{pax_id}/room-type.
type UpdatePaxRoomTypeRequest struct {
	RoomType string `json:"room_type"`
}

// AddBookingDiscountRequest adalah payload untuk POST /api/admin/bookings/{id}/discounts.
type AddBookingDiscountRequest struct {
	Nama    string  `json:"nama"`
	Nominal float64 `json:"nominal"`
}

// AddBookingLayananRequest adalah payload untuk POST /api/admin/bookings/{id}/layanan.
type AddBookingLayananRequest struct {
	Nama    string  `json:"nama"`
	Nominal float64 `json:"nominal"`
}

// DailyBrandPax merepresentasikan agregasi pendaftaran pax harian per brand.
type DailyBrandPax struct {
	Date     string `json:"date"`
	BrandID  int64  `json:"brand_id"`
	PaxCount int    `json:"pax_count"`
}

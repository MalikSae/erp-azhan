package brand

import (
	"context"
	"encoding/json"

	"errors"
	"io"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"
)

var hexColorRegex = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)
var domainRegex = regexp.MustCompile(`(?i)^[a-z0-9.-]+$`)

type Handler struct {
	repo *Repository
	// aktivasiJamaah: rute Aktivasi Akun Jamaah menyala (AKTIVASI_JAMAAH_AKTIF). Dikirim ke klien publik supaya
	// tautan Aktivasi Akun hanya tampil bila bisa dipakai.
	aktivasiJamaah bool
	// cekKategori: pemeriksaan urutan tahap bayar kategori milik brand (modul kategori), diisi main.
	cekKategori func(ctx context.Context, brandID uint64, nilai shared.NilaiTahapBayar) (string, error)
}

// SetCekKategori memasang pemeriksaan tahap bayar kategori (category.Repository.TahapBayarBentrokBrand).
func (h *Handler) SetCekKategori(cek func(ctx context.Context, brandID uint64, nilai shared.NilaiTahapBayar) (string, error)) {
	h.cekKategori = cek
}

func NewHandler(repo *Repository) *Handler {
	return &Handler{repo: repo}
}

// SetAktivasiJamaah mencatat apakah Aktivasi Akun Jamaah menyala (diisi main dari konfigurasi aktivasi).
func (h *Handler) SetAktivasiJamaah(aktif bool) { h.aktivasiJamaah = aktif }

func sanitizeString(s *string) *string {
	if s == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func (h *Handler) ListBrands(w http.ResponseWriter, r *http.Request) {
	brands, err := h.repo.List(r.Context())
	if err != nil {
		log.Printf("[ERROR] brand: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal mengambil data brands.")
		return
	}
	// Admin yang terikat satu brand hanya melihat brand-nya sendiri.
	if scoped := identity.GetBrandID(r.Context()); scoped != nil {
		own := make([]Brand, 0, 1)
		for _, b := range brands {
			if int64(b.ID) == *scoped {
				own = append(own, b)
			}
		}
		brands = own
	}
	shared.WriteJSON(w, http.StatusOK, brands)
}

// BrandOption adalah data ringkas brand untuk dropdown, label, dan nilai bawaan di form paket.
type BrandOption struct {
	ID                   uint64  `json:"id"`
	KodeBrand            *string `json:"kode_brand"`
	Name                 string  `json:"name"`
	LogoURL              *string `json:"logo_url"`
	IconURL              *string `json:"icon_url"`
	PrimaryColor         *string `json:"primary_color"`
	MinimalDP            float64 `json:"minimal_dp"`
	MinimalBookingSeat   float64 `json:"minimal_booking_seat"`
	BatasBookingSeatHari int     `json:"batas_booking_seat_hari"`
	BatasPelunasanHari   int     `json:"batas_pelunasan_hari"`
	UjrohClosing         float64 `json:"ujroh_closing"`
	UjrohPelunasan       float64 `json:"ujroh_pelunasan"`
	UjrohPembinaan       float64 `json:"ujroh_pembinaan"`
}

// ListBrandOptions GET /api/admin/brands/options. Terbuka untuk semua admin yang login, tanpa brand.view:
// halaman paket, kategori, dan booking butuh nama brand walau perannya tidak boleh membuka pengaturan
// brand (audit menu Paket T-02). Hanya data ringkas; admin yang terikat satu brand hanya melihat brand-nya.
func (h *Handler) ListBrandOptions(w http.ResponseWriter, r *http.Request) {
	brands, err := h.repo.List(r.Context())
	if err != nil {
		log.Printf("[ERROR] brand: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal mengambil data brands.")
		return
	}
	scoped := identity.GetBrandID(r.Context())
	out := make([]BrandOption, 0, len(brands))
	for _, b := range brands {
		if scoped != nil && int64(b.ID) != *scoped {
			continue
		}
		out = append(out, BrandOption{
			ID: b.ID, KodeBrand: b.KodeBrand, Name: b.Name, LogoURL: b.LogoURL, IconURL: b.IconURL,
			PrimaryColor: b.PrimaryColor, MinimalDP: b.MinimalDP, MinimalBookingSeat: b.MinimalBookingSeat,
			BatasBookingSeatHari: b.BatasBookingSeatHari, BatasPelunasanHari: b.BatasPelunasanHari,
			UjrohClosing: b.UjrohClosing, UjrohPelunasan: b.UjrohPelunasan, UjrohPembinaan: b.UjrohPembinaan,
		})
	}
	shared.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) GetBrand(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		shared.WriteError(w, http.StatusBadRequest, "ID tidak valid.")
		return
	}

	if scoped := identity.GetBrandID(r.Context()); scoped != nil && int64(id) != *scoped {
		shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
		return
	}

	b, err := h.repo.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
			return
		}
		shared.WriteError(w, http.StatusInternalServerError, "Gagal mengambil data brand.")
		return
	}

	shared.WriteJSON(w, http.StatusOK, b)
}

func (h *Handler) CreateBrand(w http.ResponseWriter, r *http.Request) {
	// Brand baru hanya dibuat pengguna Holding; izin brand.edit saja tidak cukup bagi pengguna ber-brand.
	if identity.GetBrandID(r.Context()) != nil {
		shared.WriteError(w, http.StatusForbidden, "Hanya pengguna Holding yang dapat membuat brand.")
		return
	}
	var req CreateBrandRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}

	if req.MinimalDP < 0 {
		shared.WriteError(w, http.StatusBadRequest, "Minimal DP tidak boleh negatif.")
		return
	}
	if req.CashbackAlumni < 0 {
		shared.WriteError(w, http.StatusBadRequest, "Cashback alumni tidak boleh negatif.")
		return
	}
	if req.UjrohClosing < 0 || req.UjrohPelunasan < 0 || req.UjrohPembinaan < 0 || req.UjrohRepeatBooking < 0 {
		shared.WriteError(w, http.StatusBadRequest, "Nominal ujroh tidak boleh negatif.")
		return
	}
	if !semuaRupiahBulat(req.MinimalDP, req.MinimalBookingSeat, req.CashbackAlumni, req.UjrohClosing, req.UjrohPelunasan, req.UjrohPembinaan, req.UjrohRepeatBooking) {
		shared.WriteError(w, http.StatusBadRequest, pesanNominalBulat)
		return
	}
	req.SyaratKetentuanAgen = sanitizeString(req.SyaratKetentuanAgen)
	if !rapikanKontenAgen(w, &req.SyaratKetentuanAgen, &req.GambarRekrutmenAgen, &req.BenefitAgen, &req.MouAgen) {
		return
	}
	if req.BatasPelunasanHari == 0 {
		req.BatasPelunasanHari = 30
	}
	if req.BatasPelunasanHari < 1 || req.BatasPelunasanHari > 365 {
		shared.WriteError(w, http.StatusBadRequest, "Batas pelunasan harus antara 1 dan 365.")
		return
	}
	if !validasiTahapBayar(w, req.MinimalDP, &req.MinimalBookingSeat, req.BatasPelunasanHari, &req.BatasBookingSeatHari) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		shared.WriteError(w, http.StatusBadRequest, "Name wajib diisi.")
		return
	}

	if req.KodeBrand != nil {
		kb := strings.ToUpper(strings.TrimSpace(*req.KodeBrand))
		if kb != "" {
			if len(kb) != 2 {
				shared.WriteError(w, http.StatusBadRequest, "Kode brand harus persis 2 karakter.")
				return
			}
			existing, err := h.repo.GetByKodeBrand(r.Context(), kb)
			if err != nil {
				log.Printf("[ERROR] brand: %v", err)
				shared.WriteError(w, http.StatusInternalServerError, "Gagal mengecek kode brand.")
				return
			}
			if existing != nil {
				shared.WriteError(w, http.StatusConflict, "Kode brand sudah digunakan oleh brand lain.")
				return
			}
			req.KodeBrand = &kb
		} else {
			req.KodeBrand = nil
		}
	}

	if req.PrimaryColor != nil && *req.PrimaryColor != "" {
		if !hexColorRegex.MatchString(*req.PrimaryColor) {
			shared.WriteError(w, http.StatusBadRequest, "Warna utama harus berformat hex.")
			return
		}
	}

	if req.Domain != nil {
		domainVal := strings.TrimSpace(strings.ToLower(*req.Domain))
		if domainVal != "" {
			if !domainRegex.MatchString(domainVal) {
				shared.WriteError(w, http.StatusBadRequest, "Format domain tidak valid.")
				return
			}
			existing, err := h.repo.GetByDomain(r.Context(), domainVal)
			if err != nil {
				log.Printf("[ERROR] brand: %v", err)
				shared.WriteError(w, http.StatusInternalServerError, "Gagal mengecek domain.")
				return
			}
			if existing != nil {
				shared.WriteError(w, http.StatusConflict, "Domain sudah dipakai brand lain.")
				return
			}
			req.Domain = &domainVal
		} else {
			req.Domain = nil
		}
	}

	req.WhatsappNumber = sanitizeString(req.WhatsappNumber)
	req.Email = sanitizeString(req.Email)
	req.Phone = sanitizeString(req.Phone)
	req.Address = sanitizeString(req.Address)
	req.City = sanitizeString(req.City)
	req.Province = sanitizeString(req.Province)
	req.GmapsURL = sanitizeString(req.GmapsURL)
	req.JamKantor = sanitizeString(req.JamKantor)
	if req.JamKantor != nil && utf8.RuneCountInString(*req.JamKantor) > 100 {
		shared.WriteError(w, http.StatusBadRequest, "Jam kantor maksimal 100 karakter.")
		return
	}
	req.Legalitas = sanitizeString(req.Legalitas)
	req.PPIUNumber = sanitizeString(req.PPIUNumber)
	req.PIHKNumber = sanitizeString(req.PIHKNumber)
	req.Akreditasi = sanitizeString(req.Akreditasi)
	req.BankName = sanitizeString(req.BankName)
	req.BankAccountNumber = sanitizeString(req.BankAccountNumber)
	req.BankAccountHolder = sanitizeString(req.BankAccountHolder)
	req.SocialFacebook = sanitizeString(req.SocialFacebook)
	req.SocialInstagram = sanitizeString(req.SocialInstagram)
	req.SocialTiktok = sanitizeString(req.SocialTiktok)
	req.SocialYoutube = sanitizeString(req.SocialYoutube)
	req.LogoURL = sanitizeString(req.LogoURL)
	req.IconURL = sanitizeString(req.IconURL)
	req.PrimaryColor = sanitizeString(req.PrimaryColor)
	req.MetaTitle = sanitizeString(req.MetaTitle)
	req.MetaDescription = sanitizeString(req.MetaDescription)
	req.OgImageURL = sanitizeString(req.OgImageURL)
	req.GoogleVerificationCode = sanitizeString(req.GoogleVerificationCode)
	if !normalizeAgenSettings(w, &req.BiayaPendaftaranAgen, &req.NoWAAdminTravel, req.PencairanHariProses) {
		return
	}

	b, err := h.repo.Create(r.Context(), req)
	if err != nil {
		log.Printf("[ERROR] brand: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal membuat brand.")
		return
	}

	shared.WriteJSON(w, http.StatusCreated, b)
}

func (h *Handler) UpdateBrand(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		shared.WriteError(w, http.StatusBadRequest, "ID tidak valid.")
		return
	}
	// Pengguna ber-brand hanya boleh mengubah brand-nya sendiri, sama dengan aturan baca di GetBrand.
	if scoped := identity.GetBrandID(r.Context()); scoped != nil && int64(id) != *scoped {
		shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
		return
	}

	badan, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maksBadanBrand))
	if err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	var req UpdateBrandRequest
	if err := json.Unmarshal(badan, &req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	// Nominal yang tidak dikirim berarti tidak diubah (keputusan 11 November 2026). Dulu field yang
	// terlewat tersimpan 0, sehingga satu permintaan yang kurang lengkap menghapus komisi bawaan brand.
	lama, err := h.repo.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
			return
		}
		log.Printf("[ERROR] brand.Update baca brand: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal mengambil brand.")
		return
	}
	if err := pertahankanNominalKosong(badan, &req, lama); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}

	if req.MinimalDP < 0 {
		shared.WriteError(w, http.StatusBadRequest, "Minimal DP tidak boleh negatif.")
		return
	}
	if req.CashbackAlumni < 0 {
		shared.WriteError(w, http.StatusBadRequest, "Cashback alumni tidak boleh negatif.")
		return
	}
	if req.UjrohClosing < 0 || req.UjrohPelunasan < 0 || req.UjrohPembinaan < 0 || req.UjrohRepeatBooking < 0 {
		shared.WriteError(w, http.StatusBadRequest, "Nominal ujroh tidak boleh negatif.")
		return
	}
	if !semuaRupiahBulat(req.MinimalDP, req.MinimalBookingSeat, req.CashbackAlumni, req.UjrohClosing, req.UjrohPelunasan, req.UjrohPembinaan, req.UjrohRepeatBooking) {
		shared.WriteError(w, http.StatusBadRequest, pesanNominalBulat)
		return
	}
	req.SyaratKetentuanAgen = sanitizeString(req.SyaratKetentuanAgen)
	if !rapikanKontenAgen(w, &req.SyaratKetentuanAgen, &req.GambarRekrutmenAgen, &req.BenefitAgen, &req.MouAgen) {
		return
	}
	if req.BatasPelunasanHari == 0 {
		req.BatasPelunasanHari = 30
	}
	if req.BatasPelunasanHari < 1 || req.BatasPelunasanHari > 365 {
		shared.WriteError(w, http.StatusBadRequest, "Batas pelunasan harus antara 1 dan 365.")
		return
	}
	if !validasiTahapBayar(w, req.MinimalDP, &req.MinimalBookingSeat, req.BatasPelunasanHari, &req.BatasBookingSeatHari) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		shared.WriteError(w, http.StatusBadRequest, "Name wajib diisi.")
		return
	}

	if req.KodeBrand != nil {
		kb := strings.ToUpper(strings.TrimSpace(*req.KodeBrand))
		if kb != "" {
			if len(kb) != 2 {
				shared.WriteError(w, http.StatusBadRequest, "Kode brand harus persis 2 karakter.")
				return
			}
			existing, err := h.repo.GetByKodeBrand(r.Context(), kb)
			if err != nil {
				log.Printf("[ERROR] brand: %v", err)
				shared.WriteError(w, http.StatusInternalServerError, "Gagal mengecek kode brand.")
				return
			}
			if existing != nil && existing.ID != id {
				shared.WriteError(w, http.StatusConflict, "Kode brand sudah digunakan oleh brand lain.")
				return
			}
			req.KodeBrand = &kb
		} else {
			req.KodeBrand = nil
		}
	}

	if req.PrimaryColor != nil && *req.PrimaryColor != "" {
		if !hexColorRegex.MatchString(*req.PrimaryColor) {
			shared.WriteError(w, http.StatusBadRequest, "Warna utama harus berformat hex.")
			return
		}
	}

	if req.Domain != nil {
		domainVal := strings.TrimSpace(strings.ToLower(*req.Domain))
		if domainVal != "" {
			if !domainRegex.MatchString(domainVal) {
				shared.WriteError(w, http.StatusBadRequest, "Format domain tidak valid.")
				return
			}
			existing, err := h.repo.GetByDomain(r.Context(), domainVal)
			if err != nil {
				log.Printf("[ERROR] brand: %v", err)
				shared.WriteError(w, http.StatusInternalServerError, "Gagal mengecek domain.")
				return
			}
			if existing != nil && existing.ID != id {
				shared.WriteError(w, http.StatusConflict, "Domain sudah dipakai brand lain.")
				return
			}
			req.Domain = &domainVal
		} else {
			req.Domain = nil
		}
	}

	req.WhatsappNumber = sanitizeString(req.WhatsappNumber)
	req.Email = sanitizeString(req.Email)
	req.Phone = sanitizeString(req.Phone)
	req.Address = sanitizeString(req.Address)
	req.City = sanitizeString(req.City)
	req.Province = sanitizeString(req.Province)
	req.GmapsURL = sanitizeString(req.GmapsURL)
	req.JamKantor = sanitizeString(req.JamKantor)
	if req.JamKantor != nil && utf8.RuneCountInString(*req.JamKantor) > 100 {
		shared.WriteError(w, http.StatusBadRequest, "Jam kantor maksimal 100 karakter.")
		return
	}
	req.Legalitas = sanitizeString(req.Legalitas)
	req.PPIUNumber = sanitizeString(req.PPIUNumber)
	req.PIHKNumber = sanitizeString(req.PIHKNumber)
	req.Akreditasi = sanitizeString(req.Akreditasi)
	req.BankName = sanitizeString(req.BankName)
	req.BankAccountNumber = sanitizeString(req.BankAccountNumber)
	req.BankAccountHolder = sanitizeString(req.BankAccountHolder)
	req.SocialFacebook = sanitizeString(req.SocialFacebook)
	req.SocialInstagram = sanitizeString(req.SocialInstagram)
	req.SocialTiktok = sanitizeString(req.SocialTiktok)
	req.SocialYoutube = sanitizeString(req.SocialYoutube)
	req.LogoURL = sanitizeString(req.LogoURL)
	req.IconURL = sanitizeString(req.IconURL)
	req.PrimaryColor = sanitizeString(req.PrimaryColor)
	req.MetaTitle = sanitizeString(req.MetaTitle)
	req.MetaDescription = sanitizeString(req.MetaDescription)
	req.OgImageURL = sanitizeString(req.OgImageURL)
	req.GoogleVerificationCode = sanitizeString(req.GoogleVerificationCode)
	if !normalizeAgenSettings(w, &req.BiayaPendaftaranAgen, &req.NoWAAdminTravel, req.PencairanHariProses) {
		return
	}

	validDP, dpErr := h.repo.ValidateMinimalDP(r.Context(), id, req.MinimalDP)
	if dpErr != nil {
		log.Printf("[ERROR] brand: %v", dpErr)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memeriksa DP paket.")
		return
	}
	if !validDP {
		shared.WriteError(w, http.StatusBadRequest, "DP brand melebihi harga paket yang mengikuti DP brand.")
		return
	}
	if h.cekKategori != nil {
		nilai := shared.NilaiTahapBayar{DP: req.MinimalDP, BookingSeat: req.MinimalBookingSeat,
			BatasBookingSeatHari: req.BatasBookingSeatHari, BatasPelunasanHari: req.BatasPelunasanHari}
		if pesan, err := h.cekKategori(r.Context(), id, nilai); err != nil {
			log.Printf("[ERROR] brand: %v", err)
			shared.WriteError(w, http.StatusInternalServerError, "Gagal memeriksa ketentuan kategori.")
			return
		} else if pesan != "" {
			shared.WriteError(w, http.StatusBadRequest, pesan)
			return
		}
	}
	b, err := h.repo.Update(r.Context(), id, req, identity.GetAdminUserID(r.Context()))
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
			return
		}
		shared.WriteError(w, http.StatusInternalServerError, "Gagal mengupdate brand.")
		return
	}

	shared.WriteJSON(w, http.StatusOK, b)
}

func (h *Handler) DeleteBrand(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		shared.WriteError(w, http.StatusBadRequest, "ID tidak valid.")
		return
	}
	if identity.GetBrandID(r.Context()) != nil {
		shared.WriteError(w, http.StatusForbidden, "Hanya pengguna Holding yang dapat menghapus brand.")
		return
	}

	err = h.repo.Delete(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
			return
		}
		if errors.Is(err, ErrInUse) {
			shared.WriteError(w, http.StatusConflict, err.Error())
			return
		}
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menghapus brand.")
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]string{"message": "brand berhasil dihapus"})
}

func (h *Handler) ResolveDomain(w http.ResponseWriter, r *http.Request) {
	domain := r.URL.Query().Get("domain")
	if strings.TrimSpace(domain) == "" {
		shared.WriteError(w, http.StatusBadRequest, "Parameter domain wajib diisi.")
		return
	}

	b, err := h.repo.GetByDomain(r.Context(), domain)
	if err != nil {
		log.Printf("[ERROR] brand: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal mengambil data brand.")
		return
	}
	if b == nil {
		shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan untuk domain ini.")
		return
	}

	socialMedia := map[string]string{}
	if b.SocialFacebook != nil && *b.SocialFacebook != "" {
		socialMedia["facebook"] = *b.SocialFacebook
	}
	if b.SocialInstagram != nil && *b.SocialInstagram != "" {
		socialMedia["instagram"] = *b.SocialInstagram
	}
	if b.SocialTiktok != nil && *b.SocialTiktok != "" {
		socialMedia["tiktok"] = *b.SocialTiktok
	}
	if b.SocialYoutube != nil && *b.SocialYoutube != "" {
		socialMedia["youtube"] = *b.SocialYoutube
	}

	legalInfo := b.Legalitas
	if legalInfo == nil || *legalInfo == "" {
		var parts []string
		if b.PPIUNumber != nil && *b.PPIUNumber != "" {
			parts = append(parts, "PPIU: "+*b.PPIUNumber)
		}
		if b.PIHKNumber != nil && *b.PIHKNumber != "" {
			parts = append(parts, "PIHK: "+*b.PIHKNumber)
		}
		if len(parts) > 0 {
			formatted := strings.Join(parts, " | ")
			legalInfo = &formatted
		}
	}

	resp := map[string]any{
		"id":                       b.ID,
		"name":                     b.Name,
		"whatsapp_number":          b.WhatsappNumber,
		"email":                    b.Email,
		"phone":                    b.Phone,
		"address":                  b.Address,
		"city":                     b.City,
		"province":                 b.Province,
		"gmaps_url":                b.GmapsURL,
		"jam_kantor":               b.JamKantor,
		"legalitas":                legalInfo,
		"legal_info":               legalInfo,
		"ppiu_number":              b.PPIUNumber,
		"pihk_number":              b.PIHKNumber,
		"logo_url":                 b.LogoURL,
		"icon_url":                 b.IconURL,
		"primary_color":            b.PrimaryColor,
		"meta_title":               b.MetaTitle,
		"meta_description":         b.MetaDescription,
		"og_image_url":             b.OgImageURL,
		"google_verification_code": b.GoogleVerificationCode,
		"minimal_dp":               b.MinimalDP,
		"minimal_booking_seat":     b.MinimalBookingSeat,
		"batas_booking_seat_hari":  b.BatasBookingSeatHari,
		// Hari sebelum berangkat saat pelunasan jatuh tempo; app memakainya untuk aturan bayar lunas.
		"batas_pelunasan_hari": b.BatasPelunasanHari,
		"ketentuan_pembatalan": b.KetentuanPembatalan,
		"social_media":         socialMedia,
		// Aktivasi Akun Jamaah tersedia; false = klien menyembunyikan tautannya.
		"aktivasi_jamaah": h.aktivasiJamaah,
	}

	shared.WriteJSON(w, http.StatusOK, resp)
}

// --- My Brand (Travel Admin) -------------------------------------------------------------

func (h *Handler) GetMyBrand(w http.ResponseWriter, r *http.Request) {
	brandID := identity.GetBrandID(r.Context())
	var b *Brand
	var err error

	if brandID == nil {
		// Fallback untuk super admin atau testing: ambil brand pertama yang ada
		brands, listErr := h.repo.List(r.Context())
		if listErr != nil || len(brands) == 0 {
			shared.WriteError(w, http.StatusNotFound, "Belum ada data brand.")
			return
		}
		b = &brands[0]
	} else {
		b, err = h.repo.GetByID(r.Context(), uint64(*brandID))
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
				return
			}
			shared.WriteError(w, http.StatusInternalServerError, "Gagal mengambil data brand.")
			return
		}
	}

	// Hanya kembalikan field publik/esensial
	resp := map[string]any{
		"id":            b.ID,
		"name":          b.Name,
		"logo_url":      b.LogoURL,
		"icon_url":      b.IconURL,
		"primary_color": b.PrimaryColor,
	}

	shared.WriteJSON(w, http.StatusOK, resp)
}

// maksBadanBrand: batas ukuran badan permintaan ubah brand (syarat dan ketentuan agen bisa panjang).
const maksBadanBrand = 1 << 20

// pertahankanNominalKosong mengisi nominal yang tidak ada di badan permintaan dengan nilai yang tersimpan.
func pertahankanNominalKosong(badan []byte, req *UpdateBrandRequest, lama *Brand) error {
	var kunci map[string]json.RawMessage
	if err := json.Unmarshal(badan, &kunci); err != nil {
		return err
	}
	for nama, pasangan := range map[string]struct {
		tujuan *float64
		lama   float64
	}{
		"minimal_dp":             {&req.MinimalDP, lama.MinimalDP},
		"minimal_booking_seat":   {&req.MinimalBookingSeat, lama.MinimalBookingSeat},
		"cashback_alumni":        {&req.CashbackAlumni, lama.CashbackAlumni},
		"biaya_pendaftaran_agen": {&req.BiayaPendaftaranAgen, lama.BiayaPendaftaranAgen},
		"ujroh_closing":          {&req.UjrohClosing, lama.UjrohClosing},
		"ujroh_pelunasan":        {&req.UjrohPelunasan, lama.UjrohPelunasan},
		"ujroh_pembinaan":        {&req.UjrohPembinaan, lama.UjrohPembinaan},
		"ujroh_repeat_booking":   {&req.UjrohRepeatBooking, lama.UjrohRepeatBooking},
	} {
		if _, dikirim := kunci[nama]; !dikirim {
			*pasangan.tujuan = pasangan.lama
		}
	}
	if _, dikirim := kunci["batas_booking_seat_hari"]; !dikirim {
		req.BatasBookingSeatHari = lama.BatasBookingSeatHari
	}
	// Klien lama yang belum mengenal isian ini tidak menghapus nilainya.
	if _, dikirim := kunci["pencairan_hari_proses"]; !dikirim {
		req.PencairanHariProses = lama.PencairanHariProses
	}
	return nil
}

// validasiTahapBayar memeriksa ketentuan Booking Seat brand (ADR 0008) dan mengisi nilai awal bila kosong:
// nominal Booking Seat Rp 5.000.000 dan batas 60 hari. Booking Seat wajib di atas DP, batasnya lebih awal dari
// batas pelunasan.
func validasiTahapBayar(w http.ResponseWriter, dp float64, bookingSeat *float64, batasPelunasan int, batasBookingSeat *int) bool {
	if *bookingSeat == 0 {
		*bookingSeat = shared.BookingSeatAwal
	}
	if *batasBookingSeat == 0 {
		*batasBookingSeat = shared.BatasBookingSeatAwal
	}

	switch {
	case *bookingSeat <= dp:
		shared.WriteError(w, http.StatusBadRequest, "Booking Seat harus lebih besar dari DP.")
	case *batasBookingSeat < 1 || *batasBookingSeat > 365:
		shared.WriteError(w, http.StatusBadRequest, "Batas Booking Seat harus antara 1 dan 365.")
	case *batasBookingSeat <= batasPelunasan:
		shared.WriteError(w, http.StatusBadRequest, "Batas Booking Seat harus lebih awal dari batas pelunasan.")
	default:
		return true
	}
	return false
}

// pesanNominalBulat: nominal brand yang masuk dari luar harus bilangan bulat rupiah (ADR-0001).
const pesanNominalBulat = "minimal_dp, minimal_booking_seat, cashback_alumni, dan nominal ujroh harus bilangan bulat rupiah"

func semuaRupiahBulat(nilai ...float64) bool {
	for _, v := range nilai {
		if !shared.RupiahBulat(v) {
			return false
		}
	}
	return true
}

// normalizeAgenSettings memvalidasi pengaturan agen Syiar per brand
// (agen-azhan.md 7.9). Nomor WA disimpan dalam format 62... agar langsung
// bisa dipakai untuk tautan wa.me.
func normalizeAgenSettings(w http.ResponseWriter, biaya *float64, noWA **string, hariProses *int) bool {
	if hariProses != nil && (*hariProses < 1 || *hariProses > maksHariProsesPencairan) {
		shared.WriteError(w, http.StatusBadRequest, "Lama proses pencairan harus antara 1 dan 30 hari.")
		return false
	}
	if *biaya < 0 {
		shared.WriteError(w, http.StatusBadRequest, "Biaya pendaftaran agen tidak boleh kurang dari 0.")
		return false
	}
	if !shared.RupiahBulat(*biaya) {
		shared.WriteError(w, http.StatusBadRequest, "Biaya pendaftaran agen harus bilangan bulat rupiah.")
		return false
	}
	*noWA = sanitizeString(*noWA)
	if *noWA != nil {
		canonical, _ := shared.PhoneVariants(**noWA)
		if len(canonical) < 9 || len(canonical) > 15 {
			shared.WriteError(w, http.StatusBadRequest, "Nomor WhatsApp admin tidak valid.")
			return false
		}
		*noWA = &canonical
	}
	return true
}

// maksHariProsesPencairan: batas atas lama proses pencairan komisi (hari kerja).
const maksHariProsesPencairan = 30

// Batas konten halaman Jadi Agen. MoU dan S&K bisa panjang, tetapi tetap dibatasi supaya badan permintaan wajar.
const (
	maksBenefitAgen   = 3000
	maksHTMLAgen      = 200000
	maksGambarAgenURL = 500
)

// rapikanKontenAgen membersihkan konten agen dari form Brand: S&K dan MoU menjadi HTML terbatas (lihat
// shared.SanitasiHTML; isi kosong dari editor disimpan NULL), benefit dirapikan per baris, dan gambar rekrutmen
// harus unggahan ERP (/uploads/...) atau URL https. false berarti jawaban galat sudah ditulis.
func rapikanKontenAgen(w http.ResponseWriter, sk, gambar, benefit, mou **string) bool {
	for _, p := range []**string{sk, mou} {
		if *p == nil {
			continue
		}
		bersih := shared.SanitasiHTML(**p)
		if shared.HTMLKosong(bersih) {
			*p = nil
			continue
		}
		if len(bersih) > maksHTMLAgen {
			shared.WriteError(w, http.StatusBadRequest, "Syarat & ketentuan atau MoU agen terlalu panjang.")
			return false
		}
		*p = &bersih
	}
	if *benefit != nil {
		var baris []string
		for _, b := range strings.Split(**benefit, "\n") {
			if t := strings.TrimSpace(b); t != "" {
				baris = append(baris, t)
			}
		}
		gabung := strings.Join(baris, "\n")
		if utf8.RuneCountInString(gabung) > maksBenefitAgen {
			shared.WriteError(w, http.StatusBadRequest, "Benefit agen maksimal 3000 karakter.")
			return false
		}
		if gabung == "" {
			*benefit = nil
		} else {
			*benefit = &gabung
		}
	}
	*gambar = sanitizeString(*gambar)
	if *gambar != nil {
		g := **gambar
		if len(g) > maksGambarAgenURL || !(strings.HasPrefix(g, "/uploads/") || strings.HasPrefix(g, "https://")) {
			shared.WriteError(w, http.StatusBadRequest, "Gambar rekrutmen agen harus diunggah lewat ERP.")
			return false
		}
	}
	return true
}

package category

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	repo *Repository
}

func NewHandler(repo *Repository) *Handler {
	return &Handler{repo: repo}
}

// ─── Helpers ─────────────────────────────────────────────────────────────────

func slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	reg := regexp.MustCompile(`[^a-z0-9]+`)
	s = reg.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// normalizeBadgeColor merapikan warna badge: kosong -> nil (otomatis); selain palet -> tidak valid.
func normalizeBadgeColor(c *string) (*string, bool) {
	if c == nil {
		return nil, true
	}
	v := strings.ToLower(strings.TrimSpace(*c))
	if v == "" {
		return nil, true
	}
	if !ValidBadgeColor(v) {
		return nil, false
	}
	return &v, true
}

// normalizeSEOTier merapikan tier SEO: kosong -> nil (belum dipetakan); selain vocab -> tidak valid.
func normalizeSEOTier(t *string) (*string, bool) {
	if t == nil {
		return nil, true
	}
	v := strings.ToLower(strings.TrimSpace(*t))
	if v == "" {
		return nil, true
	}
	if !ValidSEOTier(v) {
		return nil, false
	}
	return &v, true
}

func parseID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	raw := chi.URLParam(r, "id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "ID tidak valid.")
		return 0, false
	}
	return id, true
}

func handleRepoError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		shared.WriteError(w, http.StatusNotFound, "Kategori tidak ditemukan.")
	case errors.Is(err, ErrSlugDuplicate):
		shared.WriteError(w, http.StatusConflict, "Slug kategori sudah digunakan.")
	case errors.Is(err, ErrTahapBayar):
		shared.WriteError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, ErrConflict), errors.Is(err, ErrDipakai), errors.Is(err, ErrDPMelebihiHarga):

		shared.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrForbidden):
		shared.WriteError(w, http.StatusForbidden, err.Error())
	default:
		if shared.IsFKDipakai(err) {
			shared.WriteError(w, http.StatusConflict, "Tidak bisa dihapus, masih dipakai oleh paket umroh.")
			return
		}
		log.Printf("[ERROR] category: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Permintaan gagal diproses. Coba lagi.")
	}
}

// ─── Admin Handlers ──────────────────────────────────────────────────────────

// ListCategories GET /api/admin/categories
func (h *Handler) ListCategories(w http.ResponseWriter, r *http.Request) {
	var brandID *int64
	ctxBrandID := identity.GetBrandID(r.Context())
	if ctxBrandID != nil {
		brandID = ctxBrandID
	} else if bParam := r.URL.Query().Get("brand_id"); bParam != "" {
		if bid, err := strconv.ParseInt(bParam, 10, 64); err == nil && bid > 0 {
			brandID = &bid
		}
	}

	activeOnly := r.URL.Query().Get("active_only") == "true"

	items, err := h.repo.List(r.Context(), brandID, activeOnly)
	if err != nil {
		handleRepoError(w, err)
		return
	}

	shared.WriteJSON(w, http.StatusOK, items)
}

// GetCategory GET /api/admin/categories/{id}
func (h *Handler) GetCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	cat, err := h.repo.GetByID(r.Context(), id)
	if err != nil {
		handleRepoError(w, err)
		return
	}

	// Admin brand hanya melihat kategori yang terhubung ke brand-nya (MP-01).
	if ctxBrandID := identity.GetBrandID(r.Context()); ctxBrandID != nil {
		linked := false
		for _, b := range cat.Brands {
			if b.ID == *ctxBrandID {
				linked = true
				break
			}
		}
		if !linked {
			shared.WriteError(w, http.StatusNotFound, "Kategori tidak ditemukan.")
			return
		}
	}

	shared.WriteJSON(w, http.StatusOK, cat)
}

// CreateCategory POST /api/admin/categories
func (h *Handler) CreateCategory(w http.ResponseWriter, r *http.Request) {
	var req CreateCategoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}

	badge, ok := normalizeBadgeColor(req.BadgeColor)
	if !ok {
		shared.WriteError(w, http.StatusBadRequest, "Warna badge tidak valid.")
		return
	}
	req.BadgeColor = badge

	tier, ok := normalizeSEOTier(req.SEOTier)
	if !ok {
		shared.WriteError(w, http.StatusBadRequest, "Tingkat SEO harus salah satu dari hemat, reguler, comfort, premium.")
		return
	}
	req.SEOTier = tier

	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		shared.WriteError(w, http.StatusBadRequest, "Nama kategori wajib diisi.")
		return
	}
	if len([]rune(req.Name)) > 100 {
		shared.WriteError(w, http.StatusBadRequest, "Nama kategori maksimal 100 karakter.")
		return
	}

	if strings.TrimSpace(req.Slug) == "" {
		req.Slug = slugify(req.Name)
	} else {
		req.Slug = slugify(req.Slug)
	}

	if exists, err := h.repo.CheckSlugExists(r.Context(), req.Slug, nil); err != nil {
		handleRepoError(w, err)
		return
	} else if exists {
		shared.WriteError(w, http.StatusConflict, "Slug kategori sudah digunakan.")
		return
	}

	if pesan := pesanKetentuanTidakSah(req.KetentuanPaket); pesan != "" {
		shared.WriteError(w, http.StatusBadRequest, pesan)
		return
	}

	// Kategori wajib bertaut ke minimal satu brand (keputusan 11 November 2026).
	if len(req.BrandIDs) == 0 {
		shared.WriteError(w, http.StatusBadRequest, pesanBrandWajib)
		return
	}
	// Validasi brand IDs
	if valid, err := h.repo.ValidateBrandIDs(r.Context(), req.BrandIDs); err != nil {
		handleRepoError(w, err)
		return
	} else if !valid {
		shared.WriteError(w, http.StatusBadRequest, "Satu atau lebih brand tidak valid.")
		return
	}

	cat, err := h.repo.Create(r.Context(), req, identity.GetAdminUserID(r.Context()))
	if err != nil {
		handleRepoError(w, err)
		return
	}

	shared.WriteJSON(w, http.StatusCreated, cat)
}

// UpdateCategory PUT /api/admin/categories/{id}
func (h *Handler) UpdateCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	var req UpdateCategoryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}

	badge, ok := normalizeBadgeColor(req.BadgeColor)
	if !ok {
		shared.WriteError(w, http.StatusBadRequest, "Warna badge tidak valid.")
		return
	}
	req.BadgeColor = badge

	tier, ok := normalizeSEOTier(req.SEOTier)
	if !ok {
		shared.WriteError(w, http.StatusBadRequest, "Tingkat SEO harus salah satu dari hemat, reguler, comfort, premium.")
		return
	}
	req.SEOTier = tier

	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		shared.WriteError(w, http.StatusBadRequest, "Nama kategori wajib diisi.")
		return
	}
	if len([]rune(req.Name)) > 100 {
		shared.WriteError(w, http.StatusBadRequest, "Nama kategori maksimal 100 karakter.")
		return
	}

	if strings.TrimSpace(req.Slug) == "" {
		req.Slug = slugify(req.Name)
	} else {
		req.Slug = slugify(req.Slug)
	}

	lama, err := h.repo.GetByID(r.Context(), id)
	if err != nil {
		handleRepoError(w, err)
		return
	}
	if lama.Slug == SlugLowCost {
		// Kategori low cost dikenali app dari slug-nya (strip promosi Beranda, filter tab Paket): slug dan tier
		// SEO tetap, kategori tidak bisa dinonaktifkan. Nama, deskripsi, warna, dan brand boleh diubah.
		if req.IsActive != nil && !*req.IsActive {
			shared.WriteError(w, http.StatusConflict, "Kategori low cost tidak bisa dinonaktifkan.")
			return
		}
		req.Slug, req.SEOTier = lama.Slug, lama.SEOTier
	}

	if exists, err := h.repo.CheckSlugExists(r.Context(), req.Slug, &id); err != nil {
		handleRepoError(w, err)
		return
	} else if exists {
		shared.WriteError(w, http.StatusConflict, "Slug kategori sudah digunakan.")
		return
	}

	if pesan := pesanKetentuanTidakSah(req.KetentuanPaket); pesan != "" {
		shared.WriteError(w, http.StatusBadRequest, pesan)
		return
	}

	if len(req.BrandIDs) == 0 {
		shared.WriteError(w, http.StatusBadRequest, pesanBrandWajib)
		return
	}
	if valid, err := h.repo.ValidateBrandIDs(r.Context(), req.BrandIDs); err != nil {
		handleRepoError(w, err)
		return
	} else if !valid {
		shared.WriteError(w, http.StatusBadRequest, "Satu atau lebih brand tidak valid.")
		return
	}

	if err := h.bolehUbah(r, id, req.BrandIDs); err != nil {
		handleRepoError(w, err)
		return
	}

	cat, err := h.repo.Update(r.Context(), id, req, identity.GetAdminUserID(r.Context()))
	if err != nil {
		handleRepoError(w, err)
		return
	}

	shared.WriteJSON(w, http.StatusOK, cat)
}

// bolehUbah membatasi admin yang terikat satu brand (audit menu Paket S-08): ia hanya boleh mengubah atau
// menghapus kategori yang khusus milik brand-nya, dan tidak boleh menautkannya ke brand lain.
// Admin holding tidak dibatasi. brandBaru nil = hapus.
func (h *Handler) bolehUbah(r *http.Request, id int64, brandBaru []int64) error {
	scoped := identity.GetBrandID(r.Context())
	if scoped == nil {
		return nil
	}
	lama, err := h.repo.BrandIDs(r.Context(), id)
	if err != nil {
		return err
	}
	if len(lama) != 1 || lama[0] != *scoped {
		return ErrForbidden
	}
	if brandBaru != nil && (len(brandBaru) != 1 || brandBaru[0] != *scoped) {
		return ErrForbidden
	}
	return nil
}

// DeleteCategory DELETE /api/admin/categories/{id}
func (h *Handler) DeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}

	if err := h.bolehUbah(r, id, nil); err != nil {
		handleRepoError(w, err)
		return
	}
	if lama, err := h.repo.GetByID(r.Context(), id); err != nil {
		handleRepoError(w, err)
		return
	} else if lama.Slug == SlugLowCost {
		shared.WriteError(w, http.StatusConflict, "Kategori low cost tidak bisa dihapus.")
		return
	}

	if err := h.repo.Delete(r.Context(), id); err != nil {
		handleRepoError(w, err)
		return
	}

	shared.WriteJSON(w, http.StatusOK, map[string]string{"message": "kategori berhasil dihapus"})
}

// ─── Public Handlers ─────────────────────────────────────────────────────────

// pesanBrandWajib: kategori tanpa brand tidak punya arti; dulu dibaca "semua brand" di paket dan "tidak
// tampil" di daftar kategori.
const pesanBrandWajib = "pilih minimal satu brand untuk kategori ini"

// ListPublicCategories GET /api/public/categories?brand_id=...
func (h *Handler) ListPublicCategories(w http.ResponseWriter, r *http.Request) {
	// brand_id wajib, sama dengan daftar paket dan rekening publik: tanpa itu kategori semua brand terbaca.
	bid, err := strconv.ParseInt(r.URL.Query().Get("brand_id"), 10, 64)
	if err != nil || bid <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Brand wajib diisi.")
		return
	}

	items, err := h.repo.ListPublik(r.Context(), bid)
	if err != nil {
		handleRepoError(w, err)
		return
	}

	shared.WriteJSON(w, http.StatusOK, items)
}

// pesanKetentuanTidakSah memeriksa DP minimal dan nominal komisi kategori (kosong boleh = ikut brand).
// String kosong berarti lolos.
func pesanKetentuanTidakSah(k KetentuanPaket) string {
	isian := []struct {
		nilai *float64
		nama  string
	}{
		{k.MinimalDP, "DP minimal"},
		{k.MinimalBookingSeat, "Booking Seat"},
		{k.NominalKomisiLangsung, "Komisi agen"},
		{k.NominalKomisiPelunasan, "Komisi pelunasan"},
		{k.NominalBonusPembinaan, "Bonus pembinaan"},
	}
	for _, h := range []struct {
		nilai *int
		nama  string
	}{{k.BatasBookingSeatHari, "Batas Booking Seat"}, {k.BatasPelunasanHari, "Batas pelunasan"}} {
		if h.nilai != nil && (*h.nilai < 1 || *h.nilai > 365) {
			return h.nama + " harus antara 1 dan 365."
		}
	}
	for _, i := range isian {
		if i.nilai == nil {
			continue
		}
		if math.IsNaN(*i.nilai) || math.IsInf(*i.nilai, 0) || *i.nilai < 0 {
			return i.nama + " tidak boleh kurang dari 0."
		}
		if !shared.RupiahBulat(*i.nilai) {
			return i.nama + " harus bilangan bulat rupiah."
		}
	}
	return ""
}

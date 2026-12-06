package landingpage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/agen"
	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/metacapi"
	"erp-azhan/api/internal/shared"
)

// eventPerIPPerJam: batas event CAPI dari satu IP (PageView dan klik tombol).
const eventPerIPPerJam = 300

type Handler struct {
	db        *sql.DB
	dirUnggah string
	now       func() time.Time
	eventIP   *shared.WindowLimiter
}

func NewHandler(db *sql.DB) *Handler {
	return &Handler{db: db, dirUnggah: "uploads", now: time.Now, eventIP: shared.NewWindowLimiter(eventPerIPPerJam, time.Hour)}
}

func tulisGalat(w http.ResponseWriter, err error) {
	var val *ErrValidasi
	var kon *ErrKonflik
	switch {
	case errors.As(err, &val):
		shared.WriteError(w, http.StatusBadRequest, val.Pesan)
	case errors.As(err, &kon):
		shared.WriteError(w, http.StatusConflict, kon.Pesan)
	case errors.Is(err, ErrTidakAda):
		shared.WriteError(w, http.StatusNotFound, err.Error())
	default:
		log.Printf("[ERROR] landing page: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Permintaan gagal diproses. Coba lagi.")
	}
}

func idParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "ID tidak valid.")
		return 0, false
	}
	return id, true
}

func baca(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(v); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return false
	}
	return true
}

// brandAdmin: brand admin brand, atau brand pilihan admin holding (field body atau query brand_id). 0 = semua/belum dipilih.
func brandAdmin(r *http.Request, dariBody int64) int64 {
	if b := identity.GetBrandID(r.Context()); b != nil {
		return *b
	}
	if dariBody > 0 {
		return dariBody
	}
	id, _ := strconv.ParseInt(r.URL.Query().Get("brand_id"), 10, 64)
	return id
}

// ─── Admin ───────────────────────────────────────────────────────────────────

// Daftar GET /api/admin/landing-page?brand_id=
func (h *Handler) Daftar(w http.ResponseWriter, r *http.Request) {
	items, err := Daftar(r.Context(), h.db, brandAdmin(r, 0))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, items)
}

// Detail GET /api/admin/landing-page/{id}
func (h *Handler) Detail(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	l, err := Ambil(r.Context(), h.db, id, identity.GetBrandID(r.Context()))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, l)
}

// Buat POST /api/admin/landing-page
func (h *Handler) Buat(w http.ResponseWriter, r *http.Request) {
	var in Input
	if !baca(w, r, &in) {
		return
	}
	in.BrandID = brandAdmin(r, in.BrandID)
	if in.BrandID <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Pilih brand.")
		return
	}
	admin := identity.GetAdminUserID(r.Context())
	id, err := Buat(r.Context(), h.db, h.dirUnggah, admin, in)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	catatAudit("dibuat", id, admin, in)
	h.jawab(w, r, id, http.StatusCreated)
}

// Ubah PUT /api/admin/landing-page/{id}
func (h *Handler) Ubah(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var in Input
	if !baca(w, r, &in) {
		return
	}
	admin := identity.GetAdminUserID(r.Context())
	if err := Ubah(r.Context(), h.db, h.dirUnggah, id, identity.GetBrandID(r.Context()), admin, in); err != nil {
		tulisGalat(w, err)
		return
	}
	catatAudit("diubah", id, admin, in)
	h.jawab(w, r, id, http.StatusOK)
}

// catatAudit: default, agen, dan token menentukan upline pendaftar dan tujuan data iklan. Nilai token tidak dicatat.
func catatAudit(aksi string, id, admin int64, in Input) {
	agenID := int64(0)
	if in.AgenAkunID != nil {
		agenID = *in.AgenAkunID
	}
	pixel, diganti, dihapus := 0, 0, 0
	for _, p := range in.Meta.Pixel {
		if strings.TrimSpace(p.PixelID) != "" {
			pixel++
		}
		if p.Token != nil && strings.TrimSpace(*p.Token) != "" {
			diganti++
		}
		if p.HapusToken {
			dihapus++
		}
	}
	log.Printf("[AUDIT] landing_page %s id=%d admin=%d status=%s default=%v agen=%d pixel=%d token_diganti=%d token_dihapus=%d",
		aksi, id, admin, in.Status, in.JadiDefault, agenID, pixel, diganti, dihapus)
}

func (h *Handler) jawab(w http.ResponseWriter, r *http.Request, id int64, status int) {
	l, err := Ambil(r.Context(), h.db, id, identity.GetBrandID(r.Context()))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, status, l)
}

// Hapus DELETE /api/admin/landing-page/{id}
func (h *Handler) Hapus(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := Hapus(r.Context(), h.db, id, identity.GetBrandID(r.Context())); err != nil {
		tulisGalat(w, err)
		return
	}
	log.Printf("[AUDIT] landing_page dihapus id=%d admin=%d", id, identity.GetAdminUserID(r.Context()))
	w.WriteHeader(http.StatusNoContent)
}

// CariAgen GET /api/admin/landing-page/agen?brand_id=&q= : agen aktif untuk dikaitkan.
func (h *Handler) CariAgen(w http.ResponseWriter, r *http.Request) {
	brand := brandAdmin(r, 0)
	if brand <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Pilih brand.")
		return
	}
	items, err := agen.ListAgenAktif(r.Context(), h.db, brand, r.URL.Query().Get("q"))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, items)
}

// ─── Publik ──────────────────────────────────────────────────────────────────

func brandPublik(w http.ResponseWriter, r *http.Request) (int64, bool) {
	brand, err := strconv.ParseInt(r.URL.Query().Get("brand_id"), 10, 64)
	if err != nil || brand <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Brand wajib diisi.")
		return 0, false
	}
	return brand, true
}

// Publik GET /api/public/v1/landing-page/{slug}?brand_id=
func (h *Handler) Publik(w http.ResponseWriter, r *http.Request) {
	brand, ok := brandPublik(w, r)
	if !ok {
		return
	}
	slug := chi.URLParam(r, "slug")
	if !SlugSah(slug) {
		tulisGalat(w, ErrTidakAda)
		return
	}
	p, err := AmbilPublik(r.Context(), h.db, brand, slug)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, p)
}

// Default GET /api/public/v1/landing-page-default?brand_id= : pengganti /jadi-agen; 404 bila tidak ada.
func (h *Handler) Default(w http.ResponseWriter, r *http.Request) {
	brand, ok := brandPublik(w, r)
	if !ok {
		return
	}
	p, err := AmbilDefault(r.Context(), h.db, brand)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, p)
}

type eventRequest struct {
	BrandID       int64              `json:"brand_id"`
	LandingPageID int64              `json:"landing_page_id"`
	Event         string             `json:"event"` // PageView | Lead | Contact
	EventID       string             `json:"event_id"`
	Atribusi      *metacapi.Atribusi `json:"atribusi"`
}

// Event POST /api/public/landing-page/event: PageView atau klik tombol dari halaman landing, diantrekan ke Meta
// Conversions API (dataset brand dan dataset landing page). Dipanggil server web dengan atribusi dari cookie pengunjung.
// Isian sah selalu dijawab 204, juga bila tidak ada dataset yang menerima.
func (h *Handler) Event(w http.ResponseWriter, r *http.Request) {
	var req eventRequest
	if !baca(w, r, &req) {
		return
	}
	switch {
	case req.BrandID <= 0 || req.LandingPageID <= 0:
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	case req.Event != metacapi.EventPageView && req.Event != metacapi.EventLead && req.Event != metacapi.EventContact:
		shared.WriteError(w, http.StatusBadRequest, "Event tidak dikenal.")
		return
	case !metacapi.EventIDSah(req.EventID):
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	ip := shared.ClientIP(r)
	if !h.eventIP.Take(ip) {
		shared.WriteError(w, http.StatusTooManyRequests, "Terlalu banyak permintaan. Coba lagi nanti.")
		return
	}
	id, err := idTayang(r.Context(), h.db, req.BrandID, req.LandingPageID)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	if id > 0 {
		metacapi.AntrekanLanding(r.Context(), h.db, req.BrandID, id, req.Event, req.EventID, req.Atribusi, ip, r.UserAgent(), h.now())
	}
	w.WriteHeader(http.StatusNoContent)
}

// Package versiapp menyimpan versi minimum app mobile per brand dan per platform. App membandingkan versi terpasangnya
// dengan nilai ini saat dibuka; di bawahnya, app menampilkan layar "Perbarui App" dengan tombol ke toko aplikasi.
// Kosong berarti tanpa batas. Admin mengaturnya di form brand (izin brand.edit).
package versiapp

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"
)

// dbq: *sql.DB atau *sql.Tx.
type dbq interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// BrandDariDomain memetakan domain ke ID brand (0 bila tidak ada). Diisi dari modul brand agar modul ini tidak membaca
// tabel brands langsung.
type BrandDariDomain func(ctx context.Context, domain string) (int64, error)

type Handler struct {
	q         dbq
	brandOleh BrandDariDomain
}

func NewHandler(db *sql.DB, brandOleh BrandDariDomain) *Handler {
	return &Handler{q: db, brandOleh: brandOleh}
}

// Versi: angka dipisah titik, satu sampai tiga bagian (1, 1.2, 1.2.3), sama dengan versi app di toko.
var polaVersi = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){0,2}$`)

// Versi minimum per platform; string kosong = tanpa batas.
type Versi struct {
	Android string `json:"android"`
	IOS     string `json:"ios"`
}

func baca(ctx context.Context, q dbq, brandID int64) (Versi, error) {
	var v Versi
	rows, err := q.QueryContext(ctx, `SELECT platform, versi_minimum FROM versi_app_brand WHERE brand_id = ?`, brandID)
	if err != nil {
		return v, err
	}
	defer rows.Close()
	for rows.Next() {
		var p, nilai string
		if err := rows.Scan(&p, &nilai); err != nil {
			return v, err
		}
		switch p {
		case "android":
			v.Android = nilai
		case "ios":
			v.IOS = nilai
		}
	}
	return v, rows.Err()
}

func brandIDParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Brand tidak valid.")
		return 0, false
	}
	return id, true
}

// Get GET /api/admin/brands/{id}/versi-app
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	v, err := baca(r.Context(), h.q, id)
	if err != nil {
		log.Printf("[ERROR] versiapp get: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat versi app.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, v)
}

// Put PUT /api/admin/brands/{id}/versi-app: {"android": "1.0.0", "ios": ""}. Kosong menghapus batas platform itu.
func (h *Handler) Put(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	var req Versi
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	req.Android = strings.TrimSpace(req.Android)
	req.IOS = strings.TrimSpace(req.IOS)
	if req.Android != "" && !polaVersi.MatchString(req.Android) {
		shared.WriteError(w, http.StatusBadRequest, "Versi Android tidak valid. Contoh: 1.0.0.")
		return
	}
	if req.IOS != "" && !polaVersi.MatchString(req.IOS) {
		shared.WriteError(w, http.StatusBadRequest, "Versi iOS tidak valid. Contoh: 1.0.0.")
		return
	}
	var admin any
	if a := identity.GetAdminUserID(r.Context()); a > 0 {
		admin = a
	}
	for _, baris := range []struct{ platform, versi string }{{"android", req.Android}, {"ios", req.IOS}} {
		_, err := h.q.ExecContext(r.Context(), `INSERT INTO versi_app_brand (brand_id, platform, versi_minimum, diubah_oleh)
			VALUES (?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE versi_minimum = VALUES(versi_minimum), diubah_oleh = VALUES(diubah_oleh)`,
			id, baris.platform, baris.versi, admin)
		if err != nil {
			if strings.Contains(err.Error(), "1452") {
				shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
				return
			}
			log.Printf("[ERROR] versiapp put: %v", err)
			shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan versi app.")
			return
		}
	}
	log.Printf("[AUDIT] versi_app brand=%d admin=%v android=%q ios=%q", id, admin, req.Android, req.IOS)
	v, err := baca(r.Context(), h.q, id)
	if err != nil {
		log.Printf("[ERROR] versiapp put baca: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat versi app.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, v)
}

// Publik GET /api/public/versi-app?domain=&platform=android|ios -> {"platform": "android", "versi_minimum": "1.0.0"}.
// versi_minimum kosong = tanpa batas (juga untuk brand yang belum mengaturnya).
func (h *Handler) Publik(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	platform := r.URL.Query().Get("platform")
	if domain == "" {
		shared.WriteError(w, http.StatusBadRequest, "Domain wajib diisi.")
		return
	}
	if platform != "android" && platform != "ios" {
		shared.WriteError(w, http.StatusBadRequest, "Platform harus android atau ios.")
		return
	}
	brandID, err := h.brandOleh(r.Context(), domain)
	if err != nil {
		log.Printf("[ERROR] versiapp publik brand: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat versi app.")
		return
	}
	if brandID == 0 {
		shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
		return
	}
	v, err := baca(r.Context(), h.q, brandID)
	if err != nil {
		log.Printf("[ERROR] versiapp publik: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat versi app.")
		return
	}
	minimum := v.Android
	if platform == "ios" {
		minimum = v.IOS
	}
	shared.WriteJSON(w, http.StatusOK, map[string]string{"platform": platform, "versi_minimum": minimum})
}

package notifikasi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"
	"github.com/go-chi/chi/v5"
)

// Handler: rute akun pelanggan untuk kotak masuk notifikasi app.
type Handler struct {
	db  *sql.DB
	now func() time.Time
}

func NewHandler(db *sql.DB) *Handler { return &Handler{db: db, now: time.Now} }

// Daftar: GET /api/account/notifikasi -> {belum_dibaca, notifikasi: [...]}.
func (h *Handler) Daftar(w http.ResponseWriter, r *http.Request) {
	akun := identity.GetCustomerAccountID(r.Context())
	now := h.now()
	items, err := Daftar(r.Context(), h.db, akun, now)
	if err != nil {
		log.Printf("[ERROR] notifikasi daftar akun=%d: %v", akun, err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat notifikasi.")
		return
	}
	belum, err := JumlahBelumDibaca(r.Context(), h.db, akun, now)
	if err != nil {
		log.Printf("[ERROR] notifikasi jumlah akun=%d: %v", akun, err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat notifikasi.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"belum_dibaca": belum, "notifikasi": items})
}

// Jumlah: GET /api/account/notifikasi/jumlah -> {belum_dibaca}.
func (h *Handler) Jumlah(w http.ResponseWriter, r *http.Request) {
	akun := identity.GetCustomerAccountID(r.Context())
	belum, err := JumlahBelumDibaca(r.Context(), h.db, akun, h.now())
	if err != nil {
		log.Printf("[ERROR] notifikasi jumlah akun=%d: %v", akun, err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat notifikasi.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]int{"belum_dibaca": belum})
}

// Baca: POST /api/account/notifikasi/{id}/baca -> 204.
func (h *Handler) Baca(w http.ResponseWriter, r *http.Request) {
	akun := identity.GetCustomerAccountID(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "ID tidak valid.")
		return
	}
	if err := TandaiDibaca(r.Context(), h.db, akun, id); err != nil {
		if errors.Is(err, ErrTidakAda) {
			shared.WriteError(w, http.StatusNotFound, "Notifikasi tidak ditemukan.")
			return
		}
		log.Printf("[ERROR] notifikasi baca akun=%d id=%d: %v", akun, id, err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// BacaSemua: POST /api/account/notifikasi/baca-semua -> 204.
func (h *Handler) BacaSemua(w http.ResponseWriter, r *http.Request) {
	akun := identity.GetCustomerAccountID(r.Context())
	if err := TandaiSemuaDibaca(r.Context(), h.db, akun); err != nil {
		log.Printf("[ERROR] notifikasi baca semua akun=%d: %v", akun, err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Pengumuman: GET /api/account/notifikasi/pengumuman/{id} -> isi lengkap pengumuman.
func (h *Handler) Pengumuman(w http.ResponseWriter, r *http.Request) {
	akun := identity.GetCustomerAccountID(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "ID tidak valid.")
		return
	}
	p, err := AmbilPengumuman(r.Context(), h.db, akun, id)
	if err != nil {
		if errors.Is(err, ErrTidakAda) {
			shared.WriteError(w, http.StatusNotFound, "Pengumuman tidak ditemukan.")
			return
		}
		log.Printf("[ERROR] notifikasi pengumuman akun=%d id=%d: %v", akun, id, err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat pengumuman.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, p)
}

type perangkatReq struct {
	Token    string `json:"token"`
	Platform string `json:"platform"`
}

// SimpanPerangkat: PUT /api/account/perangkat-push -> 204.
func (h *Handler) SimpanPerangkat(w http.ResponseWriter, r *http.Request) {
	akun := identity.GetCustomerAccountID(r.Context())
	var req perangkatReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if !TokenValid(req.Token) {
		shared.WriteError(w, http.StatusBadRequest, "Perangkat tidak dikenali. Buka ulang aplikasi.")
		return
	}
	if req.Platform != "ios" && req.Platform != "android" {
		shared.WriteError(w, http.StatusBadRequest, "Platform harus ios atau android.")
		return
	}
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		h.gagalPerangkat(w, "simpan", akun, err)
		return
	}
	defer tx.Rollback()
	if err := SimpanPerangkat(r.Context(), tx, akun, req.Token, req.Platform); err != nil {
		h.gagalPerangkat(w, "simpan", akun, err)
		return
	}
	if err := tx.Commit(); err != nil {
		h.gagalPerangkat(w, "simpan", akun, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HapusPerangkat: DELETE /api/account/perangkat-push -> 204.
func (h *Handler) HapusPerangkat(w http.ResponseWriter, r *http.Request) {
	akun := identity.GetCustomerAccountID(r.Context())
	var req perangkatReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Token == "" {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if err := HapusPerangkat(r.Context(), h.db, akun, req.Token); err != nil {
		h.gagalPerangkat(w, "hapus", akun, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) gagalPerangkat(w http.ResponseWriter, aksi string, akun int64, err error) {
	log.Printf("[ERROR] notifikasi perangkat %s akun=%d: %v", aksi, akun, err)
	shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan. Coba lagi.")
}

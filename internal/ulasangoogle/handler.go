package ulasangoogle

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"
)

func enkripsi(teks string) ([]byte, error) { return shared.EnkripsiRahasia(infoKunci, teks) }

func dekripsi(data []byte) (string, error) { return shared.DekripsiRahasia(infoKunci, data) }

// Handler: rute admin (izin brand.edit) dan endpoint publik.
type Handler struct{ q dbq }

func NewHandler(db *sql.DB) *Handler { return &Handler{q: db} }

func brandIDParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Brand tidak valid.")
		return 0, false
	}
	return id, true
}

// muatView: 404 bila brand tidak ada.
func (h *Handler) muatView(w http.ResponseWriter, ctx context.Context, id int64) (*konfigView, bool) {
	ada, err := brandAda(ctx, h.q, id)
	if err != nil {
		log.Printf("[ERROR] ulasangoogle brand: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat Ulasan Google.")
		return nil, false
	}
	if !ada {
		shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
		return nil, false
	}
	k, err := bacaKonfig(ctx, h.q, id)
	var sembunyi map[string]bool
	if err == nil {
		sembunyi, err = bacaSembunyi(ctx, h.q, id)
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle baca: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat Ulasan Google.")
		return nil, false
	}
	return k.view(sembunyi), true
}

// Get GET /api/admin/brands/{id}/ulasan-google
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	if v, ok := h.muatView(w, r.Context(), id); ok {
		shared.WriteJSON(w, http.StatusOK, v)
	}
}

type simpanRequest struct {
	Tempat     string  `json:"tempat"` // tautan Google Maps, atau data_id/place_id
	Aktif      bool    `json:"aktif"`
	Kunci      *string `json:"kunci"`       // diisi = ganti kunci; kosong/null = biarkan
	HapusKunci bool    `json:"hapus_kunci"` // true = hapus kunci tersimpan
}

// Put PUT /api/admin/brands/{id}/ulasan-google. Bila aktif dan tempat atau kunci berubah (atau belum pernah
// diambil), ulasan langsung diambil supaya admin melihat hasilnya; galat pengambilan tampil di kartu, bukan 4xx.
func (h *Handler) Put(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	var req simpanRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	ada, err := brandAda(r.Context(), h.q, id)
	if err != nil {
		log.Printf("[ERROR] ulasangoogle put brand: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan Ulasan Google.")
		return
	}
	if !ada {
		shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
		return
	}
	k, err := bacaKonfig(r.Context(), h.q, id)
	if err != nil {
		log.Printf("[ERROR] ulasangoogle put baca: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan Ulasan Google.")
		return
	}
	// Isian tempat: tautan yang sama dengan tempat tersimpan (dashboard menampilkan tautannya) = tidak berubah.
	tempat := strings.TrimSpace(req.Tempat)
	if tempat != "" && tempat != k.TempatID && (k.TempatID == "" || tempat != tautanMaps(k.TempatID)) {
		c, batal := context.WithTimeout(r.Context(), 15*time.Second)
		tempat, err = uraiTempat(c, tempat)
		batal()
		if err != nil {
			shared.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else if tempat != "" {
		tempat = k.TempatID
	}
	kunciBaru := ""
	if req.Kunci != nil {
		kunciBaru = strings.TrimSpace(*req.Kunci)
	}
	if kunciBaru != "" && !polaKunci.MatchString(kunciBaru) {
		shared.WriteError(w, http.StatusBadRequest, "Kunci SerpApi tidak valid.")
		return
	}
	adaKunci := (len(k.kunciEnc) > 0 && !req.HapusKunci) || kunciBaru != ""
	if req.Aktif && (tempat == "" || !adaKunci) {
		shared.WriteError(w, http.StatusBadRequest, errBelumLengkap.Error())
		return
	}
	enc, akhir := k.kunciEnc, k.KunciAkhir
	if req.HapusKunci {
		enc, akhir = nil, ""
	}
	if kunciBaru != "" {
		enc, err = enkripsi(kunciBaru)
		if err != nil {
			if errors.Is(err, shared.ErrKunciServerTidakAda) {
				shared.WriteError(w, http.StatusBadRequest, err.Error())
				return
			}
			log.Printf("[ERROR] ulasangoogle enkripsi: %v", err)
			shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan Ulasan Google.")
			return
		}
		akhir = kunciBaru[len(kunciBaru)-4:]
	}
	var admin any
	if a := identity.GetAdminUserID(r.Context()); a > 0 {
		admin = a
	}
	now := time.Now()
	tempatBerubah := tempat != k.TempatID
	// Tempat diganti: salinan tempat lama dibuang supaya ulasan tempat lain tidak tampil.
	_, err = h.q.ExecContext(r.Context(), `INSERT INTO ulasan_google_brand (brand_id, tempat_id, kunci_enc, kunci_akhir, aktif, diubah_oleh, diubah_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE tempat_id = VALUES(tempat_id), kunci_enc = VALUES(kunci_enc), kunci_akhir = VALUES(kunci_akhir),
			aktif = VALUES(aktif), diubah_oleh = VALUES(diubah_oleh), diubah_at = VALUES(diubah_at)`,
		id, tempat, enc, akhir, req.Aktif, admin, now)
	if err == nil && tempatBerubah {
		_, err = h.q.ExecContext(r.Context(), `UPDATE ulasan_google_brand SET rating = NULL, jumlah = 0, tautan = '', ulasan = NULL,
			diambil_at = NULL, galat_terakhir = NULL, galat_at = NULL WHERE brand_id = ?`, id)
		if err == nil {
			_, err = h.q.ExecContext(r.Context(), `DELETE FROM ulasan_google_sembunyi WHERE brand_id = ?`, id)
		}
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle put: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan Ulasan Google.")
		return
	}
	log.Printf("[AUDIT] ulasan_google brand=%d admin=%v aktif=%v tempat_diubah=%v kunci_diganti=%v kunci_dihapus=%v",
		id, admin, req.Aktif, tempatBerubah, kunciBaru != "", req.HapusKunci)
	if req.Aktif && (tempatBerubah || kunciBaru != "" || !k.DiambilAt.Valid) {
		c, batal := context.WithTimeout(r.Context(), 45*time.Second)
		if err := ambil(c, h.q, id, time.Now()); err != nil {
			log.Printf("[WARN] ulasangoogle put ambil brand=%d: %v", id, err)
		}
		batal()
	}
	if v, ok := h.muatView(w, r.Context(), id); ok {
		shared.WriteJSON(w, http.StatusOK, v)
	}
}

// Perbarui POST /api/admin/brands/{id}/ulasan-google/perbarui: ambil ulang di luar jadwal harian.
func (h *Handler) Perbarui(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	k, err := bacaKonfig(r.Context(), h.q, id)
	if err != nil {
		log.Printf("[ERROR] ulasangoogle perbarui: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memperbarui Ulasan Google.")
		return
	}
	if k.TempatID == "" || len(k.kunciEnc) == 0 {
		shared.WriteError(w, http.StatusBadRequest, errBelumLengkap.Error())
		return
	}
	now := time.Now()
	terakhir := k.DiambilAt
	if k.GalatAt.Valid && (!terakhir.Valid || k.GalatAt.Time.After(terakhir.Time)) {
		terakhir = k.GalatAt
	}
	if terakhir.Valid && now.Sub(terakhir.Time) < jedaPerbaruiManual {
		shared.WriteError(w, http.StatusTooManyRequests, "Baru saja diperbarui. Coba lagi beberapa menit lagi.")
		return
	}
	c, batal := context.WithTimeout(r.Context(), 45*time.Second)
	err = ambil(c, h.q, id, now)
	batal()
	var gs *galatSerpApi
	if err != nil && !errors.As(err, &gs) {
		log.Printf("[ERROR] ulasangoogle perbarui ambil: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memperbarui Ulasan Google.")
		return
	}
	// Galat SerpApi sudah dicatat: kartu menampilkannya dari galat_terakhir.
	if v, ok := h.muatView(w, r.Context(), id); ok {
		shared.WriteJSON(w, http.StatusOK, v)
	}
}

// Publik GET /api/public/v1/ulasan-google?brand_id= untuk web dan app. Nonaktif atau belum ada salinan:
// 200 dengan ulasan [] (bagian disembunyikan, tanpa galat).
func (h *Handler) Publik(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("brand_id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Brand wajib diisi.")
		return
	}
	k, err := bacaKonfig(r.Context(), h.q, id)
	var sembunyi map[string]bool
	if err == nil {
		sembunyi, err = bacaSembunyi(r.Context(), h.q, id)
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle publik: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat ulasan.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, k.publik(sembunyi))
}

type sembunyiRequest struct {
	Kunci    string `json:"kunci"`
	Sembunyi bool   `json:"sembunyi"`
}

// Sembunyi PUT /api/admin/brands/{id}/ulasan-google/sembunyi: sembunyikan atau tampilkan lagi satu ulasan di web dan
// app. Menyembunyikan hanya untuk ulasan yang ada di salinan; menampilkan lagi selalu boleh.
func (h *Handler) Sembunyi(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	var req sembunyiRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Kunci) == "" {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	k, err := bacaKonfig(r.Context(), h.q, id)
	if err != nil {
		log.Printf("[ERROR] ulasangoogle sembunyi baca: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan.")
		return
	}
	var admin any
	if a := identity.GetAdminUserID(r.Context()); a > 0 {
		admin = a
	}
	if req.Sembunyi {
		var target *Ulasan
		for _, u := range k.ulasan() {
			if kunciUlasan(u) == req.Kunci {
				u := u
				target = &u
				break
			}
		}
		if target == nil {
			shared.WriteError(w, http.StatusNotFound, "Ulasan tidak ditemukan.")
			return
		}
		_, err = h.q.ExecContext(r.Context(), `INSERT IGNORE INTO ulasan_google_sembunyi (brand_id, kunci, nama, dibuat_oleh)
			VALUES (?, ?, ?, ?)`, id, req.Kunci, potong(target.Nama, 120), admin)
	} else {
		_, err = h.q.ExecContext(r.Context(), `DELETE FROM ulasan_google_sembunyi WHERE brand_id = ? AND kunci = ?`, id, req.Kunci)
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle sembunyi: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan.")
		return
	}
	log.Printf("[AUDIT] ulasan_google_sembunyi brand=%d admin=%v kunci=%s sembunyi=%v", id, admin, req.Kunci, req.Sembunyi)
	if v, ok := h.muatView(w, r.Context(), id); ok {
		shared.WriteJSON(w, http.StatusOK, v)
	}
}

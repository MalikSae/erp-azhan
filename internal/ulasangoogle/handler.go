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

// Handler: rute admin (izin brand.edit) dan endpoint publik. latar: pengambilan SerpApi berjalan di goroutine
// (API); false di tes supaya berjalan langsung di transaksi uji.
type Handler struct {
	q     dbq
	latar bool
}

func NewHandler(db *sql.DB) *Handler { return &Handler{q: db, latar: true} }

// halamanParam: ?halaman= mulai 1; kosong = 1.
func halamanParam(r *http.Request) (int, bool) {
	s := r.URL.Query().Get("halaman")
	if s == "" {
		return 1, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= 1 && n <= 10000
}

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
	var tersimpan, tampil int
	if err == nil {
		tersimpan, tampil, err = hitungUlasan(ctx, h.q, id)
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle baca: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat Ulasan Google.")
		return nil, false
	}
	return k.view(tersimpan, tampil, sedangBerjalan(id)), true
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
		_, err = h.q.ExecContext(r.Context(), `UPDATE ulasan_google_brand SET rating = NULL, jumlah = 0, tautan = '',
			diambil_at = NULL, galat_terakhir = NULL, galat_at = NULL WHERE brand_id = ?`, id)
		if err == nil {
			err = hapusUlasanBrand(r.Context(), h.q, id)
		}
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle put: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan Ulasan Google.")
		return
	}
	log.Printf("[AUDIT] ulasan_google brand=%d admin=%v aktif=%v tempat_diubah=%v kunci_diganti=%v kunci_dihapus=%v",
		id, admin, req.Aktif, tempatBerubah, kunciBaru != "", req.HapusKunci)
	// Pengambilan berjalan di latar; dashboard memantau sedang_diambil.
	if req.Aktif && (tempatBerubah || kunciBaru != "" || !k.DiambilAt.Valid) {
		h.mulaiAmbil(id)
	}
	if v, ok := h.muatView(w, r.Context(), id); ok {
		shared.WriteJSON(w, http.StatusOK, v)
	}
}

// Perbarui POST /api/admin/brands/{id}/ulasan-google/perbarui: admin mengambil ulasan baru (±sebulan sekali).
// Berjalan di latar; jawaban langsung dengan sedang_diambil = true, dashboard memantau lewat GET.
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
	if sedangBerjalan(id) {
		shared.WriteError(w, http.StatusConflict, "Ulasan sedang diambil.")
		return
	}
	terakhir := k.DiambilAt
	if k.GalatAt.Valid && (!terakhir.Valid || k.GalatAt.Time.After(terakhir.Time)) {
		terakhir = k.GalatAt
	}
	if terakhir.Valid && time.Since(terakhir.Time) < jedaPerbaruiManual {
		shared.WriteError(w, http.StatusTooManyRequests, "Baru saja diperbarui. Coba lagi beberapa menit lagi.")
		return
	}
	if !h.mulaiAmbil(id) {
		shared.WriteError(w, http.StatusConflict, "Ulasan sedang diambil.")
		return
	}
	// Galat SerpApi dicatat di galat_terakhir dan tampil di kartu.
	if v, ok := h.muatView(w, r.Context(), id); ok {
		shared.WriteJSON(w, http.StatusOK, v)
	}
}

// Publik GET /api/public/v1/ulasan-google?brand_id= untuk web dan app: ringkasan Google + 10 ulasan terbaru yang
// tampil. Nonaktif atau belum pernah diambil: 200 dengan ulasan [] (bagian disembunyikan, tanpa galat).
func (h *Handler) Publik(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("brand_id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Brand wajib diisi.")
		return
	}
	s := Salinan{Ulasan: []Ulasan{}}
	k, err := bacaKonfig(r.Context(), h.q, id)
	if err == nil && k.tayang() {
		s.Jumlah, s.Tautan = k.Jumlah, k.Tautan
		if k.Rating.Valid {
			r := k.Rating.Float64
			s.Rating = &r
		}
		_, s.JumlahTampil, err = hitungUlasan(r.Context(), h.q, id)
		if err == nil {
			s.Ulasan, err = ulasanTampil(r.Context(), h.q, id, 0, maksTampil)
		}
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle publik: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat ulasan.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, s)
}

// Semua GET /api/public/v1/ulasan-google/semua?brand_id=&halaman= untuk "Lihat semua ulasan": 20 per halaman,
// terbaru dulu, tanpa yang disembunyikan. Nonaktif: daftar kosong.
func (h *Handler) Semua(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Query().Get("brand_id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Brand wajib diisi.")
		return
	}
	hal, ok := halamanParam(r)
	if !ok {
		shared.WriteError(w, http.StatusBadRequest, "Halaman tidak valid.")
		return
	}
	d := DaftarUlasan{Ulasan: []Ulasan{}, Halaman: hal, PerHalaman: perHalaman}
	k, err := bacaKonfig(r.Context(), h.q, id)
	if err == nil && k.tayang() {
		_, d.Total, err = hitungUlasan(r.Context(), h.q, id)
		if err == nil {
			d.Ulasan, err = ulasanTampil(r.Context(), h.q, id, (hal-1)*perHalaman, perHalaman)
		}
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle semua: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat ulasan.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, d)
}

// Daftar GET /api/admin/brands/{id}/ulasan-google/ulasan?halaman=: semua ulasan tersimpan beserta status
// sembunyi, 20 per halaman, terbaru dulu.
func (h *Handler) Daftar(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	hal, ok := halamanParam(r)
	if !ok {
		shared.WriteError(w, http.StatusBadRequest, "Halaman tidak valid.")
		return
	}
	d := daftarAdmin{Halaman: hal, PerHalaman: perHalaman}
	var err error
	d.Total, _, err = hitungUlasan(r.Context(), h.q, id)
	if err == nil {
		d.Ulasan, err = ulasanSemua(r.Context(), h.q, id, (hal-1)*perHalaman, perHalaman)
	}
	if err != nil {
		log.Printf("[ERROR] ulasangoogle daftar: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat ulasan.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, d)
}

type sembunyiRequest struct {
	Kunci    string `json:"kunci"`
	Sembunyi bool   `json:"sembunyi"`
}

// Sembunyi PUT /api/admin/brands/{id}/ulasan-google/sembunyi: sembunyikan atau tampilkan lagi satu ulasan di web dan
// app. Menyembunyikan hanya untuk ulasan tersimpan; menampilkan lagi selalu boleh. Jawaban = jawaban GET.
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
	var admin any
	if a := identity.GetAdminUserID(r.Context()); a > 0 {
		admin = a
	}
	var err error
	if req.Sembunyi {
		nama, ada, e := namaUlasan(r.Context(), h.q, id, req.Kunci)
		if e == nil && !ada {
			shared.WriteError(w, http.StatusNotFound, "Ulasan tidak ditemukan.")
			return
		}
		err = e
		if err == nil {
			_, err = h.q.ExecContext(r.Context(), `INSERT IGNORE INTO ulasan_google_sembunyi (brand_id, kunci, nama, dibuat_oleh)
				VALUES (?, ?, ?, ?)`, id, req.Kunci, potong(nama, 120), admin)
		}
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

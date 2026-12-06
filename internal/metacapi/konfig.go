package metacapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"
)

// Konfigurasi CAPI per brand di dashboard ERP (keputusan K-6): Pixel ID, token (tulis-saja), sakelar aktif, event uji.
// Rute dijaga izin brand.edit (hanya Super Admin).

type konfig struct {
	BrandID    int64
	PixelID    string
	Aktif      bool
	TokenAkhir string
	tokenEnc   []byte
}

func bacaKonfig(ctx context.Context, q dbq, brandID int64) (*konfig, error) {
	k := konfig{BrandID: brandID}
	err := q.QueryRowContext(ctx, `SELECT pixel_id, aktif, token_akhir, token_enc FROM meta_capi_brand WHERE brand_id = ?`, brandID).
		Scan(&k.PixelID, &k.Aktif, &k.TokenAkhir, &k.tokenEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return &k, nil
	}
	return &k, err
}

// Handler: rute admin konfigurasi CAPI.
type Handler struct{ q dbq }

func NewHandler(db *sql.DB) *Handler { return &Handler{q: db} }

var (
	polaPixel = regexp.MustCompile(`^[0-9]{8,20}$`) // sama dengan validasi Pixel di menu Tracking CMS
	polaToken = regexp.MustCompile(`^[A-Za-z0-9_\-|.]{20,1000}$`)
)

type ringkasan struct {
	Terkirim      int     `json:"terkirim"`
	Antre         int     `json:"antre"`
	Gagal         int     `json:"gagal"`
	Kedaluwarsa   int     `json:"kedaluwarsa"`
	GalatTerakhir *string `json:"galat_terakhir"`
}

type konfigView struct {
	PixelID        string    `json:"pixel_id"`
	Aktif          bool      `json:"aktif"`
	TokenTersimpan bool      `json:"token_tersimpan"`
	TokenAkhir     string    `json:"token_akhir"`
	KunciTersedia  bool      `json:"kunci_tersedia"`
	Ringkasan7Hari ringkasan `json:"ringkasan_7_hari"`
}

func brandIDParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		shared.WriteError(w, http.StatusBadRequest, "Brand tidak valid.")
		return 0, false
	}
	return id, true
}

func (h *Handler) view(ctx context.Context, brandID int64) (*konfigView, error) {
	var ada int
	if err := h.q.QueryRowContext(ctx, `SELECT COUNT(*) FROM brands WHERE id = ?`, brandID).Scan(&ada); err != nil {
		return nil, err
	}
	if ada == 0 {
		return nil, sql.ErrNoRows
	}
	k, err := bacaKonfig(ctx, h.q, brandID)
	if err != nil {
		return nil, err
	}
	v := konfigView{PixelID: k.PixelID, Aktif: k.Aktif, TokenTersimpan: len(k.tokenEnc) > 0, TokenAkhir: k.TokenAkhir, KunciTersedia: kunciTersedia()}
	rows, err := h.q.QueryContext(ctx, `SELECT status, COUNT(*) FROM meta_capi_event WHERE brand_id = ? AND landing_page_id IS NULL AND dibuat_at >= ? GROUP BY status`,
		brandID, time.Now().Add(-7*24*time.Hour))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var s string
		var n int
		if err := rows.Scan(&s, &n); err != nil {
			rows.Close()
			return nil, err
		}
		switch s {
		case "terkirim":
			v.Ringkasan7Hari.Terkirim = n
		case "antre":
			v.Ringkasan7Hari.Antre = n
		case "gagal":
			v.Ringkasan7Hari.Gagal = n
		case "kedaluwarsa":
			v.Ringkasan7Hari.Kedaluwarsa = n
		}
	}
	rows.Close()
	var galat sql.NullString
	err = h.q.QueryRowContext(ctx, `SELECT galat_terakhir FROM meta_capi_event WHERE brand_id = ? AND landing_page_id IS NULL AND galat_terakhir IS NOT NULL ORDER BY id DESC LIMIT 1`, brandID).Scan(&galat)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if galat.Valid {
		v.Ringkasan7Hari.GalatTerakhir = &galat.String
	}
	return &v, nil
}

// Get GET /api/admin/brands/{id}/meta-capi
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	v, err := h.view(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
		return
	}
	if err != nil {
		log.Printf("[ERROR] metacapi get: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat pengaturan Meta.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, v)
}

type simpanRequest struct {
	PixelID    string  `json:"pixel_id"`
	Aktif      bool    `json:"aktif"`
	Token      *string `json:"token"`       // diisi = ganti token; kosong/null = biarkan
	HapusToken bool    `json:"hapus_token"` // true = hapus token tersimpan
}

// Put PUT /api/admin/brands/{id}/meta-capi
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
	pixel := strings.TrimSpace(req.PixelID)
	if pixel != "" && !polaPixel.MatchString(pixel) {
		shared.WriteError(w, http.StatusBadRequest, "Pixel ID harus 8 sampai 20 angka.")
		return
	}
	k, err := bacaKonfig(r.Context(), h.q, id)
	if err != nil {
		log.Printf("[ERROR] metacapi put baca: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan pengaturan Meta.")
		return
	}
	tokenBaru := ""
	if req.Token != nil {
		tokenBaru = strings.TrimSpace(*req.Token)
	}
	if tokenBaru != "" && !polaToken.MatchString(tokenBaru) {
		shared.WriteError(w, http.StatusBadRequest, "Isian Conversions API tidak valid. Tempel ulang dari Events Manager.")
		return
	}
	adaToken := (len(k.tokenEnc) > 0 && !req.HapusToken) || tokenBaru != ""
	if req.Aktif && (pixel == "" || !adaToken) {
		shared.WriteError(w, http.StatusBadRequest, "Isi Pixel ID dan Conversions API sebelum mengaktifkan.")
		return
	}
	enc, akhir := k.tokenEnc, k.TokenAkhir
	if req.HapusToken {
		enc, akhir = nil, ""
	}
	if tokenBaru != "" {
		enc, err = enkripsi(tokenBaru)
		if err != nil {
			if errors.Is(err, errKunciTidakAda) {
				shared.WriteError(w, http.StatusBadRequest, err.Error())
				return
			}
			log.Printf("[ERROR] metacapi enkripsi: %v", err)
			shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan pengaturan Meta.")
			return
		}
		akhir = tokenBaru[len(tokenBaru)-4:]
	}
	var admin any
	if a := identity.GetAdminUserID(r.Context()); a > 0 {
		admin = a
	}
	_, err = h.q.ExecContext(r.Context(), `INSERT INTO meta_capi_brand (brand_id, pixel_id, token_enc, token_akhir, aktif, diubah_oleh)
		VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE pixel_id = VALUES(pixel_id), token_enc = VALUES(token_enc), token_akhir = VALUES(token_akhir),
			aktif = VALUES(aktif), diubah_oleh = VALUES(diubah_oleh)`, id, pixel, enc, akhir, req.Aktif, admin)
	if err != nil {
		if strings.Contains(err.Error(), "1452") {
			shared.WriteError(w, http.StatusNotFound, "Brand tidak ditemukan.")
			return
		}
		log.Printf("[ERROR] metacapi put: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan pengaturan Meta.")
		return
	}
	log.Printf("[AUDIT] meta_capi brand=%d admin=%v aktif=%v pixel_diisi=%v token_diganti=%v token_dihapus=%v",
		id, admin, req.Aktif, pixel != "", tokenBaru != "", req.HapusToken)
	v, err := h.view(r.Context(), id)
	if err != nil {
		log.Printf("[ERROR] metacapi put view: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memuat pengaturan Meta.")
		return
	}
	shared.WriteJSON(w, http.StatusOK, v)
}

type ujiRequest struct {
	TestEventCode string `json:"test_event_code"`
}

var polaTestCode = regexp.MustCompile(`^[A-Za-z0-9]{3,40}$`)

// Uji POST /api/admin/brands/{id}/meta-capi/uji: satu event uji dengan kode Test Events dari Events Manager.
// Tidak dihitung Meta sebagai konversi. Memakai Pixel ID dan token tersimpan.
func (h *Handler) Uji(w http.ResponseWriter, r *http.Request) {
	id, ok := brandIDParam(w, r)
	if !ok {
		return
	}
	var req ujiRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	code := strings.TrimSpace(req.TestEventCode)
	if !polaTestCode.MatchString(code) {
		shared.WriteError(w, http.StatusBadRequest, "Isi kode uji dari tab Test Events di Events Manager.")
		return
	}
	k, err := bacaKonfig(r.Context(), h.q, id)
	if err != nil {
		log.Printf("[ERROR] metacapi uji: %v", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal mengirim event uji.")
		return
	}
	if k.PixelID == "" || len(k.tokenEnc) == 0 {
		shared.WriteError(w, http.StatusBadRequest, "Simpan Pixel ID dan Conversions API dulu.")
		return
	}
	token, err := dekripsi(k.tokenEnc)
	if err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Conversions API tersimpan tidak bisa dibuka. Isi ulang Conversions API.")
		return
	}
	now := time.Now()
	e := event{
		EventName: "PageView", EventTime: now.Unix(), EventID: fmt.Sprintf("uji-%d-%d", id, now.UnixNano()),
		ActionSource: "system_generated",
		UserData:     userData{ExternalID: []string{hashSHA256(fmt.Sprintf("uji:%d", now.UnixNano()))}, Country: []string{negaraID}},
	}
	raw, _ := json.Marshal(e)
	diterima, err := kirim(r.Context(), k.PixelID, token, []json.RawMessage{raw}, code)
	if err != nil {
		var gm *galatMeta
		pesan := "Meta tidak bisa dihubungi. Coba lagi."
		if errors.As(err, &gm) && gm.Status > 0 {
			pesan = "Meta menolak: " + gm.Pesan
		}
		shared.WriteError(w, http.StatusBadGateway, pesan)
		return
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"diterima": diterima})
}

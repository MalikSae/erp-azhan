package layanan

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/bankaccount"
	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/media"
	"erp-azhan/api/internal/shared"
)

type Handler struct {
	db        *sql.DB
	dirUnggah string
	now       func() time.Time
}

func NewHandler(db *sql.DB) *Handler { return &Handler{db: db, dirUnggah: "uploads", now: time.Now} }

func tulisGalat(w http.ResponseWriter, err error) {
	var val *ErrValidasi
	var kon *ErrKonflik
	var unggah *media.UploadError
	switch {
	case errors.As(err, &val):
		shared.WriteError(w, http.StatusBadRequest, val.Pesan)
	case errors.As(err, &unggah):
		shared.WriteError(w, http.StatusBadRequest, unggah.Message)
	case errors.As(err, &kon):
		shared.WriteError(w, http.StatusConflict, kon.Pesan)
	case errors.Is(err, ErrTidakAda), errors.Is(err, ErrPesananTidakAda):
		shared.WriteError(w, http.StatusNotFound, err.Error())
	default:
		log.Printf("[ERROR] layanan: %v", err)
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
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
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

// ─── Admin: katalog ──────────────────────────────────────────────────────────

// Daftar GET /api/admin/layanan?brand_id=&q=
func (h *Handler) Daftar(w http.ResponseWriter, r *http.Request) {
	items, err := Daftar(r.Context(), h.db, brandAdmin(r, 0), r.URL.Query().Get("q"))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, items)
}

// Detail GET /api/admin/layanan/{id}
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

// Buat POST /api/admin/layanan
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
	id, err := Buat(r.Context(), h.db, h.dirUnggah, identity.GetAdminUserID(r.Context()), in)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	l, err := Ambil(r.Context(), h.db, id, nil)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusCreated, l)
}

// Ubah PUT /api/admin/layanan/{id}
func (h *Handler) Ubah(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var in Input
	if !baca(w, r, &in) {
		return
	}
	scope := identity.GetBrandID(r.Context())
	if err := Ubah(r.Context(), h.db, h.dirUnggah, id, scope, in); err != nil {
		tulisGalat(w, err)
		return
	}
	l, err := Ambil(r.Context(), h.db, id, scope)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, l)
}

// Hapus DELETE /api/admin/layanan/{id}
func (h *Handler) Hapus(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := Hapus(r.Context(), h.db, id, identity.GetBrandID(r.Context())); err != nil {
		tulisGalat(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ─── Admin: pesanan ──────────────────────────────────────────────────────────

// DaftarPesanan GET /api/admin/pesanan-layanan?brand_id=&status=&q=
func (h *Handler) DaftarPesanan(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := DaftarPesanan(r.Context(), h.db, FilterPesanan{BrandID: brandAdmin(r, 0), Status: q.Get("status"), Cari: q.Get("q")})
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, items)
}

func (h *Handler) tulisPesananAdmin(w http.ResponseWriter, r *http.Request, id int64, kode int) {
	p, err := AmbilPesanan(r.Context(), h.db, id, identity.GetBrandID(r.Context()))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, kode, p)
}

// DetailPesanan GET /api/admin/pesanan-layanan/{id}
func (h *Handler) DetailPesanan(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	h.tulisPesananAdmin(w, r, id, http.StatusOK)
}

// validasiBuktiAdmin: bukti yang dicatat admin harus unggahan resmi kategori payment-proofs brand itu.
func (h *Handler) validasiBuktiAdmin(r *http.Request, bukti *string) error {
	b := teksOpsional(bukti)
	if b == nil {
		return nil
	}
	return media.ValidateAdminPaymentProof(r.Context(), h.db, *b, identity.GetBrandID(r.Context()))
}

// BuatPesanan POST /api/admin/pesanan-layanan
func (h *Handler) BuatPesanan(w http.ResponseWriter, r *http.Request) {
	var in InputPesanan
	if !baca(w, r, &in) {
		return
	}
	if in.Dibayar {
		if err := h.validasiBuktiAdmin(r, in.BuktiURL); err != nil {
			tulisGalat(w, err)
			return
		}
	} else {
		in.BuktiURL = nil
	}
	id, err := BuatAdmin(r.Context(), h.db, identity.GetBrandID(r.Context()), identity.GetAdminUserID(r.Context()), in, h.now())
	if err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAdmin(w, r, id, http.StatusCreated)
}

// Verifikasi PUT /api/admin/pesanan-layanan/{id}/verifikasi: {terima, alasan}
func (h *Handler) Verifikasi(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req struct {
		Terima bool   `json:"terima"`
		Alasan string `json:"alasan"`
	}
	if !baca(w, r, &req) {
		return
	}
	err := Verifikasi(r.Context(), h.db, id, identity.GetBrandID(r.Context()), identity.GetAdminUserID(r.Context()), req.Terima, req.Alasan, h.now())
	if err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAdmin(w, r, id, http.StatusOK)
}

// CatatBayar PUT /api/admin/pesanan-layanan/{id}/bayar: {bukti_url}
func (h *Handler) CatatBayar(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req struct {
		BuktiURL *string `json:"bukti_url"`
	}
	if !baca(w, r, &req) {
		return
	}
	if err := h.validasiBuktiAdmin(r, req.BuktiURL); err != nil {
		tulisGalat(w, err)
		return
	}
	if err := CatatBayar(r.Context(), h.db, id, identity.GetBrandID(r.Context()), identity.GetAdminUserID(r.Context()), req.BuktiURL, h.now()); err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAdmin(w, r, id, http.StatusOK)
}

// Selesaikan PUT /api/admin/pesanan-layanan/{id}/selesai: {hasil_jenis, hasil_url}
func (h *Handler) Selesaikan(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var in InputSelesai
	if !baca(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.HasilJenis) == HasilFile && strings.TrimSpace(in.HasilURL) != "" {
		err := media.ValidateAdminProof(r.Context(), h.db, strings.TrimSpace(in.HasilURL), identity.GetBrandID(r.Context()), KategoriHasil)
		if err != nil {
			shared.WriteError(w, http.StatusBadRequest, "Berkas hasil harus diunggah melalui formulir ini.")
			return
		}
	}
	if err := Selesaikan(r.Context(), h.db, id, identity.GetBrandID(r.Context()), in, h.now()); err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAdmin(w, r, id, http.StatusOK)
}

// BatalAdmin PUT /api/admin/pesanan-layanan/{id}/batal: {alasan}
func (h *Handler) BatalAdmin(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req struct {
		Alasan string `json:"alasan"`
	}
	if !baca(w, r, &req) {
		return
	}
	if err := BatalAdmin(r.Context(), h.db, id, identity.GetBrandID(r.Context()), identity.GetAdminUserID(r.Context()), req.Alasan, h.now()); err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAdmin(w, r, id, http.StatusOK)
}

// UbahCatatan PUT /api/admin/pesanan-layanan/{id}/catatan: {catatan}
func (h *Handler) UbahCatatan(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req struct {
		Catatan *string `json:"catatan"`
	}
	if !baca(w, r, &req) {
		return
	}
	if err := UbahCatatan(r.Context(), h.db, id, identity.GetBrandID(r.Context()), req.Catatan); err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAdmin(w, r, id, http.StatusOK)
}

// CariAkun GET /api/admin/pesanan-layanan/akun?brand_id=&q=
func (h *Handler) CariAkun(w http.ResponseWriter, r *http.Request) {
	items, err := CariAkun(r.Context(), h.db, brandAdmin(r, 0), r.URL.Query().Get("q"))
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

// Katalog GET /api/public/v1/layanan?brand_id=
func (h *Handler) Katalog(w http.ResponseWriter, r *http.Request) {
	brand, ok := brandPublik(w, r)
	if !ok {
		return
	}
	items, err := Katalog(r.Context(), h.db, brand)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, items)
}

// DetailPublik GET /api/public/v1/layanan/{slug}?brand_id=
func (h *Handler) DetailPublik(w http.ResponseWriter, r *http.Request) {
	brand, ok := brandPublik(w, r)
	if !ok {
		return
	}
	p, _, err := DetailPublik(r.Context(), h.db, brand, chi.URLParam(r, "slug"))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, p)
}

// ─── Akun pembeli ────────────────────────────────────────────────────────────

// PesananAkunView: detail pesanan untuk pembeli, beserta rekening tujuan saat menunggu pembayaran.
type PesananAkunView struct {
	Pesanan
	Rekening []bankaccount.BankAccount `json:"rekening"`
}

func (h *Handler) tulisPesananAkun(w http.ResponseWriter, r *http.Request, id int64, kode int) {
	akun := identity.GetCustomerAccountID(r.Context())
	p, err := SatuPesananAkun(r.Context(), h.db, id, akun)
	if err != nil {
		tulisGalat(w, err)
		return
	}
	view := PesananAkunView{Pesanan: p.untukAkun(), Rekening: []bankaccount.BankAccount{}}
	if p.Status == PesananMenunggu {
		brand := p.BrandID
		rek, err := bankaccount.NewRepository(h.db).List(r.Context(), &brand, true)
		if err != nil {
			tulisGalat(w, err)
			return
		}
		if rek != nil {
			view.Rekening = rek
		}
	}
	shared.WriteJSON(w, kode, view)
}

// BuatPesananAkun POST /api/account/pesanan-layanan: {layanan_id, jumlah, catatan}
func (h *Handler) BuatPesananAkun(w http.ResponseWriter, r *http.Request) {
	var in InputPesanan
	if !baca(w, r, &in) {
		return
	}
	ctx := r.Context()
	id, err := BuatMandiri(ctx, h.db, identity.GetCustomerAccountID(ctx), identity.GetCustomerBrandID(ctx),
		InputPesanan{LayananID: in.LayananID, Jumlah: in.Jumlah, Catatan: in.Catatan}, h.now())
	if err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAkun(w, r, id, http.StatusCreated)
}

// DaftarPesananAkun GET /api/account/pesanan-layanan
func (h *Handler) DaftarPesananAkun(w http.ResponseWriter, r *http.Request) {
	items, err := PesananAkun(r.Context(), h.db, identity.GetCustomerAccountID(r.Context()))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, items)
}

// DetailPesananAkun GET /api/account/pesanan-layanan/{id}
func (h *Handler) DetailPesananAkun(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	h.tulisPesananAkun(w, r, id, http.StatusOK)
}

// KirimBuktiAkun POST /api/account/pesanan-layanan/{id}/bukti: {bukti_url} dari /api/account/media/upload.
func (h *Handler) KirimBuktiAkun(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var req struct {
		BuktiURL string `json:"bukti_url"`
	}
	if !baca(w, r, &req) {
		return
	}
	ctx := r.Context()
	akun := identity.GetCustomerAccountID(ctx)
	bukti := strings.TrimSpace(req.BuktiURL)
	if err := media.ValidateCustomerUpload(ctx, h.db, bukti, akun); err != nil {
		tulisGalat(w, err)
		return
	}
	if err := KirimBukti(ctx, h.db, id, akun, bukti, h.now()); err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAkun(w, r, id, http.StatusOK)
}

// BatalAkun POST /api/account/pesanan-layanan/{id}/batal
func (h *Handler) BatalAkun(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if err := BatalAkun(r.Context(), h.db, id, identity.GetCustomerAccountID(r.Context()), h.now()); err != nil {
		tulisGalat(w, err)
		return
	}
	h.tulisPesananAkun(w, r, id, http.StatusOK)
}

var polaHasil = regexp.MustCompile(`^/api/admin/media/layanan-hasil/([0-9a-f-]{36}\.[a-z0-9]+)$`)

// UnduhHasil GET /api/account/pesanan-layanan/{id}/hasil: berkas hasil pesanan milik akun.
func (h *Handler) UnduhHasil(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	p, err := SatuPesananAkun(r.Context(), h.db, id, identity.GetCustomerAccountID(r.Context()))
	if err != nil {
		tulisGalat(w, err)
		return
	}
	if p.Status != PesananSelesai || p.HasilJenis == nil || *p.HasilJenis != HasilFile || p.HasilURL == nil {
		shared.WriteError(w, http.StatusNotFound, "Berkas tidak ditemukan.")
		return
	}
	m := polaHasil.FindStringSubmatch(*p.HasilURL)
	if m == nil {
		shared.WriteError(w, http.StatusNotFound, "Berkas tidak ditemukan.")
		return
	}
	path := filepath.Join(h.dirUnggah, KategoriHasil, m[1])
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		shared.WriteError(w, http.StatusNotFound, "Berkas tidak ditemukan.")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", `attachment; filename="`+p.Kode+filepath.Ext(m[1])+`"`)
	http.ServeFile(w, r, path)
}

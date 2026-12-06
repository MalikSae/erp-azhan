package media

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// uploadQuota membatasi jumlah berkas dan total byte per kunci dalam jendela waktu. reserve
// memeriksa dan mencatat secara atomik (tidak bisa diakali permintaan paralel).
type uploadQuota struct {
	mu        sync.Mutex
	files     int
	bytes     int64
	window    time.Duration
	pemakaian map[string]*quotaUse
}

type quotaUse struct {
	files int
	bytes int64
	start time.Time
}

func newUploadQuota(files int, bytes int64, window time.Duration) *uploadQuota {
	return &uploadQuota{files: files, bytes: bytes, window: window, pemakaian: map[string]*quotaUse{}}
}

func (q *uploadQuota) reserve(key string, size int64) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	if len(q.pemakaian) > 10000 {
		for k, u := range q.pemakaian {
			if now.Sub(u.start) > q.window {
				delete(q.pemakaian, k)
			}
		}
	}
	u, ok := q.pemakaian[key]
	if !ok || now.Sub(u.start) > q.window {
		u = &quotaUse{start: now}
		q.pemakaian[key] = u
	}
	if u.files+1 > q.files || u.bytes+size > q.bytes {
		return false
	}
	u.files++
	u.bytes += size
	return true
}

var validCategoryRegex = regexp.MustCompile(`^[a-zA-Z0-9\-]+$`)

// Batas unggahan (tinjauan keamanan 2026-10-22). Satu tempat untuk semua jalur unggah.
const (
	// MaxUploadBytes: ukuran berkas maksimum (foto bukti transfer dari HP biasanya < 10 MB;
	// azhan-booking juga membatasi 10 MB di sisi klien).
	MaxUploadBytes = 10 << 20
	// multipartOverhead: ruang untuk boundary dan field lain di body multipart.
	multipartOverhead = 512 << 10

	customerUploadFilesPerDay = 20        // berkas per akun pelanggan per 24 jam
	customerUploadBytesPerDay = 100 << 20 // total byte per akun pelanggan per 24 jam
	customerUploadIPPerHour   = 60        // unggahan pelanggan per IP per jam
	adminUploadIPPerHour      = 300       // unggahan admin per IP per jam
)

// adminUploadCategoryPerms: kategori yang boleh diunggah lewat /api/admin/media/upload beserta
// izin yang dibutuhkan (salah satu cukup). Kategori di luar daftar ditolak. Disusun dari pemanggil
// nyata di dashboard (frontend/*/uploadMedia) dan route yang memakai URL-nya.
var adminUploadCategoryPerms = map[string][]string{
	"dokumen-jamaah":  {"dokumen.edit"},
	"payment-proofs":  {"payment.edit", "agen.approve", "agen.payout.approve"},
	"brand-logos":     {"brand.edit"},
	"brand-icons":     {"brand.edit"},
	"brand-og":        {"brand.edit"},
	"bank-logos":      {"bankaccount.edit"},
	"hotel-photos":    {"masterdata.edit"},
	"hotel-logos":     {"masterdata.edit"},
	"airline-logos":   {"masterdata.edit"},
	"perlengkapan":    {"masterdata.edit"},
	"schedule-brosur": {"schedule.edit"},
	"banner-promosi":  {"banner.manage"},
	"haramain":        {"haramain.manage"},
	"layanan":         {"layanan.manage"},
	"landing-page":    {"landingpage.manage"},
	"layanan-hasil":   {"layanan.manage"},
}

// protectedViewPerms: izin untuk GET /api/admin/media/{category}/{file} (berlaku juga untuk user
// holding tanpa brand). Bukti bayar pelanggan disimpan di kategori dokumen-jamaah (unggahan akun),
// jadi peran keuangan/agen boleh membuka berkas dokumen-jamaah yang BUKAN dokumen identitas
// (tidak tercatat di dokumen_jamaah), lihat canViewCategory.
var protectedViewPerms = map[string][]string{
	"dokumen-jamaah": {"dokumen.view"},
	"payment-proofs": {"payment.view", "agen.view", "agen.approve", "agen.payout.approve"},
	"layanan-hasil":  {"layanan.manage"},
}

// akun.view: foto profil akun (bukan dokumen identitas jamaah) boleh dilihat admin yang melihat daftar akun.
var buktiViewPerms = []string{"payment.view", "agen.view", "agen.approve", "agen.payout.approve", "akun.view"}

// Handler struct
type Handler struct {
	db            *sql.DB
	customerQuota *uploadQuota
	customerIP    *shared.WindowLimiter
	adminIP       *shared.WindowLimiter
}

var publicCategories = map[string]struct{}{
	"brand-logos":     {},
	"brand-icons":     {},
	"hotel-logos":     {},
	"hotel-photos":    {},
	"airline-logos":   {},
	"bank-logos":      {},
	"schedule-brosur": {},
	"banner-promosi":  {},
	"haramain":        {},
	"ulasan-haramain": {},
	"layanan":         {},
	"landing-page":    {},
}

var protectedCategories = map[string]struct{}{
	"dokumen-jamaah": {},
	"payment-proofs": {},
	"layanan-hasil":  {},
}

// NewHandler creates a new media handler
func NewHandler(db *sql.DB) *Handler {
	return &Handler{
		db:            db,
		customerQuota: newUploadQuota(customerUploadFilesPerDay, customerUploadBytesPerDay, 24*time.Hour),
		customerIP:    shared.NewWindowLimiter(customerUploadIPPerHour, time.Hour),
		adminIP:       shared.NewWindowLimiter(adminUploadIPPerHour, time.Hour),
	}
}

func hasAnyPermission(ctx context.Context, perms []string) bool {
	for _, p := range perms {
		if identity.HasPermission(ctx, p) {
			return true
		}
	}
	return false
}

// canViewCategory memeriksa izin baca berkas terlindungi sesuai kategorinya.
func (h *Handler) canViewCategory(r *http.Request, category, name string) bool {
	ctx := r.Context()
	if hasAnyPermission(ctx, protectedViewPerms[category]) {
		return true
	}
	// Pengelola layanan: hanya bukti transfer yang tercatat di pesanan layanan.
	if category == "dokumen-jamaah" && identity.HasPermission(ctx, "layanan.manage") {
		var bukti bool
		err := h.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM pesanan_layanan WHERE bukti_url = ?)`,
			"/api/admin/media/"+category+"/"+name).Scan(&bukti)
		if err == nil && bukti {
			return true
		}
	}
	if category != "dokumen-jamaah" || !hasAnyPermission(ctx, buktiViewPerms) {
		return false
	}
	// Tanpa dokumen.view: hanya berkas yang bukan dokumen identitas jamaah, termasuk versi lamanya
	// (mis. bukti transfer).
	var dokumen bool
	canonical, legacy := "/api/admin/media/"+category+"/"+name, "/uploads/"+category+"/"+name
	err := h.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM dokumen_jamaah WHERE file_url IN (?,?)) OR EXISTS(SELECT 1 FROM dokumen_jamaah_versions WHERE file_url IN (?,?))`,
		canonical, legacy, canonical, legacy).Scan(&dokumen)
	return err == nil && !dokumen
}

// ServePublic serves only non-sensitive branding media. It deliberately
// rejects directory requests so uploads can never be enumerated.
func (h *Handler) ServePublic(w http.ResponseWriter, r *http.Request) {
	category := chi.URLParam(r, "category")
	filename := chi.URLParam(r, "filename")
	if _, ok := publicCategories[category]; !ok || !safeFilename(filename) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", publicMediaCacheControl(filename))
	if lebar := lebarDiminta(r.URL.Query().Get("w")); lebar > 0 {
		p, err := pathVarian(filepath.Join(".", "uploads"), category, filename, lebar)
		if err == nil {
			http.ServeFile(w, r, p)
			return
		}
		if !errors.Is(err, errTanpaVarian) {
			log.Printf("[WARN] varian %s/%s w=%d: %v", category, filename, lebar, err)
		}
	}
	http.ServeFile(w, r, filepath.Join(".", "uploads", category, filename))
}

var uuidFilename = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\.[a-z0-9]+$`)

// publicMediaCacheControl: uploads get a fresh UUID name and are never rewritten in place, so they can be
// cached for good. Other names (seeded logos such as garuda-indonesia.webp) may be replaced, so one day.
func publicMediaCacheControl(filename string) string {
	if uuidFilename.MatchString(strings.ToLower(filename)) {
		return "public, max-age=31536000, immutable"
	}
	return "public, max-age=86400"
}

// ServeProtected serves sensitive media only after the admin middleware has
// authenticated the request. Every refusal (category, permission, other brand,
// missing file) answers the same 404 JSON, so a response never reveals whether
// a file exists.
func (h *Handler) ServeProtected(w http.ResponseWriter, r *http.Request) {
	category := chi.URLParam(r, "category")
	filename := chi.URLParam(r, "filename")
	if _, ok := protectedCategories[category]; !ok || !safeFilename(filename) {
		shared.WriteError(w, http.StatusNotFound, "Berkas tidak ditemukan.")
		return
	}
	if !h.canViewCategory(r, category, filename) || !h.canReadAdminFile(r, category, filename) {
		shared.WriteError(w, http.StatusNotFound, "Berkas tidak ditemukan.")
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	path := filepath.Join(".", "uploads", category, filename)
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		shared.WriteError(w, http.StatusNotFound, "Berkas tidak ditemukan.")
		return
	}
	http.ServeFile(w, r, path)
}

func safeFilename(name string) bool {
	return name != "" && name != "." && name != ".." && filepath.Base(name) == name && !strings.ContainsAny(name, `/\\`)
}

// UploadMedia godoc
// POST /api/admin/media/upload
func (h *Handler) UploadMedia(w http.ResponseWriter, r *http.Request) {
	if ip := shared.ClientIP(r); h.adminIP != nil {
		if !h.adminIP.Take(ip) {
			shared.WriteError(w, http.StatusTooManyRequests, "Terlalu banyak unggahan, coba lagi nanti.")
			return
		}
	}
	// Batasi body SEBELUM FormValue mem-parse multipart.
	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBytes+multipartOverhead)
	if err := r.ParseMultipartForm(MaxUploadBytes); err != nil {
		shared.WriteError(w, http.StatusRequestEntityTooLarge, "Ukuran file terlalu besar (maksimal 10MB).")
		return
	}
	category := r.FormValue("category")
	if strings.TrimSpace(category) == "" {
		shared.WriteError(w, http.StatusBadRequest, "Category wajib diisi.")
		return
	}
	perms, known := adminUploadCategoryPerms[category]
	if !validCategoryRegex.MatchString(category) || !known {
		shared.WriteError(w, http.StatusBadRequest, "Category tidak valid.")
		return
	}
	if !hasAnyPermission(r.Context(), perms) {
		shared.WriteError(w, http.StatusForbidden, "Anda tidak memiliki izin untuk mengunggah ke kategori ini.")
		return
	}

	h.processUpload(w, r, category, "")
}

// UploadPortalMedia godoc
// POST /api/account/media/upload
// Category is strictly forced to "dokumen-jamaah" regardless of request payload.
// Dibatasi per IP dan kuota harian per akun pelanggan (jumlah berkas dan total byte).
func (h *Handler) UploadPortalMedia(w http.ResponseWriter, r *http.Request) {
	ip := shared.ClientIP(r)
	if h.customerIP != nil {
		if !h.customerIP.Take(ip) {
			shared.WriteError(w, http.StatusTooManyRequests, "Terlalu banyak unggahan, coba lagi dalam 1 jam.")
			return
		}
	}
	key := "ip:" + ip
	if id := identity.GetCustomerAccountID(r.Context()); id > 0 {
		key = "akun:" + strconv.FormatInt(id, 10)
	}
	r.Body = http.MaxBytesReader(w, r.Body, MaxUploadBytes+multipartOverhead)
	if err := r.ParseMultipartForm(MaxUploadBytes); err != nil {
		shared.WriteError(w, http.StatusRequestEntityTooLarge, "Ukuran file terlalu besar (maksimal 10MB).")
		return
	}
	// Foto ulasan Jelajah Haramain bersifat publik; selebihnya (dokumen, bukti bayar) terlindungi.
	if r.FormValue("category") == "ulasan-haramain" {
		h.processUpload(w, r, "ulasan-haramain", key)
		return
	}
	h.processUpload(w, r, "dokumen-jamaah", key)
}

// processUpload menyimpan berkas dari form yang SUDAH di-parse pemanggil (dengan batas ukuran).
// quotaKey kosong = tanpa kuota harian (unggahan admin).
func (h *Handler) processUpload(w http.ResponseWriter, r *http.Request, category, quotaKey string) {
	// 2. Get the file
	file, header, err := r.FormFile("file")
	if err != nil {
		shared.WriteError(w, http.StatusBadRequest, "File tidak ditemukan dalam request.")
		return
	}
	defer file.Close()
	if header.Size > MaxUploadBytes {
		shared.WriteError(w, http.StatusRequestEntityTooLarge, "Ukuran file terlalu besar (maksimal 10MB).")
		return
	}
	if quotaKey != "" && h.customerQuota != nil && !h.customerQuota.reserve(quotaKey, header.Size) {
		shared.WriteError(w, http.StatusTooManyRequests, "Kuota unggahan harian akun Anda sudah habis, coba lagi besok atau hubungi admin.")
		return
	}

	// Read first 512 bytes for magic bytes to detect content type
	buffer := make([]byte, 512)
	n, err := file.Read(buffer)
	if err != nil && err != io.EOF {
		shared.WriteError(w, http.StatusInternalServerError, "Gagal membaca file.")
		return
	}

	contentType := http.DetectContentType(buffer[:n])
	extensions := map[string]string{
		"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif",
	}
	ext, isImage := extensions[contentType]
	if contentType == "application/pdf" && category == "dokumen-jamaah" {
		ext = ".pdf"
	}
	if ext == "" {
		shared.WriteError(w, http.StatusBadRequest, "File harus berupa JPG, PNG, WEBP, GIF, atau PDF.")
		return
	}

	// Rewind the file
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memproses file.")
		return
	}
	// Gambar: dimensi dibaca dari header (tanpa mendekode piksel). Gambar yang mengaku raksasa ditolak agar
	// tidak bisa dipakai sebagai bom dekompresi; logo brand didekode server untuk surat PDF, jadi batasnya lebih ketat.
	if isImage {
		batas := int64(shared.MaxImagePixels)
		if category == "brand-logos" {
			batas = shared.MaxLogoPixels
		}
		if err := shared.CekDimensiGambar(file, batas); err != nil {
			shared.WriteError(w, http.StatusBadRequest, "Gambar rusak atau dimensinya terlalu besar.")
			return
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			shared.WriteError(w, http.StatusInternalServerError, "Gagal memproses file.")
			return
		}
	}

	// Foto dan poster dikecilkan sebelum disimpan (lebar maks 2000 px, berkas > 1 MB disimpan ulang). Kategori lain
	// dan gambar yang sudah kecil disimpan apa adanya.
	var sumber io.Reader = file
	if isImage {
		if _, ok := kategoriVarian[category]; ok {
			data, err := io.ReadAll(io.LimitReader(file, MaxUploadBytes+1))
			if err != nil {
				shared.WriteError(w, http.StatusInternalServerError, "Gagal membaca file.")
				return
			}
			sumber = bytes.NewReader(data)
			if isi, ekstensi, ok := optimasiUnggahan(category, ext, data); ok {
				sumber, ext = bytes.NewReader(isi), ekstensi
			}
		}
	}

	// 3. Generate unique name
	newFileName := uuid.New().String() + ext
	uploadDir := filepath.Join(".", "uploads", category)

	// 4. Create folder if not exists
	if err := os.MkdirAll(uploadDir, 0755); err != nil {
		fmt.Printf("Gagal membuat direktori upload: %v\n", err)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal memproses gambar.")
		return
	}

	finalPath := filepath.Join(uploadDir, newFileName)
	destination, err := os.OpenFile(finalPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan file.")
		return
	}
	if _, err := io.Copy(destination, sumber); err != nil {
		destination.Close()
		_ = os.Remove(finalPath)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan file.")
		return
	}
	if err := destination.Close(); err != nil {
		_ = os.Remove(finalPath)
		shared.WriteError(w, http.StatusInternalServerError, "Gagal menyimpan file.")
		return
	}

	publicURL := fmt.Sprintf("/uploads/%s/%s", category, newFileName)
	if _, ok := protectedCategories[category]; ok {
		publicURL = fmt.Sprintf("/api/admin/media/%s/%s", category, newFileName)
		var brandID any = identity.GetBrandID(r.Context())
		var jamaahID, adminID, customerID any
		if id := identity.GetCustomerAccountID(r.Context()); id > 0 {
			customerID = id
			brandID = identity.GetCustomerBrandID(r.Context())
		} else if id := identity.GetPortalJamaahID(r.Context()); id > 0 {
			jamaahID = id
			var brand int64
			if err := h.db.QueryRowContext(r.Context(), `SELECT brand_id FROM jamaah WHERE id=?`, id).Scan(&brand); err != nil {
				_ = os.Remove(finalPath)
				shared.WriteError(w, 500, "Gagal memeriksa pemilik berkas.")
				return
			}
			brandID = brand
		} else {
			adminID = identity.GetAdminUserID(r.Context())
		}
		if _, err := h.db.ExecContext(r.Context(), `INSERT INTO media_uploads(path,brand_id,jamaah_id,admin_user_id,customer_account_id) VALUES(?,?,?,?,?)`, publicURL, brandID, jamaahID, adminID, customerID); err != nil {
			_ = os.Remove(finalPath)
			shared.WriteError(w, 500, "Gagal mencatat pemilik berkas.")
			return
		}
	}
	response := map[string]string{"url": publicURL}

	// Foto dan poster sudah dikecilkan di atas (optimasiUnggahan); kategori lain disimpan dalam format asli.
	_ = isImage

	// 8. Success
	shared.WriteJSON(w, http.StatusCreated, response)
}

// ─── Shared helpers ───────────────────────────────────────────────────────────

package agen

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"erp-azhan/api/internal/shared"
)

// Konsultan dari tautan agen (docs/spek/SPEK-KONSULTAN-TAUTAN-AGEN-2026-11-27.md): pengunjung yang membuka tautan ?ref
// melihat nama dan foto agen di halaman paket dan WhatsApp diarahkan ke agen itu. Domisili tetap privat. Foto hanya
// disajikan untuk agen aktif; agen yang tidak mau tampil cukup menghapus foto akunnya.

// Batas kode berbeda per IP per jam. Kode yang sama dari IP yang sama dalam jam itu tidak menghabiskan jatah, jadi
// pengunjung biasa yang membuka banyak halaman paket tidak pernah kena; yang kena hanya penebakan kode.
const konsultanKodePerIPPerJam = 20

type KonsultanView struct {
	NamaLengkap string `json:"nama_lengkap"`
	WhatsApp    string `json:"whatsapp"` // angka saja berawalan 62, siap dipakai di wa.me
	AdaFoto     bool   `json:"ada_foto"` // foto di GET /api/public/v1/agen/konsultan/foto dengan brand_id dan kode yang sama
}

// konsultan: tampilan publik plus lokasi berkas foto (internal, tidak ikut JSON).
type konsultan struct {
	KonsultanView
	berkasFoto string
}

// cariKonsultan mengembalikan agen aktif pemilik kode di brand ini, atau nil (kode tidak valid, tidak dikenal,
// milik agen nonaktif atau brand lain, atau agen tanpa nomor).
func cariKonsultan(ctx context.Context, q querier, brandID int64, kode string) (*konsultan, error) {
	kode = strings.ToUpper(strings.TrimSpace(kode))
	if brandID <= 0 || !KodeAgenValid(kode) {
		return nil, nil
	}
	var v konsultan
	var hp string
	var foto sql.NullString
	err := q.QueryRowContext(ctx,
		`SELECT nama_lengkap, no_hp, foto_url FROM customer_accounts WHERE brand_id = ? AND kode_referral = ? AND status_agen = 'aktif'`,
		brandID, kode).Scan(&v.NamaLengkap, &hp, &foto)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agen: cari konsultan: %w", err)
	}
	v.NamaLengkap = strings.TrimSpace(v.NamaLengkap)
	v.WhatsApp, _ = shared.PhoneVariants(hp)
	if v.NamaLengkap == "" || len(v.WhatsApp) < 8 {
		return nil, nil
	}
	v.berkasFoto, v.AdaFoto = BerkasFotoPortal(foto.String)
	return &v, nil
}

// ambilJatahKonsultan: true bila IP ini boleh menanyakan kode ini sekarang.
func (h *Handler) ambilJatahKonsultan(ip string, brandID int64, kode string) bool {
	kunci := kunciKlikKode(ip, brandID, kode)
	if !h.konsultanIPKode.Take(kunci) {
		return true // kode ini sudah ditanyakan IP ini dalam jam ini
	}
	if !h.konsultanIP.Take(ip) {
		h.konsultanIPKode.Refund(kunci)
		return false
	}
	return true
}

// konsultanDariQuery: konsultan untuk brand_id dan kode di query, nil bila tidak ada atau lewat batas per IP.
func (h *Handler) konsultanDariQuery(r *http.Request) *konsultan {
	q := r.URL.Query()
	brandID, _ := strconv.ParseInt(q.Get("brand_id"), 10, 64)
	kode := strings.ToUpper(strings.TrimSpace(q.Get("kode")))
	if brandID <= 0 || !KodeAgenValid(kode) || !h.ambilJatahKonsultan(shared.ClientIP(r), brandID, kode) {
		return nil
	}
	v, err := cariKonsultan(r.Context(), h.repo.db, brandID, kode)
	if err != nil {
		log.Printf("[ERROR] konsultan publik: %v", err)
	}
	return v
}

// KonsultanPublik GET /api/public/v1/agen/konsultan?brand_id=&kode=: {"konsultan": {...} | null}. Selalu 200 dengan
// bentuk yang sama; kode tak dikenal dan lewat batas sama-sama null, supaya endpoint tidak bisa dipakai menebak kode.
func (h *Handler) KonsultanPublik(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var view *KonsultanView
	if k := h.konsultanDariQuery(r); k != nil {
		view = &k.KonsultanView
	}
	shared.WriteJSON(w, http.StatusOK, map[string]any{"konsultan": view})
}

// KonsultanFotoPublik GET /api/public/v1/agen/konsultan/foto?brand_id=&kode=: foto agen aktif pemilik kode, 404 bila tidak
// ada. Batas per IP sama dengan KonsultanPublik; kode yang sama tidak menghabiskan jatah. Cache singkat dan private, supaya
// foto yang dihapus agen cepat hilang dan tidak disimpan cache bersama.
func (h *Handler) KonsultanFotoPublik(w http.ResponseWriter, r *http.Request) {
	berkas := ""
	if k := h.konsultanDariQuery(r); k != nil {
		berkas = k.berkasFoto
	}
	SajikanFoto(w, r, berkas, "private, max-age=60")
}

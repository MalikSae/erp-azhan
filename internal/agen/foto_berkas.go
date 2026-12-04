package agen

import (
	"net/http"
	"path"
	"path/filepath"

	"erp-azhan/api/internal/shared"
)

// BerkasFotoPortal menerjemahkan URL foto profil akun (FotoPortalURL) menjadi lokasi berkasnya; false untuk bentuk lain.
func BerkasFotoPortal(url string) (string, bool) {
	if !FotoPortalURL.MatchString(url) {
		return "", false
	}
	return "uploads/dokumen-jamaah/" + path.Base(url), true
}

// SajikanFoto menyajikan berkas foto profil dengan Cache-Control yang diberikan; berkas kosong = 404 {"error"}.
// Dipakai semua endpoint foto akun (konsultan, peringkat, akun sendiri, upline).
func SajikanFoto(w http.ResponseWriter, r *http.Request, berkas, cacheControl string) {
	if berkas == "" {
		w.Header().Set("Cache-Control", "no-store")
		shared.WriteError(w, http.StatusNotFound, "Foto tidak ditemukan.")
		return
	}
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, filepath.FromSlash(berkas))
}

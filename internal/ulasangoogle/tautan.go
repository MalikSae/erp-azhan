package ulasangoogle

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Admin menempel tautan Google Maps (tombol Bagikan: maps.app.goo.gl/…, atau alamat profil dari peramban);
// ERP mengambil data_id tempat dari tautan itu. Kode data_id/place_id yang ditempel langsung juga diterima.

var errTautanTidakDikenali = errors.New("Tautan Google Maps tidak dikenali. Salin dari tombol Bagikan di Google Maps.")

// polaDataIDDiTautan: data_id di alamat profil (…!1s0x…:0x…) atau parameter ftid=0x…:0x….
var polaDataIDDiTautan = regexp.MustCompile(`0x[0-9a-fA-F]{1,16}:0x[0-9a-fA-F]{1,16}`)

var polaHostGoogle = regexp.MustCompile(`^(www\.|maps\.)?google\.(com|co\.id|co\.[a-z]{2}|com\.[a-z]{2}|[a-z]{2})$`)

// hostDiizinkan: hanya domain Google Maps dan pemendek tautannya yang dibuka (mencegah ERP diarahkan ke alamat
// lain). Bisa diganti tes.
var hostDiizinkan = func(host string) bool {
	host = strings.ToLower(host)
	return host == "maps.app.goo.gl" || host == "goo.gl" || polaHostGoogle.MatchString(host)
}

var klienTautan = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !hostDiizinkan(req.URL.Hostname()) {
			return http.ErrUseLastResponse
		}
		return nil
	},
}

func dataIDDari(s string) string {
	if d, err := url.QueryUnescape(s); err == nil {
		s = d
	}
	return polaDataIDDiTautan.FindString(s)
}

// uraiTempat mengubah isian admin menjadi data_id/place_id. Tautan pendek dibuka (mengikuti pengalihan, hanya
// domain Google) untuk membaca alamat profil lengkapnya.
func uraiTempat(ctx context.Context, masukan string) (string, error) {
	s := strings.TrimSpace(masukan)
	if tempatValid(s) {
		return s, nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !hostDiizinkan(u.Hostname()) {
		return "", errTautanTidakDikenali
	}
	if id := dataIDDari(s); id != "" {
		return id, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", errTautanTidakDikenali
	}
	res, err := klienTautan.Do(req)
	if err != nil {
		return "", errTautanTidakDikenali
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	kandidat := []string{res.Request.URL.String()}
	// Pengalihan yang tidak diikuti (batas 5 atau domain lain): alamat tujuannya hanya dipakai bila domain Google.
	if loc, err := res.Request.URL.Parse(res.Header.Get("Location")); err == nil && loc.Host != "" && hostDiizinkan(loc.Hostname()) {
		kandidat = append(kandidat, loc.String())
	}
	for _, k := range kandidat {
		if id := dataIDDari(k); id != "" {
			return id, nil
		}
	}
	return "", errTautanTidakDikenali
}

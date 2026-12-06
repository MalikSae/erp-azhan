package agen

import (
	"strings"
	"time"
)

// usiaMinimalAgen: pendaftar agen minimal berusia 17 tahun (batas usia memiliki KTP).
const usiaMinimalAgen = 17

// validasiBiodata memeriksa jenis kelamin dan tanggal lahir agen; mengembalikan pesan galat, atau "" bila sah.
// Nilainya dirapikan di tempat (trim, huruf besar untuk jenis kelamin). wajib=false (pengajuan): isian kosong
// lolos dan dilengkapi nanti lewat data diri; yang terisi tetap diperiksa.
func validasiBiodata(jk, tl *string, sekarang time.Time, wajib bool) string {
	*jk = strings.ToUpper(strings.TrimSpace(*jk))
	*tl = strings.TrimSpace(*tl)
	if *jk != "L" && *jk != "P" && (wajib || *jk != "") {
		return "jenis kelamin wajib dipilih"
	}
	if *tl == "" {
		if wajib {
			return "tanggal lahir wajib diisi"
		}
		return ""
	}
	lahir, err := time.Parse("2006-01-02", *tl)
	hariIni := time.Date(sekarang.Year(), sekarang.Month(), sekarang.Day(), 0, 0, 0, 0, time.UTC)
	if err != nil || lahir.After(hariIni) || lahir.Year() < 1900 {
		return "tanggal lahir tidak valid"
	}
	if lahir.AddDate(usiaMinimalAgen, 0, 0).After(hariIni) {
		return "pendaftar agen minimal berusia 17 tahun"
	}
	return ""
}

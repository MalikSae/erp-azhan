package agen

import (
	"testing"
	"time"
)

func TestValidasiBiodata(t *testing.T) {
	sekarang := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)
	type isian struct{ jk, tl string }
	ok := isian{"L", "1990-05-12"}
	if msg := validasiBiodata(&ok.jk, &ok.tl, sekarang, true); msg != "" {
		t.Fatalf("biodata sah ditolak: %s", msg)
	}

	for nama, c := range map[string]struct {
		ubah func(r *isian)
		want string
	}{
		"jenis kelamin kosong":    {func(r *isian) { r.jk = "" }, "jenis kelamin"},
		"jenis kelamin lain":      {func(r *isian) { r.jk = "X" }, "jenis kelamin"},
		"tanggal lahir kosong":    {func(r *isian) { r.tl = "" }, "tanggal lahir"},
		"format tanggal salah":    {func(r *isian) { r.tl = "12-05-1990" }, "tanggal lahir"},
		"tanggal di masa depan":   {func(r *isian) { r.tl = "2030-01-01" }, "tanggal lahir"},
		"sebelum 1900":            {func(r *isian) { r.tl = "1899-12-31" }, "tanggal lahir"},
		"belum 17 tahun":          {func(r *isian) { r.tl = "2009-11-06" }, "17 tahun"},
		"tepat 17 tahun hari ini": {func(r *isian) { r.tl = "2009-11-05" }, ""},
	} {
		r := ok
		c.ubah(&r)
		msg := validasiBiodata(&r.jk, &r.tl, sekarang, true)
		if c.want == "" {
			if msg != "" {
				t.Errorf("%s: ditolak (%s), seharusnya lolos", nama, msg)
			}
			continue
		}
		if msg == "" || !contains(msg, c.want) {
			t.Errorf("%s: msg = %q, want memuat %q", nama, msg, c.want)
		}
	}

	// Tidak wajib (pengajuan): kosong lolos, isian salah tetap ditolak.
	for nama, c := range map[string]struct {
		r    isian
		want string
	}{
		"keduanya kosong":      {isian{"", ""}, ""},
		"hanya jenis kelamin":  {isian{"p", ""}, ""},
		"jenis kelamin lain":   {isian{"X", ""}, "jenis kelamin"},
		"belum 17 tahun":       {isian{"", "2015-01-01"}, "17 tahun"},
		"tanggal format salah": {isian{"", "1990/05/12"}, "tanggal lahir"},
	} {
		r := c.r
		msg := validasiBiodata(&r.jk, &r.tl, sekarang, false)
		if (c.want == "") != (msg == "") || (c.want != "" && !contains(msg, c.want)) {
			t.Errorf("opsional %s: msg = %q, want %q", nama, msg, c.want)
		}
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

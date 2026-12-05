package ulasangoogle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

const alamatProfilAlsha = "https://www.google.com/maps/place/Alsha+Tours+%26+Travel/@-6.2818613,106.8552863,17z/data=!4m6!3m5!1s0x2e69f23d5e21b489:0x12b4228a8a19f6df!8m2!3d-6.2818613!4d106.8552863"

func TestUraiTempat(t *testing.T) {
	ctx := context.Background()
	// Kode langsung dan alamat profil dari peramban: tanpa permintaan jaringan.
	for masukan, mau := range map[string]string{
		"0x2e69f23d5e21b489:0x12b4228a8a19f6df": "0x2e69f23d5e21b489:0x12b4228a8a19f6df",
		"ChIJibQhXj3yaS4R3_YZioooIhI":           "ChIJibQhXj3yaS4R3_YZioooIhI",
		alamatProfilAlsha:                       "0x2e69f23d5e21b489:0x12b4228a8a19f6df",
		"https://maps.google.com/?q=Alsha&ftid=0x2e69f23d5e21b489%3A0x12b4228a8a19f6df": "0x2e69f23d5e21b489:0x12b4228a8a19f6df",
	} {
		if got, err := uraiTempat(ctx, "  "+masukan+" "); err != nil || got != mau {
			t.Fatalf("%q: %q %v", masukan, got, err)
		}
	}
	// Selain domain Google ditolak tanpa dibuka.
	for _, salah := range []string{"https://contoh.com/maps/place/!1s0x1:0x2", "javascript:alert(1)", "Alsha Tours", ""} {
		if _, err := uraiTempat(ctx, salah); err != errTautanTidakDikenali {
			t.Fatalf("%q harus ditolak: %v", salah, err)
		}
	}
}

func TestUraiTempatTautanPendek(t *testing.T) {
	// Server uji meniru maps.app.goo.gl: /pendek → alamat profil; /luar → domain lain (tidak boleh diikuti).
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pendek":
			http.Redirect(w, r, srv.URL+"/maps/place/Alsha/data=!4m2!3m1!1s0x2e69f23d5e21b489:0x12b4228a8a19f6df", http.StatusFound)
		case "/luar":
			http.Redirect(w, r, "https://contoh.com/!1s0x1:0x2", http.StatusFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	lama := hostDiizinkan
	hostDiizinkan = func(h string) bool { return h == u.Hostname() }
	defer func() { hostDiizinkan = lama }()

	if got, err := uraiTempat(context.Background(), srv.URL+"/pendek"); err != nil || got != "0x2e69f23d5e21b489:0x12b4228a8a19f6df" {
		t.Fatalf("tautan pendek: %q %v", got, err)
	}
	// Pengalihan ke domain lain tidak diikuti, dan kode di alamat tujuannya tidak dipakai.
	if got, err := uraiTempat(context.Background(), srv.URL+"/luar"); err == nil {
		t.Fatalf("pengalihan ke luar harus ditolak, dapat %q", got)
	}
	if _, err := uraiTempat(context.Background(), srv.URL+"/kosong"); err != errTautanTidakDikenali {
		t.Fatalf("tanpa kode: %v", err)
	}
}

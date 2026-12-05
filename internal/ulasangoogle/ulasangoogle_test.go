package ulasangoogle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const kunciUji = "a1b2c3d4e5f60718293a4b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f90"

// serverPalsu menggantikan SerpApi selama tes dan mencatat query terakhir.
func serverPalsu(t *testing.T, status int, body string) *string {
	t.Helper()
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	lama := alamatSerpApi
	alamatSerpApi = srv.URL
	t.Cleanup(func() { alamatSerpApi = lama; srv.Close() })
	return &query
}

const jawabContoh = `{
  "search_metadata": {"status": "Success"},
  "place_info": {"title": "Alsha Tours", "rating": 4.8, "reviews": 544},
  "reviews": [
    {"link": "https://www.google.com/maps/reviews/1", "rating": 5.0, "iso_date": "2026-11-10T03:00:00Z",
     "snippet": "Terjemahan", "extracted_snippet": {"original": "Pelayanan sangat baik"},
     "user": {"name": "Nur Azizah", "thumbnail": "https://lh3.googleusercontent.com/a/1"}},
    {"link": "https://www.google.com/maps/reviews/2", "rating": 3.0, "iso_date": "2026-11-09T03:00:00Z",
     "snippet": "Biasa saja", "user": {"name": "Penulis Tiga"}},
    {"link": "https://www.google.com/maps/reviews/3", "rating": 4.0, "iso_date": "2026-11-08T03:00:00Z",
     "snippet": "", "user": {"name": "Tanpa Teks"}},
    {"link": "javascript:alert(1)", "rating": 4.0, "iso_date": "2026-11-07T03:00:00Z",
     "snippet": "Amanah", "user": {"name": "Abdul Hamid", "thumbnail": "http://tidak-aman/foto"}},
    {"link": "https://www.google.com/maps/reviews/5", "rating": 1.0, "snippet": "Kecewa", "user": {"name": "Penulis Satu"}}
  ]
}`

func TestAmbilSerpApiMenyaringBintang4DanBerteks(t *testing.T) {
	query := serverPalsu(t, 200, jawabContoh)
	s, err := ambilSerpApi(context.Background(), kunciUji, "0x2e69f23d5e21b489:0x12b4228a8a19f6df", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{"engine=google_maps_reviews", "data_id=0x2e69f23d5e21b489%3A0x12b4228a8a19f6df", "sort_by=newestFirst", "hl=id"} {
		if !strings.Contains(*query, w) {
			t.Fatalf("query tanpa %q: %s", w, *query)
		}
	}
	if s.Rating == nil || *s.Rating != 4.8 || s.Jumlah != 544 {
		t.Fatalf("ringkasan: %+v", s)
	}
	if s.Berikutnya != "" || strings.Contains(*query, "num=") || strings.Contains(*query, "next_page_token") {
		t.Fatalf("halaman pertama tanpa token dan num: %q %s", s.Berikutnya, *query)
	}
	if got := tautanMaps("0x2e69f23d5e21b489:0x12b4228a8a19f6df"); got != "https://www.google.com/maps?cid=1347740166908409567" {
		t.Fatalf("tautan: %s", got)
	}
	if len(s.Ulasan) != 2 {
		t.Fatalf("harus 2 ulasan (bintang 4+ berteks), dapat %d: %+v", len(s.Ulasan), s.Ulasan)
	}
	u := s.Ulasan[0]
	if u.Nama != "Nur Azizah" || u.Teks != "Pelayanan sangat baik" || u.Rating != 5 || u.Foto == "" || u.Tanggal != "2026-11-10T03:00:00Z" {
		t.Fatalf("ulasan pertama (teks asli, bukan terjemahan): %+v", u)
	}
	if s.Ulasan[1].Foto != "" || s.Ulasan[1].Tautan != "" {
		t.Fatalf("foto/tautan non-https harus dibuang: %+v", s.Ulasan[1])
	}
}

func TestAmbilSerpApiPlaceID(t *testing.T) {
	query := serverPalsu(t, 200, jawabContoh)
	if _, err := ambilSerpApi(context.Background(), kunciUji, "ChIJibQhXj3yaS4R3_YZioooIhI", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(*query, "place_id=ChIJibQhXj3yaS4R3_YZioooIhI") || strings.Contains(*query, "data_id") {
		t.Fatalf("query place_id: %s", *query)
	}
}

func TestAmbilSerpApiGalatTanpaKunci(t *testing.T) {
	serverPalsu(t, 401, `{"error": "Invalid API key `+kunciUji+`. Your API key should be here"}`)
	_, err := ambilSerpApi(context.Background(), kunciUji, "0x1:0x2", "")
	if err == nil {
		t.Fatal("harus galat")
	}
	if strings.Contains(err.Error(), kunciUji) || !strings.Contains(err.Error(), "Invalid API key ***") {
		t.Fatalf("pesan galat: %q", err.Error())
	}

	serverPalsu(t, 200, `{"search_metadata": {"status": "Success"}}`)
	if _, err := ambilSerpApi(context.Background(), kunciUji, "0x1:0x2", ""); err == nil || err.Error() != "jawaban SerpApi tidak dikenali" {
		t.Fatalf("tanpa place_info: %v", err)
	}

	alamatSerpApi = "http://127.0.0.1:1"
	if _, err := ambilSerpApi(context.Background(), kunciUji, "0x1:0x2", ""); err == nil || strings.Contains(err.Error(), kunciUji) {
		t.Fatalf("galat jaringan tidak boleh memuat kunci: %v", err)
	}
}

func TestTempatValid(t *testing.T) {
	for _, ok := range []string{"0x2e69f23d5e21b489:0x12b4228a8a19f6df", "ChIJibQhXj3yaS4R3_YZioooIhI"} {
		if !tempatValid(ok) {
			t.Fatalf("%q harus valid", ok)
		}
	}
	for _, salah := range []string{"", "0x2e69:", "https://maps.app.goo.gl/abc", "ChIJ pendek", "0xZZ:0x1"} {
		if tempatValid(salah) {
			t.Fatalf("%q harus ditolak", salah)
		}
	}
	if got := tautanMaps("ChIJibQhXj3yaS4R3_YZioooIhI"); got != "https://www.google.com/maps/place/?q=place_id:ChIJibQhXj3yaS4R3_YZioooIhI" {
		t.Fatalf("tautan place_id: %s", got)
	}
}

func TestAmbilSerpApiHalamanBerikutnya(t *testing.T) {
	query := serverPalsu(t, 200, `{"reviews": [{"link": "https://www.google.com/maps/reviews/9", "rating": 5, "snippet": "Mantap",
		"user": {"name": "Penulis"}}], "serpapi_pagination": {"next_page_token": "TOKEN3"}}`)
	h, err := ambilSerpApi(context.Background(), kunciUji, "0x1:0x2", "TOKEN2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(*query, "next_page_token=TOKEN2") || !strings.Contains(*query, "num=20") {
		t.Fatalf("query halaman berikutnya: %s", *query)
	}
	// Halaman selain pertama tidak memuat place_info: tetap diterima.
	if len(h.Ulasan) != 1 || h.Berikutnya != "TOKEN3" || h.Rating != nil {
		t.Fatalf("halaman berikutnya: %+v", h)
	}
}

package ulasangoogle

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// alamatSerpApi bisa diganti tes.
var alamatSerpApi = "https://serpapi.com/search.json"

var klienHTTP = &http.Client{Timeout: 30 * time.Second}

var (
	// polaDataID: data_id Google Maps, contoh 0x2e69f23d5e21b489:0x12b4228a8a19f6df.
	polaDataID = regexp.MustCompile(`^0x[0-9a-fA-F]{1,16}:0x[0-9a-fA-F]{1,16}$`)
	// polaPlaceID: place_id Google, contoh ChIJ... (huruf, angka, - dan _).
	polaPlaceID = regexp.MustCompile(`^[A-Za-z0-9_-]{20,200}$`)
	// polaKunci: kunci SerpApi (64 karakter heksadesimal saat ini; dilonggarkan untuk format lain).
	polaKunci = regexp.MustCompile(`^[A-Za-z0-9]{20,200}$`)
)

func tempatValid(id string) bool { return polaDataID.MatchString(id) || polaPlaceID.MatchString(id) }

// tautanMaps: tautan profil Google Maps untuk "Lihat semua di Google". data_id → ?cid= (bagian kedua sebagai
// bilangan desimal), place_id → ?q=place_id:.
func tautanMaps(tempatID string) string {
	if polaDataID.MatchString(tempatID) {
		bagian := strings.SplitN(tempatID, ":", 2)
		cid, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(bagian[1]), "0x"), 16, 64)
		if err == nil {
			return "https://www.google.com/maps?cid=" + strconv.FormatUint(cid, 10)
		}
		return ""
	}
	return "https://www.google.com/maps/place/?q=place_id:" + url.QueryEscape(tempatID)
}

// galatSerpApi: jawaban gagal dari SerpApi. Pesan tidak pernah memuat kunci.
type galatSerpApi struct{ Pesan string }

func (g *galatSerpApi) Error() string { return g.Pesan }

type jawabSerpApi struct {
	Error     string `json:"error"`
	PlaceInfo *struct {
		Rating  float64 `json:"rating"`
		Reviews int     `json:"reviews"`
	} `json:"place_info"`
	Reviews []struct {
		Link             string  `json:"link"`
		Rating           float64 `json:"rating"`
		ISODate          string  `json:"iso_date"`
		Snippet          string  `json:"snippet"`
		ExtractedSnippet *struct {
			Original string `json:"original"`
		} `json:"extracted_snippet"`
		User struct {
			Name      string `json:"name"`
			Thumbnail string `json:"thumbnail"`
		} `json:"user"`
	} `json:"reviews"`
	Pagination *struct {
		NextPageToken string `json:"next_page_token"`
	} `json:"serpapi_pagination"`
}

// halamanSerpApi hasil satu halaman ulasan: ringkasan tempat (hanya di halaman pertama), ulasan bintang 4+ berteks,
// dan token halaman berikutnya (kosong = habis).
type halamanSerpApi struct {
	Rating     *float64
	Jumlah     int
	Ulasan     []Ulasan
	Berikutnya string
}

// ambilSerpApi mengambil satu halaman ulasan terbaru (satu panggilan = satu pencarian SerpApi). token kosong =
// halaman pertama (±8 ulasan, wajib memuat place_info); halaman berikutnya memakai token dan 20 ulasan.
func ambilSerpApi(ctx context.Context, kunci, tempatID, token string) (*halamanSerpApi, error) {
	q := url.Values{}
	q.Set("engine", "google_maps_reviews")
	if polaDataID.MatchString(tempatID) {
		q.Set("data_id", tempatID)
	} else {
		q.Set("place_id", tempatID)
	}
	q.Set("sort_by", "newestFirst")
	q.Set("hl", "id")
	if token != "" {
		// num hanya boleh di halaman selain pertama.
		q.Set("next_page_token", token)
		q.Set("num", "20")
	}
	q.Set("api_key", kunci)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, alamatSerpApi+"?"+q.Encode(), nil)
	if err != nil {
		return nil, &galatSerpApi{Pesan: "permintaan tidak valid"}
	}
	res, err := klienHTTP.Do(req)
	if err != nil {
		// Galat jaringan net/http memuat URL lengkap (beserta kunci): ganti dengan pesan tanpa URL.
		return nil, &galatSerpApi{Pesan: "SerpApi tidak bisa dihubungi"}
	}
	defer res.Body.Close()
	isi, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	var j jawabSerpApi
	errJSON := json.Unmarshal(isi, &j)
	if res.StatusCode < 200 || res.StatusCode >= 300 || j.Error != "" {
		pesan := strings.TrimSpace(j.Error)
		if pesan == "" {
			pesan = fmt.Sprintf("SerpApi %d", res.StatusCode)
		}
		return nil, &galatSerpApi{Pesan: potong(strings.ReplaceAll(pesan, kunci, "***"), 400)}
	}
	if errJSON != nil || (token == "" && j.PlaceInfo == nil) {
		return nil, &galatSerpApi{Pesan: "jawaban SerpApi tidak dikenali"}
	}
	h := &halamanSerpApi{Ulasan: []Ulasan{}}
	if j.PlaceInfo != nil {
		h.Jumlah = j.PlaceInfo.Reviews
		if j.PlaceInfo.Rating > 0 {
			r := j.PlaceInfo.Rating
			h.Rating = &r
		}
	}
	if j.Pagination != nil {
		h.Berikutnya = strings.TrimSpace(j.Pagination.NextPageToken)
	}
	for _, rv := range j.Reviews {
		teks := rv.Snippet
		if rv.ExtractedSnippet != nil && strings.TrimSpace(rv.ExtractedSnippet.Original) != "" {
			teks = rv.ExtractedSnippet.Original
		}
		teks = strings.TrimSpace(teks)
		nama := strings.TrimSpace(rv.User.Name)
		if int(rv.Rating) < ratingMinimal || teks == "" || nama == "" {
			continue
		}
		h.Ulasan = append(h.Ulasan, Ulasan{
			Nama:    potong(nama, 120),
			Foto:    hanyaHTTPS(rv.User.Thumbnail),
			Rating:  int(rv.Rating),
			Teks:    potong(teks, 4000),
			Tanggal: potong(rv.ISODate, 40),
			Tautan:  hanyaHTTPS(rv.Link),
		})
	}
	return h, nil
}

// hanyaHTTPS menerima URL https saja (foto dan tautan dipasang apa adanya di web dan app).
func hanyaHTTPS(u string) string {
	u = strings.TrimSpace(u)
	p, err := url.Parse(u)
	if err != nil || p.Scheme != "https" || p.Host == "" || len(u) > 1000 {
		return ""
	}
	return u
}

func potong(s string, maks int) string {
	if utf8.RuneCountInString(s) <= maks {
		return s
	}
	return string([]rune(s)[:maks])
}

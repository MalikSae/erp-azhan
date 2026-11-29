package metacapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// versiGraphBawaan: versi Graph API yang diuji. Diperbarui manual; env META_GRAPH_VERSION bisa menimpanya.
const versiGraphBawaan = "v24.0"

// alamatGraph bisa diganti tes.
var alamatGraph = "https://graph.facebook.com"

var klienHTTP = &http.Client{Timeout: 15 * time.Second}

func versiGraph() string {
	if v := strings.TrimSpace(os.Getenv("META_GRAPH_VERSION")); v != "" {
		return v
	}
	return versiGraphBawaan
}

// galatMeta: jawaban gagal dari Meta. Sementara = layak dicoba lagi (jaringan, 429, 5xx).
type galatMeta struct {
	Status    int
	Pesan     string
	Sementara bool
}

func (g *galatMeta) Error() string { return fmt.Sprintf("Meta %d: %s", g.Status, g.Pesan) }

// kirim mengirim satu kelompok event ke dataset pixelID. testCode diisi untuk event uji (tab Test Events).
// Token tidak pernah masuk pesan galat.
func kirim(ctx context.Context, pixelID, token string, data []json.RawMessage, testCode string) (int, error) {
	body := map[string]any{"data": data}
	if testCode != "" {
		body["test_event_code"] = testCode
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return 0, err
	}
	u := fmt.Sprintf("%s/%s/%s/events?access_token=%s", alamatGraph, versiGraph(), url.PathEscape(pixelID), url.QueryEscape(token))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := klienHTTP.Do(req)
	if err != nil {
		// Galat jaringan dari net/http memuat URL lengkap (beserta token): ganti dengan pesan tanpa URL.
		return 0, &galatMeta{Status: 0, Pesan: "tidak bisa menghubungi Meta", Sementara: true}
	}
	defer res.Body.Close()
	isi, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	var jawab struct {
		EventsReceived int `json:"events_received"`
		Error          *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(isi, &jawab)
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return jawab.EventsReceived, nil
	}
	pesan := http.StatusText(res.StatusCode)
	if jawab.Error != nil && jawab.Error.Message != "" {
		pesan = jawab.Error.Message
	}
	pesan = strings.ReplaceAll(pesan, token, "***")
	return 0, &galatMeta{Status: res.StatusCode, Pesan: potong(pesan, 400), Sementara: res.StatusCode == 429 || res.StatusCode >= 500}
}

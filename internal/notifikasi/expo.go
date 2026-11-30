package notifikasi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Klien Expo Push Service (https://docs.expo.dev/push-notifications/sending-notifications/).
// Expo meneruskan pesan ke FCM (Android) dan APNs (iOS); kunci FCM/APNs disimpan di akun Expo, bukan di ERP.

const (
	expoURLKirim       = "https://exp.host/--/api/v2/push/send"
	expoURLTandaTerima = "https://exp.host/--/api/v2/push/getReceipts"
	expoMaksPesan      = 100  // batas pesan per request kirim
	expoMaksTiket      = 1000 // batas id per request tanda terima
)

// galatTokenMati: Expo melaporkan token tidak terdaftar lagi (app dihapus atau izin dicabut).
const galatTokenMati = "DeviceNotRegistered"

// errCobaLagi: galat sementara (jaringan, 429, 5xx); baris dikirim ulang pada putaran berikutnya.
var errCobaLagi = errors.New("expo: coba lagi")

type pesanExpo struct {
	To        string         `json:"to"`
	Title     string         `json:"title"`
	Body      string         `json:"body,omitempty"`
	Data      map[string]any `json:"data"`
	Sound     string         `json:"sound"`
	ChannelID string         `json:"channelId"`
	Priority  string         `json:"priority"`
	Badge     int            `json:"badge"`
}

type detailExpo struct {
	Error string `json:"error"`
}

// tiketExpo: jawaban per pesan, urutannya sama dengan pesan yang dikirim.
type tiketExpo struct {
	Status  string     `json:"status"`
	ID      string     `json:"id"`
	Message string     `json:"message"`
	Details detailExpo `json:"details"`
}

type terimaExpo struct {
	Status  string     `json:"status"`
	Message string     `json:"message"`
	Details detailExpo `json:"details"`
}

type klienExpo struct {
	urlKirim, urlTerima string
	token               string // EXPO_ACCESS_TOKEN; kosong bila enhanced push security mati
	http                *http.Client
}

func newKlienExpo(token string) *klienExpo {
	return &klienExpo{urlKirim: expoURLKirim, urlTerima: expoURLTandaTerima, token: token,
		http: &http.Client{Timeout: 15 * time.Second}}
}

func (k *klienExpo) post(ctx context.Context, url string, body any, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if k.token != "" {
		req.Header.Set("Authorization", "Bearer "+k.token)
	}
	res, err := k.http.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", errCobaLagi, err)
	}
	defer res.Body.Close()
	isi, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
		return fmt.Errorf("%w: HTTP %d %s", errCobaLagi, res.StatusCode, potong(string(isi), 300))
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("expo: HTTP %d %s", res.StatusCode, potong(string(isi), 300))
	}
	if err := json.Unmarshal(isi, out); err != nil {
		return fmt.Errorf("expo: jawaban tidak terbaca: %w", err)
	}
	return nil
}

// kirim mengirim maks expoMaksPesan pesan; tiket kembali dengan urutan yang sama.
func (k *klienExpo) kirim(ctx context.Context, pesan []pesanExpo) ([]tiketExpo, error) {
	var out struct {
		Data []tiketExpo `json:"data"`
	}
	if err := k.post(ctx, k.urlKirim, pesan, &out); err != nil {
		return nil, err
	}
	if len(out.Data) != len(pesan) {
		return nil, fmt.Errorf("expo: %d tiket untuk %d pesan", len(out.Data), len(pesan))
	}
	return out.Data, nil
}

// tandaTerima mengambil status maks expoMaksTiket tiket. Tiket yang belum siap tidak ada di jawaban.
func (k *klienExpo) tandaTerima(ctx context.Context, tiket []string) (map[string]terimaExpo, error) {
	var out struct {
		Data map[string]terimaExpo `json:"data"`
	}
	if err := k.post(ctx, k.urlTerima, map[string]any{"ids": tiket}, &out); err != nil {
		return nil, err
	}
	if out.Data == nil {
		out.Data = map[string]terimaExpo{}
	}
	return out.Data, nil
}

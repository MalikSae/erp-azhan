package metacapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Pixel dan token Conversions API per landing page (spek docs/spek/SPEK-LANDING-PAGE-2026-12-06.md, L8 sampai L10).
// Event dari landing page dikirim ke dataset brand (bila CAPI brand aktif) dan ke tiap pixel landing page yang
// punya token. Tabel meta_capi_landing_page milik modul ini; modul landingpage hanya memanggil fungsi di bawah.

// akhiranPixel membedakan baris antrean tiap pixel landing page dari baris dataset brand (kolom event_id unik).
func akhiranPixel(pixelRowID int64) string { return fmt.Sprintf("#lp%d", pixelRowID) }

// Event dari halaman landing.
const (
	EventPageView = "PageView"
	EventContact  = "Contact"
)

// GalatIsian membawa pesan yang aman ditampilkan ke admin.
type GalatIsian struct{ Pesan string }

func (e *GalatIsian) Error() string { return e.Pesan }

// MaksPixelLanding: batas Meta Pixel per landing page.
const MaksPixelLanding = 5

// PixelLanding: satu Meta Pixel landing page yang boleh dilihat admin. Token tidak pernah keluar.
type PixelLanding struct {
	ID             int64  `json:"id"`
	PixelID        string `json:"pixel_id"`
	TokenTersimpan bool   `json:"token_tersimpan"`
	TokenAkhir     string `json:"token_akhir"`
}

// KonfigLanding: semua pixel landing page, urut dibuat.
type KonfigLanding struct {
	Pixel []PixelLanding `json:"pixel"`
}

// SimpanPixel: isian form satu pixel. ID 0 = pixel baru. Token diisi = ganti; kosong = biarkan; HapusToken = buang token tersimpan.
type SimpanPixel struct {
	ID         int64   `json:"id"`
	PixelID    string  `json:"pixel_id"`
	Token      *string `json:"token"`
	HapusToken bool    `json:"hapus_token"`
}

// SimpanLanding: daftar pixel lengkap (replace-all: pixel yang tidak dikirim dihapus beserta antreannya).
type SimpanLanding struct {
	Pixel []SimpanPixel `json:"pixel"`
}

// bacaKonfigPixel: Pixel ID dan token satu baris meta_capi_landing_page (untuk worker).
func bacaKonfigPixel(ctx context.Context, q dbq, pixelRowID int64) (string, []byte, error) {
	var pixel string
	var enc []byte
	err := q.QueryRowContext(ctx, `SELECT pixel_id, token_enc FROM meta_capi_landing_page WHERE id = ?`, pixelRowID).Scan(&pixel, &enc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	return pixel, enc, err
}

// pixelCAPILanding: baris pixel landing page milik brand itu yang punya token (penerima CAPI).
func pixelCAPILanding(ctx context.Context, q dbq, brandID, landingID int64) []int64 {
	if landingID <= 0 {
		return nil
	}
	rows, err := q.QueryContext(ctx, `SELECT id FROM meta_capi_landing_page
		WHERE landing_page_id = ? AND brand_id = ? AND pixel_id <> '' AND token_enc IS NOT NULL ORDER BY id`, landingID, brandID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// BacaKonfigLanding untuk form admin.
func BacaKonfigLanding(ctx context.Context, q dbq, landingID int64) (KonfigLanding, error) {
	k := KonfigLanding{Pixel: []PixelLanding{}}
	rows, err := q.QueryContext(ctx, `SELECT id, pixel_id, token_enc IS NOT NULL, token_akhir FROM meta_capi_landing_page WHERE landing_page_id = ? ORDER BY id`, landingID)
	if err != nil {
		return k, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PixelLanding
		if err := rows.Scan(&p.ID, &p.PixelID, &p.TokenTersimpan, &p.TokenAkhir); err != nil {
			return k, err
		}
		k.Pixel = append(k.Pixel, p)
	}
	return k, rows.Err()
}

// PixelIDLanding: semua Pixel ID landing page untuk browser pixel di halaman publik (dengan atau tanpa token).
func PixelIDLanding(ctx context.Context, q dbq, landingID int64) ([]string, error) {
	ids := []string{}
	rows, err := q.QueryContext(ctx, `SELECT pixel_id FROM meta_capi_landing_page WHERE landing_page_id = ? AND pixel_id <> '' ORDER BY id`, landingID)
	if err != nil {
		return ids, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return ids, err
		}
		ids = append(ids, p)
	}
	return ids, rows.Err()
}

type pixelTersimpan struct {
	enc   []byte
	akhir string
}

// SimpanKonfigLanding menyimpan semua pixel landing page (dipanggil dalam transaksi simpan landing page).
// Baris kosong (tanpa Pixel ID dan token) diabaikan. admin 0 = tidak dicatat.
func SimpanKonfigLanding(ctx context.Context, q dbq, landingID, brandID, admin int64, in SimpanLanding) error {
	lama := map[int64]pixelTersimpan{}
	rows, err := q.QueryContext(ctx, `SELECT id, token_enc, token_akhir FROM meta_capi_landing_page WHERE landing_page_id = ? FOR UPDATE`, landingID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		var t pixelTersimpan
		if err := rows.Scan(&id, &t.enc, &t.akhir); err != nil {
			rows.Close()
			return err
		}
		lama[id] = t
	}
	rows.Close()

	type baris struct {
		id           int64
		pixel, akhir string
		enc          []byte
	}
	var simpan []baris
	dipakai := map[string]bool{}
	for _, p := range in.Pixel {
		pixel := strings.TrimSpace(p.PixelID)
		tokenBaru := ""
		if p.Token != nil {
			tokenBaru = strings.TrimSpace(*p.Token)
		}
		t, ada := lama[p.ID]
		if !ada {
			p.ID = 0
		}
		if p.HapusToken {
			t = pixelTersimpan{}
		}
		if pixel == "" {
			if tokenBaru != "" || len(t.enc) > 0 {
				return &GalatIsian{Pesan: "Isi Pixel ID."}
			}
			continue
		}
		if !polaPixel.MatchString(pixel) {
			return &GalatIsian{Pesan: "Pixel ID harus 8 sampai 20 angka."}
		}
		if dipakai[pixel] {
			return &GalatIsian{Pesan: "Pixel ID " + pixel + " diisi lebih dari sekali."}
		}
		dipakai[pixel] = true
		if tokenBaru != "" {
			if !polaToken.MatchString(tokenBaru) {
				return &GalatIsian{Pesan: "Isian Conversions API tidak valid. Tempel ulang dari Events Manager."}
			}
			enc, err := enkripsi(tokenBaru)
			if err != nil {
				if errors.Is(err, errKunciTidakAda) {
					return &GalatIsian{Pesan: err.Error()}
				}
				return err
			}
			t = pixelTersimpan{enc: enc, akhir: tokenBaru[len(tokenBaru)-4:]}
		}
		simpan = append(simpan, baris{id: p.ID, pixel: pixel, enc: t.enc, akhir: t.akhir})
	}
	if len(simpan) > MaksPixelLanding {
		return &GalatIsian{Pesan: fmt.Sprintf("Maksimal %d Meta Pixel.", MaksPixelLanding)}
	}

	// Pixel yang tidak dikirim dihapus (antreannya ikut terhapus). Pixel ID baris yang dipertahankan dikosongkan dulu
	// supaya pertukaran Pixel ID antarbaris tidak bentrok dengan indeks unik (landing_page_id, pixel_id).
	tetap := map[int64]bool{}
	for _, b := range simpan {
		if b.id > 0 {
			tetap[b.id] = true
		}
	}
	for id := range lama {
		if !tetap[id] {
			if _, err := q.ExecContext(ctx, `DELETE FROM meta_capi_landing_page WHERE id = ?`, id); err != nil {
				return err
			}
		} else if _, err := q.ExecContext(ctx, `UPDATE meta_capi_landing_page SET pixel_id = CONCAT('#', id) WHERE id = ?`, id); err != nil {
			return err
		}
	}
	var oleh any
	if admin > 0 {
		oleh = admin
	}
	for _, b := range simpan {
		if b.id > 0 {
			_, err = q.ExecContext(ctx, `UPDATE meta_capi_landing_page SET pixel_id = ?, token_enc = ?, token_akhir = ?, diubah_oleh = ? WHERE id = ?`,
				b.pixel, b.enc, b.akhir, oleh, b.id)
		} else {
			_, err = q.ExecContext(ctx, `INSERT INTO meta_capi_landing_page (landing_page_id, brand_id, pixel_id, token_enc, token_akhir, diubah_oleh)
				VALUES (?, ?, ?, ?, ?, ?)`,
				landingID, brandID, b.pixel, b.enc, b.akhir, oleh)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

var polaEventID = regexp.MustCompile(`^[A-Za-z0-9_-]{8,40}$`)

// EventIDSah: event_id dari browser (dipakai juga oleh pixel untuk deduplikasi).
func EventIDSah(id string) bool { return polaEventID.MatchString(id) }

// AntrekanLanding: PageView atau klik tombol di halaman landing. Tanpa akun; pencocokan memakai cookie Meta, IP, dan
// user agent. eventID sama dengan yang dikirim browser pixel.
func AntrekanLanding(ctx context.Context, q dbq, brandID, landingID int64, nama, eventID string, atr *Atribusi, clientIP, uaHeader string, now time.Time) {
	if nama != EventPageView && nama != EventLead && nama != EventContact {
		return
	}
	if !EventIDSah(eventID) {
		return
	}
	a := atr.Rapikan(clientIP, uaHeader)
	if a == nil || a.Sumber != "web" {
		return
	}
	t := tujuanEvent(ctx, q, brandID, landingID)
	if !t.ada() {
		return
	}
	e := event{
		EventName: nama, EventTime: now.Unix(), EventID: eventID,
		ActionSource: "website", EventSourceURL: a.URL,
		UserData: userData{Country: []string{negaraID}, FBP: a.FBP, FBC: a.FBC, ClientIPAddress: a.ClientIP, ClientUserAgent: a.UserAgent},
	}

	catat("antre landing", masukkanLanding(ctx, q, brandID, landingID, e, t))
}

func masukkanLanding(ctx context.Context, q dbq, brandID, landingID int64, e event, t tujuan) error {
	// Kolom event_id unik lintas brand: diawali id landing page.
	kunci := fmt.Sprintf("lp%d-%s", landingID, e.EventID)
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	payload := string(raw)
	if t.brand {
		if _, err := q.ExecContext(ctx, `INSERT IGNORE INTO meta_capi_event (brand_id, event_name, event_id, event_time, payload)
			VALUES (?, ?, ?, FROM_UNIXTIME(?), ?)`, brandID, e.EventName, kunci, e.EventTime, payload); err != nil {
			return err
		}
	}
	for _, px := range t.pixel {
		if _, err := q.ExecContext(ctx, `INSERT IGNORE INTO meta_capi_event (brand_id, landing_page_id, landing_pixel_id, event_name, event_id, event_time, payload)
			VALUES (?, ?, ?, ?, ?, FROM_UNIXTIME(?), ?)`, brandID, t.landing, px, e.EventName, kunci+akhiranPixel(px), e.EventTime, payload); err != nil {
			return err
		}
	}
	return nil
}

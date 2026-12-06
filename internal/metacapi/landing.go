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
// Event dari landing page dikirim ke dataset brand (bila CAPI brand aktif) dan ke dataset landing page (bila Pixel ID
// dan tokennya terisi). Tabel meta_capi_landing_page milik modul ini; modul landingpage hanya memanggil fungsi di bawah.

// akhiranLanding membedakan baris antrean dataset landing page dari baris dataset brand (kolom event_id unik).
const akhiranLanding = "#lp"

// Event dari halaman landing.
const (
	EventPageView = "PageView"
	EventContact  = "Contact"
)

// GalatIsian membawa pesan yang aman ditampilkan ke admin.
type GalatIsian struct{ Pesan string }

func (e *GalatIsian) Error() string { return e.Pesan }

// KonfigLanding: yang boleh dilihat admin. Token tidak pernah keluar.
type KonfigLanding struct {
	PixelID        string `json:"pixel_id"`
	TokenTersimpan bool   `json:"token_tersimpan"`
	TokenAkhir     string `json:"token_akhir"`
}

// SimpanLanding: isian form. Token diisi = ganti; kosong = biarkan; HapusToken = buang token tersimpan.
type SimpanLanding struct {
	PixelID    string  `json:"pixel_id"`
	Token      *string `json:"token"`
	HapusToken bool    `json:"hapus_token"`
}

func bacaKonfigLanding(ctx context.Context, q dbq, landingID int64) (string, []byte, error) {
	var pixel string
	var enc []byte
	err := q.QueryRowContext(ctx, `SELECT pixel_id, token_enc FROM meta_capi_landing_page WHERE landing_page_id = ?`, landingID).Scan(&pixel, &enc)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, nil
	}
	return pixel, enc, err
}

// landingAktif: landing page milik brand itu dan punya Pixel ID serta token.
func landingAktif(ctx context.Context, q dbq, brandID, landingID int64) bool {
	if landingID <= 0 {
		return false
	}
	var ada bool
	err := q.QueryRowContext(ctx, `SELECT pixel_id <> '' AND token_enc IS NOT NULL FROM meta_capi_landing_page
		WHERE landing_page_id = ? AND brand_id = ?`, landingID, brandID).Scan(&ada)
	return err == nil && ada
}

// BacaKonfigLanding untuk form admin.
func BacaKonfigLanding(ctx context.Context, q dbq, landingID int64) (KonfigLanding, error) {
	var k KonfigLanding
	var enc []byte
	err := q.QueryRowContext(ctx, `SELECT pixel_id, token_enc, token_akhir FROM meta_capi_landing_page WHERE landing_page_id = ?`, landingID).
		Scan(&k.PixelID, &enc, &k.TokenAkhir)
	if errors.Is(err, sql.ErrNoRows) {
		return k, nil
	}
	k.TokenTersimpan = len(enc) > 0
	return k, err
}

// PixelLanding: Pixel ID untuk browser pixel di halaman publik. Kosong bila belum diisi.
func PixelLanding(ctx context.Context, q dbq, landingID int64) (string, error) {
	pixel, _, err := bacaKonfigLanding(ctx, q, landingID)
	return pixel, err
}

// SimpanKonfigLanding menyimpan Pixel ID dan token landing page (dipanggil dalam transaksi simpan landing page).
// admin 0 = tidak dicatat.
func SimpanKonfigLanding(ctx context.Context, q dbq, landingID, brandID, admin int64, in SimpanLanding) error {
	pixel := strings.TrimSpace(in.PixelID)
	if pixel != "" && !polaPixel.MatchString(pixel) {
		return &GalatIsian{Pesan: "Pixel ID harus 8 sampai 20 angka."}
	}
	tokenBaru := ""
	if in.Token != nil {
		tokenBaru = strings.TrimSpace(*in.Token)
	}
	if tokenBaru != "" && !polaToken.MatchString(tokenBaru) {
		return &GalatIsian{Pesan: "Isian Conversions API tidak valid. Tempel ulang dari Events Manager."}
	}
	var enc []byte
	var akhir string
	err := q.QueryRowContext(ctx, `SELECT token_enc, token_akhir FROM meta_capi_landing_page WHERE landing_page_id = ? FOR UPDATE`, landingID).Scan(&enc, &akhir)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if in.HapusToken {
		enc, akhir = nil, ""
	}
	if tokenBaru != "" {
		enc, err = enkripsi(tokenBaru)
		if err != nil {
			if errors.Is(err, errKunciTidakAda) {
				return &GalatIsian{Pesan: err.Error()}
			}
			return err
		}
		akhir = tokenBaru[len(tokenBaru)-4:]
	}
	if len(enc) > 0 && pixel == "" {
		return &GalatIsian{Pesan: "Isi Pixel ID."}
	}
	if pixel == "" {
		_, err = q.ExecContext(ctx, `DELETE FROM meta_capi_landing_page WHERE landing_page_id = ?`, landingID)
		return err
	}
	var oleh any
	if admin > 0 {
		oleh = admin
	}
	_, err = q.ExecContext(ctx, `INSERT INTO meta_capi_landing_page (landing_page_id, brand_id, pixel_id, token_enc, token_akhir, diubah_oleh)
		VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE pixel_id = VALUES(pixel_id), token_enc = VALUES(token_enc), token_akhir = VALUES(token_akhir),
			diubah_oleh = VALUES(diubah_oleh)`, landingID, brandID, pixel, enc, akhir, oleh)
	return err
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
	if t.landing > 0 {
		_, err = q.ExecContext(ctx, `INSERT IGNORE INTO meta_capi_event (brand_id, landing_page_id, event_name, event_id, event_time, payload)
			VALUES (?, ?, ?, ?, FROM_UNIXTIME(?), ?)`, brandID, t.landing, e.EventName, kunci+akhiranLanding, e.EventTime, payload)
	}
	return err
}

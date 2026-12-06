package metacapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"strings"
	"time"
)

const (
	batasKelompok = 500 // Meta menerima hingga 1.000 event per permintaan
	maksPercobaan = 5
	umurMaksEvent = 7 * 24 * time.Hour // Meta menolak event lebih dari 7 hari
	retensi       = 30 * 24 * time.Hour
)

// jedaCobaLagi setelah percobaan ke-n gagal sementara.
var jedaCobaLagi = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

// testCodeEnv: event dev/staging masuk tab Test Events. Diabaikan di produksi.
func testCodeEnv() string {
	if strings.EqualFold(os.Getenv("APP_ENV"), "production") {
		return ""
	}
	return strings.TrimSpace(os.Getenv("META_CAPI_TEST_CODE"))
}

// JalankanWorker mengirim antrean tiap jeda dan membersihkan data lama sekali sehari. Berhenti saat ctx selesai.
func JalankanWorker(ctx context.Context, db *sql.DB, jeda time.Duration) {
	var hariBersih string
	t := time.NewTicker(jeda)
	defer t.Stop()
	for {
		now := time.Now()
		if err := KirimAntrean(ctx, db, now); err != nil {
			log.Printf("[ERROR] metacapi kirim: %v", err)
		}
		if h := now.Format("2006-01-02"); h != hariBersih {
			if err := Bersihkan(ctx, db, now); err != nil {
				log.Printf("[ERROR] metacapi bersihkan: %v", err)
			} else {
				hariBersih = h
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

type antrean struct {
	id        int64
	percobaan int
	waktu     time.Time
	payload   json.RawMessage
}

// KirimAntrean mengirim event berstatus antre yang sudah waktunya, satu permintaan per brand.
func KirimAntrean(ctx context.Context, db dbq, now time.Time) error {
	// Event yang terlalu tua tidak akan diterima Meta.
	if _, err := db.ExecContext(ctx, `UPDATE meta_capi_event SET status = 'kedaluwarsa' WHERE status = 'antre' AND event_time < ?`, now.Add(-umurMaksEvent+time.Hour)); err != nil {
		return err
	}
	brands, err := idAntre(ctx, db, `SELECT DISTINCT brand_id FROM meta_capi_event WHERE status = 'antre' AND coba_lagi_at <= ? AND landing_page_id IS NULL`, now)
	if err != nil {
		return err
	}
	for _, b := range brands {
		k, err := bacaKonfig(ctx, db, b)
		if err == nil {
			err = kirimKelompok(ctx, db, `brand_id = ? AND landing_page_id IS NULL`, b, k.Aktif, k.PixelID, k.tokenEnc, now)
		}
		if err != nil {
			log.Printf("[ERROR] metacapi brand %d: %v", b, err)
		}
	}
	// Pixel landing page: satu permintaan per pixel, dengan Pixel ID dan token pixel itu.
	pixel, err := idAntre(ctx, db, `SELECT DISTINCT landing_pixel_id FROM meta_capi_event WHERE status = 'antre' AND coba_lagi_at <= ? AND landing_pixel_id IS NOT NULL`, now)
	if err != nil {
		return err
	}
	for _, px := range pixel {
		pixelID, enc, err := bacaKonfigPixel(ctx, db, px)
		if err == nil {
			err = kirimKelompok(ctx, db, `landing_pixel_id = ?`, px, true, pixelID, enc, now)
		}
		if err != nil {
			log.Printf("[ERROR] metacapi pixel landing page %d: %v", px, err)
		}
	}
	return nil
}

func idAntre(ctx context.Context, db dbq, query string, now time.Time) ([]int64, error) {
	rows, err := db.QueryContext(ctx, query, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// kirimKelompok mengirim antrean satu dataset (brand atau pixel landing page) dalam satu permintaan.
func kirimKelompok(ctx context.Context, db dbq, saring string, id int64, aktif bool, pixelID string, tokenEnc []byte, now time.Time) error {
	rows, err := db.QueryContext(ctx, `SELECT id, percobaan, event_time, payload FROM meta_capi_event
		WHERE `+saring+` AND status = 'antre' AND coba_lagi_at <= ? ORDER BY id LIMIT ?`, id, now, batasKelompok)
	if err != nil {
		return err
	}
	var daftar []antrean
	for rows.Next() {
		var a antrean
		var p string
		if err := rows.Scan(&a.id, &a.percobaan, &a.waktu, &p); err != nil {
			rows.Close()
			return err
		}
		a.payload = json.RawMessage(p)
		daftar = append(daftar, a)
	}
	rows.Close()
	if len(daftar) == 0 {
		return nil
	}
	// Konfigurasi dimatikan atau tidak lengkap setelah event diantrekan: event ditahan sampai diaktifkan lagi
	// (atau kedaluwarsa setelah 7 hari).
	if !aktif || pixelID == "" || len(tokenEnc) == 0 {
		return nil
	}
	token, err := dekripsi(tokenEnc)
	if err != nil {
		return tandai(ctx, db, daftar, now, &galatMeta{Pesan: "token tidak bisa dibuka: " + err.Error()})
	}
	data := make([]json.RawMessage, len(daftar))
	for i, a := range daftar {
		data[i] = a.payload
	}
	_, errKirim := kirim(ctx, pixelID, token, data, testCodeEnv())
	return tandai(ctx, db, daftar, now, errKirim)
}

// tandai mencatat hasil satu pengiriman ke semua event di kelompok itu.
func tandai(ctx context.Context, db dbq, daftar []antrean, now time.Time, galat error) error {
	for _, a := range daftar {
		var err error
		if galat == nil {
			_, err = db.ExecContext(ctx, `UPDATE meta_capi_event SET status = 'terkirim', dikirim_at = ?, percobaan = percobaan + 1, galat_terakhir = NULL WHERE id = ?`, now, a.id)
		} else {
			var gm *galatMeta
			sementara := errors.As(galat, &gm) && gm.Sementara
			n := a.percobaan + 1
			pesan := potong(galat.Error(), 500)
			if sementara && n < maksPercobaan {
				_, err = db.ExecContext(ctx, `UPDATE meta_capi_event SET percobaan = ?, coba_lagi_at = ?, galat_terakhir = ? WHERE id = ?`,
					n, now.Add(jedaCobaLagi[min(n-1, len(jedaCobaLagi)-1)]), pesan, a.id)
			} else {
				_, err = db.ExecContext(ctx, `UPDATE meta_capi_event SET status = 'gagal', percobaan = ?, galat_terakhir = ? WHERE id = ?`, n, pesan, a.id)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Bersihkan: data atribusi pengenal (IP, user agent, cookie Meta) dikosongkan dan event selesai dihapus setelah 30 hari.
func Bersihkan(ctx context.Context, db dbq, now time.Time) error {
	batas := now.Add(-retensi)
	if _, err := db.ExecContext(ctx, `UPDATE meta_atribusi SET fbp = NULL, fbc = NULL, client_ip = NULL, user_agent = NULL
		WHERE dibuat_at < ? AND (fbp IS NOT NULL OR fbc IS NOT NULL OR client_ip IS NOT NULL OR user_agent IS NOT NULL)`, batas); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, `DELETE FROM meta_capi_event WHERE status <> 'antre' AND dibuat_at < ?`, batas)
	return err
}

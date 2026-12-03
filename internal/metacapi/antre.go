package metacapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"time"
)

// Nama event Meta dan sumber aksi.
const (
	EventLead                 = "Lead"
	EventPurchase             = "Purchase"
	EventCompleteRegistration = "CompleteRegistration"
)

// catat menulis kegagalan antre ke log tanpa menggagalkan pemanggil (konversi iklan tidak boleh menahan booking).
func catat(apa string, err error) {
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("[ERROR] metacapi %s: %v", apa, err)
	}
}

// brandAktif: brand punya konfigurasi CAPI aktif lengkap (Pixel ID dan token).
func brandAktif(ctx context.Context, q dbq, brandID int64) bool {
	var aktif bool
	err := q.QueryRowContext(ctx, `SELECT aktif = 1 AND pixel_id <> '' AND token_enc IS NOT NULL FROM meta_capi_brand WHERE brand_id = ?`, brandID).Scan(&aktif)
	return err == nil && aktif
}

func simpanAtribusi(ctx context.Context, q dbq, kolom string, id int64, a *atribusiBersih) error {
	_, err := q.ExecContext(ctx, `INSERT IGNORE INTO meta_atribusi (`+kolom+`, sumber, persetujuan_pemasaran, fbp, fbc, client_ip, user_agent, event_source_url)
		VALUES (?, ?, 1, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))`,
		id, a.Sumber, a.FBP, a.FBC, a.ClientIP, a.UserAgent, a.URL)
	return err
}

func masukkan(ctx context.Context, q dbq, brandID int64, bookingID, akunID *int64, e event) error {
	payload, err := json.Marshal(e)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `INSERT IGNORE INTO meta_capi_event (brand_id, booking_id, akun_id, event_name, event_id, event_time, payload)
		VALUES (?, ?, ?, ?, ?, FROM_UNIXTIME(?), ?)`, brandID, bookingID, akunID, e.EventName, e.EventID, e.EventTime, string(payload))
	return err
}

func actionSource(sumber string) string {
	if sumber == "app" {
		return "app"
	}
	return "website"
}

type infoBooking struct {
	brandID, akunID, scheduleID int64
	total                       float64
	seat                        int
	email, hp                   string
}

func bacaBooking(ctx context.Context, q dbq, bookingID int64) (*infoBooking, error) {
	var b infoBooking
	err := q.QueryRowContext(ctx, `
		SELECT s.brand_id, b.customer_account_id, b.schedule_id, COALESCE(b.total_harga, 0), b.seat_count, ca.email, ca.no_hp
		FROM bookings b
		JOIN schedules s ON s.id = b.schedule_id
		JOIN customer_accounts ca ON ca.id = b.customer_account_id AND ca.dihapus_at IS NULL
		WHERE b.id = ?`, bookingID).Scan(&b.brandID, &b.akunID, &b.scheduleID, &b.total, &b.seat, &b.email, &b.hp)
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func dataPengguna(brandID, akunID int64, email, hp string, a *atribusiBersih) userData {
	u := userData{
		Em:         satu(hashEmail(email)),
		Ph:         satu(hashTelepon(hp)),
		ExternalID: satu(hashExternalID(brandID, akunID)),
		Country:    []string{negaraID},
	}
	if a != nil {
		u.FBP, u.FBC, u.ClientIPAddress, u.ClientUserAgent = a.FBP, a.FBC, a.ClientIP, a.UserAgent
	}
	return u
}

func dataKonten(b *infoBooking, denganNilai bool) map[string]any {
	c := map[string]any{
		"currency":     "IDR",
		"content_ids":  []string{fmt.Sprint(b.scheduleID)},
		"content_type": "product",
		"num_items":    b.seat,
	}
	if denganNilai {
		c["value"] = b.total
	}
	return c
}

// AntrekanLead: booking mandiri baru dibuat (web/app). Menyimpan atribusi untuk dipakai Purchase nanti.
// Tanpa persetujuan (atribusi nil) atau brand tanpa CAPI aktif: tidak ada apa pun yang disimpan.
func AntrekanLead(ctx context.Context, q dbq, bookingID int64, atr *Atribusi, clientIP, uaHeader string, now time.Time) {
	a := atr.Rapikan(clientIP, uaHeader)
	if a == nil {
		return
	}
	b, err := bacaBooking(ctx, q, bookingID)
	if err != nil {
		catat("lead booking", err)
		return
	}
	if !brandAktif(ctx, q, b.brandID) {
		return
	}
	if err := simpanAtribusi(ctx, q, "booking_id", bookingID, a); err != nil {
		catat("atribusi booking", err)
		return
	}
	e := event{
		EventName: EventLead, EventTime: now.Unix(), EventID: fmt.Sprintf("booking-%d-lead", bookingID),
		ActionSource: actionSource(a.Sumber), EventSourceURL: a.URL,
		UserData:   dataPengguna(b.brandID, b.akunID, b.email, b.hp, a),
		CustomData: dataKonten(b, false),
	}
	catat("antre lead", masukkan(ctx, q, b.brandID, &bookingID, &b.akunID, e))
}

// AntrekanStatusBooking: dipanggil di transaksi perubahan status booking. Booking yang pertama kali memegang kursi
// (masuk dp/lunas dari status lain) menghasilkan Purchase senilai total harga booking (keputusan K-4), hanya bila
// booking itu dibuat mandiri dengan persetujuan pemasaran.
func AntrekanStatusBooking(ctx context.Context, q dbq, bookingID int64, dari, ke string, now time.Time) {
	kursi := func(s string) bool { return s == "dp" || s == "booking_seat" || s == "lunas" }
	if !kursi(ke) || kursi(dari) {
		return
	}
	var a atribusiBersih
	var fbp, fbc, ip, ua, url sql.NullString
	err := q.QueryRowContext(ctx, `SELECT sumber, fbp, fbc, client_ip, user_agent, event_source_url
		FROM meta_atribusi WHERE booking_id = ? AND persetujuan_pemasaran = 1`, bookingID).Scan(&a.Sumber, &fbp, &fbc, &ip, &ua, &url)
	if err != nil {
		catat("atribusi purchase", err) // ErrNoRows (tanpa persetujuan/booking admin) tidak dicatat
		return
	}
	a.FBP, a.FBC, a.ClientIP, a.UserAgent, a.URL = fbp.String, fbc.String, ip.String, ua.String, url.String
	b, err := bacaBooking(ctx, q, bookingID)
	if err != nil {
		catat("purchase booking", err)
		return
	}
	if !brandAktif(ctx, q, b.brandID) {
		return
	}
	e := event{
		EventName: EventPurchase, EventTime: now.Unix(), EventID: fmt.Sprintf("booking-%d-purchase", bookingID),
		// Pembayaran dikonfirmasi admin di ERP, bukan aksi pengunjung di situs.
		ActionSource: "system_generated",
		UserData:     dataPengguna(b.brandID, b.akunID, b.email, b.hp, &a),
		CustomData:   dataKonten(b, true),
	}
	catat("antre purchase", masukkan(ctx, q, b.brandID, &bookingID, &b.akunID, e))
}

// AntrekanDaftar: akun pelanggan baru dibuat (web/app) dengan persetujuan pemasaran (keputusan K-5).
func AntrekanDaftar(ctx context.Context, q dbq, akunID int64, atr *Atribusi, clientIP, uaHeader string, now time.Time) {
	a := atr.Rapikan(clientIP, uaHeader)
	if a == nil {
		return
	}
	var brandID int64
	var email, hp string
	if err := q.QueryRowContext(ctx, `SELECT brand_id, email, no_hp FROM customer_accounts WHERE id = ?`, akunID).Scan(&brandID, &email, &hp); err != nil {
		catat("daftar akun", err)
		return
	}
	if !brandAktif(ctx, q, brandID) {
		return
	}
	if err := simpanAtribusi(ctx, q, "akun_id", akunID, a); err != nil {
		catat("atribusi akun", err)
		return
	}
	e := event{
		EventName: EventCompleteRegistration, EventTime: now.Unix(), EventID: fmt.Sprintf("akun-%d-daftar", akunID),
		ActionSource: actionSource(a.Sumber), EventSourceURL: a.URL,
		UserData: dataPengguna(brandID, akunID, email, hp, a),
	}
	catat("antre daftar", masukkan(ctx, q, brandID, nil, &akunID, e))
}

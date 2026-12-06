// Package metacapi mengirim konversi ke Meta Conversions API (spek docs/spek/SPEK-META-CAPI-2026-11-28.md).
//
// Alur: modul booking/pembayaran/akun memanggil Antrekan* (event masuk tabel meta_capi_event, sebisa mungkin dalam
// transaksi yang sama), lalu Worker mengirimnya ke Meta secara asinkron. Kegagalan Meta tidak pernah menggagalkan
// booking, pembayaran, atau pendaftaran. Tanpa dataset tujuan (CAPI brand atau pixel landing page), tidak ada event.
// Persetujuan pemasaran tidak lagi disyaratkan (keputusan 2026-12-06: mengakses situs berarti setuju); app iOS tetap
// tidak mengirim atribusi tanpa izin ATT.
package metacapi

import (
	"context"
	"database/sql"
	"strings"
)

// dbq: *sql.DB atau *sql.Tx.
type dbq interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Atribusi dikirim klien (server web atau app) bersama permintaan booking, daftar akun, atau pengajuan agen. Semua
// opsional; persetujuan hanya dicatat, bukan syarat.
type Atribusi struct {
	Persetujuan bool   `json:"persetujuan_pemasaran"`
	Sumber      string `json:"sumber"` // web | app
	FBP         string `json:"fbp"`
	FBC         string `json:"fbc"`
	URL         string `json:"url"`
	// UserAgent pengunjung: diisi server web (permintaannya sendiri ber-UA server). App boleh kosong (diambil dari header).
	UserAgent string `json:"user_agent"`
	// LandingPageID: landing page terakhir yang dibuka pengunjung sebelum aksi ini (cookie web, 30 hari). Event juga dikirim ke
	// dataset landing page itu bila Pixel ID dan tokennya terisi (spek Landing Page L10).
	LandingPageID int64 `json:"landing_page_id"`
}

// Rapikan memotong dan menyaring nilai dari klien; mengembalikan nil bila atribusi kosong atau sumber tidak dikenal.
// clientIP dan uaHeader dari permintaan HTTP.
func (a *Atribusi) Rapikan(clientIP, uaHeader string) *atribusiBersih {
	if a == nil {
		return nil
	}
	sumber := strings.ToLower(strings.TrimSpace(a.Sumber))
	if sumber != "web" && sumber != "app" {
		return nil
	}
	ua := strings.TrimSpace(a.UserAgent)
	if ua == "" {
		ua = uaHeader
	}
	b := &atribusiBersih{
		Persetujuan: a.Persetujuan,
		Sumber:      sumber,
		FBP:       potong(cookieMeta(a.FBP), 255),
		FBC:       potong(cookieMeta(a.FBC), 255),
		ClientIP:  potong(strings.TrimSpace(clientIP), 45),
		UserAgent: potong(ua, 500),
	}
	if u := strings.TrimSpace(a.URL); strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://") {
		b.URL = potong(u, 500)
	}
	if sumber == "app" { // app tidak punya cookie Meta
		b.FBP, b.FBC = "", ""
	} else if a.LandingPageID > 0 {
		b.LandingPageID = a.LandingPageID
	}
	return b
}

type atribusiBersih struct {
	Persetujuan                                bool
	Sumber, FBP, FBC, ClientIP, UserAgent, URL string
	LandingPageID                              int64
}

// cookieMeta menerima nilai _fbp/_fbc berbentuk "fb.<angka>.<angka>.<isi>"; selain itu dibuang.
func cookieMeta(v string) string {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "fb.") || strings.ContainsAny(v, " \t\r\n\"'<>") {
		return ""
	}
	return v
}

func potong(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// event mengikuti format server event Meta.
type event struct {
	EventName      string         `json:"event_name"`
	EventTime      int64          `json:"event_time"`
	EventID        string         `json:"event_id"`
	ActionSource   string         `json:"action_source"`
	EventSourceURL string         `json:"event_source_url,omitempty"`
	UserData       userData       `json:"user_data"`
	CustomData     map[string]any `json:"custom_data,omitempty"`
}

type userData struct {
	Em              []string `json:"em,omitempty"`
	Ph              []string `json:"ph,omitempty"`
	ExternalID      []string `json:"external_id,omitempty"`
	Fn              []string `json:"fn,omitempty"`
	Ln              []string `json:"ln,omitempty"`
	Ct              []string `json:"ct,omitempty"`
	Country         []string `json:"country,omitempty"`
	FBP             string   `json:"fbp,omitempty"`
	FBC             string   `json:"fbc,omitempty"`
	ClientIPAddress string   `json:"client_ip_address,omitempty"`
	ClientUserAgent string   `json:"client_user_agent,omitempty"`
}

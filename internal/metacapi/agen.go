package metacapi

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// Event rekrutmen agen (spek docs/spek/SPEK-FUNNEL-AGEN-2026-12-06.md): InitiateCheckout saat pengajuan agen masuk,
// Purchase saat akun pertama kali aktif sebagai agen. Hanya dikirim ke pixel landing page Rekrutmen Agen yang terakhir
// dibuka pendaftar (cookie 30 hari, disimpan di meta_atribusi akun), tidak ke dataset brand: Purchase brand sudah
// dipakai untuk DP booking umroh.

const (
	EventInitiateCheckout = "InitiateCheckout"
	kategoriKontenAgen    = "agen"
)

// normalNama: huruf kecil, hanya huruf (panduan Meta untuk fn/ln).
func normalNama(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func hashNama(s string) string {
	if n := normalNama(s); n != "" {
		return hashSHA256(n)
	}
	return ""
}

// pisahNama: kata pertama = nama depan, kata terakhir = nama belakang (kosong bila satu kata).
func pisahNama(nama string) (depan, belakang string) {
	f := strings.Fields(nama)
	if len(f) == 0 {
		return "", ""
	}
	if len(f) == 1 {
		return f[0], ""
	}
	return f[0], f[len(f)-1]
}

// hashKota: domisili "Kota Bandung" / "Kabupaten Bogor" / "Kab. Bogor" menjadi "bandung" / "bogor".
func hashKota(domisili string) string {
	d := strings.ToLower(strings.TrimSpace(domisili))
	for _, awalan := range []string{"kabupaten ", "kab. ", "kab ", "kota "} {
		if strings.HasPrefix(d, awalan) {
			d = d[len(awalan):]
			break
		}
	}
	return hashNama(d)
}

type infoAkunAgen struct {
	brandID                   int64
	email, hp, nama, domisili string
	biaya                     float64
}

func bacaAkunAgen(ctx context.Context, q dbq, akunID int64) (*infoAkunAgen, error) {
	var a infoAkunAgen
	var email, hp, domisili sql.NullString
	err := q.QueryRowContext(ctx, `SELECT ca.brand_id, ca.email, ca.no_hp, ca.nama_lengkap, ca.domisili, COALESCE(b.biaya_pendaftaran_agen, 0)
		FROM customer_accounts ca JOIN brands b ON b.id = ca.brand_id
		WHERE ca.id = ? AND ca.dihapus_at IS NULL`, akunID).Scan(&a.brandID, &email, &hp, &a.nama, &domisili, &a.biaya)
	if err != nil {
		return nil, err
	}
	a.email, a.hp, a.domisili = email.String, hp.String, domisili.String
	return &a, nil
}

func (a *infoAkunAgen) userData(akunID int64, atr *atribusiBersih) userData {
	depan, belakang := pisahNama(a.nama)
	u := dataPengguna(a.brandID, akunID, a.email, a.hp, atr)
	u.Fn, u.Ln, u.Ct = satu(hashNama(depan)), satu(hashNama(belakang)), satu(hashKota(a.domisili))
	return u
}

func (a *infoAkunAgen) konten() map[string]any {
	return map[string]any{
		"currency":         "IDR",
		"value":            a.biaya,
		"content_category": kategoriKontenAgen,
		"content_name":     "Pendaftaran agen",
	}
}

// tujuanAgen: pixel landing page Rekrutmen Agen milik brand akun, tanpa dataset brand.
func tujuanAgen(ctx context.Context, q dbq, brandID, landingID int64) tujuan {
	if landingID <= 0 {
		return tujuan{}
	}
	var rekrutmen bool
	if err := q.QueryRowContext(ctx, `SELECT kategori = 'rekrutmen_agen' FROM landing_pages WHERE id = ? AND brand_id = ?`,
		landingID, brandID).Scan(&rekrutmen); err != nil || !rekrutmen {
		return tujuan{}
	}
	t := tujuan{pixel: pixelCAPILanding(ctx, q, brandID, landingID)}
	if len(t.pixel) > 0 {
		t.landing = landingID
	}
	return t
}

// simpanAtribusiAgen menimpa atribusi akun dengan sentuhan terakhir (pengajuan agen). Landing page lama dipertahankan
// bila pengajuan datang tanpa landing page, asalkan tercatat dalam 30 hari terakhir (atribusi last-touch 30 hari).
// landing_page_id ditulis sebelum dibuat_at, jadi syarat umurnya membaca dibuat_at lama.
func simpanAtribusiAgen(ctx context.Context, q dbq, akunID int64, a *atribusiBersih) error {
	_, err := q.ExecContext(ctx, `INSERT INTO meta_atribusi (akun_id, landing_page_id, sumber, persetujuan_pemasaran, fbp, fbc, client_ip, user_agent, event_source_url)
		VALUES (?, NULLIF(?, 0), ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))
		ON DUPLICATE KEY UPDATE landing_page_id = COALESCE(VALUES(landing_page_id), IF(dibuat_at >= NOW() - INTERVAL 30 DAY, landing_page_id, NULL)),
		  sumber = VALUES(sumber),
		  persetujuan_pemasaran = VALUES(persetujuan_pemasaran), fbp = COALESCE(VALUES(fbp), fbp), fbc = COALESCE(VALUES(fbc), fbc),
		  client_ip = VALUES(client_ip), user_agent = VALUES(user_agent), event_source_url = COALESCE(VALUES(event_source_url), event_source_url),
		  dibuat_at = NOW()`,
		akunID, a.LandingPageID, a.Sumber, a.Persetujuan, a.FBP, a.FBC, a.ClientIP, a.UserAgent, a.URL)
	return err
}

// bacaAtribusiAkun: atribusi tersimpan akun (nil bila tidak ada).
func bacaAtribusiAkun(ctx context.Context, q dbq, akunID int64) *atribusiBersih {
	var a atribusiBersih
	var fbp, fbc, ip, ua, url sql.NullString
	var landing sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT sumber, fbp, fbc, client_ip, user_agent, event_source_url, landing_page_id
		FROM meta_atribusi WHERE akun_id = ?`, akunID).Scan(&a.Sumber, &fbp, &fbc, &ip, &ua, &url, &landing); err != nil {
		catat("atribusi akun agen", err)
		return nil
	}
	a.FBP, a.FBC, a.ClientIP, a.UserAgent, a.URL, a.LandingPageID = fbp.String, fbc.String, ip.String, ua.String, url.String, landing.Int64
	return &a
}

// AntrekanPengajuanAgen: dipanggil di transaksi pengajuan agen. Atribusi disimpan untuk Purchase saat aktif nanti.
func AntrekanPengajuanAgen(ctx context.Context, q dbq, akunID int64, atr *Atribusi, clientIP, uaHeader string, now time.Time) {
	info, err := bacaAkunAgen(ctx, q, akunID)
	if err != nil {
		catat("pengajuan agen akun", err)
		return
	}
	a := atr.Rapikan(clientIP, uaHeader)
	if a != nil {
		if err := simpanAtribusiAgen(ctx, q, akunID, a); err != nil {
			catat("atribusi pengajuan agen", err)
			return
		}
	}
	a = bacaAtribusiAkun(ctx, q, akunID)
	if a == nil {
		return
	}
	t := tujuanAgen(ctx, q, info.brandID, a.LandingPageID)
	if !t.ada() {
		return
	}
	e := event{
		EventName: EventInitiateCheckout, EventTime: now.Unix(), EventID: fmt.Sprintf("akun-%d-agen-ajukan-%d", akunID, now.Unix()),
		ActionSource: actionSource(a.Sumber), EventSourceURL: a.URL,
		UserData:   info.userData(akunID, a),
		CustomData: info.konten(),
	}
	catat("antre pengajuan agen", masukkan(ctx, q, info.brandID, nil, &akunID, e, t))
}

// AntrekanAgenAktif: dipanggil di transaksi saat akun menjadi agen aktif (jalur mana pun). event_id tetap per akun,
// jadi aktif ulang tidak menambah Purchase.
func AntrekanAgenAktif(ctx context.Context, q dbq, akunID int64, now time.Time) {
	a := bacaAtribusiAkun(ctx, q, akunID)
	if a == nil {
		return
	}
	info, err := bacaAkunAgen(ctx, q, akunID)
	if err != nil {
		catat("agen aktif akun", err)
		return
	}
	t := tujuanAgen(ctx, q, info.brandID, a.LandingPageID)
	if !t.ada() {
		return
	}
	e := event{
		EventName: EventPurchase, EventTime: now.Unix(), EventID: fmt.Sprintf("akun-%d-agen-aktif", akunID),
		// Aktif lewat persetujuan admin, verifikasi bayar, atau DP: bukan aksi pengunjung di situs.
		ActionSource: "system_generated",
		UserData:     info.userData(akunID, a),
		CustomData:   info.konten(),
	}
	catat("antre agen aktif", masukkan(ctx, q, info.brandID, nil, &akunID, e, t))
}

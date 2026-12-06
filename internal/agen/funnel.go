package agen

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"erp-azhan/api/internal/shared"
)

// Funnel rekrutmen agen (spek docs/spek/SPEK-FUNNEL-AGEN-2026-12-06.md). Tahap atas dicatat situs publik ke
// agen_funnel_langkah (satu pengunjung per langkah per brand per hari); tahap bawah (pengajuan sampai aktif) dibaca dari
// siklus pembayaran_pendaftaran_agen dan akun.

// Langkah funnel, berurutan.
var langkahFunnel = []string{"halaman", "form", "mulai", "kirim"}

const funnelPerIPPerJam = 120

type FunnelRequest struct {
	BrandID       int64  `json:"brand_id"`
	Langkah       string `json:"langkah"`
	Pengunjung    string `json:"pengunjung"`
	KodeAgen      string `json:"kode_agen"`
	LandingPageID int64  `json:"landing_page_id"`
	UTMSource     string `json:"utm_source"`
	UTMMedium     string `json:"utm_medium"`
	UTMCampaign   string `json:"utm_campaign"`
}

func langkahSah(l string) bool {
	for _, x := range langkahFunnel {
		if x == l {
			return true
		}
	}
	return false
}

func potongTeks(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		s = s[:n]
	}
	return s
}

// catatFunnel menyimpan satu langkah. Sumber: landing page Rekrutmen Agen milik brand, lalu kode agen aktif, selain itu
// langsung. Nilai yang tidak dikenal dibuang tanpa galat. baru = true bila baris ditambahkan.
func catatFunnel(ctx context.Context, db interface {
	querier
	execer
}, req FunnelRequest, pengunjungHash string, now time.Time) (bool, error) {
	if req.BrandID <= 0 || !langkahSah(req.Langkah) {
		return false, nil
	}
	sumber := "langsung"
	var landing sql.NullInt64
	if req.LandingPageID > 0 {
		var id int64
		err := db.QueryRowContext(ctx, `SELECT id FROM landing_pages WHERE id = ? AND brand_id = ? AND kategori = 'rekrutmen_agen'`,
			req.LandingPageID, req.BrandID).Scan(&id)
		if err == nil {
			landing = sql.NullInt64{Int64: id, Valid: true}
			sumber = "landing"
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("agen: funnel cari landing page: %w", err)
		}
	}
	var kode sql.NullString
	if k := strings.ToUpper(strings.TrimSpace(req.KodeAgen)); KodeAgenValid(k) {
		var id int64
		err := db.QueryRowContext(ctx, `SELECT id FROM customer_accounts WHERE brand_id = ? AND kode_referral = ? AND status_agen = 'aktif'`,
			req.BrandID, k).Scan(&id)
		if err == nil {
			kode = sql.NullString{String: k, Valid: true}
			if sumber == "langsung" {
				sumber = "agen"
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("agen: funnel cari kode: %w", err)
		}
	}
	res, err := db.ExecContext(ctx, `INSERT IGNORE INTO agen_funnel_langkah
		(brand_id, tanggal, langkah, pengunjung, sumber, landing_page_id, kode_agen, utm_source, utm_medium, utm_campaign)
		VALUES (?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), NULLIF(?, ''))`,
		req.BrandID, now.In(zonaWIB).Format("2006-01-02"), req.Langkah, pengunjungHash, sumber, landing, kode,
		potongTeks(req.UTMSource, 100), potongTeks(req.UTMMedium, 100), potongTeks(req.UTMCampaign, 150))
	if err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1452 { // brand tidak ada
			return false, nil
		}
		return false, fmt.Errorf("agen: catat funnel: %w", err)
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// CatatFunnel POST /api/public/agen/funnel. Selalu 204.
func (h *Handler) CatatFunnel(w http.ResponseWriter, r *http.Request) {
	var req FunnelRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	ip := shared.ClientIP(r)
	if !h.funnelIP.Take(ip) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	pengunjung := strings.TrimSpace(req.Pengunjung)
	if !pengunjungValid(pengunjung) {
		pengunjung = ""
	}
	baru, err := catatFunnel(r.Context(), h.repo.db, req, HashPengunjung(pengunjung, ip, r.UserAgent()), time.Now())
	if err != nil {
		log.Printf("[ERROR] funnel agen: %v", err)
	}
	if !baru {
		h.funnelIP.Refund(ip)
	}
	w.WriteHeader(http.StatusNoContent)
}

// ─── Laporan ─────────────────────────────────────────────────────────────────

type FunnelLangkah struct {
	Langkah  string `json:"langkah"`
	Total    int    `json:"total"`
	Agen     int    `json:"agen"`
	Landing  int    `json:"landing"`
	Langsung int    `json:"langsung"`
}

type FunnelLanding struct {
	LandingPageID int64  `json:"landing_page_id"`
	Nama          string `json:"nama"`
	Halaman       int    `json:"halaman"`
	Kirim         int    `json:"kirim"`
	Aktif         int    `json:"aktif"`
}

// FunnelSumber: jumlah per sumber (landing page Rekrutmen Agen > upline agen > langsung).
type FunnelSumber struct {
	Agen     int `json:"agen"`
	Landing  int `json:"landing"`
	Langsung int `json:"langsung"`
}

func (s *FunnelSumber) tambah(sumber string) {
	switch sumber {
	case "agen":
		s.Agen++
	case "landing":
		s.Landing++
	default:
		s.Langsung++
	}
}

type FunnelPengajuan struct {
	Masuk int `json:"masuk"`
	// AktifBayar: tagihan terverifikasi. AktifDP: dibebaskan otomatis karena booking minimal DP, baik sudah jamaah
	// saat mengajukan maupun DP sesudahnya. AktifAdmin: disetujui lewat jalur lain (dibebaskan atau bayar menyusul).
	AktifBayar  int          `json:"aktif_bayar"`
	AktifDP     int          `json:"aktif_dp"`
	AktifAdmin  int          `json:"aktif_admin"`
	Menunggu    int          `json:"menunggu"`
	Ditolak     int          `json:"ditolak"`
	MasukSumber FunnelSumber `json:"masuk_sumber"`
	AktifSumber FunnelSumber `json:"aktif_sumber"`
}

// FunnelUTM: kunjungan dan kiriman per kombinasi UTM (tahap web).
type FunnelUTM struct {
	Source   string `json:"utm_source"`
	Medium   string `json:"utm_medium"`
	Campaign string `json:"utm_campaign"`
	Halaman  int    `json:"halaman"`
	Kirim    int    `json:"kirim"`
}

type LaporanFunnel struct {
	Dari      string          `json:"dari"`
	Sampai    string          `json:"sampai"`
	Langkah   []FunnelLangkah `json:"langkah"`
	Landing   []FunnelLanding `json:"landing"`
	UTM       []FunnelUTM     `json:"utm"`
	Pengajuan FunnelPengajuan `json:"pengajuan"`
	// MedianJamAktif: median lama dari pengajuan sampai aktif (jam); null bila belum ada yang aktif.
	MedianJamAktif *float64 `json:"median_jam_aktif"`
}

// rentangFunnel: dari dan sampai YYYY-MM-DD (WIB), bawaan 30 hari terakhir. Maksimal 366 hari.
func rentangFunnel(dari, sampai string, now time.Time) (string, string, error) {
	hariIni := now.In(zonaWIB)
	if sampai == "" {
		sampai = hariIni.Format("2006-01-02")
	}
	if dari == "" {
		dari = hariIni.AddDate(0, 0, -29).Format("2006-01-02")
	}
	d, err1 := time.Parse("2006-01-02", dari)
	s, err2 := time.Parse("2006-01-02", sampai)
	if err1 != nil || err2 != nil || s.Before(d) || s.Sub(d) > 366*24*time.Hour {
		return "", "", ErrPeriodeTidakValid
	}
	return dari, sampai, nil
}

func laporanFunnel(ctx context.Context, q querier, brandID *int64, dari, sampai string) (*LaporanFunnel, error) {
	l := &LaporanFunnel{Dari: dari, Sampai: sampai, Landing: []FunnelLanding{}, UTM: []FunnelUTM{}}
	idx := map[string]*FunnelLangkah{}
	for _, x := range langkahFunnel {
		l.Langkah = append(l.Langkah, FunnelLangkah{Langkah: x})
	}
	for i := range l.Langkah {
		idx[l.Langkah[i].Langkah] = &l.Langkah[i]
	}
	filterBrand, args := "", []any{dari, sampai}
	if brandID != nil {
		filterBrand = " AND f.brand_id = ?"
		args = append(args, *brandID)
	}
	rows, err := q.QueryContext(ctx, `SELECT f.langkah, f.sumber, COUNT(*) FROM agen_funnel_langkah f
		WHERE f.tanggal BETWEEN ? AND ?`+filterBrand+` GROUP BY f.langkah, f.sumber`, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: laporan funnel langkah: %w", err)
	}
	for rows.Next() {
		var langkah, sumber string
		var n int
		if err := rows.Scan(&langkah, &sumber, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if s := idx[langkah]; s != nil {
			s.Total += n
			switch sumber {
			case "agen":
				s.Agen += n
			case "landing":
				s.Landing += n
			default:
				s.Langsung += n
			}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = q.QueryContext(ctx, `SELECT f.landing_page_id, lp.nama, SUM(f.langkah = 'halaman'), SUM(f.langkah = 'kirim')
		FROM agen_funnel_langkah f JOIN landing_pages lp ON lp.id = f.landing_page_id
		WHERE f.tanggal BETWEEN ? AND ?`+filterBrand+` GROUP BY f.landing_page_id, lp.nama ORDER BY 3 DESC, 1 LIMIT 20`, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: laporan funnel landing: %w", err)
	}
	idxLanding := map[int64]int{}
	for rows.Next() {
		var x FunnelLanding
		if err := rows.Scan(&x.LandingPageID, &x.Nama, &x.Halaman, &x.Kirim); err != nil {
			rows.Close()
			return nil, err
		}
		idxLanding[x.LandingPageID] = len(l.Landing)
		l.Landing = append(l.Landing, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = q.QueryContext(ctx, `SELECT COALESCE(f.utm_source, ''), COALESCE(f.utm_medium, ''), COALESCE(f.utm_campaign, ''),
		SUM(f.langkah = 'halaman'), SUM(f.langkah = 'kirim')
		FROM agen_funnel_langkah f
		WHERE f.tanggal BETWEEN ? AND ?`+filterBrand+` AND (f.utm_source IS NOT NULL OR f.utm_medium IS NOT NULL OR f.utm_campaign IS NOT NULL)
		GROUP BY 1, 2, 3 ORDER BY 4 DESC, 5 DESC LIMIT 20`, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: laporan funnel utm: %w", err)
	}
	for rows.Next() {
		var x FunnelUTM
		if err := rows.Scan(&x.Source, &x.Medium, &x.Campaign, &x.Halaman, &x.Kirim); err != nil {
			rows.Close()
			return nil, err
		}
		l.UTM = append(l.UTM, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Tahap bawah: satu siklus pengajuan = satu baris pembayaran_pendaftaran_agen yang dibuat dalam rentang (WIB).
	// Sumber pengajuan: landing page Rekrutmen Agen dari atribusi akun (sentuhan terakhir saat mengajukan, maks 30 hari),
	// lalu upline agen, selain itu langsung.
	filterBrand = ""
	args = []any{dari, sampai}
	if brandID != nil {
		filterBrand = " AND p.brand_id = ?"
		args = append(args, *brandID)
	}
	rows, err = q.QueryContext(ctx, `SELECT p.status, p.keputusan_agen, p.disetujui_otomatis, p.created_at, ca.disetujui_agen_at,
		lp.id, lp.nama, ca.upline_akun_id IS NOT NULL
		FROM pembayaran_pendaftaran_agen p JOIN customer_accounts ca ON ca.id = p.akun_id
		LEFT JOIN meta_atribusi ma ON ma.akun_id = p.akun_id
		LEFT JOIN landing_pages lp ON lp.id = ma.landing_page_id AND lp.brand_id = p.brand_id AND lp.kategori = 'rekrutmen_agen'
		WHERE DATE(p.created_at) BETWEEN ? AND ?`+filterBrand, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: laporan funnel pengajuan: %w", err)
	}
	defer rows.Close()
	var lama []float64
	for rows.Next() {
		var status, keputusan string
		var otomatis, berUpline bool
		var dibuat time.Time
		var disetujui sql.NullTime
		var landingID sql.NullInt64
		var landingNama sql.NullString
		if err := rows.Scan(&status, &keputusan, &otomatis, &dibuat, &disetujui, &landingID, &landingNama, &berUpline); err != nil {
			return nil, err
		}
		sumber := "langsung"
		switch {
		case landingID.Valid:
			sumber = "landing"
		case berUpline:
			sumber = "agen"
		}
		l.Pengajuan.Masuk++
		l.Pengajuan.MasukSumber.tambah(sumber)
		switch {
		case keputusan == "ditolak":
			l.Pengajuan.Ditolak++
		case keputusan == "disetujui":
			l.Pengajuan.AktifSumber.tambah(sumber)
			if landingID.Valid {
				i, ada := idxLanding[landingID.Int64]
				if !ada {
					i = len(l.Landing)
					idxLanding[landingID.Int64] = i
					l.Landing = append(l.Landing, FunnelLanding{LandingPageID: landingID.Int64, Nama: landingNama.String})
				}
				l.Landing[i].Aktif++
			}
			switch {
			case status == "dibebaskan" && otomatis:
				l.Pengajuan.AktifDP++
			case status == "terverifikasi":
				l.Pengajuan.AktifBayar++
			default:
				l.Pengajuan.AktifAdmin++
			}
			if disetujui.Valid && !disetujui.Time.Before(dibuat) {
				lama = append(lama, disetujui.Time.Sub(dibuat).Hours())
			}
		default:
			l.Pengajuan.Menunggu++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(lama) > 0 {
		sort.Float64s(lama)
		m := lama[len(lama)/2]
		if len(lama)%2 == 0 {
			m = (lama[len(lama)/2-1] + lama[len(lama)/2]) / 2
		}
		m = float64(int(m*10+0.5)) / 10
		l.MedianJamAktif = &m
	}
	return l, nil
}

// LaporanFunnelAdmin GET /api/admin/agen/funnel?brand_id=&dari=&sampai=
func (h *Handler) LaporanFunnelAdmin(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	dari, sampai, err := rentangFunnel(q.Get("dari"), q.Get("sampai"), time.Now())
	if err != nil {
		shared.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	l, err := laporanFunnel(r.Context(), h.repo.db, adminBrandScope(r), dari, sampai)
	if err != nil {
		handleError(w, err)
		return
	}
	shared.WriteJSON(w, http.StatusOK, l)
}

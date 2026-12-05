package agen

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"erp-azhan/api/internal/komisi"
)

// Tampilan kinerja agen: Dashboard Agen (A3), Riwayat Komisi (A6), Daftar
// Agen (B2), Detail Agen (B2a), dan Riwayat Komisi brand (B3).

var ErrBukanAgenAktif = errors.New("fitur ini hanya untuk agen aktif")

// ErrStatusKomisi: ?status= di Riwayat Komisi portal bukan kosong, tertahan, tersedia, atau batal.
var ErrStatusKomisi = errors.New("Status komisi tidak valid.")

// statusKomisiPortal: penyaring status yang boleh dipakai agen.
var statusKomisiPortal = map[string]bool{"": true, "tertahan": true, "tersedia": true, "batal": true}

// KomisiItem adalah satu baris ledger transaksi_komisi.
type KomisiItem struct {
	ID               int64     `json:"id"`
	Jenis            string    `json:"jenis"`
	Nominal          float64   `json:"nominal"`
	BookingID        int64     `json:"booking_id"`
	BookingCode      string    `json:"booking_code"`
	PenerimaID       int64     `json:"penerima_id"`
	PenerimaNama     string    `json:"penerima_nama"`
	SumberNama       string    `json:"sumber_nama"`
	BerangkatTanggal time.Time `json:"berangkat_tanggal"`
	PaketNama        string    `json:"paket_nama"`
	// Ketersediaan: "batal" bila komisinya dibatalkan, "kredit" untuk cashback, "tersedia" sejak komisi.SQLTersediaMulai
	// (komisi langsung sejak tercatat, lainnya komisi.HariTahanSetelahBerangkat hari dari tanggal berangkat), selain itu "tertahan".
	Ketersediaan string `json:"ketersediaan"`
	// TersediaMulai: tanggal komisi ini menjadi tersedia (komisi.SQLTersediaMulai).
	TersediaMulai time.Time  `json:"tersedia_mulai"`
	DibatalkanAt  *time.Time `json:"dibatalkan_at"`
	SebabBatal    *string    `json:"sebab_batal"`
	CreatedAt     time.Time  `json:"created_at"`
}

// KomisiFilter untuk list ledger. BrandID nil = semua brand (super admin).
type KomisiFilter struct {
	BrandID    *int64
	PenerimaID int64
	Jenis      string
	Dari       string // YYYY-MM-DD, tanggal transaksi
	Sampai     string
	// Cari: teks bebas, dicocokkan dengan nama penerima, nama jamaah sumber, dan kode booking.
	Cari string
	// Status: "" hanya komisi aktif (bawaan, juga untuk portal agen), "batal" hanya yang batal, "semua" keduanya.
	Status string
	Limit  int
	Offset int
}

// RingkasanKomisi: hitungan server atas seluruh baris yang cocok dengan filter, bukan hanya halaman yang tampil.
// Total, Matang, dan BelumMatang hanya menjumlah komisi aktif (tanpa cashback).
type RingkasanKomisi struct {
	Jumlah      int     `json:"jumlah"`
	Total       float64 `json:"total"`
	Matang      float64 `json:"matang"`
	BelumMatang float64 `json:"belum_matang"`
}

// HalamanKomisi adalah jawaban Riwayat Komisi admin: satu halaman baris beserta ringkasannya.
type HalamanKomisi struct {
	Items     []KomisiItem    `json:"items"`
	Ringkasan RingkasanKomisi `json:"ringkasan"`
}

var jenisKomisi = map[string]bool{"langsung": true, "pelunasan": true, "pembinaan": true, "repeat_order": true, "cashback": true}

// syaratKomisi menyusun WHERE dan argumennya dari filter; dipakai daftar dan ringkasan supaya selalu sama.
func syaratKomisi(f KomisiFilter) (string, []any) {
	where := []string{"1=1"}
	args := []any{}
	// Status komisi di layar admin punya tiga nilai: tertahan, tersedia (dapat dicairkan), batal.
	// "semua" = ketiganya; kosong = yang tidak batal (bawaan portal agen dan pemanggil lama).
	switch f.Status {
	case "semua":
	case "batal":
		where = append(where, "tk.dibatalkan_at IS NOT NULL")
	case "tersedia":
		where = append(where, "tk.dibatalkan_at IS NULL AND tk.jenis <> 'cashback' AND "+komisi.SQLTersediaMulai+" <= CURRENT_DATE")
	case "tertahan":
		where = append(where, "tk.dibatalkan_at IS NULL AND tk.jenis <> 'cashback' AND "+komisi.SQLTersediaMulai+" > CURRENT_DATE")
	default:
		where = append(where, "tk.dibatalkan_at IS NULL")
	}
	if f.BrandID != nil {
		where = append(where, "tk.brand_id = ?")
		args = append(args, *f.BrandID)
	}
	if f.PenerimaID > 0 {
		where = append(where, "tk.akun_penerima_id = ?")
		args = append(args, f.PenerimaID)
	}
	if jenisKomisi[f.Jenis] {
		where = append(where, "tk.jenis = ?")
		args = append(args, f.Jenis)
	}
	if _, err := time.Parse("2006-01-02", f.Dari); err == nil {
		where = append(where, "tk.created_at >= ?")
		args = append(args, f.Dari)
	}
	if _, err := time.Parse("2006-01-02", f.Sampai); err == nil {
		where = append(where, "tk.created_at < DATE_ADD(?, INTERVAL 1 DAY)")
		args = append(args, f.Sampai)
	}
	if c := strings.TrimSpace(f.Cari); c != "" {
		where = append(where, "(pn.nama_lengkap LIKE ? OR sb.nama_lengkap LIKE ? OR b.id_booking LIKE ?)")
		like := "%" + c + "%"
		args = append(args, like, like, like)
	}
	return strings.Join(where, " AND "), args
}

func listKomisi(ctx context.Context, q querier, f KomisiFilter) ([]KomisiItem, error) {
	syarat, args := syaratKomisi(f)
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	args = append(args, f.Limit, f.Offset)

	rows, err := q.QueryContext(ctx, `
		SELECT tk.id, tk.jenis, tk.nominal, tk.booking_id, b.id_booking,
		       tk.akun_penerima_id, pn.nama_lengkap, sb.nama_lengkap, s.berangkat_tanggal, s.jadwal_nama,
		       `+komisi.SQLTersediaMulai+` <= CURRENT_DATE, `+komisi.SQLTersediaMulai+`,
		       tk.dibatalkan_at, tk.sebab_batal, tk.created_at
		FROM transaksi_komisi tk
		JOIN bookings b ON b.id = tk.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		JOIN customer_accounts pn ON pn.id = tk.akun_penerima_id
		JOIN jamaah sb ON sb.id = tk.jamaah_sumber_id
		WHERE `+syarat+`
		ORDER BY tk.created_at DESC, tk.id DESC
		LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: list komisi: %w", err)
	}
	defer rows.Close()
	items := []KomisiItem{}
	for rows.Next() {
		var k KomisiItem
		var sudahMatang bool
		if err := rows.Scan(&k.ID, &k.Jenis, &k.Nominal, &k.BookingID, &k.BookingCode,
			&k.PenerimaID, &k.PenerimaNama, &k.SumberNama, &k.BerangkatTanggal, &k.PaketNama, &sudahMatang, &k.TersediaMulai,
			&k.DibatalkanAt, &k.SebabBatal, &k.CreatedAt); err != nil {
			return nil, fmt.Errorf("agen: scan komisi: %w", err)
		}
		switch {
		case k.DibatalkanAt != nil:
			k.Ketersediaan = "batal"
		case k.Jenis == komisi.JenisCashback:
			k.Ketersediaan = "kredit"
		case sudahMatang:
			k.Ketersediaan = "tersedia"
		default:
			k.Ketersediaan = "tertahan"
		}
		items = append(items, k)
	}
	return items, rows.Err()
}

// ringkasanKomisi menghitung jumlah baris dan total komisi untuk seluruh hasil filter.
func ringkasanKomisi(ctx context.Context, q querier, f KomisiFilter) (RingkasanKomisi, error) {
	var r RingkasanKomisi
	syarat, args := syaratKomisi(f)
	aktif := "tk.dibatalkan_at IS NULL AND tk.jenis <> 'cashback'"
	err := q.QueryRowContext(ctx, `
		SELECT COUNT(*),
		       COALESCE(SUM(CASE WHEN `+aktif+` THEN tk.nominal END), 0),
		       COALESCE(SUM(CASE WHEN `+aktif+` AND `+komisi.SQLTersediaMulai+` <= CURRENT_DATE THEN tk.nominal END), 0),
		       COALESCE(SUM(CASE WHEN `+aktif+` AND `+komisi.SQLTersediaMulai+` > CURRENT_DATE THEN tk.nominal END), 0)
		FROM transaksi_komisi tk
		JOIN bookings b ON b.id = tk.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		JOIN customer_accounts pn ON pn.id = tk.akun_penerima_id
		JOIN jamaah sb ON sb.id = tk.jamaah_sumber_id
		WHERE `+syarat, args...).Scan(&r.Jumlah, &r.Total, &r.Matang, &r.BelumMatang)
	if err != nil {
		return r, fmt.Errorf("agen: ringkasan komisi: %w", err)
	}
	return r, nil
}

// TotalPerJenis: total komisi aktif sepanjang waktu per jenis.
type TotalPerJenis struct {
	Langsung    float64 `json:"langsung"`
	Pelunasan   float64 `json:"pelunasan"`
	Pembinaan   float64 `json:"pembinaan"`
	RepeatOrder float64 `json:"repeat_order"`
	Cashback    float64 `json:"cashback"`
}

func totalPerJenis(ctx context.Context, q querier, akunID int64) (TotalPerJenis, error) {
	var t TotalPerJenis
	err := q.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(CASE WHEN jenis='langsung' THEN nominal END),0),
		       COALESCE(SUM(CASE WHEN jenis='pelunasan' THEN nominal END),0),
		       COALESCE(SUM(CASE WHEN jenis='pembinaan' THEN nominal END),0),
		       COALESCE(SUM(CASE WHEN jenis='repeat_order' THEN nominal END),0),
		       COALESCE(SUM(CASE WHEN jenis='cashback' THEN nominal END),0)
		FROM transaksi_komisi WHERE akun_penerima_id = ? AND dibatalkan_at IS NULL`, akunID).
		Scan(&t.Langsung, &t.Pelunasan, &t.Pembinaan, &t.RepeatOrder, &t.Cashback)
	if err != nil {
		return t, fmt.Errorf("agen: total komisi: %w", err)
	}
	return t, nil
}

// jaringan: jumlah downline (akun berstatus agen yang upline-nya agen ini; akun biasa juga punya upline, jadi
// tidak dihitung) dan jumlah jamaah yang upline-nya agen ini.
func jaringan(ctx context.Context, q querier, agenID int64) (downline, closing int, err error) {
	err = q.QueryRowContext(ctx, `
		SELECT (SELECT COUNT(*) FROM customer_accounts WHERE upline_akun_id = ? AND status_agen IN ('aktif','nonaktif')),
		       (SELECT COUNT(*) FROM jamaah WHERE upline_akun_id = ?)`, agenID, agenID).
		Scan(&downline, &closing)
	if err != nil {
		err = fmt.Errorf("agen: jaringan: %w", err)
	}
	return
}

// ─── Portal (A3, A6) ─────────────────────────────────────────────────────────

type DashboardAgen struct {
	komisi.Saldo
	KodeReferral   *string       `json:"kode_referral"`
	JumlahClosing  int           `json:"jumlah_closing"`
	JumlahDownline int           `json:"jumlah_downline"`
	Total          TotalPerJenis `json:"total_per_jenis"`
	KomisiTerbaru  []KomisiItem  `json:"komisi_terbaru"`
	// BatasSeat: batas hold seat agen yang berlaku dan seat yang sedang ditahan ("Seat ditahan: X dari Y").
	BatasSeat *BatasSeatAgen `json:"batas_seat"`
	// JumlahJamaah: jamaah per booking minimal DP dari jamaah terikat (= isi halaman Data Jamaah di app).
	JumlahJamaah int `json:"jumlah_jamaah"`
	// KlikReferralBulanIni: klik link referral bulan berjalan (WIB).
	KlikReferralBulanIni int `json:"klik_referral_bulan_ini"`
	// PerkiraanCair: komisi tertahan yang tersedia bulan ini dan bulan depan.
	PerkiraanCair komisi.PerkiraanCair `json:"perkiraan_cair"`
}

func requireAgenAktif(ctx context.Context, q querier, akunID int64) (*string, error) {
	var status string
	var kode sql.NullString
	err := q.QueryRowContext(ctx, `SELECT status_agen, kode_referral FROM customer_accounts WHERE id = ?`, akunID).Scan(&status, &kode)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("agen: cek status: %w", err)
	}
	if status != StatusAgenAktif {
		return nil, ErrBukanAgenAktif
	}
	if kode.Valid {
		return &kode.String, nil
	}
	return nil, nil
}

func getDashboardAgen(ctx context.Context, q querier, akunID int64) (*DashboardAgen, error) {
	kode, err := requireAgenAktif(ctx, q, akunID)
	if err != nil {
		return nil, err
	}
	d := DashboardAgen{KodeReferral: kode}
	if d.Saldo, err = komisi.HitungSaldo(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.PerkiraanCair, err = komisi.HitungPerkiraanCair(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.JumlahDownline, d.JumlahClosing, err = jaringan(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.Total, err = totalPerJenis(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.KomisiTerbaru, err = listKomisi(ctx, q, KomisiFilter{PenerimaID: akunID, Limit: 5}); err != nil {
		return nil, err
	}
	d.KomisiTerbaru = samarkanSumberBinaan(d.KomisiTerbaru)
	if d.BatasSeat, err = getBatasSeatAgen(ctx, q, akunID, nil, false); err != nil {
		return nil, err
	}
	now := time.Now()
	jamaah, err := listDataJamaah(ctx, q, akunID, now)
	if err != nil {
		return nil, err
	}
	d.JumlahJamaah = len(jamaah)
	if d.KlikReferralBulanIni, err = klikBulanIni(ctx, q, akunID, now); err != nil {
		return nil, err
	}
	return &d, nil
}

func (r *Repository) GetDashboardAgen(ctx context.Context, akunID int64) (*DashboardAgen, error) {
	return getDashboardAgen(ctx, r.db, akunID)
}

func (r *Repository) ListKomisiAgen(ctx context.Context, akunID int64, f KomisiFilter) ([]KomisiItem, error) {
	if _, err := requireAgenAktif(ctx, r.db, akunID); err != nil {
		return nil, err
	}
	f.BrandID = nil
	f.PenerimaID = akunID
	// Portal: kosong = tertahan + tersedia (bawaan); tertahan, tersedia, atau batal untuk penyaring.
	if !statusKomisiPortal[f.Status] {
		return nil, ErrStatusKomisi
	}
	items, err := listKomisi(ctx, r.db, f)
	if err != nil {
		return nil, err
	}
	return samarkanSumberBinaan(items), nil
}

// samarkanSumberBinaan: di portal agen, bonus pembinaan berasal dari jamaah milik downline. Nama jamaahnya disamarkan
// seperti di Detail Binaan dan kode bookingnya dikosongkan (audit keamanan 2026-11-26), supaya upline tidak bisa
// mengenali atau menghubungi jamaah agen lain. Riwayat Komisi admin tidak memakai ini.
func samarkanSumberBinaan(items []KomisiItem) []KomisiItem {
	for i := range items {
		if items[i].Jenis == komisi.JenisPembinaan {
			items[i].SumberNama = namaTersamar(items[i].SumberNama)
			items[i].BookingCode = ""
		}
	}
	return items
}

// ─── Admin (B2, B2a, B3) ─────────────────────────────────────────────────────

type AgenListItem struct {
	AkunID          int64      `json:"akun_id"`
	BrandID         int64      `json:"brand_id"`
	BrandName       string     `json:"brand_name"`
	NamaLengkap     string     `json:"nama_lengkap"`
	KodeReferral    *string    `json:"kode_referral"`
	StatusAgen      string     `json:"status_agen"`
	DisetujuiAgenAt *time.Time `json:"disetujui_agen_at"`
	UplineID        *int64     `json:"upline_akun_id"`
	UplineNama      *string    `json:"upline_nama"`
	// JumlahClosing = jamaah yang terikat ke agen ini, sepanjang waktu (sama dengan Detail Agen).
	JumlahClosing int `json:"jumlah_closing"`
	// PaxClosing dan TotalKomisi mengikuti rentang waktu bila diisi, selain itu sepanjang waktu.
	// PaxClosing = pax yang menghasilkan komisi langsung atau repeat order untuk agen ini (sama dengan
	// peringkat agen). TotalKomisi = langsung + pembinaan + repeat order; cashback tidak dihitung karena
	// diterima agen sebagai pemesan, bukan hasil closing.
	PaxClosing  int     `json:"pax_closing"`
	TotalKomisi float64 `json:"total_komisi"`
}

// RentangAgen: rentang waktu komisi tercatat (YYYY-MM-DD). Keduanya kosong = sepanjang waktu.
type RentangAgen struct {
	Dari, Sampai string
}

func (r RentangAgen) kosong() bool { return r.Dari == "" && r.Sampai == "" }

func listAgen(ctx context.Context, q querier, brandID *int64, cari string, rentang RentangAgen) ([]AgenListItem, error) {
	syaratRentang := ""
	var argRentang []any
	if !rentang.kosong() {
		d1, err1 := time.Parse("2006-01-02", rentang.Dari)
		d2, err2 := time.Parse("2006-01-02", rentang.Sampai)
		if err1 != nil || err2 != nil || d1.After(d2) {
			return nil, ErrPeriodeTidakValid
		}
		syaratRentang = ` AND tk.created_at >= ? AND tk.created_at < DATE_ADD(?, INTERVAL 1 DAY)`
		argRentang = []any{rentang.Dari, rentang.Sampai}
	}
	query := `
		SELECT j.id, j.brand_id, b.name, j.nama_lengkap, j.kode_referral, j.status_agen, j.disetujui_agen_at,
		       up.id, up.nama_lengkap,
		       (SELECT COUNT(*) FROM jamaah r WHERE r.upline_akun_id = j.id),
		       (SELECT COUNT(DISTINCT tk.booking_pax_id) FROM transaksi_komisi tk
		         WHERE tk.akun_penerima_id = j.id AND tk.jenis IN ('langsung','repeat_order') AND tk.dibatalkan_at IS NULL` + syaratRentang + `),
		       (SELECT COALESCE(SUM(tk.nominal),0) FROM transaksi_komisi tk
		         WHERE tk.akun_penerima_id = j.id AND tk.jenis <> 'cashback' AND tk.dibatalkan_at IS NULL` + syaratRentang + `)
		FROM customer_accounts j JOIN brands b ON b.id = j.brand_id
		LEFT JOIN customer_accounts up ON up.id = j.upline_akun_id
		WHERE j.status_agen IN ('aktif','nonaktif')`
	args := append(append([]any{}, argRentang...), argRentang...)
	if brandID != nil {
		query += ` AND j.brand_id = ?`
		args = append(args, *brandID)
	}
	if c := strings.TrimSpace(cari); c != "" {
		query += ` AND (j.nama_lengkap LIKE ? OR j.kode_referral LIKE ?)`
		args = append(args, "%"+c+"%", "%"+c+"%")
	}
	query += ` ORDER BY j.status_agen ASC, j.nama_lengkap ASC`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: list agen: %w", err)
	}
	defer rows.Close()
	items := []AgenListItem{}
	for rows.Next() {
		var a AgenListItem
		var upline sql.NullInt64
		if err := rows.Scan(&a.AkunID, &a.BrandID, &a.BrandName, &a.NamaLengkap, &a.KodeReferral, &a.StatusAgen, &a.DisetujuiAgenAt,
			&upline, &a.UplineNama, &a.JumlahClosing, &a.PaxClosing, &a.TotalKomisi); err != nil {
			return nil, fmt.Errorf("agen: scan agen: %w", err)
		}
		if upline.Valid {
			a.UplineID = &upline.Int64
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

type Pencairan struct {
	ID                     int64      `json:"id"`
	NominalDiajukan        float64    `json:"nominal_diajukan"`
	Status                 string     `json:"status"`
	DiajukanAt             time.Time  `json:"diajukan_at"`
	DiprosesAt             *time.Time `json:"diproses_at"`
	CatatanPenolakan       *string    `json:"catatan_penolakan"`
	BuktiTransferKeluarURL *string    `json:"bukti_transfer_keluar_url"`
}

// DetailAgen berisi 8 kelompok data screen B2a (screen-agen.md).
type DetailAgen struct {
	// a. Identitas & data profil
	AkunID      int64      `json:"akun_id"`
	BrandID     int64      `json:"brand_id"`
	BrandName   string     `json:"brand_name"`
	NamaLengkap string     `json:"nama_lengkap"`
	NoHP        *string    `json:"no_hp"`
	FotoURL     *string    `json:"foto_url"`
	Domisili    *string    `json:"domisili"`
	SetujuSKAt  *time.Time `json:"menyetujui_syarat_ketentuan_agen_at"`
	// b. Status keagenan
	StatusAgen        string     `json:"status_agen"`
	KodeReferral      *string    `json:"kode_referral"`
	DiajukanAt        *time.Time `json:"diajukan_agen_at"`
	DisetujuiAt       *time.Time `json:"disetujui_agen_at"`
	DisetujuiOlehNama *string    `json:"disetujui_agen_oleh_nama"`
	// NIKMasked: NIK agen tersamar; kosong bila belum tercatat.
	NIKMasked string `json:"nik_masked"`
	// c. Jaringan (agen ke agen)
	UplineID       *int64  `json:"upline_akun_id"`
	UplineNama     *string `json:"upline_nama"`
	JumlahDownline int     `json:"jumlah_downline"`
	// d. Performa closing
	JumlahClosing int `json:"jumlah_closing"`
	// e. Ringkasan komisi & saldo
	Saldo komisi.Saldo  `json:"saldo"`
	Total TotalPerJenis `json:"total_per_jenis"`
	// f. Riwayat pencairan (read-only)
	Pencairan []Pencairan `json:"pencairan"`
	// g. Riwayat siklus pengajuan (terbaru dulu)
	Siklus []Pembayaran `json:"siklus"`
	// h. Riwayat perubahan status aktif dan nonaktif (terbaru dulu)
	RiwayatStatus []StatusLog `json:"riwayat_status"`
}

func getDetailAgen(ctx context.Context, q querier, akunID int64, brandID *int64) (*DetailAgen, error) {
	var d DetailAgen
	var upline sql.NullInt64
	var nik sql.NullString
	err := q.QueryRowContext(ctx, `
		SELECT j.id, j.brand_id, b.name, j.nama_lengkap, j.no_hp, j.foto_url, j.domisili,
		       j.menyetujui_syarat_ketentuan_agen_at, j.status_agen, j.kode_referral, j.diajukan_agen_at,
		       j.disetujui_agen_at, COALESCE(au.display_name, au.email), j.upline_akun_id, up.nama_lengkap, j.nik_agen
		FROM customer_accounts j
		JOIN brands b ON b.id = j.brand_id
		LEFT JOIN admin_users au ON au.id = j.disetujui_agen_oleh
		LEFT JOIN customer_accounts up ON up.id = j.upline_akun_id
		WHERE j.id = ? AND j.status_agen IN ('aktif','nonaktif')`, akunID).
		Scan(&d.AkunID, &d.BrandID, &d.BrandName, &d.NamaLengkap, &d.NoHP, &d.FotoURL, &d.Domisili,
			&d.SetujuSKAt, &d.StatusAgen, &d.KodeReferral, &d.DiajukanAt,
			&d.DisetujuiAt, &d.DisetujuiOlehNama, &upline, &d.UplineNama, &nik)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && brandID != nil && *brandID != d.BrandID) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("agen: detail: %w", err)
	}
	if upline.Valid {
		d.UplineID = &upline.Int64
	}
	if nik.Valid && nik.String != "" {
		d.NIKMasked = maskNIK(nik.String)
	}
	if d.JumlahDownline, d.JumlahClosing, err = jaringan(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.Saldo, err = komisi.HitungSaldo(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.Total, err = totalPerJenis(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.Pencairan, err = listPencairan(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.Siklus, err = listSiklus(ctx, q, akunID); err != nil {
		return nil, err
	}
	if d.RiwayatStatus, err = listRiwayatStatus(ctx, q, akunID); err != nil {
		return nil, err
	}
	return &d, nil
}

func listPencairan(ctx context.Context, q querier, akunID int64) ([]Pencairan, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, nominal_diajukan, status, diajukan_at, diproses_at, catatan_penolakan, bukti_transfer_keluar_url
		FROM pengajuan_pencairan WHERE akun_agen_id = ? ORDER BY diajukan_at DESC, id DESC`, akunID)
	if err != nil {
		return nil, fmt.Errorf("agen: list pencairan: %w", err)
	}
	defer rows.Close()
	items := []Pencairan{}
	for rows.Next() {
		var p Pencairan
		if err := rows.Scan(&p.ID, &p.NominalDiajukan, &p.Status, &p.DiajukanAt, &p.DiprosesAt, &p.CatatanPenolakan, &p.BuktiTransferKeluarURL); err != nil {
			return nil, fmt.Errorf("agen: scan pencairan: %w", err)
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// listSiklus: semua siklus pembayaran_pendaftaran_agen (tanpa riwayat upload;
// upload per siklus sudah tampil di B1).
func listSiklus(ctx context.Context, q querier, akunID int64) ([]Pembayaran, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, nominal_tagihan, status, bukti_transfer_url, catatan_penolakan, diverifikasi_at,
		       keputusan_agen, keputusan_agen_at, alasan_ditolak_agen, catatan_admin, created_at
		FROM pembayaran_pendaftaran_agen WHERE akun_id = ? ORDER BY id DESC`, akunID)
	if err != nil {
		return nil, fmt.Errorf("agen: list siklus: %w", err)
	}
	defer rows.Close()
	items := []Pembayaran{}
	for rows.Next() {
		var p Pembayaran
		if err := rows.Scan(&p.ID, &p.NominalTagihan, &p.Status, &p.BuktiTransferURL, &p.CatatanPenolakan, &p.DiverifikasiAt,
			&p.KeputusanAgen, &p.KeputusanAgenAt, &p.AlasanDitolakAgen, &p.CatatanAdmin, &p.CreatedAt); err != nil {
			return nil, fmt.Errorf("agen: scan siklus: %w", err)
		}
		p.Uploads = []Upload{}
		items = append(items, p)
	}
	return items, rows.Err()
}

func (r *Repository) ListAgen(ctx context.Context, brandID *int64, cari string, rentang RentangAgen) ([]AgenListItem, error) {
	return listAgen(ctx, r.db, brandID, cari, rentang)
}

func (r *Repository) GetDetailAgen(ctx context.Context, akunID int64, brandID *int64) (*DetailAgen, error) {
	return getDetailAgen(ctx, r.db, akunID, brandID)
}

// HalamanKomisiBrand: satu halaman Riwayat Komisi admin beserta ringkasan seluruh hasil filter.
func (r *Repository) HalamanKomisiBrand(ctx context.Context, f KomisiFilter) (*HalamanKomisi, error) {
	items, err := listKomisi(ctx, r.db, f)
	if err != nil {
		return nil, err
	}
	ringkasan, err := ringkasanKomisi(ctx, r.db, f)
	if err != nil {
		return nil, err
	}
	return &HalamanKomisi{Items: items, Ringkasan: ringkasan}, nil
}

// ─── Peringkat agen per periode (Laporan & Analytics) ────────────────────────

// PeringkatItem: kinerja satu agen dalam periode, dihitung dari ledger
// transaksi_komisi (tercatat saat booking pertama kali lunas). PaxClosing dan
// BookingClosing hanya menghitung closing yang menghasilkan komisi langsung
// atau repeat order untuk agen ini.
type PeringkatItem struct {
	Peringkat      int     `json:"peringkat"`
	AkunID         int64   `json:"akun_id"`
	BrandID        int64   `json:"brand_id"`
	BrandName      string  `json:"brand_name"`
	NamaLengkap    string  `json:"nama_lengkap"`
	KodeReferral   *string `json:"kode_referral"`
	StatusAgen     string  `json:"status_agen"`
	PaxClosing     int     `json:"pax_closing"`
	BookingClosing int     `json:"booking_closing"`
	Langsung       float64 `json:"komisi_langsung"`
	Pelunasan      float64 `json:"komisi_pelunasan"`
	Pembinaan      float64 `json:"bonus_pembinaan"`
	RepeatOrder    float64 `json:"repeat_order"`
	TotalKomisi    float64 `json:"total_komisi"`
}

var ErrPeriodeTidakValid = errors.New("periode tidak valid: isi dari dan sampai (YYYY-MM-DD), dari tidak boleh setelah sampai")

func peringkatAgen(ctx context.Context, q querier, brandID *int64, dari, sampai string) ([]PeringkatItem, error) {
	d1, err1 := time.Parse("2006-01-02", dari)
	d2, err2 := time.Parse("2006-01-02", sampai)
	if err1 != nil || err2 != nil || d1.After(d2) {
		return nil, ErrPeriodeTidakValid
	}
	query := `
		SELECT j.id, j.brand_id, b.name, j.nama_lengkap, j.kode_referral, j.status_agen,
		       COUNT(DISTINCT CASE WHEN tk.jenis IN ('langsung','repeat_order') THEN tk.booking_pax_id END),
		       COUNT(DISTINCT CASE WHEN tk.jenis IN ('langsung','repeat_order') THEN tk.booking_id END),
		       COALESCE(SUM(CASE WHEN tk.jenis='langsung' THEN tk.nominal END),0),
		       COALESCE(SUM(CASE WHEN tk.jenis='pelunasan' THEN tk.nominal END),0),
		       COALESCE(SUM(CASE WHEN tk.jenis='pembinaan' THEN tk.nominal END),0),
		       COALESCE(SUM(CASE WHEN tk.jenis='repeat_order' THEN tk.nominal END),0),
		       SUM(tk.nominal)
		FROM transaksi_komisi tk
		JOIN customer_accounts j ON j.id = tk.akun_penerima_id
		JOIN brands b ON b.id = j.brand_id
		WHERE tk.jenis <> 'cashback' AND tk.dibatalkan_at IS NULL
		  AND tk.created_at >= ? AND tk.created_at < DATE_ADD(?, INTERVAL 1 DAY)`
	args := []any{dari, sampai}
	if brandID != nil {
		query += ` AND tk.brand_id = ?`
		args = append(args, *brandID)
	}
	query += `
		GROUP BY j.id, j.brand_id, b.name, j.nama_lengkap, j.kode_referral, j.status_agen
		ORDER BY SUM(tk.nominal) DESC, 7 DESC, j.nama_lengkap ASC`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: peringkat: %w", err)
	}
	defer rows.Close()
	items := []PeringkatItem{}
	for rows.Next() {
		var p PeringkatItem
		if err := rows.Scan(&p.AkunID, &p.BrandID, &p.BrandName, &p.NamaLengkap, &p.KodeReferral, &p.StatusAgen,
			&p.PaxClosing, &p.BookingClosing, &p.Langsung, &p.Pelunasan, &p.Pembinaan, &p.RepeatOrder, &p.TotalKomisi); err != nil {
			return nil, fmt.Errorf("agen: scan peringkat: %w", err)
		}
		p.Peringkat = len(items) + 1
		items = append(items, p)
	}
	return items, rows.Err()
}

func (r *Repository) PeringkatAgen(ctx context.Context, brandID *int64, dari, sampai string) ([]PeringkatItem, error) {
	return peringkatAgen(ctx, r.db, brandID, dari, sampai)
}

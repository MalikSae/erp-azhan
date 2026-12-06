package agen

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"erp-azhan/api/internal/komisi"
	"erp-azhan/api/internal/notifikasi"
	"erp-azhan/api/internal/shared"
)

// Pencairan saldo agen: A7 (agen mengajukan) dan C1 (Admin Master memproses,
// lintas brand). agen-azhan.md §5 poin 9–11, 7.6, 7.7, keputusan D6/D7/L5.

const MinimalPencairan = 500_000

var (
	ErrPencairanMasihPending = errors.New("masih ada pengajuan pencairan yang sedang diproses")
	ErrPencairanMinimal      = errors.New("nominal pencairan minimal Rp500.000")
	ErrPencairanTidakBulat   = errors.New("nominal harus bilangan bulat rupiah")
	ErrPencairanMelebihi     = errors.New("nominal melebihi saldo tersedia")
	ErrRekeningTidakLengkap  = errors.New("rekening tujuan wajib diisi lengkap (bank, nomor, atas nama)")
	ErrPencairanBukanPending = errors.New("pengajuan pencairan sudah diproses")
	ErrSaldoTidakCukup       = errors.New("saldo tersedia agen tidak lagi mencukupi, tolak pengajuan ini")
)

type Rekening struct {
	Bank     string `json:"rekening_bank"`
	Nomor    string `json:"rekening_nomor"`
	AtasNama string `json:"rekening_atas_nama"`
}

type AjukanPencairanRequest struct {
	Nominal float64 `json:"nominal"`
	Rekening
}

// PencairanPortal adalah state halaman A7.
type PencairanPortal struct {
	komisi.Saldo
	Minimal    float64            `json:"minimal"`
	AdaPending bool               `json:"ada_pending"`
	Rekening   Rekening           `json:"rekening"` // tersimpan dari pengajuan sebelumnya
	Riwayat    []PencairanRiwayat `json:"riwayat"`
	// HariProses: lama proses pencairan brand agen (hari kerja); nil = tidak ditampilkan.
	HariProses *int `json:"hari_proses"`
}

type PencairanRiwayat struct {
	Pencairan
	Rekening
	PunyaBukti bool `json:"punya_bukti"`
}

// PencairanAdmin adalah satu baris antrian C1.
type PencairanAdmin struct {
	PencairanRiwayat
	AkunAgenID       int64     `json:"akun_agen_id"`
	NamaAgen         string    `json:"nama_agen"`
	KodeReferral     *string   `json:"kode_referral"`
	BrandID          int64     `json:"brand_id"`
	BrandName        string    `json:"brand_name"`
	SaldoTersedia    float64   `json:"saldo_tersedia"` // sudah dikurangi pengajuan ini bila pending
	DiprosesOlehNama *string   `json:"diproses_oleh_nama"`
	BuktiURL         *string   `json:"bukti_transfer_keluar_url"`
	DiajukanAt       time.Time `json:"diajukan_at"`
}

func (req *AjukanPencairanRequest) normalize() error {
	req.Bank = strings.TrimSpace(req.Bank)
	req.Nomor = strings.TrimSpace(req.Nomor)
	req.AtasNama = strings.TrimSpace(req.AtasNama)
	if req.Bank == "" || req.Nomor == "" || req.AtasNama == "" ||
		utf8.RuneCountInString(req.Bank) > 100 || len(req.Nomor) > 50 || utf8.RuneCountInString(req.AtasNama) > 150 {
		return ErrRekeningTidakLengkap
	}
	if strings.Trim(req.Nomor, "0123456789 -") != "" {
		return ErrRekeningTidakLengkap
	}
	if req.Nominal < MinimalPencairan {
		return ErrPencairanMinimal
	}
	if !shared.RupiahBulat(req.Nominal) {
		return ErrPencairanTidakBulat
	}
	return nil
}

func listPencairanRiwayat(ctx context.Context, q querier, where string, args ...any) ([]PencairanRiwayat, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT id, nominal_diajukan, status, diajukan_at, diproses_at, catatan_penolakan,
		       rekening_bank, rekening_nomor, rekening_atas_nama, bukti_transfer_keluar_url IS NOT NULL
		FROM pengajuan_pencairan WHERE `+where+` ORDER BY diajukan_at DESC, id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: riwayat pencairan: %w", err)
	}
	defer rows.Close()
	items := []PencairanRiwayat{}
	for rows.Next() {
		var p PencairanRiwayat
		if err := rows.Scan(&p.ID, &p.NominalDiajukan, &p.Status, &p.DiajukanAt, &p.DiprosesAt, &p.CatatanPenolakan,
			&p.Bank, &p.Nomor, &p.AtasNama, &p.PunyaBukti); err != nil {
			return nil, fmt.Errorf("agen: scan riwayat pencairan: %w", err)
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func getPencairanPortal(ctx context.Context, q querier, agenID int64) (*PencairanPortal, error) {
	if _, err := requireAgenAktif(ctx, q, agenID); err != nil {
		return nil, err
	}
	var p PencairanPortal
	p.Minimal = MinimalPencairan
	var bank, nomor, atas sql.NullString
	var hari sql.NullInt64
	if err := q.QueryRowContext(ctx,
		`SELECT a.rekening_bank_agen, a.rekening_nomor_agen, a.rekening_atas_nama_agen, br.pencairan_hari_proses
		 FROM customer_accounts a LEFT JOIN brands br ON br.id = a.brand_id WHERE a.id = ?`, agenID).
		Scan(&bank, &nomor, &atas, &hari); err != nil {
		return nil, fmt.Errorf("agen: rekening agen: %w", err)
	}
	if hari.Valid {
		h := int(hari.Int64)
		p.HariProses = &h
	}
	p.Rekening = Rekening{Bank: bank.String, Nomor: nomor.String, AtasNama: atas.String}
	var err error
	if p.Saldo, err = komisi.HitungSaldo(ctx, q, agenID); err != nil {
		return nil, err
	}
	if p.Riwayat, err = listPencairanRiwayat(ctx, q, "akun_agen_id = ?", agenID); err != nil {
		return nil, err
	}
	for _, r := range p.Riwayat {
		if r.Status == pencairanPending {
			p.AdaPending = true
		}
	}
	return &p, nil
}

// ajukanPencairanTx: baris agen dikunci supaya dua pengajuan bersamaan tidak
// lolos cek "satu pending" dan cek saldo (7.6).
func ajukanPencairanTx(ctx context.Context, tx *sql.Tx, agenID int64, req AjukanPencairanRequest) (int64, error) {
	if err := req.normalize(); err != nil {
		return 0, err
	}
	var status string
	var brandID int64
	err := tx.QueryRowContext(ctx, `SELECT status_agen, brand_id FROM customer_accounts WHERE id = ? FOR UPDATE`, agenID).Scan(&status, &brandID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("agen: kunci agen: %w", err)
	}
	if status != StatusAgenAktif {
		return 0, ErrBukanAgenAktif
	}
	var pending int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM pengajuan_pencairan WHERE akun_agen_id = ? AND status = 'pending'`, agenID).Scan(&pending); err != nil {
		return 0, fmt.Errorf("agen: cek pending: %w", err)
	}
	if pending > 0 {
		return 0, ErrPencairanMasihPending
	}
	saldo, err := komisi.HitungSaldo(ctx, tx, agenID)
	if err != nil {
		return 0, err
	}
	if req.Nominal > saldo.Tersedia {
		return 0, ErrPencairanMelebihi
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE customer_accounts SET rekening_bank_agen = ?, rekening_nomor_agen = ?, rekening_atas_nama_agen = ? WHERE id = ?`,
		req.Bank, req.Nomor, req.AtasNama, agenID); err != nil {
		return 0, fmt.Errorf("agen: simpan rekening: %w", err)
	}
	res, err := tx.ExecContext(ctx, `
		INSERT INTO pengajuan_pencairan (brand_id, akun_agen_id, nominal_diajukan, rekening_bank, rekening_nomor, rekening_atas_nama)
		VALUES (?, ?, ?, ?, ?, ?)`, brandID, agenID, req.Nominal, req.Bank, req.Nomor, req.AtasNama)
	if err != nil {
		return 0, fmt.Errorf("agen: insert pencairan: %w", err)
	}
	return res.LastInsertId()
}

// lockPencairan mengunci pengajuan pending beserta baris agennya.
func lockPencairan(ctx context.Context, tx *sql.Tx, id int64) (agenID int64, err error) {
	var status string
	err = tx.QueryRowContext(ctx, `SELECT akun_agen_id, status FROM pengajuan_pencairan WHERE id = ? FOR UPDATE`, id).Scan(&agenID, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("agen: kunci pencairan: %w", err)
	}
	if status != pencairanPending {
		return 0, ErrPencairanBukanPending
	}
	var terkunci int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM customer_accounts WHERE id = ? FOR UPDATE`, agenID).Scan(&terkunci); err != nil {
		return 0, fmt.Errorf("agen: kunci agen: %w", err)
	}
	return agenID, nil
}

// setujuiPencairanTx: saldo dicek ulang saat disetujui (7.6). Pengajuan ini
// sudah ikut mengurangi saldo tersedia, jadi saldo tidak boleh negatif.
func setujuiPencairanTx(ctx context.Context, tx *sql.Tx, id, adminID int64, buktiURL string) error {
	agenID, err := lockPencairan(ctx, tx, id)
	if err != nil {
		return err
	}
	saldo, err := komisi.HitungSaldo(ctx, tx, agenID)
	if err != nil {
		return err
	}
	if saldo.Tersedia < 0 {
		return ErrSaldoTidakCukup
	}
	_, err = tx.ExecContext(ctx, `
		UPDATE pengajuan_pencairan SET status = 'disetujui', bukti_transfer_keluar_url = ?, diproses_oleh = ?, diproses_at = NOW()
		WHERE id = ?`, buktiURL, adminID, id)
	if err != nil {
		return fmt.Errorf("agen: setujui pencairan: %w", err)
	}
	notifikasi.Pencairan(ctx, tx, id, true)
	return nil
}

func tolakPencairanTx(ctx context.Context, tx *sql.Tx, id, adminID int64, catatan string) error {
	if _, err := lockPencairan(ctx, tx, id); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE pengajuan_pencairan SET status = 'ditolak', catatan_penolakan = ?, diproses_oleh = ?, diproses_at = NOW()
		WHERE id = ?`, catatan, adminID, id)
	if err != nil {
		return fmt.Errorf("agen: tolak pencairan: %w", err)
	}
	notifikasi.Pencairan(ctx, tx, id, false)
	return nil
}

// batasDaftarPencairan: jumlah baris terbanyak di daftar pencairan admin. Yang menunggu selalu di depan,
// jadi yang terpotong hanya riwayat lama.
const batasDaftarPencairan = 500

func listPencairanAdmin(ctx context.Context, q querier, status string, brandID *int64) ([]PencairanAdmin, error) {
	query := `
		SELECT p.id, p.nominal_diajukan, p.status, p.diajukan_at, p.diproses_at, p.catatan_penolakan,
		       p.rekening_bank, p.rekening_nomor, p.rekening_atas_nama, p.bukti_transfer_keluar_url IS NOT NULL,
		       p.akun_agen_id, a.nama_lengkap, a.kode_referral, p.brand_id, b.name, COALESCE(au.display_name, au.email), p.bukti_transfer_keluar_url
		FROM pengajuan_pencairan p
		JOIN customer_accounts a ON a.id = p.akun_agen_id
		JOIN brands b ON b.id = p.brand_id
		LEFT JOIN admin_users au ON au.id = p.diproses_oleh
		WHERE 1=1`
	args := []any{}
	if status == pencairanPending || status == pencairanDisetujui || status == pencairanDitolak {
		query += ` AND p.status = ?`
		args = append(args, status)
	}
	if brandID != nil {
		query += ` AND p.brand_id = ?`
		args = append(args, *brandID)
	}
	// Yang menunggu selalu di depan (terlama dulu) supaya tidak terpotong batas baris; sisanya terbaru dulu.
	query += ` ORDER BY (p.status = 'pending') DESC, CASE WHEN p.status = 'pending' THEN p.diajukan_at END ASC, p.diajukan_at DESC, p.id DESC LIMIT ?`
	args = append(args, batasDaftarPencairan)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("agen: list pencairan admin: %w", err)
	}
	items := []PencairanAdmin{}
	for rows.Next() {
		var p PencairanAdmin
		if err := rows.Scan(&p.ID, &p.NominalDiajukan, &p.Status, &p.DiajukanAt, &p.DiprosesAt, &p.CatatanPenolakan,
			&p.Bank, &p.Nomor, &p.AtasNama, &p.PunyaBukti,
			&p.AkunAgenID, &p.NamaAgen, &p.KodeReferral, &p.BrandID, &p.BrandName, &p.DiprosesOlehNama, &p.BuktiURL); err != nil {
			rows.Close()
			return nil, fmt.Errorf("agen: scan pencairan admin: %w", err)
		}
		p.Pencairan.DiajukanAt = p.DiajukanAt
		items = append(items, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("agen: baca pencairan admin: %w", err)
	}
	for i := range items {
		if items[i].Status != pencairanPending {
			continue
		}
		s, err := komisi.HitungSaldo(ctx, q, items[i].AkunAgenID)
		if err != nil {
			return nil, err
		}
		items[i].SaldoTersedia = s.Tersedia
	}
	return items, nil
}

// buktiPencairan mengembalikan URL bukti transfer keluar. agenID > 0 membatasi
// ke pengajuan milik agen itu (portal).
func buktiPencairan(ctx context.Context, q querier, id, agenID int64) (string, error) {
	query := `SELECT bukti_transfer_keluar_url FROM pengajuan_pencairan WHERE id = ? AND status = 'disetujui'`
	args := []any{id}
	if agenID > 0 {
		query += ` AND akun_agen_id = ?`
		args = append(args, agenID)
	}
	var url sql.NullString
	err := q.QueryRowContext(ctx, query, args...).Scan(&url)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !url.Valid) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("agen: bukti pencairan: %w", err)
	}
	return url.String, nil
}

func (r *Repository) GetPencairanPortal(ctx context.Context, agenID int64) (*PencairanPortal, error) {
	return getPencairanPortal(ctx, r.db, agenID)
}

func (r *Repository) AjukanPencairan(ctx context.Context, agenID int64, req AjukanPencairanRequest) (int64, error) {
	var id int64
	err := r.withTx(ctx, func(tx *sql.Tx) error {
		var e error
		id, e = ajukanPencairanTx(ctx, tx, agenID, req)
		return e
	})
	return id, err
}

// brandPencairanTx menolak pengajuan pencairan di luar brand pemanggil. brandID nil berarti pengguna Holding.
// Pengajuan brand lain dijawab "tidak ditemukan" supaya keberadaannya tidak terbaca.
func brandPencairanTx(ctx context.Context, tx *sql.Tx, id int64, brandID *int64) error {
	if brandID == nil {
		return nil
	}
	var brand int64
	err := tx.QueryRowContext(ctx, `SELECT brand_id FROM pengajuan_pencairan WHERE id = ?`, id).Scan(&brand)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && brand != *brandID) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("agen: cek brand pencairan: %w", err)
	}
	return nil
}

func (r *Repository) SetujuiPencairan(ctx context.Context, id, adminID int64, buktiURL string, brandID *int64) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		if err := brandPencairanTx(ctx, tx, id, brandID); err != nil {
			return err
		}
		return setujuiPencairanTx(ctx, tx, id, adminID, buktiURL)
	})
}

func (r *Repository) TolakPencairan(ctx context.Context, id, adminID int64, catatan string, brandID *int64) error {
	return r.withTx(ctx, func(tx *sql.Tx) error {
		if err := brandPencairanTx(ctx, tx, id, brandID); err != nil {
			return err
		}
		return tolakPencairanTx(ctx, tx, id, adminID, catatan)
	})
}

// RingkasanPencairan: jumlah dan nominal pengajuan per status, dihitung di server supaya tidak ikut
// terpotong batasDaftarPencairan.
type RingkasanPencairan struct {
	Pending        int     `json:"pending"`
	PendingNominal float64 `json:"pending_nominal"`
	Disetujui      int     `json:"disetujui"`
	Dicairkan      float64 `json:"dicairkan"`
	Ditolak        int     `json:"ditolak"`
}

func ringkasanPencairan(ctx context.Context, q querier, brandID *int64) (RingkasanPencairan, error) {
	query := `
		SELECT COALESCE(SUM(status = 'pending'), 0),
		       COALESCE(SUM(CASE WHEN status = 'pending' THEN nominal_diajukan END), 0),
		       COALESCE(SUM(status = 'disetujui'), 0),
		       COALESCE(SUM(CASE WHEN status = 'disetujui' THEN nominal_diajukan END), 0),
		       COALESCE(SUM(status = 'ditolak'), 0)
		FROM pengajuan_pencairan WHERE 1=1`
	args := []any{}
	if brandID != nil {
		query += ` AND brand_id = ?`
		args = append(args, *brandID)
	}
	var s RingkasanPencairan
	if err := q.QueryRowContext(ctx, query, args...).Scan(&s.Pending, &s.PendingNominal, &s.Disetujui, &s.Dicairkan, &s.Ditolak); err != nil {
		return s, fmt.Errorf("agen: ringkasan pencairan: %w", err)
	}
	return s, nil
}

func (r *Repository) RingkasanPencairan(ctx context.Context, brandID *int64) (RingkasanPencairan, error) {
	return ringkasanPencairan(ctx, r.db, brandID)
}

func (r *Repository) ListPencairanAdmin(ctx context.Context, status string, brandID *int64) ([]PencairanAdmin, error) {
	return listPencairanAdmin(ctx, r.db, status, brandID)
}

func (r *Repository) BuktiPencairan(ctx context.Context, id, agenID int64) (string, error) {
	return buktiPencairan(ctx, r.db, id, agenID)
}

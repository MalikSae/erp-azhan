package agen

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"

	"erp-azhan/api/internal/metacapi"
	"erp-azhan/api/internal/notifikasi"
	"erp-azhan/api/internal/shared"
)

// Repository membungkus operasi agen. Setiap operasi tulis punya pasangan
// fungsi ...Tx(ctx, tx, ...) supaya bisa diuji di dalam transaksi yang
// di-rollback (internal/testdb).
type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (r *Repository) withTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("agen: begin tx: %w", err)
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) GetStatusPortal(ctx context.Context, akunID int64) (*StatusPortal, error) {
	return getStatusPortal(ctx, r.db, akunID)
}

func (r *Repository) Ajukan(ctx context.Context, akunID int64, req AjukanRequest) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return ajukanTx(ctx, tx, akunID, req) })
}

// AjukanTx menjalankan pengajuan agen di dalam transaksi pemanggil (dipakai tes lintas paket).
func AjukanTx(ctx context.Context, tx *sql.Tx, akunID int64, req AjukanRequest) error {
	return ajukanTx(ctx, tx, akunID, req)
}

func (r *Repository) UploadBuktiAkun(ctx context.Context, akunID int64, url string) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return uploadBuktiAkunTx(ctx, tx, akunID, url) })
}

func (r *Repository) ListPengajuan(ctx context.Context, brandID *int64) ([]Pengajuan, error) {
	return listPengajuan(ctx, r.db, brandID)
}

func (r *Repository) Setujui(ctx context.Context, akunID int64, brandID *int64, adminID int64) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return setujuiTx(ctx, tx, akunID, brandID, adminID) })
}

func (r *Repository) Tolak(ctx context.Context, akunID int64, brandID *int64, adminID int64, alasan string) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return tolakTx(ctx, tx, akunID, brandID, adminID, alasan) })
}

func (r *Repository) UbahStatus(ctx context.Context, akunID int64, brandID *int64, adminID int64, status, alasan string) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return ubahStatusTx(ctx, tx, akunID, brandID, adminID, status, alasan) })
}

func (r *Repository) VerifikasiPembayaran(ctx context.Context, ppaID int64, brandID *int64, adminID int64) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return verifikasiPembayaranTx(ctx, tx, ppaID, brandID, adminID) })
}

func (r *Repository) TolakPembayaran(ctx context.Context, ppaID int64, brandID *int64, adminID int64, catatan string) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return tolakPembayaranTx(ctx, tx, ppaID, brandID, adminID, catatan) })
}

func (r *Repository) UploadBuktiAdmin(ctx context.Context, ppaID int64, brandID *int64, adminID int64, url string) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return uploadBuktiAdminTx(ctx, tx, ppaID, brandID, adminID, url) })
}

// ─── Portal (akun yang login) ───────────────────────────────────────────────

// getStatusPortal mengembalikan state Syiar akun beserta siklus pembayaran terakhir.
func getStatusPortal(ctx context.Context, q querier, akunID int64) (*StatusPortal, error) {
	var s StatusPortal
	var nik sql.NullString
	err := q.QueryRowContext(ctx, `
		SELECT j.status_agen, j.kode_referral, j.foto_url, j.domisili,
		       b.name, b.biaya_pendaftaran_agen, b.no_wa_admin_travel,
		       j.nik_agen, j.jenis_kelamin, DATE_FORMAT(j.tanggal_lahir, '%Y-%m-%d')
		FROM customer_accounts j JOIN brands b ON b.id = j.brand_id
		WHERE j.id = ?`, akunID).
		Scan(&s.StatusAgen, &s.KodeReferral, &s.FotoURL, &s.Domisili,
			&s.BrandName, &s.BiayaPendaftaranAgen, &s.NoWAAdminTravel,
			&nik, &s.JenisKelamin, &s.TanggalLahir)
	if err == nil {
		s.NIKMasked = maskNIK(nik.String)
		s.DataDiriLengkap = lengkap(nik.String, s.JenisKelamin, s.TanggalLahir)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("agen.GetStatusPortal: %w", err)
	}
	if s.AkunJamaah, err = akunJamaah(ctx, q, akunID); err != nil {
		return nil, err
	}
	if s.Pembayaran, err = latestPembayaran(ctx, q, akunID); err != nil {
		return nil, err
	}
	// catatan_admin adalah catatan internal (alasan pembebasan biaya, bayar menyusul). Pesan untuk pemohon
	// ada di catatan_penolakan (minta unggah ulang) dan alasan_ditolak_agen (tolak).
	if s.Pembayaran != nil {
		s.Pembayaran.CatatanAdmin = nil
	}
	return &s, nil
}

// ajukanTx menyimpan kelengkapan agen, mengubah status menjadi 'pengajuan', dan
// membuat satu siklus pembayaran dengan nominal snapshot biaya brand (3.6.3).
func ajukanTx(ctx context.Context, tx *sql.Tx, akunID int64, req AjukanRequest) error {
	var status string
	var brandID int64
	var biaya float64
	var mou sql.NullString
	err := tx.QueryRowContext(ctx, `
		SELECT j.status_agen, j.brand_id, b.biaya_pendaftaran_agen, b.mou_agen
		FROM customer_accounts j JOIN brands b ON b.id = j.brand_id
		WHERE j.id = ? FOR UPDATE`, akunID).Scan(&status, &brandID, &biaya, &mou)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("agen.Ajukan baca akun: %w", err)
	}
	if status != StatusAgenTidakAktif {
		return ErrSudahMengajukan
	}
	adaMoU := mou.Valid && strings.TrimSpace(mou.String) != ""
	if adaMoU && !req.SetujuMoU {
		return ErrMoUWajib
	}

	nik, err := nikAgenPengajuan(ctx, tx, akunID, brandID, req.NIK)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE customer_accounts SET domisili = ?, nik_agen = NULLIF(?, ''), jenis_kelamin = COALESCE(NULLIF(?, ''), jenis_kelamin), tanggal_lahir = COALESCE(NULLIF(?, ''), tanggal_lahir), menyetujui_syarat_ketentuan_agen_at = NOW(),
		       status_agen = 'pengajuan', diajukan_agen_at = NOW()
		WHERE id = ?`, req.Domisili, nik, req.JenisKelamin, req.TanggalLahir, akunID); err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1062 {
			return ErrNIKAgenTidakBisaDipakai
		}
		return fmt.Errorf("agen.Ajukan update akun: %w", err)
	}
	if req.FotoURL != "" {
		if _, err := tx.ExecContext(ctx, `UPDATE customer_accounts SET foto_url = ? WHERE id = ?`, req.FotoURL, akunID); err != nil {
			return fmt.Errorf("agen.Ajukan foto: %w", err)
		}
	}
	// Akun jamaah (booking minimal DP) langsung aktif tanpa biaya (keputusan 14 November 2026).
	jamaah, err := akunJamaah(ctx, tx, akunID)
	if err != nil {
		return err
	}

	// Biaya Rp0: langkah pembayaran dilewati, status langsung terverifikasi
	// tanpa diverifikasi_oleh (dianggap otomatis oleh sistem).
	statusBayar := "menunggu_verifikasi"
	var catatan *string
	switch {
	case jamaah && biaya > 0:
		statusBayar = "dibebaskan"
		c := catatanOtomatisJamaah
		catatan = &c
	case biaya <= 0:
		statusBayar = "terverifikasi"
	}
	var mouSalinan *string
	if adaMoU {
		mouSalinan = &mou.String
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO pembayaran_pendaftaran_agen (akun_id, brand_id, nominal_tagihan, status, catatan_admin, mou_disetujui, mou_disetujui_at, disetujui_otomatis)
		VALUES (?, ?, ?, ?, ?, ?, IF(? IS NULL, NULL, NOW()), ?)`, akunID, brandID, biaya, statusBayar, catatan, mouSalinan, mouSalinan, jamaah); err != nil {
		return fmt.Errorf("agen.Ajukan insert pembayaran: %w", err)
	}
	// InitiateCheckout ke pixel landing page Rekrutmen Agen (bila ada); kegagalannya tidak menggagalkan pengajuan.
	metacapi.AntrekanPengajuanAgen(ctx, tx, akunID, req.Atribusi, req.clientIP, req.userAgent, time.Now())
	if jamaah {
		return setujuiTx(ctx, tx, akunID, nil, 0)
	}
	return nil
}

// catatanOtomatisJamaah: catatan admin pada tagihan yang dibebaskan sistem untuk akun jamaah.
const catatanOtomatisJamaah = "Dibebaskan otomatis: akun jamaah (booking minimal DP)."

// nikAgenPengajuan menentukan nik_agen yang disimpan saat mengajukan. Akun tertaut ke jamaah: NIK jamaah itu,
// isian pengguna diabaikan. Akun tidak tertaut: NIK isian, ditolak bila sudah tercatat sebagai NIK jamaah di
// brand yang sama, kecuali jamaah buatan akun itu sendiri yang tidak tertaut ke akun lain; admin menyelesaikannya lewat Kosongkan NIK Agen.
func nikAgenPengajuan(ctx context.Context, tx *sql.Tx, akunID, brandID int64, isian string) (string, error) {
	var jamaahID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `SELECT jamaah_id FROM customer_accounts WHERE id = ?`, akunID).Scan(&jamaahID); err != nil {
		return "", fmt.Errorf("agen.Ajukan baca tautan: %w", err)
	}
	if !jamaahID.Valid {
		// NIK wajib untuk akun tidak tertaut diperiksa handler; di sini isian kosong tidak ditolak.
		if isian == "" {
			return "", nil
		}
		if !nikAgenPattern.MatchString(isian) {
			return "", ErrNIKAgenTidakValid
		}
		// Jamaah buatan akun ini sendiri yang tidak tertaut ke akun lain tidak menghalangi (pemesan untuk dirinya).
		var ada bool
		if err := tx.QueryRowContext(ctx, `
			SELECT EXISTS (SELECT 1 FROM jamaah j WHERE j.brand_id = ? AND j.nik = ?
			    AND NOT (j.dibuat_oleh_akun_id <=> ?
			             AND NOT EXISTS (SELECT 1 FROM customer_accounts c WHERE c.jamaah_id = j.id AND c.id <> ?)))`,
			brandID, isian, akunID, akunID).Scan(&ada); err != nil {
			return "", fmt.Errorf("agen.Ajukan cek NIK jamaah: %w", err)
		}
		if ada {
			return "", ErrNIKAgenTidakBisaDipakai
		}
		return isian, nil
	}
	var nik sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT nik FROM jamaah WHERE id = ? FOR UPDATE`, jamaahID.Int64).
		Scan(&nik); err != nil {
		return "", fmt.Errorf("agen.Ajukan baca jamaah tertaut: %w", err)
	}
	if !nikAgenPattern.MatchString(nik.String) {
		return "", ErrNIKAgenTidakBisaDipakai
	}
	return nik.String, nil
}

// akunJamaah melaporkan akun jamaah untuk pendaftaran agen (keputusan 14 November 2026, dipersempit E3):
//   - akun punya booking sendiri dengan pembayaran minimal DP (status dp atau lunas, termasuk yang sudah berangkat); atau
//   - akun hasil aktivasi: jamaah tertaut terikat_agen dengan upline terisi, upline akun sama dengan upline
//     jamaah itu, dan ada booking dp atau lunas yang memuat jamaah itu (pax aktif, bukan bayi).
//
// Jamaah tanpa_agen tidak termasuk: akunnya lewat persetujuan admin.
func akunJamaah(ctx context.Context, q querier, akunID int64) (bool, error) {
	var ada bool
	if err := q.QueryRowContext(ctx, `
		SELECT EXISTS (SELECT 1 FROM bookings WHERE customer_account_id = ? AND status IN ('dp', 'booking_seat', 'lunas'))
		    OR EXISTS (
		        SELECT 1 FROM customer_accounts c
		        JOIN jamaah j ON j.id = c.jamaah_id
		        WHERE c.id = ? AND j.kaitan_status = 'terikat_agen' AND j.upline_akun_id IS NOT NULL
		          AND c.upline_akun_id = j.upline_akun_id
		          AND EXISTS (
		              SELECT 1 FROM booking_pax bp JOIN bookings b ON b.id = bp.booking_id
		              WHERE bp.jamaah_id = j.id AND bp.pax_status = 'aktif' AND bp.pax_type <> 'infant'
		                AND b.status IN ('dp', 'booking_seat', 'lunas')))`, akunID, akunID).Scan(&ada); err != nil {
		return false, fmt.Errorf("agen: cek akun jamaah: %w", err)
	}
	return ada, nil
}

// uploadBuktiAkunTx mencatat bukti transfer dari pemohon untuk siklus terakhirnya.
func uploadBuktiAkunTx(ctx context.Context, tx *sql.Tx, akunID int64, url string) error {
	var ppaID int64
	err := tx.QueryRowContext(ctx, `
		SELECT id FROM pembayaran_pendaftaran_agen WHERE akun_id = ?
		ORDER BY id DESC LIMIT 1 FOR UPDATE`, akunID).Scan(&ppaID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTidakAdaPengajuan
	}
	if err != nil {
		return fmt.Errorf("agen.UploadBuktiAkun cari siklus: %w", err)
	}
	return insertUpload(ctx, tx, ppaID, url, "akun", akunID)
}

// ─── Admin Travel ─────────────────────────────────────────────────────────────

// listPengajuan mengembalikan antrian screen B1: akun berstatus 'pengajuan',
// ditambah agen yang sudah disetujui tetapi pembayaran pendaftarannya belum
// beres (approval tidak menunggu pembayaran, §5 poin 20, jadi verifikasinya
// tetap perlu tempat). brandID nil = Super Admin (semua brand).
func listPengajuan(ctx context.Context, db querier, brandID *int64) ([]Pengajuan, error) {
	q := `
		SELECT j.id, j.brand_id, j.nama_lengkap, j.no_hp, j.status_agen,
		       j.foto_url, j.domisili, j.jenis_kelamin, DATE_FORMAT(j.tanggal_lahir, '%Y-%m-%d'), j.menyetujui_syarat_ketentuan_agen_at, j.diajukan_agen_at,
		       rek.nama_lengkap, j.nik_agen
		FROM customer_accounts j
		LEFT JOIN customer_accounts rek ON rek.id = j.upline_akun_id
		WHERE (j.status_agen = 'pengajuan'
		       OR EXISTS (
		         SELECT 1 FROM pembayaran_pendaftaran_agen p
		         WHERE p.id = (SELECT MAX(p2.id) FROM pembayaran_pendaftaran_agen p2 WHERE p2.akun_id = j.id)
		           AND p.keputusan_agen = 'disetujui' AND p.status NOT IN ('terverifikasi','dibebaskan') AND p.nominal_tagihan > 0))`
	args := []any{}
	if brandID != nil {
		q += ` AND j.brand_id = ?`
		args = append(args, *brandID)
	}
	q += ` ORDER BY j.diajukan_agen_at ASC, j.id ASC`

	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("agen.ListPengajuan: %w", err)
	}
	items := []Pengajuan{}
	niks := []string{}
	for rows.Next() {
		var p Pengajuan
		var nik sql.NullString
		if err := rows.Scan(&p.AkunID, &p.BrandID, &p.NamaLengkap, &p.NoHP, &p.StatusAgen,
			&p.FotoURL, &p.Domisili, &p.JenisKelamin, &p.TanggalLahir, &p.SetujuSKAt, &p.DiajukanAt, &p.UplineNama, &nik); err != nil {
			rows.Close()
			return nil, fmt.Errorf("agen.ListPengajuan scan: %w", err)
		}
		items = append(items, p)
		niks = append(niks, nik.String)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Pembayaran, err = latestPembayaran(ctx, db, items[i].AkunID); err != nil {
			return nil, err
		}
		if items[i].Pembayaran != nil {
			if items[i].Pembayaran.RiwayatKeputusan, err = listRiwayatKeputusan(ctx, db, items[i].Pembayaran.ID); err != nil {
				return nil, err
			}
		}
		items[i].NIKMasked = maskNIK(niks[i])
		if items[i].PeringatanNIK, err = peringatanNIK(ctx, db, items[i].BrandID, items[i].AkunID, items[i].NamaLengkap, niks[i]); err != nil {
			return nil, err
		}
	}
	return items, nil
}

func maskNIK(nik string) string {
	if len(nik) != 16 {
		return ""
	}
	return strings.Repeat("•", 12) + nik[12:]
}

// peringatanNIK membandingkan NIK pendaftar dengan jamaah yang sudah tercatat di brand yang sama, untuk kartu B1:
// admin perlu tahu bila NIK itu dikenal atas nama lain atau jamaahnya terkunci ke agen lain sebelum menyetujui.
func peringatanNIK(ctx context.Context, q querier, brandID, akunID int64, nama, nik string) ([]string, error) {
	peringatan := []string{}
	if nik == "" {
		return peringatan, nil
	}
	var namaJamaah string
	var uplineJamaah sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT nama_lengkap, upline_akun_id FROM jamaah WHERE brand_id = ? AND nik = ? LIMIT 1`,
		brandID, nik).Scan(&namaJamaah, &uplineJamaah)
	if errors.Is(err, sql.ErrNoRows) {
		return peringatan, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agen.peringatanNIK: %w", err)
	}
	if !strings.EqualFold(strings.TrimSpace(namaJamaah), strings.TrimSpace(nama)) {
		peringatan = append(peringatan, fmt.Sprintf("NIK ini sudah tercatat sebagai jamaah atas nama %q, berbeda dengan nama akun", namaJamaah))
	}
	if uplineJamaah.Valid && uplineJamaah.Int64 != akunID {
		peringatan = append(peringatan, "Jamaah dengan NIK ini terkunci ke agen lain")
	}
	return peringatan, nil
}

// setujuiTx mengaktifkan agen. Tidak memeriksa status pembayaran sama sekali
// (§5 poin 20). Kode referral dibuat sekali; upline diambil dari agen yang
// merekrut akun ini (§5 poin 4).
func setujuiTx(ctx context.Context, tx *sql.Tx, akunID int64, brandID *int64, adminID int64) error {
	var kode sql.NullString
	if err := lockPengajuan(ctx, tx, akunID, brandID, &kode); err != nil {
		return err
	}
	if !kode.Valid || kode.String == "" {
		generated, err := shared.UniqueCode(ctx, tx, "customer_accounts", "kode_referral", "", 6)
		if err != nil {
			return fmt.Errorf("agen.Setujui kode referral: %w", err)
		}
		kode = sql.NullString{String: generated, Valid: true}
	}
	var pernahAktif bool
	if err := tx.QueryRowContext(ctx, `SELECT disetujui_agen_at IS NOT NULL FROM customer_accounts WHERE id = ?`, akunID).Scan(&pernahAktif); err != nil {
		return fmt.Errorf("agen.Setujui baca: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE customer_accounts SET status_agen = 'aktif', kode_referral = ?,
		       disetujui_agen_at = NOW(), disetujui_agen_oleh = NULLIF(?, 0)
		WHERE id = ?`, kode.String, adminID, akunID); err != nil {
		return fmt.Errorf("agen.Setujui update: %w", err)
	}
	notifikasi.AgenDisetujui(ctx, tx, akunID)
	// Purchase ke pixel landing page Rekrutmen Agen hanya saat pertama kali aktif.
	if !pernahAktif {
		metacapi.AntrekanAgenAktif(ctx, tx, akunID, time.Now())
	}
	return catatKeputusan(ctx, tx, akunID, "disetujui", nil)
}

// tolakTx mengembalikan status ke 'tidak_aktif' (identik dengan belum pernah
// mengajukan, 3.6.4-B) dan mencatat alasannya di siklus pembayaran.
//
// NIK agen dikosongkan: pemohon yang ditolak belum agen, jadi tidak menahan NIK itu (unik per brand) dari
// pemilik aslinya. Pemohon mengisinya lagi saat mengajukan ulang. Pelepasan NIK dicatat di akun_data_log
// bila pelakunya diketahui.
func tolakTx(ctx context.Context, tx *sql.Tx, akunID int64, brandID *int64, adminID int64, alasan string) error {
	if err := lockPengajuan(ctx, tx, akunID, brandID, nil); err != nil {
		return err
	}
	var nik sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT nik_agen FROM customer_accounts WHERE id = ?`, akunID).Scan(&nik); err != nil {
		return fmt.Errorf("agen.Tolak baca NIK: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE customer_accounts SET status_agen = 'tidak_aktif', nik_agen = NULL WHERE id = ?`, akunID); err != nil {
		return fmt.Errorf("agen.Tolak update: %w", err)
	}
	if nik.Valid && nik.String != "" && adminID > 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO akun_data_log (akun_id, kolom, nilai_lama, nilai_baru, diubah_oleh, alasan) VALUES (?, 'nik_agen', ?, NULL, ?, ?)`,
			akunID, maskNIK(nik.String), adminID, "Pengajuan agen ditolak: "+alasan); err != nil {
			return fmt.Errorf("agen.Tolak log NIK: %w", err)
		}
	}
	return catatKeputusan(ctx, tx, akunID, "ditolak", &alasan)
}

// ubahStatusTx men-toggle agen antara 'aktif' dan 'nonaktif' (screen B2a).
// Alasan wajib, dan tiap perubahan dicatat di agen_status_log beserta pelakunya.
func ubahStatusTx(ctx context.Context, tx *sql.Tx, akunID int64, brandID *int64, adminID int64, status, alasan string) error {
	if !sudahAgen(status) {
		return ErrStatusTidakValid
	}
	alasan = strings.TrimSpace(alasan)
	if n := utf8.RuneCountInString(alasan); n < 5 || n > 500 {
		return ErrAlasanStatusWajib
	}
	var cur string
	var jBrand int64
	err := tx.QueryRowContext(ctx, `SELECT status_agen, brand_id FROM customer_accounts WHERE id = ? FOR UPDATE`, akunID).Scan(&cur, &jBrand)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && brandID != nil && *brandID != jBrand) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("agen.UbahStatus baca: %w", err)
	}
	if !sudahAgen(cur) {
		return ErrStatusTidakValid
	}
	if cur == status {
		return ErrStatusSama
	}
	if _, err := tx.ExecContext(ctx, `UPDATE customer_accounts SET status_agen = ? WHERE id = ?`, status, akunID); err != nil {
		return fmt.Errorf("agen.UbahStatus update: %w", err)
	}
	var pelaku any
	if adminID > 0 {
		pelaku = adminID
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO agen_status_log (akun_id, status_lama, status_baru, alasan, diubah_oleh) VALUES (?, ?, ?, ?, ?)`,
		akunID, cur, status, alasan, pelaku); err != nil {
		return fmt.Errorf("agen.UbahStatus log: %w", err)
	}
	return nil
}

// verifikasiPembayaranTx menandai pembayaran terverifikasi (dari menunggu atau ditolak).
func verifikasiPembayaranTx(ctx context.Context, tx *sql.Tx, ppaID int64, brandID *int64, adminID int64) error {
	status, err := lockPembayaran(ctx, tx, ppaID, brandID)
	if err != nil {
		return err
	}
	if pembayaranFinal(status) {
		return ErrPembayaranFinal
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE pembayaran_pendaftaran_agen SET status = 'terverifikasi', diverifikasi_oleh = ?, diverifikasi_at = NOW()
		WHERE id = ?`, adminID, ppaID); err != nil {
		return fmt.Errorf("agen.VerifikasiPembayaran update: %w", err)
	}
	return nil
}

// tolakPembayaranTx menolak pembayaran yang sedang menunggu verifikasi.
func tolakPembayaranTx(ctx context.Context, tx *sql.Tx, ppaID int64, brandID *int64, adminID int64, catatan string) error {
	status, err := lockPembayaran(ctx, tx, ppaID, brandID)
	if err != nil {
		return err
	}
	if status != bayarMenungguVerifikasi {
		return ErrPembayaranBukanMenunggu
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE pembayaran_pendaftaran_agen SET status = 'ditolak', catatan_penolakan = ?,
		       diverifikasi_oleh = ?, diverifikasi_at = NOW()
		WHERE id = ?`, catatan, adminID, ppaID); err != nil {
		return fmt.Errorf("agen.TolakPembayaran update: %w", err)
	}
	return nil
}

// uploadBuktiAdminTx mencatat bukti transfer yang diunggah Admin Travel atas nama pemohon.
func uploadBuktiAdminTx(ctx context.Context, tx *sql.Tx, ppaID int64, brandID *int64, adminID int64, url string) error {
	if _, err := lockPembayaran(ctx, tx, ppaID, brandID); err != nil {
		return err
	}
	return insertUpload(ctx, tx, ppaID, url, "admin", adminID)
}

// ─── Helpers ──────────────────────────────────────────────────────────────────

// lockPengajuan mengunci akun yang berstatus 'pengajuan' di brand yang benar.
func lockPengajuan(ctx context.Context, tx *sql.Tx, akunID int64, brandID *int64, kode *sql.NullString) error {
	var status string
	var jBrand int64
	var k sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT status_agen, brand_id, kode_referral FROM customer_accounts WHERE id = ? FOR UPDATE`, akunID).
		Scan(&status, &jBrand, &k)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && brandID != nil && *brandID != jBrand) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("agen: kunci akun: %w", err)
	}
	if status != StatusAgenPengajuan {
		return ErrBukanPengajuan
	}
	if kode != nil {
		*kode = k
	}
	return nil
}

// lockPembayaran mengunci siklus pembayaran di brand yang benar dan mengembalikan statusnya.
func lockPembayaran(ctx context.Context, tx *sql.Tx, ppaID int64, brandID *int64) (string, error) {
	var status string
	var pBrand int64
	err := tx.QueryRowContext(ctx, `SELECT status, brand_id FROM pembayaran_pendaftaran_agen WHERE id = ? FOR UPDATE`, ppaID).
		Scan(&status, &pBrand)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && brandID != nil && *brandID != pBrand) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("agen: kunci pembayaran: %w", err)
	}
	return status, nil
}

// catatKeputusan menulis audit trail keputusan keagenan ke siklus terakhir (7.10).
func catatKeputusan(ctx context.Context, tx *sql.Tx, akunID int64, keputusan string, alasan *string) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE pembayaran_pendaftaran_agen SET keputusan_agen = ?, keputusan_agen_at = NOW(), alasan_ditolak_agen = ?
		WHERE id = (SELECT id FROM (SELECT MAX(id) AS id FROM pembayaran_pendaftaran_agen WHERE akun_id = ?) t)`,
		keputusan, alasan, akunID)
	if err != nil {
		return fmt.Errorf("agen: catat keputusan: %w", err)
	}
	return nil
}

// insertUpload menambah riwayat upload (tidak pernah menimpa), menyinkronkan
// bukti terakhir, dan mengembalikan status 'ditolak' ke 'menunggu_verifikasi'
// (3.6.4-A). Siklus yang keagenannya sudah ditolak tidak menerima upload lagi.
func insertUpload(ctx context.Context, tx *sql.Tx, ppaID int64, url, tipe string, olehID int64) error {
	var status, keputusan string
	if err := tx.QueryRowContext(ctx, `SELECT status, keputusan_agen FROM pembayaran_pendaftaran_agen WHERE id = ?`, ppaID).
		Scan(&status, &keputusan); err != nil {
		return fmt.Errorf("agen: baca siklus: %w", err)
	}
	if keputusan == keputusanDitolak {
		return ErrSiklusDitutup
	}
	if pembayaranFinal(status) {
		return ErrPembayaranFinal
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO pembayaran_pendaftaran_agen_upload (pembayaran_pendaftaran_agen_id, bukti_transfer_url, diupload_oleh_tipe, diupload_oleh_id)
		VALUES (?, ?, ?, ?)`, ppaID, url, tipe, olehID); err != nil {
		return fmt.Errorf("agen: insert upload: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE pembayaran_pendaftaran_agen SET bukti_transfer_url = ?,
		       status = IF(status = 'ditolak', 'menunggu_verifikasi', status)
		WHERE id = ?`, url, ppaID); err != nil {
		return fmt.Errorf("agen: sinkron bukti: %w", err)
	}
	return nil
}

// latestPembayaran mengambil siklus pembayaran terakhir akun + riwayat upload.
func latestPembayaran(ctx context.Context, q querier, akunID int64) (*Pembayaran, error) {
	var p Pembayaran
	err := q.QueryRowContext(ctx, `
		SELECT id, nominal_tagihan, status, bukti_transfer_url, catatan_penolakan, diverifikasi_at,
		       keputusan_agen, keputusan_agen_at, alasan_ditolak_agen, catatan_admin, created_at
		FROM pembayaran_pendaftaran_agen WHERE akun_id = ? ORDER BY id DESC LIMIT 1`, akunID).
		Scan(&p.ID, &p.NominalTagihan, &p.Status, &p.BuktiTransferURL, &p.CatatanPenolakan, &p.DiverifikasiAt,
			&p.KeputusanAgen, &p.KeputusanAgenAt, &p.AlasanDitolakAgen, &p.CatatanAdmin, &p.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("agen: baca pembayaran: %w", err)
	}
	rows, err := q.QueryContext(ctx, `
		SELECT id, bukti_transfer_url, diupload_oleh_tipe, created_at
		FROM pembayaran_pendaftaran_agen_upload WHERE pembayaran_pendaftaran_agen_id = ? ORDER BY id ASC`, p.ID)
	if err != nil {
		return nil, fmt.Errorf("agen: baca upload: %w", err)
	}
	defer rows.Close()
	p.Uploads = []Upload{}
	for rows.Next() {
		var u Upload
		if err := rows.Scan(&u.ID, &u.BuktiTransferURL, &u.DiuploadOlehTipe, &u.CreatedAt); err != nil {
			return nil, fmt.Errorf("agen: scan upload: %w", err)
		}
		p.Uploads = append(p.Uploads, u)
	}
	return &p, rows.Err()
}

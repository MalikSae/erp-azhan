package booking

import (
	"context"
	"crypto/rand"
	"database/sql"
	"erp-azhan/api/internal/perlengkapan"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	"erp-azhan/api/internal/agen"
	"erp-azhan/api/internal/komisi"
	"erp-azhan/api/internal/notifikasi"
	"erp-azhan/api/internal/payment"
	"erp-azhan/api/internal/shared"
	"erp-azhan/api/internal/tahapan"
)

const idBookingCharset = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

// Sentinel errors
var (
	ErrNotFound          = errors.New("data tidak ditemukan")
	ErrSeatHabis         = errors.New("seat tidak cukup")
	ErrInvalidStatus     = errors.New("status tidak valid")
	ErrSeatBelumDiblokir = errors.New("seat booking ini belum di-hold")
	ErrSeatSudahDiblokir = errors.New("seat booking ini sudah di-hold oleh permintaan lain")
	// ErrSeatTerkonfirmasi: seat booking yang sudah dibayar (dp/lunas) hanya lepas lewat pembatalan.
	ErrSeatTerkonfirmasi               = errors.New("seat booking yang sudah dibayar tidak dapat dilepas. Batalkan booking atau jamaahnya bila seat memang harus dilepas")
	ErrTemplatePerlengkapanBelumDiatur = errors.New("template set perlengkapan belum diatur untuk brand ini")
	ErrPerlengkapanSudahDiberikan      = errors.New("perlengkapan untuk booking ini sudah pernah diberikan")
	ErrPerlengkapanBelumDiberikan      = errors.New("perlengkapan belum pernah diberikan untuk booking ini")
	// ErrPerlengkapanSudahDiterima: akun sudah mengonfirmasi penerimaan; penyerahan tidak bisa dibatalkan lagi.
	ErrPerlengkapanSudahDiterima    = errors.New("jamaah sudah mengonfirmasi perlengkapan diterima, penyerahan tidak bisa dibatalkan")
	ErrKodeBrandNotSet              = errors.New("kode_brand belum diatur untuk brand ini, hubungi Super Admin untuk mengatur di Kelola Brand")
	ErrGenerateIDBookingFailed      = errors.New("gagal generate ID Booking unik, coba lagi")
	ErrPaxAlreadyCancelled          = errors.New("pax sudah dalam status batal")
	ErrCannotChangeInfantRoom       = errors.New("tidak bisa mengubah tipe kamar untuk infant")
	ErrCannotChangeCancelledPaxRoom = errors.New("tidak bisa mengubah tipe kamar untuk pax yang sudah batal")
	ErrOnlyDraftCanBeDeleted        = errors.New("Hanya booking berstatus draft yang dapat dihapus. Booking yang sudah final harus dibatalkan, bukan dihapus.")
	ErrBookingBatal                 = errors.New("booking sudah dibatalkan, data tagihan dan progress tidak dapat diubah")
)

// BusinessError adalah pelanggaran aturan bisnis yang pesannya aman ditampilkan
// ke pengguna (HTTP 400). Error lain dianggap internal: dicatat di log dan
// dijawab pesan generik agar detail SQL tidak bocor (JB-05).
type BusinessError struct {
	Message string
}

func (e *BusinessError) Error() string {
	return e.Message
}

// errDraftTidakDibatalkan: draft belum memegang seat atau tagihan, jadi cukup dihapus.
var errDraftTidakDibatalkan = &BusinessError{Message: "Draft tidak bisa dibatalkan. Hapus draft-nya."}

func bizErr(format string, args ...any) error {
	return &BusinessError{Message: fmt.Sprintf(format, args...)}
}

// NIK wajib untuk pax reguler di booking dashboard (audit menu Agen S-10, spek K14). Pengenalan "diri agen"
// (K13) dan pencocokan jamaah yang sama bergantung pada NIK; tanpa NIK, agen bisa menerima komisi atas
// dirinya sendiri. Pax infant dikecualikan.
const pesanNIKWajib = "Jamaah %s belum memiliki NIK. Lengkapi NIK di data jamaah sebelum booking dapat diproses."

// wajibNIKPaxRegulerTx menolak finalisasi draft bila ada pax reguler aktif yang jamaahnya belum punya NIK.
func wajibNIKPaxRegulerTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT j.nama_lengkap FROM booking_pax bp JOIN jamaah j ON j.id = bp.jamaah_id
		WHERE bp.booking_id = ? AND bp.pax_status = 'aktif' AND bp.pax_type <> 'infant'
		  AND (j.nik IS NULL OR TRIM(j.nik) = '')
		ORDER BY bp.id`, bookingID)
	if err != nil {
		return fmt.Errorf("booking cek NIK pax: %w", err)
	}
	defer rows.Close()
	var nama []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return fmt.Errorf("booking cek NIK pax scan: %w", err)
		}
		nama = append(nama, n)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("booking cek NIK pax: %w", err)
	}
	if len(nama) > 0 {
		return bizErr(pesanNIKWajib, strings.Join(nama, ", "))
	}
	return nil
}

type ErrStokKurang struct {
	Message string
}

func (e *ErrStokKurang) Error() string {
	return e.Message
}

type ErrSeatNotEnough struct {
	Message string
}

func (e *ErrSeatNotEnough) Error() string {
	return e.Message
}

// sqlEffectiveDP adalah subquery DP per pax efektif paket (DP kategori paket atau
// bawaan brand) untuk satu schedule_id; dipakai sebagai snapshot bookings.dp_per_pax.
const sqlEffectiveDP = `SELECT COALESCE(pc.minimal_dp, br.minimal_dp, 0) FROM schedules s JOIN brands br ON br.id = s.brand_id
	LEFT JOIN package_categories pc ON pc.id = s.category_id WHERE s.id = ?`

// Status yang menandakan kursi sudah terkunci (pernah dp/lebih).
var lockedStatuses = map[string]bool{
	"dp":           true,
	"booking_seat": true,
	"lunas":        true,
}

var (
	ErrPaxBatal = errors.New("tidak dapat mengubah progress untuk pax yang sudah dibatalkan")
)

// AllowedHeaderProgressFields adalah mapping dari key request header ke nama kolom bookings.
var AllowedHeaderProgressFields = map[string]string{
	"tiket":            "progress_tiket",
	"hotel":            "progress_hotel",
	"land_arrangement": "progress_land_arrangement",
}

// AllowedPaxProgressFields adalah mapping dari key request pax ke nama kolom booking_pax.
var AllowedPaxProgressFields = map[string]string{
	"visa":              "progress_visa",
	"siskopatuh":        "progress_siskopatuh",
	"vaksin_meningitis": "progress_vaksin_meningitis",
}

// selectBookingFull adalah query SELECT booking dengan JOIN ke jamaah + schedules + primary pax.
const selectBookingFull = `
	SELECT b.id, b.id_booking, b.schedule_id, s.brand_id, s.jadwal_nama, s.berangkat_tanggal, s.itinerary_id,
		b.pic_jamaah_id, j.nama_lengkap,
		bp.room_type,
		bp.harga_pax,
		b.seat_count, b.status, b.is_seat_blocked, b.seat_hold_expires_at,
		b.total_harga,
		COALESCE(bp.progress_visa, FALSE) AS progress_visa,
		b.progress_tiket,
		b.progress_hotel,
		b.progress_land_arrangement,
		COALESCE(bp.progress_manasik, FALSE) AS progress_manasik,
		COALESCE(bp.progress_siskopatuh, FALSE) AS progress_siskopatuh,
		COALESCE(bp.progress_vaksin_meningitis, FALSE) AS progress_vaksin_meningitis,
		b.created_by, b.created_at,
		b.pic_jamaah_id AS primary_jamaah_id,
		(SELECT COUNT(*) FROM booking_pax WHERE booking_id = b.id AND pax_status = 'aktif') AS pax_count,
		(SELECT COUNT(*) FROM booking_pax WHERE booking_id = b.id AND pax_status = 'aktif' AND pax_type = 'reguler') AS regular_pax_count,
		(SELECT COUNT(*) FROM booking_pax WHERE booking_id = b.id AND pax_status = 'aktif' AND pax_type = 'infant') AS infant_pax_count,
		(SELECT COALESCE(SUM(jumlah), 0) FROM payments WHERE booking_id = b.id AND status = 'confirmed') AS total_dibayar,
		(SELECT COALESCE(SUM(jumlah), 0) FROM booking_refunds WHERE booking_id = b.id) AS total_refund,
		COALESCE(DATE_FORMAT(b.tenggat_booking_seat, '%Y-%m-%d'), '') AS tenggat_booking_seat,
		COALESCE(DATE_FORMAT(b.tenggat_pelunasan, '%Y-%m-%d'),
			(SELECT DATE_FORMAT(c.due_at, '%Y-%m-%d') FROM booking_checkout c WHERE c.booking_id = b.id), '') AS tenggat_pelunasan,
		(` + SQLLewatTenggatAdmin + `) AS lewat_tenggat
	FROM bookings b
	LEFT JOIN jamaah j ON j.id = b.pic_jamaah_id
	JOIN schedules s ON s.id = b.schedule_id
	LEFT JOIN booking_pax bp ON bp.id = (
		SELECT id FROM booking_pax 
		WHERE booking_id = b.id AND pax_status = 'aktif'
		ORDER BY CASE WHEN jamaah_id = b.pic_jamaah_id THEN 0 ELSE 1 END,
		         CASE WHEN room_type IS NOT NULL THEN 0 ELSE 1 END,
		         id ASC
		LIMIT 1
	)`

// Repository mengelola semua query ke tabel bookings dan booking_pax.
type Repository struct {
	db *sql.DB
}

// NewRepository membuat instance Repository.
func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// ─── List ─────────────────────────────────────────────────────────────────────

// List mengambil semua booking, filter brand via schedules.brand_id dan opsional jamaah_id serta status.
// ListOpts membatasi hasil daftar (opsional). Limit <= 0 berarti tanpa batas;
// Limit dibatasi maksimal 1000 baris per permintaan.
type ListOpts struct {
	Limit  int
	Offset int
}

func (r *Repository) List(ctx context.Context, brandID *int64, jamaahID *int64, status string, opts ...ListOpts) ([]Booking, error) {
	q := selectBookingFull + " WHERE 1=1"
	var args []interface{}
	if brandID != nil {
		q += " AND s.brand_id = ?"
		args = append(args, *brandID)
	}
	if jamaahID != nil {
		q += " AND (b.pic_jamaah_id = ? OR EXISTS (SELECT 1 FROM booking_pax bp2 WHERE bp2.booking_id = b.id AND bp2.jamaah_id = ?))"
		args = append(args, *jamaahID, *jamaahID)
	}

	if status == "draft" {
		q += " AND b.status = 'draft'"
	} else if status == "non_draft" {
		q += " AND b.status != 'draft'"
	} else if status == "lewat_tenggat" {
		// Antrean lonceng "lewat tenggat" (booking admin, ADR 0008).
		q += " AND " + SQLLewatTenggatAdmin
	} else if status != "" && status != "all" {
		q += " AND b.status = ?"
		args = append(args, status)
	}

	q += " ORDER BY b.created_at DESC, b.id DESC"
	// Tanpa limit eksplisit tetap ada batas (shared.DefaultListCap); limit eksplisit dibatasi 1000 per permintaan.
	limit, offset := shared.DefaultListCap, 0
	if len(opts) > 0 {
		if opts[0].Limit > 0 {
			limit = opts[0].Limit
			if limit > 1000 {
				limit = 1000
			}
		}
		if opts[0].Offset > 0 {
			offset = opts[0].Offset
		}
	}
	q += " LIMIT ? OFFSET ?"
	args = append(args, limit, offset)

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("booking.List: %w", err)
	}
	defer rows.Close()

	items := make([]Booking, 0)
	for rows.Next() {
		b, err := scanBookingRow(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *b)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	// Status paspor dimuat sekali untuk semua jamaah (bukan satu query per booking).
	ids := make([]int64, 0, len(items))
	for i := range items {
		if items[i].JamaahID != nil && *items[i].JamaahID > 0 {
			ids = append(ids, *items[i].JamaahID)
		}
	}
	withPaspor, err := pasporDisetujuiSet(ctx, r.db, ids)
	if err != nil {
		return nil, err
	}
	// Daftar tidak memuat pax per booking, jadi kelengkapan pax dihitung sekali untuk semua booking.
	bookingIDs := make([]int64, len(items))
	for i := range items {
		bookingIDs[i] = items[i].ID
	}
	belumLengkap, err := paxBelumLengkapSet(ctx, r.db, bookingIDs)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].JamaahID != nil {
			items[i].ProgressPaspor = withPaspor[*items[i].JamaahID]
		}
		b := &items[i]
		b.SiapBerangkat = b.PaxCount > 0 && b.ProgressTiket && !belumLengkap[b.ID]
	}
	return items, nil
}

// paxBelumLengkapSet mengembalikan booking yang punya minimal satu pax aktif dengan tahapan belum selesai.
// Aturannya sama dengan terapkanTahapan (internal/tahapan): perlengkapan diserahkan (tidak berlaku untuk infant),
// paspor disetujui, SISKOPATUH, dan visa. Tiket dicek per booking oleh pemanggil.
func paxBelumLengkapSet(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, bookingIDs []int64) (map[int64]bool, error) {
	out := make(map[int64]bool)
	const chunk = 1000
	for start := 0; start < len(bookingIDs); start += chunk {
		end := start + chunk
		if end > len(bookingIDs) {
			end = len(bookingIDs)
		}
		part := bookingIDs[start:end]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		query := `SELECT DISTINCT bp.booking_id FROM booking_pax bp
			WHERE bp.pax_status = 'aktif' AND bp.booking_id IN (?` + strings.Repeat(",?", len(part)-1) + `)
			AND NOT (
				COALESCE(bp.progress_visa, FALSE) AND COALESCE(bp.progress_siskopatuh, FALSE)
				AND (bp.pax_type = 'infant' OR bp.perlengkapan_status = 'sudah_diberikan')
				AND EXISTS (SELECT 1 FROM dokumen_jamaah d WHERE d.jamaah_id = bp.jamaah_id
					AND d.jenis = 'paspor' AND d.status = 'approved')
			)`
		rows, err := q.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("booking.paxBelumLengkapSet: %w", err)
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, fmt.Errorf("booking.paxBelumLengkapSet scan: %w", err)
			}
			out[id] = true
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// pasporDisetujuiSet mengembalikan himpunan jamaah_id yang dokumen paspornya sudah disetujui admin
// (keputusan 2026-11-25: menunggu verifikasi dan ditolak belum dihitung).
func pasporDisetujuiSet(ctx context.Context, db querier, jamaahIDs []int64) (map[int64]bool, error) {
	out := make(map[int64]bool, len(jamaahIDs))
	const chunk = 1000
	for start := 0; start < len(jamaahIDs); start += chunk {
		end := start + chunk
		if end > len(jamaahIDs) {
			end = len(jamaahIDs)
		}
		part := jamaahIDs[start:end]
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		q := `SELECT DISTINCT jamaah_id FROM dokumen_jamaah
			WHERE jenis = 'paspor' AND status = 'approved' AND file_url IS NOT NULL AND file_url != ''
			AND jamaah_id IN (?` + strings.Repeat(",?", len(part)-1) + `)`
		rows, err := db.QueryContext(ctx, q, args...)
		if err != nil {
			return nil, fmt.Errorf("booking.pasporDisetujuiSet: %w", err)
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, fmt.Errorf("booking.pasporDisetujuiSet scan: %w", err)
			}
			out[id] = true
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ─── GetByID ──────────────────────────────────────────────────────────────────

// GetByID mengambil booking lengkap, verify brand via schedule, beserta daftar pax dan addons.
func (r *Repository) GetByID(ctx context.Context, id int64, brandID *int64) (*Booking, error) {
	q := selectBookingFull + " WHERE b.id=?"
	var args []interface{}
	args = append(args, id)
	if brandID != nil {
		q += " AND s.brand_id=?"
		args = append(args, *brandID)
	}

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("booking.GetByID: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("booking.GetByID rows: %w", err)
		}
		return nil, ErrNotFound
	}
	b, err := scanBookingRow(rows)
	if err != nil {
		return nil, err
	}

	if b.JamaahID != nil && *b.JamaahID > 0 {
		disetujui, _, err := statusPaspor(ctx, r.db, *b.JamaahID)
		if err == nil {
			b.ProgressPaspor = disetujui
		}
	}

	paxList, err := r.ListPaxByBookingID(ctx, id)
	if err != nil {
		return nil, err
	}
	b.Pax = paxList
	tahap, err := tahapan.MuatBooking(ctx, r.db, id)
	if err != nil {
		return nil, fmt.Errorf("booking.GetByID tahapan: %w", err)
	}
	terapkanTahapan(b, tahap)

	layanan, err := r.ListLayanan(ctx, id)
	if err != nil {
		return nil, err
	}
	b.Layanan = layanan

	discounts, err := r.ListDiscounts(ctx, id)
	if err != nil {
		return nil, err
	}
	b.Discounts = discounts

	var pm Pemesan
	var ikut sql.NullBool
	err = r.db.QueryRowContext(ctx, `
		SELECT a.id, IF(a.status_agen IN ('aktif','nonaktif'), a.kode_referral, NULL), a.nama_lengkap, a.no_hp, a.email, b.pemesan_ikut
		FROM bookings b JOIN customer_accounts a ON a.id=b.customer_account_id
		WHERE b.id=?`, id).Scan(&pm.ID, &pm.KodeReferral, &pm.Nama, &pm.NoHP, &pm.Email, &ikut)
	if err == nil {
		if ikut.Valid {
			pm.Ikut = &ikut.Bool
		}
		b.Pemesan = &pm
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("booking.GetByID pemesan: %w", err)
	}

	return b, nil
}

// ListPaxByBookingID mengambil semua pax untuk sebuah booking.
func (r *Repository) ListPaxByBookingID(ctx context.Context, bookingID int64) ([]BookingPax, error) {
	const q = `
		SELECT bp.id, bp.booking_id, bp.jamaah_id, j.nama_lengkap, bp.pax_type, bp.room_type,
			bp.harga_pax, bp.counts_for_seat, bp.pax_status,
			bp.progress_visa, bp.progress_siskopatuh, bp.progress_manasik, bp.progress_vaksin_meningitis,
			bp.perlengkapan_status, DATE_FORMAT(bp.perlengkapan_tanggal, '%Y-%m-%d') AS perlengkapan_tanggal,
			bp.perlengkapan_metode, DATE_FORMAT(bp.perlengkapan_diajukan_at, '%Y-%m-%d %H:%i'),
			DATE_FORMAT(bp.perlengkapan_diserahkan_at, '%Y-%m-%d %H:%i'), bp.perlengkapan_diserahkan_nama,
			DATE_FORMAT(bp.perlengkapan_diterima_at, '%Y-%m-%d %H:%i'), ca.nama_lengkap,
			bp.created_at, bp.updated_at
		FROM booking_pax bp
		JOIN jamaah j ON j.id = bp.jamaah_id
		LEFT JOIN customer_accounts ca ON ca.id = bp.perlengkapan_diterima_oleh
		WHERE bp.booking_id = ?
		ORDER BY bp.id ASC`

	rows, err := r.db.QueryContext(ctx, q, bookingID)
	if err != nil {
		return nil, fmt.Errorf("booking.ListPax: %w", err)
	}
	defer rows.Close()

	items := make([]BookingPax, 0)
	for rows.Next() {
		var p BookingPax
		var roomType sql.NullString
		var perlengkapanTanggal sql.NullString
		if err := rows.Scan(
			&p.ID, &p.BookingID, &p.JamaahID, &p.NamaJamaah, &p.PaxType, &roomType,
			&p.HargaPax, &p.CountsForSeat, &p.PaxStatus,
			&p.ProgressVisa, &p.ProgressSiskopatuh, &p.ProgressManasik, &p.ProgressVaksinMeningitis,
			&p.PerlengkapanStatus, &perlengkapanTanggal,
			&p.PerlengkapanMetode, &p.PerlengkapanDiajukanAt,
			&p.PerlengkapanDiserahkanAt, &p.PerlengkapanDiserahkanNama,
			&p.PerlengkapanDiterimaAt, &p.PerlengkapanDiterimaOleh,
			&p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("booking.ListPax scan: %w", err)
		}
		if roomType.Valid {
			p.RoomType = &roomType.String
		}
		if perlengkapanTanggal.Valid {
			p.PerlengkapanTanggal = &perlengkapanTanggal.String
		}
		disetujui, terunggah, err := statusPaspor(ctx, r.db, p.JamaahID)
		if err == nil {
			p.ProgressPaspor, p.PasporTerunggah = disetujui, terunggah
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// isInfantEligible mengecek apakah jamaah dengan tanggalLahir masih berusia < 2 tahun pada berangkatTanggal.
// Jika tanggalLahir nil/kosong, mengembalikan true (eligible karena data belum lengkap/fallback manual).
// Jika usia pada berangkatTanggal >= 2 tahun, mengembalikan false.
func isInfantEligible(tanggalLahir *string, berangkatTanggal *string) (bool, error) {
	if tanggalLahir == nil || strings.TrimSpace(*tanggalLahir) == "" {
		return true, nil
	}
	if berangkatTanggal == nil || strings.TrimSpace(*berangkatTanggal) == "" {
		return true, nil
	}

	dobStr := strings.TrimSpace(*tanggalLahir)
	if len(dobStr) >= 10 {
		dobStr = dobStr[:10]
	}
	dob, err := time.Parse("2006-01-02", dobStr)
	if err != nil {
		return true, nil
	}

	depStr := strings.TrimSpace(*berangkatTanggal)
	if len(depStr) >= 10 {
		depStr = depStr[:10]
	}
	dep, err := time.Parse("2006-01-02", depStr)
	if err != nil {
		return true, nil
	}

	twoYearsOld := dob.AddDate(2, 0, 0)
	if dep.After(twoYearsOld) || dep.Equal(twoYearsOld) {
		return false, nil // Berusia 2 tahun atau lebih pada hari keberangkatan
	}

	return true, nil // Berusia di bawah 2 tahun
}

// ensureJamaahFreeOnSchedule menolak jamaah yang masih aktif di booking lain
// (bukan batal/draft) pada jadwal yang sama. excludeBookingID dipakai saat
// finalisasi agar draft itu sendiri tidak terhitung. Kondisi sama dengan
// pemeriksaan duplikasi self-booking.
func ensureJamaahFreeOnSchedule(ctx context.Context, tx *sql.Tx, scheduleID, excludeBookingID int64, jamaahIDs []int64) error {
	for _, jamaahID := range jamaahIDs {
		var namaLengkap, idBooking string
		err := tx.QueryRowContext(ctx, `
			SELECT j.nama_lengkap, COALESCE(b.id_booking, '')
			FROM booking_pax bp
			JOIN bookings b ON b.id = bp.booking_id
			JOIN jamaah j ON j.id = bp.jamaah_id
			WHERE b.schedule_id = ? AND bp.jamaah_id = ? AND bp.pax_status = 'aktif'
			  AND b.status NOT IN ('batal', 'draft') AND b.id <> ?
			LIMIT 1`, scheduleID, jamaahID, excludeBookingID).Scan(&namaLengkap, &idBooking)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return fmt.Errorf("booking.ensureJamaahFreeOnSchedule: %w", err)
		}
		return bizErr("Jamaah %s sudah terdaftar pada booking %s di jadwal ini", namaLengkap, idBooking)
	}
	return nil
}

// GenerateIDBooking generates a 6-character unique booking ID: {kode_brand (2 chars)}{4 random chars from charset}.
func (r *Repository) GenerateIDBooking(ctx context.Context, tx *sql.Tx, brandID int64) (string, error) {
	var kodeBrand sql.NullString
	qBrand := "SELECT kode_brand FROM brands WHERE id = ?"
	var err error
	if tx != nil {
		err = tx.QueryRowContext(ctx, qBrand, brandID).Scan(&kodeBrand)
	} else {
		err = r.db.QueryRowContext(ctx, qBrand, brandID).Scan(&kodeBrand)
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("booking.GenerateIDBooking get brand: %w", err)
	}

	if !kodeBrand.Valid || strings.TrimSpace(kodeBrand.String) == "" {
		return "", ErrKodeBrandNotSet
	}

	prefix := strings.ToUpper(strings.TrimSpace(kodeBrand.String))
	charsetLen := big.NewInt(int64(len(idBookingCharset)))

	for attempt := 0; attempt < 10; attempt++ {
		randomBytes := make([]byte, 4)
		for i := 0; i < 4; i++ {
			num, err := rand.Int(rand.Reader, charsetLen)
			if err != nil {
				return "", fmt.Errorf("booking.GenerateIDBooking rand: %w", err)
			}
			randomBytes[i] = idBookingCharset[num.Int64()]
		}

		code := prefix + string(randomBytes)

		var count int
		qCheck := "SELECT COUNT(*) FROM bookings WHERE id_booking = ?"
		if tx != nil {
			err = tx.QueryRowContext(ctx, qCheck, code).Scan(&count)
		} else {
			err = r.db.QueryRowContext(ctx, qCheck, code).Scan(&count)
		}
		if err != nil {
			return "", fmt.Errorf("booking.GenerateIDBooking check uniqueness: %w", err)
		}

		if count == 0 {
			return code, nil
		}
	}

	return "", ErrGenerateIDBookingFailed
}

// ─── Create ───────────────────────────────────────────────────────────────────

// CreateBooking membuat booking baru dengan dukungan multi-pax.
func (r *Repository) CreateBooking(ctx context.Context, req *CreateBookingRequest, createdBy int64) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.Create tx: %w", err)
	}
	defer tx.Rollback()
	bookingID, err := r.createBookingTx(ctx, tx, req, createdBy)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.Create commit: %w", err)
	}
	return r.GetByID(ctx, bookingID, nil)
}

// createBookingTx menjalankan CreateBooking di dalam transaksi pemanggil.
func (r *Repository) createBookingTx(ctx context.Context, tx *sql.Tx, req *CreateBookingRequest, createdBy int64) (int64, error) {
	var err error

	// 0. Validasi duplikasi jamaah dalam payload
	seenJamaah := make(map[int64]bool)
	for _, p := range req.Pax {
		if seenJamaah[p.JamaahID] {
			var namaLengkap string
			_ = tx.QueryRowContext(ctx, `SELECT nama_lengkap FROM jamaah WHERE id = ?`, p.JamaahID).Scan(&namaLengkap)
			if namaLengkap == "" {
				namaLengkap = fmt.Sprintf("ID %d", p.JamaahID)
			}
			return 0, bizErr("Jamaah %s didaftarkan lebih dari satu kali dalam booking ini", namaLengkap)
		}
		seenJamaah[p.JamaahID] = true
	}

	// 1. Lock schedule row
	var brandID int64
	var seatSisa int
	var scheduleStatus string
	var hargaQuad, hargaTriple, hargaDouble float64
	var hargaInfant sql.NullFloat64
	var berangkatTanggal sql.NullString

	err = tx.QueryRowContext(ctx, `
		SELECT brand_id, status, seat_sisa, harga_quad, harga_triple, harga_double, harga_infant, DATE_FORMAT(berangkat_tanggal, '%Y-%m-%d') 
		FROM schedules 
		WHERE id = ? FOR UPDATE`, req.ScheduleID).
		Scan(&brandID, &scheduleStatus, &seatSisa, &hargaQuad, &hargaTriple, &hargaDouble, &hargaInfant, &berangkatTanggal)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("booking.Create find schedule: %w", err)
	}
	if reason := shared.ScheduleClosedReason(scheduleStatus, berangkatTanggal.String, shared.TodayWIB()); reason != "" {
		return 0, bizErr("Booking tidak dapat dibuat: %s", reason)
	}

	// Jamaah tidak boleh aktif di booking lain pada jadwal yang sama (JB-04).
	// Dicek setelah baris schedule terkunci agar booking paralel ikut berurutan.
	paxJamaahIDs := make([]int64, 0, len(req.Pax))
	for _, p := range req.Pax {
		paxJamaahIDs = append(paxJamaahIDs, p.JamaahID)
	}
	if err := ensureJamaahFreeOnSchedule(ctx, tx, req.ScheduleID, 0, paxJamaahIDs); err != nil {
		return 0, err
	}

	// Validasi PIC bukan infant
	picID := req.PicJamaahID
	if picID == 0 && len(req.Pax) > 0 {
		picID = req.Pax[0].JamaahID
	}
	if picID > 0 && berangkatTanggal.Valid {
		var picTanggalLahir sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT DATE_FORMAT(tanggal_lahir, '%Y-%m-%d') FROM jamaah WHERE id = ?`, picID).Scan(&picTanggalLahir)
		if err == nil && picTanggalLahir.Valid {
			eligible, _ := isInfantEligible(&picTanggalLahir.String, &berangkatTanggal.String)
			if eligible {
				return 0, bizErr("PIC (Kontak Utama) tidak boleh berstatus infant")
			}
		}
	}

	// 2. Hitung jumlah pax reguler
	regularCount := 0
	for _, p := range req.Pax {
		if p.PaxType == "reguler" {
			regularCount++
		}
	}

	// 3. Validasi kuota kursi
	if seatSisa < regularCount {
		return 0, &ErrSeatNotEnough{
			Message: fmt.Sprintf("Kuota seat tidak mencukupi, sisa %d seat", seatSisa),
		}
	}

	// 4. Update schedules seat_sisa jika ada pax reguler
	if regularCount > 0 {
		_, err = tx.ExecContext(ctx, `UPDATE schedules SET seat_sisa = seat_sisa - ? WHERE id = ?`, regularCount, req.ScheduleID)
		if err != nil {
			return 0, fmt.Errorf("booking.Create decrement seat: %w", err)
		}
	}

	// 5. Generate id_booking
	idBooking, err := r.GenerateIDBooking(ctx, tx, brandID)
	if err != nil {
		return 0, err
	}

	// 6. Insert header ke bookings
	isSeatBlocked := regularCount > 0

	// seat_count = jumlah pax reguler (invariant yang sama dengan self-booking);
	// dipakai blokir ulang, worker hold, dan penyesuaian kuota.
	// dp_per_pax: snapshot DP efektif saat booking dibuat agar perubahan DP paket
	// tidak berlaku surut (MP-02).
	const qBooking = `INSERT INTO bookings (id_booking, schedule_id, pic_jamaah_id, seat_count, status, is_seat_blocked, created_by, dp_per_pax)
		VALUES (?, ?, ?, ?, 'baru', ?, ?, (` + sqlEffectiveDP + `))`

	res, err := tx.ExecContext(ctx, qBooking, idBooking, req.ScheduleID, picID, regularCount, isSeatBlocked, createdBy, req.ScheduleID)
	if err != nil {
		return 0, fmt.Errorf("booking.Create insert header: %w", err)
	}

	bookingID, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("booking.Create LastInsertId: %w", err)
	}
	if err := komisi.SnapshotNominal(ctx, tx, bookingID); err != nil {
		return 0, fmt.Errorf("booking.Create snapshot komisi: %w", err)
	}
	if err := shared.SnapshotKetentuanBayar(ctx, tx, bookingID); err != nil {
		return 0, err
	}

	// 7. Insert detail booking_pax
	const qPax = `INSERT INTO booking_pax (booking_id, jamaah_id, pax_type, room_type, harga_pax, counts_for_seat, pax_status)
		VALUES (?, ?, ?, ?, ?, ?, 'aktif')`

	for _, p := range req.Pax {
		var hargaPax float64
		var countsForSeat bool
		var roomTypeVal *string

		var namaLengkap string
		var tanggalLahir, nik sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT nama_lengkap, DATE_FORMAT(tanggal_lahir, '%Y-%m-%d'), nik FROM jamaah WHERE id = ?`, p.JamaahID).Scan(&namaLengkap, &tanggalLahir, &nik)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, bizErr("jamaah tidak ditemukan: ID %d", p.JamaahID)
			}
			return 0, fmt.Errorf("booking.Create find jamaah: %w", err)
		}

		if !tanggalLahir.Valid || strings.TrimSpace(tanggalLahir.String) == "" {
			return 0, bizErr("Jamaah %s belum memiliki tanggal lahir. Lengkapi data jamaah terlebih dahulu sebelum booking dapat diproses.", namaLengkap)
		}

		if p.PaxType == "infant" {
			if berangkatTanggal.Valid {
				eligible, _ := isInfantEligible(&tanggalLahir.String, &berangkatTanggal.String)
				if !eligible {
					return 0, bizErr("Jamaah %s berusia 2 tahun atau lebih pada tanggal keberangkatan, harus didaftarkan sebagai pax reguler", namaLengkap)
				}
			}

			if !hargaInfant.Valid {
				return 0, bizErr("paket ini tidak memiliki harga infant")
			}
			hargaPax = hargaInfant.Float64
			countsForSeat = false
			roomTypeVal = nil
		} else {
			// Jamaah usia infant wajib didaftarkan sebagai infant (JB-08).
			if berangkatTanggal.Valid {
				if infant, _ := isInfantEligible(&tanggalLahir.String, &berangkatTanggal.String); infant {
					return 0, bizErr("Jamaah %s berusia di bawah 2 tahun pada tanggal keberangkatan, harus didaftarkan sebagai infant", namaLengkap)
				}
			}
			if strings.TrimSpace(nik.String) == "" {
				return 0, bizErr(pesanNIKWajib, namaLengkap)
			}
			countsForSeat = true
			if p.RoomType == nil {
				return 0, bizErr("room_type untuk pax reguler wajib diisi")
			}
			rt := *p.RoomType
			roomTypeVal = &rt
			switch rt {
			case "Quad":
				hargaPax = hargaQuad
			case "Triple":
				hargaPax = hargaTriple
			case "Double":
				hargaPax = hargaDouble
			default:
				return 0, bizErr("room_type tidak valid: %s", rt)
			}
		}

		_, err = tx.ExecContext(ctx, qPax, bookingID, p.JamaahID, p.PaxType, roomTypeVal, hargaPax, countsForSeat)
		if err != nil {
			return 0, fmt.Errorf("booking.Create insert pax: %w", err)
		}
	}

	// 8. Recalculate total harga
	if err := r.recalculateTotalTx(ctx, tx, bookingID); err != nil {
		return 0, fmt.Errorf("booking.Create recalc: %w", err)
	}

	// Auto-bind kaitan agen multi-pax (agen-azhan.md 3.4): pax yang belum punya
	// kaitan ikut agen PIC.
	if err := agen.IkatRombonganBooking(ctx, tx, bookingID); err != nil {
		return 0, fmt.Errorf("booking.Create kaitan agen: %w", err)
	}
	if err := shared.GugurkanKlaimPembuatBooking(ctx, tx, bookingID); err != nil {
		return 0, fmt.Errorf("booking.Create: %w", err)
	}

	return bookingID, nil
}

// CreateDraftBooking membuat booking berstatus 'draft' tanpa row-lock, tanpa validasi kuota kursi, tanpa pengurangan seat_sisa, dan tanpa generate id_booking.
func (r *Repository) CreateDraftBooking(ctx context.Context, req *CreateDraftBookingRequest, createdBy int64) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.CreateDraft tx: %w", err)
	}
	defer tx.Rollback()

	// Validasi duplikasi jamaah dalam draft payload
	seenJamaah := make(map[int64]bool)
	for _, p := range req.Pax {
		if p.JamaahID == 0 {
			continue
		}
		if seenJamaah[p.JamaahID] {
			var namaLengkap string
			_ = tx.QueryRowContext(ctx, `SELECT nama_lengkap FROM jamaah WHERE id = ?`, p.JamaahID).Scan(&namaLengkap)
			if namaLengkap == "" {
				namaLengkap = fmt.Sprintf("ID %d", p.JamaahID)
			}
			return nil, bizErr("Jamaah %s didaftarkan lebih dari satu kali dalam booking ini", namaLengkap)
		}
		seenJamaah[p.JamaahID] = true
	}

	// Ambil harga paket untuk kalkulasi live pax jika tipe kamar sudah dipilih
	var hargaQuad, hargaTriple, hargaDouble float64
	var hargaInfant sql.NullFloat64
	var berangkatTanggal sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT harga_quad, harga_triple, harga_double, harga_infant, DATE_FORMAT(berangkat_tanggal, '%Y-%m-%d') 
		FROM schedules WHERE id = ?`, req.ScheduleID).
		Scan(&hargaQuad, &hargaTriple, &hargaDouble, &hargaInfant, &berangkatTanggal)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("booking.CreateDraft find schedule: %w", err)
	}

	// Validasi PIC bukan infant jika tanggal lahir & tanggal berangkat ada
	if req.PicJamaahID != nil && *req.PicJamaahID > 0 && berangkatTanggal.Valid {
		var picTanggalLahir sql.NullString
		_ = tx.QueryRowContext(ctx, `SELECT DATE_FORMAT(tanggal_lahir, '%Y-%m-%d') FROM jamaah WHERE id = ?`, *req.PicJamaahID).Scan(&picTanggalLahir)
		if picTanggalLahir.Valid {
			eligible, _ := isInfantEligible(&picTanggalLahir.String, &berangkatTanggal.String)
			if eligible {
				return nil, bizErr("PIC (Kontak Utama) tidak boleh berstatus infant")
			}
		}
	}

	const qBooking = `INSERT INTO bookings (id_booking, schedule_id, pic_jamaah_id, status, is_seat_blocked, created_by)
		VALUES (NULL, ?, ?, 'draft', FALSE, ?)`

	res, err := tx.ExecContext(ctx, qBooking, req.ScheduleID, req.PicJamaahID, createdBy)
	if err != nil {
		return nil, fmt.Errorf("booking.CreateDraft insert header: %w", err)
	}

	bookingID, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("booking.CreateDraft LastInsertId: %w", err)
	}

	const qPax = `INSERT INTO booking_pax (booking_id, jamaah_id, pax_type, room_type, harga_pax, counts_for_seat, pax_status)
		VALUES (?, ?, ?, ?, ?, ?, 'aktif')`

	for _, p := range req.Pax {
		if p.JamaahID == 0 {
			continue
		}

		var hargaPax float64
		var countsForSeat bool
		var roomTypeVal *string

		if p.PaxType == "infant" {
			if hargaInfant.Valid {
				hargaPax = hargaInfant.Float64
			}
			countsForSeat = false
			roomTypeVal = nil
		} else {
			countsForSeat = true
			if p.RoomType != nil && *p.RoomType != "" {
				rt := *p.RoomType
				roomTypeVal = &rt
				switch rt {
				case "Quad":
					hargaPax = hargaQuad
				case "Triple":
					hargaPax = hargaTriple
				case "Double":
					hargaPax = hargaDouble
				}
			}
		}

		paxType := p.PaxType
		if paxType == "" {
			paxType = "reguler"
		}

		_, err = tx.ExecContext(ctx, qPax, bookingID, p.JamaahID, paxType, roomTypeVal, hargaPax, countsForSeat)
		if err != nil {
			return nil, fmt.Errorf("booking.CreateDraft insert pax: %w", err)
		}
	}

	if err := r.recalculateTotalTx(ctx, tx, bookingID); err != nil {
		return nil, fmt.Errorf("booking.CreateDraft recalc: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.CreateDraft commit: %w", err)
	}

	return r.GetByID(ctx, bookingID, nil)
}

// UpdateDraftBooking memperbarui booking yang berstatus 'draft'.
func (r *Repository) UpdateDraftBooking(ctx context.Context, bookingID int64, req *CreateDraftBookingRequest) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.UpdateDraft tx: %w", err)
	}
	defer tx.Rollback()

	var status string
	err = tx.QueryRowContext(ctx, `SELECT status FROM bookings WHERE id = ? FOR UPDATE`, bookingID).Scan(&status)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("booking.UpdateDraft get status: %w", err)
	}
	if status != "draft" {
		return nil, bizErr("hanya booking berstatus draft yang dapat diubah")
	}

	// Validasi duplikasi jamaah dalam draft payload
	seenJamaah := make(map[int64]bool)
	for _, p := range req.Pax {
		if p.JamaahID == 0 {
			continue
		}
		if seenJamaah[p.JamaahID] {
			var namaLengkap string
			_ = tx.QueryRowContext(ctx, `SELECT nama_lengkap FROM jamaah WHERE id = ?`, p.JamaahID).Scan(&namaLengkap)
			if namaLengkap == "" {
				namaLengkap = fmt.Sprintf("ID %d", p.JamaahID)
			}
			return nil, bizErr("Jamaah %s didaftarkan lebih dari satu kali dalam booking ini", namaLengkap)
		}
		seenJamaah[p.JamaahID] = true
	}

	var hargaQuad, hargaTriple, hargaDouble float64
	var hargaInfant sql.NullFloat64
	var berangkatTanggal sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT harga_quad, harga_triple, harga_double, harga_infant, DATE_FORMAT(berangkat_tanggal, '%Y-%m-%d') 
		FROM schedules WHERE id = ?`, req.ScheduleID).
		Scan(&hargaQuad, &hargaTriple, &hargaDouble, &hargaInfant, &berangkatTanggal)
	if err != nil {
		return nil, fmt.Errorf("booking.UpdateDraft find schedule: %w", err)
	}

	// Validasi PIC bukan infant jika tanggal lahir & tanggal berangkat ada
	if req.PicJamaahID != nil && *req.PicJamaahID > 0 && berangkatTanggal.Valid {
		var picTanggalLahir sql.NullString
		_ = tx.QueryRowContext(ctx, `SELECT DATE_FORMAT(tanggal_lahir, '%Y-%m-%d') FROM jamaah WHERE id = ?`, *req.PicJamaahID).Scan(&picTanggalLahir)
		if picTanggalLahir.Valid {
			eligible, _ := isInfantEligible(&picTanggalLahir.String, &berangkatTanggal.String)
			if eligible {
				return nil, bizErr("PIC (Kontak Utama) tidak boleh berstatus infant")
			}
		}
	}

	_, err = tx.ExecContext(ctx, `UPDATE bookings SET schedule_id = ?, pic_jamaah_id = ? WHERE id = ?`,
		req.ScheduleID, req.PicJamaahID, bookingID)
	if err != nil {
		return nil, fmt.Errorf("booking.UpdateDraft update header: %w", err)
	}

	_, err = tx.ExecContext(ctx, `DELETE FROM booking_pax WHERE booking_id = ?`, bookingID)
	if err != nil {
		return nil, fmt.Errorf("booking.UpdateDraft delete pax: %w", err)
	}

	const qPax = `INSERT INTO booking_pax (booking_id, jamaah_id, pax_type, room_type, harga_pax, counts_for_seat, pax_status)
		VALUES (?, ?, ?, ?, ?, ?, 'aktif')`

	for _, p := range req.Pax {
		if p.JamaahID == 0 {
			continue
		}

		var hargaPax float64
		var countsForSeat bool
		var roomTypeVal *string

		if p.PaxType == "infant" {
			if hargaInfant.Valid {
				hargaPax = hargaInfant.Float64
			}
			countsForSeat = false
			roomTypeVal = nil
		} else {
			countsForSeat = true
			if p.RoomType != nil && *p.RoomType != "" {
				rt := *p.RoomType
				roomTypeVal = &rt
				switch rt {
				case "Quad":
					hargaPax = hargaQuad
				case "Triple":
					hargaPax = hargaTriple
				case "Double":
					hargaPax = hargaDouble
				}
			}
		}

		paxType := p.PaxType
		if paxType == "" {
			paxType = "reguler"
		}

		_, err = tx.ExecContext(ctx, qPax, bookingID, p.JamaahID, paxType, roomTypeVal, hargaPax, countsForSeat)
		if err != nil {
			return nil, fmt.Errorf("booking.UpdateDraft insert pax: %w", err)
		}
	}

	if err := r.recalculateTotalTx(ctx, tx, bookingID); err != nil {
		return nil, fmt.Errorf("booking.UpdateDraft recalc: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.UpdateDraft commit: %w", err)
	}

	return r.GetByID(ctx, bookingID, nil)
}

// FinalizeBooking mengubah booking draft menjadi booking resmi ('baru') dengan row-lock, kuota validasi, pengurangan seat_sisa, dan generate id_booking.
// hargaPaxSaatIniTx menyamakan harga tiap pax aktif dengan harga paket saat ini (audit menu Paket S-05).
// Draft belum mengikat harga: harga yang berlaku adalah harga paket saat booking difinalisasi, bukan saat
// draft dibuat. Dipanggil setelah baris jadwal dikunci.
func hargaPaxSaatIniTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	const hargaSekarang = `CASE
		WHEN bp.pax_type = 'infant' THEN s.harga_infant
		WHEN LOWER(bp.room_type) = 'quad' THEN s.harga_quad
		WHEN LOWER(bp.room_type) = 'triple' THEN s.harga_triple
		WHEN LOWER(bp.room_type) = 'double' THEN s.harga_double
	END`
	var tanpaHarga sql.NullString
	if err := tx.QueryRowContext(ctx, `
		SELECT MIN(j.nama_lengkap)
		FROM booking_pax bp
		JOIN bookings b ON b.id = bp.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		JOIN jamaah j ON j.id = bp.jamaah_id
		WHERE bp.booking_id = ? AND bp.pax_status = 'aktif' AND `+hargaSekarang+` IS NULL`, bookingID).Scan(&tanpaHarga); err != nil {
		return fmt.Errorf("booking.Finalize cek harga pax: %w", err)
	}
	if tanpaHarga.Valid {
		return bizErr("Harga untuk jamaah %s belum tersedia di paket (harga bayi atau tipe kamar). Lengkapi harga paket terlebih dahulu.", tanpaHarga.String)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE booking_pax bp
		JOIN bookings b ON b.id = bp.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		SET bp.harga_pax = `+hargaSekarang+`
		WHERE bp.booking_id = ? AND bp.pax_status = 'aktif'`, bookingID); err != nil {
		return fmt.Errorf("booking.Finalize harga pax saat ini: %w", err)
	}
	return nil
}

func (r *Repository) FinalizeBooking(ctx context.Context, bookingID int64, bolehDiskonBesar bool) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.Finalize tx: %w", err)
	}
	defer tx.Rollback()
	err = r.finalizeBookingTx(ctx, tx, bookingID, bolehDiskonBesar)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.Finalize commit: %w", err)
	}
	return r.GetByID(ctx, bookingID, nil)
}

// finalizeBookingTx menjalankan FinalizeBooking di dalam transaksi pemanggil.
func (r *Repository) finalizeBookingTx(ctx context.Context, tx *sql.Tx, bookingID int64, bolehDiskonBesar bool) error {
	var err error

	var status string
	var scheduleID int64
	var picJamaahID sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT status, schedule_id, pic_jamaah_id FROM bookings WHERE id = ? FOR UPDATE`, bookingID).
		Scan(&status, &scheduleID, &picJamaahID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("booking.Finalize get booking: %w", err)
	}

	// Kunci baris jadwal sebelum baca biasa pertama di transaksi ini. Pada REPEATABLE READ, baca biasa
	// pertama membekukan snapshot; bila kunci jadwal baru diambil sesudahnya, cek jamaah ganda di bawah
	// membaca keadaan sebelum booking paralel commit dan meloloskan jamaah yang sama di dua booking.
	var jadwalTerkunci int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM schedules WHERE id = ? FOR UPDATE`, scheduleID).Scan(&jadwalTerkunci); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("booking.Finalize kunci jadwal: %w", err)
	}

	if status != "draft" {
		return bizErr("booking bukan berstatus draft (status saat ini: %s)", status)
	}

	if !picJamaahID.Valid || picJamaahID.Int64 == 0 {
		return bizErr("Kontak Utama (PIC) wajib dipilih sebelum finalisasi booking")
	}

	var activeRegularPax int
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM booking_pax 
		WHERE booking_id = ? AND counts_for_seat = TRUE AND pax_status = 'aktif'`, bookingID).Scan(&activeRegularPax)
	if err != nil {
		return fmt.Errorf("booking.Finalize count regular pax: %w", err)
	}

	if activeRegularPax == 0 {
		var totalPax int
		_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM booking_pax WHERE booking_id = ? AND pax_status = 'aktif'`, bookingID).Scan(&totalPax)
		if totalPax == 0 {
			return bizErr("Minimal 1 jamaah reguler wajib didaftarkan dalam booking")
		}
		return bizErr("Booking harus memiliki minimal 1 pax reguler (tidak boleh hanya infant)")
	}

	if err := wajibNIKPaxRegulerTx(ctx, tx, bookingID); err != nil {
		return err
	}

	// Validasi PIC bukan infant
	if picJamaahID.Valid && picJamaahID.Int64 > 0 {
		var picTanggalLahir, picBerangkatTanggal sql.NullString
		err := tx.QueryRowContext(ctx, `
			SELECT DATE_FORMAT(j.tanggal_lahir, '%Y-%m-%d'), DATE_FORMAT(s.berangkat_tanggal, '%Y-%m-%d')
			FROM jamaah j, schedules s
			WHERE j.id = ? AND s.id = ?`, picJamaahID.Int64, scheduleID).Scan(&picTanggalLahir, &picBerangkatTanggal)
		if err == nil && picTanggalLahir.Valid && picBerangkatTanggal.Valid {
			eligible, _ := isInfantEligible(&picTanggalLahir.String, &picBerangkatTanggal.String)
			if eligible {
				return bizErr("PIC (Kontak Utama) tidak boleh berstatus infant")
			}
		}
	}

	// Validasi kelengkapan tanggal lahir, duplikasi, & umur infant untuk semua pax aktif
	paxRows, err := tx.QueryContext(ctx, `
		SELECT j.id, j.nama_lengkap, DATE_FORMAT(j.tanggal_lahir, '%Y-%m-%d'), bp.pax_type, DATE_FORMAT(s.berangkat_tanggal, '%Y-%m-%d')
		FROM booking_pax bp
		JOIN jamaah j ON j.id = bp.jamaah_id
		JOIN bookings b ON b.id = bp.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		WHERE bp.booking_id = ? AND bp.pax_status = 'aktif'`, bookingID)
	if err != nil {
		return fmt.Errorf("booking.Finalize check pax data: %w", err)
	}
	defer paxRows.Close()

	seenFinalizeJamaah := make(map[int64]bool)
	for paxRows.Next() {
		var jamaahID int64
		var namaLengkap, paxType string
		var tanggalLahir, berangkatTanggal sql.NullString
		if err := paxRows.Scan(&jamaahID, &namaLengkap, &tanggalLahir, &paxType, &berangkatTanggal); err != nil {
			return fmt.Errorf("booking.Finalize scan pax data: %w", err)
		}
		if seenFinalizeJamaah[jamaahID] {
			return bizErr("Jamaah %s didaftarkan lebih dari satu kali dalam booking ini", namaLengkap)
		}
		seenFinalizeJamaah[jamaahID] = true

		if !tanggalLahir.Valid || strings.TrimSpace(tanggalLahir.String) == "" {
			return bizErr("Jamaah %s belum memiliki tanggal lahir. Lengkapi data jamaah terlebih dahulu sebelum booking dapat diproses.", namaLengkap)
		}
		if paxType == "infant" && berangkatTanggal.Valid {
			eligible, _ := isInfantEligible(&tanggalLahir.String, &berangkatTanggal.String)
			if !eligible {
				return bizErr("Jamaah %s berusia 2 tahun atau lebih pada tanggal keberangkatan, harus didaftarkan sebagai pax reguler", namaLengkap)
			}
		}
		if paxType == "reguler" && berangkatTanggal.Valid {
			if infant, _ := isInfantEligible(&tanggalLahir.String, &berangkatTanggal.String); infant {
				return bizErr("Jamaah %s berusia di bawah 2 tahun pada tanggal keberangkatan, harus didaftarkan sebagai infant", namaLengkap)
			}
		}
	}
	if err := paxRows.Err(); err != nil {
		return fmt.Errorf("booking.Finalize paxRows err: %w", err)
	}

	// 1. Lock schedule row
	var brandID int64
	var seatSisa int
	var scheduleStatus string
	var scheduleBerangkat sql.NullString
	err = tx.QueryRowContext(ctx, `
		SELECT brand_id, seat_sisa, status, DATE_FORMAT(berangkat_tanggal, '%Y-%m-%d') FROM schedules WHERE id = ? FOR UPDATE`, scheduleID).
		Scan(&brandID, &seatSisa, &scheduleStatus, &scheduleBerangkat)
	if err != nil {
		return fmt.Errorf("booking.Finalize lock schedule: %w", err)
	}
	if reason := shared.ScheduleClosedReason(scheduleStatus, scheduleBerangkat.String, shared.TodayWIB()); reason != "" {
		return bizErr("Booking tidak dapat difinalisasi: %s", reason)
	}

	finalizeJamaahIDs := make([]int64, 0, len(seenFinalizeJamaah))
	for id := range seenFinalizeJamaah {
		finalizeJamaahIDs = append(finalizeJamaahIDs, id)
	}
	if err := ensureJamaahFreeOnSchedule(ctx, tx, scheduleID, bookingID, finalizeJamaahIDs); err != nil {
		return err
	}

	// 2. Cek kuota kursi
	if seatSisa < activeRegularPax {
		return &ErrSeatNotEnough{
			Message: fmt.Sprintf("Kuota seat tidak mencukupi, sisa %d seat", seatSisa),
		}
	}

	// 3. Decrement seat_sisa
	_, err = tx.ExecContext(ctx, `UPDATE schedules SET seat_sisa = seat_sisa - ? WHERE id = ?`, activeRegularPax, scheduleID)
	if err != nil {
		return fmt.Errorf("booking.Finalize decrement seat: %w", err)
	}

	// 4. Generate id_booking
	idBooking, err := r.GenerateIDBooking(ctx, tx, brandID)
	if err != nil {
		return err
	}

	// 5. Update status ke 'baru' dan is_seat_blocked = true
	_, err = tx.ExecContext(ctx, `
		UPDATE bookings SET id_booking = ?, status = 'baru', is_seat_blocked = TRUE, seat_count = ?,
			dp_per_pax = (`+sqlEffectiveDP+`) WHERE id = ?`,
		idBooking, activeRegularPax, scheduleID, bookingID)
	if err != nil {
		return fmt.Errorf("booking.Finalize update booking: %w", err)
	}
	if err := komisi.SnapshotNominal(ctx, tx, bookingID); err != nil {
		return fmt.Errorf("booking.Finalize snapshot komisi: %w", err)
	}
	if err := shared.SnapshotKetentuanBayar(ctx, tx, bookingID); err != nil {
		return err
	}

	if err := hargaPaxSaatIniTx(ctx, tx, bookingID); err != nil {
		return err
	}

	if err := r.recalculateTotalTx(ctx, tx, bookingID); err != nil {
		return fmt.Errorf("booking.Finalize recalc: %w", err)
	}

	if err := agen.IkatRombonganBooking(ctx, tx, bookingID); err != nil {
		return fmt.Errorf("booking.Finalize kaitan agen: %w", err)
	}
	if err := shared.GugurkanKlaimPembuatBooking(ctx, tx, bookingID); err != nil {
		return fmt.Errorf("booking.Finalize: %w", err)
	}
	// Harga pax baru saja ditetapkan dari harga jadwal saat ini. Diskon yang ditambahkan selagi draft
	// diperiksa terhadap harga itu, supaya draft tidak menjadi jalan melewati batas diskon.
	if err := cekBatasDiskonSetelahHargaTurunTx(ctx, tx, bookingID, math.Inf(1), bolehDiskonBesar); err != nil {
		return err
	}

	return nil
}

// ─── Cancel Pax ───────────────────────────────────────────────────────────────

// paxAktifBerperlengkapanTx: id pax aktif sebuah booking yang perlengkapannya sudah diberikan.
func paxAktifBerperlengkapanTx(ctx context.Context, tx *sql.Tx, bookingID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id FROM booking_pax WHERE booking_id = ? AND pax_status = 'aktif' AND perlengkapan_status = 'sudah_diberikan'`, bookingID)
	if err != nil {
		return nil, fmt.Errorf("booking: cari pax berperlengkapan: %w", err)
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("booking: baca pax berperlengkapan: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("booking: baca pax berperlengkapan: %w", err)
	}
	return ids, nil
}

// sqlResetPerlengkapanPax: isian SET yang mengosongkan seluruh jejak perlengkapan pax yang dibatalkan.
const sqlResetPerlengkapanPax = `perlengkapan_status = 'belum_diberikan', perlengkapan_tanggal = NULL, perlengkapan_metode = NULL, perlengkapan_diajukan_at = NULL, perlengkapan_diajukan_oleh = NULL, perlengkapan_diserahkan_at = NULL, perlengkapan_diserahkan_oleh = NULL, perlengkapan_diserahkan_nama = NULL, perlengkapan_diterima_at = NULL, perlengkapan_diterima_oleh = NULL`

// returPerlengkapanPaxTx menghapus log perlengkapan satu pax. kembalikanStok: stok brand dikembalikan lebih
// dulu (hanya untuk booking yang belum dibayar: baru atau draft).
func returPerlengkapanPaxTx(ctx context.Context, tx *sql.Tx, brandID, paxID int64, kembalikanStok bool) error {
	type logRow struct {
		itemID uint64
		qty    int
	}
	rows, err := tx.QueryContext(ctx, `SELECT perlengkapan_item_id, qty FROM booking_pax_perlengkapan_logs WHERE booking_pax_id = ? FOR UPDATE`, paxID)
	if err != nil {
		return fmt.Errorf("booking: baca log perlengkapan pax %d: %w", paxID, err)
	}
	var logs []logRow
	for rows.Next() {
		var l logRow
		if err := rows.Scan(&l.itemID, &l.qty); err != nil {
			rows.Close()
			return fmt.Errorf("booking: baca log perlengkapan pax %d: %w", paxID, err)
		}
		logs = append(logs, l)
	}
	errRows := rows.Err()
	rows.Close()
	if errRows != nil {
		return fmt.Errorf("booking: baca log perlengkapan pax %d: %w", paxID, errRows)
	}
	if kembalikanStok {
		for _, l := range logs {
			if err := perlengkapan.ApplyBrandDelta(ctx, tx, uint64(brandID), l.itemID, l.qty, "retur", "booking_pax", uint64(paxID), 0); err != nil {
				return fmt.Errorf("booking: kembalikan stok perlengkapan pax %d: %w", paxID, err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM booking_pax_perlengkapan_logs WHERE booking_pax_id = ?`, paxID); err != nil {
		return fmt.Errorf("booking: hapus log perlengkapan pax %d: %w", paxID, err)
	}
	return nil
}

// CancelPax membatalkan status satu pax pada booking dan mengembalikan kuota kursi jika eligible.
func (r *Repository) CancelPax(ctx context.Context, bookingID int64, paxID int64, brandID *int64, bolehDiskonBesar bool) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.CancelPax tx: %w", err)
	}
	defer tx.Rollback()
	err = r.cancelPaxTx(ctx, tx, bookingID, paxID, brandID, bolehDiskonBesar)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.CancelPax commit: %w", err)
	}
	return r.GetByID(ctx, bookingID, brandID)
}

// cancelPaxTx menjalankan CancelPax di dalam transaksi pemanggil.
func (r *Repository) cancelPaxTx(ctx context.Context, tx *sql.Tx, bookingID int64, paxID int64, brandID *int64, bolehDiskonBesar bool) error {
	var err error

	// 1. Verify booking & brand
	var scheduleID int64
	var scheduleBrandID int64
	var isSeatBlocked bool
	var bookingStatus string
	var currentPIC int64
	err = tx.QueryRowContext(ctx, `
		SELECT b.schedule_id, s.brand_id, b.is_seat_blocked, b.status, b.pic_jamaah_id
		FROM bookings b
		JOIN schedules s ON s.id = b.schedule_id
		WHERE b.id = ? FOR UPDATE`, bookingID).Scan(&scheduleID, &scheduleBrandID, &isSeatBlocked, &bookingStatus, &currentPIC)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("booking.CancelPax verify booking: %w", err)
	}
	if brandID != nil && *brandID != scheduleBrandID {
		return ErrNotFound
	}

	// 2. Lock and get pax status
	var paxStatus, perlengkapanStatus, paxType string
	var countsForSeat bool
	var paxJamaahID int64
	err = tx.QueryRowContext(ctx, `
		SELECT pax_status, counts_for_seat, perlengkapan_status, jamaah_id, pax_type
		FROM booking_pax
		WHERE id = ? AND booking_id = ? FOR UPDATE`, paxID, bookingID).Scan(&paxStatus, &countsForSeat, &perlengkapanStatus, &paxJamaahID, &paxType)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("booking.CancelPax get pax: %w", err)
	}
	if paxStatus == "batal" {
		return ErrPaxAlreadyCancelled
	}
	if bookingStatus == "draft" {
		return errDraftTidakDibatalkan
	}

	hargaSebelum, err := jumlahHargaPaxTx(ctx, tx, bookingID)
	if err != nil {
		return err
	}

	// 2.5 Handle Perlengkapan
	if perlengkapanStatus == "sudah_diberikan" {
		if err := returPerlengkapanPaxTx(ctx, tx, scheduleBrandID, paxID, bookingStatus == "baru" || bookingStatus == "draft"); err != nil {
			return err
		}
	}

	// 3. Update status pax
	if bookingStatus == "baru" || bookingStatus == "draft" {
		_, err = tx.ExecContext(ctx, `UPDATE booking_pax SET pax_status = 'batal', harga_pax = 0, `+sqlResetPerlengkapanPax+` WHERE id = ?`, paxID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE booking_pax SET pax_status = 'batal', `+sqlResetPerlengkapanPax+` WHERE id = ?`, paxID)
	}
	if err != nil {
		return fmt.Errorf("booking.CancelPax update status: %w", err)
	}

	// 4. Restore seat if counts_for_seat is true and seat was blocked
	if countsForSeat && isSeatBlocked {
		if err = shared.RestoreSeats(ctx, tx, scheduleID, 1); err != nil {
			return fmt.Errorf("booking.CancelPax restore seat: %w", err)
		}
	}

	// 5. Cek active pax & PIC Transfer
	var activeAdultChildCount int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM booking_pax WHERE booking_id = ? AND pax_status = 'aktif' AND pax_type != 'infant'`, bookingID).Scan(&activeAdultChildCount)
	if err != nil {
		return fmt.Errorf("booking.CancelPax check active count: %w", err)
	}

	if activeAdultChildCount > 0 {
		if paxJamaahID == currentPIC {
			var newPICJamaahID int64
			err = tx.QueryRowContext(ctx, `SELECT jamaah_id FROM booking_pax WHERE booking_id = ? AND pax_status = 'aktif' AND pax_type != 'infant' ORDER BY created_at ASC LIMIT 1`, bookingID).Scan(&newPICJamaahID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("booking.CancelPax cari PIC baru: %w", err)
			}
			if err == nil {
				_, err = tx.ExecContext(ctx, `UPDATE bookings SET pic_jamaah_id = ? WHERE id = ?`, newPICJamaahID, bookingID)
				if err != nil {
					return fmt.Errorf("booking.CancelPax transfer PIC: %w", err)
				}
			}
		}
	} else {
		// Tidak ada pax reguler tersisa: pax yang masih aktif (bayi) ikut dibatalkan bersama bookingnya.
		// Setiap langkah wajib berhasil; kegagalan di tengah membatalkan seluruh transaksi, supaya tidak ada
		// booking batal yang paxnya masih aktif atau stok perlengkapan yang tidak kembali.
		kembalikanStok := bookingStatus == "baru" || bookingStatus == "draft"
		sisaPax, err := paxAktifBerperlengkapanTx(ctx, tx, bookingID)
		if err != nil {
			return err
		}
		for _, sisaID := range sisaPax {
			if err := returPerlengkapanPaxTx(ctx, tx, scheduleBrandID, sisaID, kembalikanStok); err != nil {
				return err
			}
		}
		qBatalSisa := `UPDATE booking_pax SET pax_status = 'batal', ` + sqlResetPerlengkapanPax + ` WHERE booking_id = ? AND pax_status = 'aktif'`
		if kembalikanStok {
			qBatalSisa = `UPDATE booking_pax SET pax_status = 'batal', harga_pax = 0, ` + sqlResetPerlengkapanPax + ` WHERE booking_id = ? AND pax_status = 'aktif'`
		}
		if _, err := tx.ExecContext(ctx, qBatalSisa, bookingID); err != nil {
			return fmt.Errorf("booking.CancelPax batalkan pax tersisa: %w", err)
		}

		_, err = tx.ExecContext(ctx, `UPDATE bookings SET status = 'batal', is_seat_blocked = FALSE WHERE id = ?`, bookingID)
		if err != nil {
			return fmt.Errorf("booking.CancelPax cancel booking: %w", err)
		}
	}

	// 5.5 Jaga invariant seat_count = pax reguler aktif, agar blokir ulang dan
	// worker hold memakai jumlah kursi yang benar setelah pax dibatalkan.
	if _, err := tx.ExecContext(ctx, `
		UPDATE bookings SET seat_count = (
			SELECT COUNT(*) FROM booking_pax
			WHERE booking_id = ? AND counts_for_seat = TRUE AND pax_status = 'aktif'
		) WHERE id = ?`, bookingID, bookingID); err != nil {
		return fmt.Errorf("booking.CancelPax sync seat_count: %w", err)
	}

	// Booking yang tetap berjalan: pembatalan pax tidak boleh membuat diskon melewati batas. Booking yang
	// ikut batal (tidak ada pax reguler tersisa) tidak punya tagihan, jadi dikecualikan.
	if activeAdultChildCount > 0 {
		if err := cekBatasDiskonSetelahHargaTurunTx(ctx, tx, bookingID, hargaSebelum, bolehDiskonBesar); err != nil {
			return err
		}
	}

	// 6. Recalculate total harga (karena sudah mengubah status/harga_pax)
	if err := r.recalculateTotalTx(ctx, tx, bookingID); err != nil {
		return fmt.Errorf("booking.CancelPax recalc: %w", err)
	}
	// Booking 'baru' bisa sudah menerima pembayaran di bawah DP. Harga pax yang dinolkan tidak boleh
	// membuat tagihan lebih kecil dari uang masuk; tanpa ini booking jadi lunas dengan kelebihan bayar.
	if activeAdultChildCount > 0 {
		if err := wajibTotalDiAtasNolTx(ctx, tx, bookingID); err != nil {
			return err
		}
		if err := ensureTotalCoversPaidTx(ctx, tx, bookingID); err != nil {
			return err
		}
	}

	// 7. Commit
	return nil
}

// ─── Update Pax Room Type ─────────────────────────────────────────────────────

// UpdatePaxRoomType mengubah tipe kamar satu pax dan memperbarui total_harga booking secara otomatis.
func (r *Repository) UpdatePaxRoomType(ctx context.Context, bookingID int64, paxID int64, newRoomType string, brandID *int64, bolehDiskonBesar bool) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.UpdatePaxRoomType tx: %w", err)
	}
	defer tx.Rollback()

	// 1. Verify booking & brand
	var scheduleID int64
	var scheduleBrandID int64
	var bookingStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT b.schedule_id, s.brand_id, b.status
		FROM bookings b
		JOIN schedules s ON s.id = b.schedule_id
		WHERE b.id = ? FOR UPDATE`, bookingID).Scan(&scheduleID, &scheduleBrandID, &bookingStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("booking.UpdatePaxRoomType verify booking: %w", err)
	}
	if brandID != nil && *brandID != scheduleBrandID {
		return nil, ErrNotFound
	}
	if bookingStatus == "batal" {
		return nil, ErrBookingBatal
	}

	// 2. Lock and verify pax
	var paxType, paxStatus string
	err = tx.QueryRowContext(ctx, `
		SELECT pax_type, pax_status
		FROM booking_pax
		WHERE id = ? AND booking_id = ? FOR UPDATE`, paxID, bookingID).Scan(&paxType, &paxStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("booking.UpdatePaxRoomType get pax: %w", err)
	}
	if paxType == "infant" {
		return nil, ErrCannotChangeInfantRoom
	}
	if paxStatus == "batal" {
		return nil, ErrCannotChangeCancelledPaxRoom
	}

	// 3. Lookup new price from schedule
	var col string
	switch newRoomType {
	case "Quad":
		col = "harga_quad"
	case "Triple":
		col = "harga_triple"
	case "Double":
		col = "harga_double"
	default:
		return nil, bizErr("room_type tidak valid: %s", newRoomType)
	}

	var newHarga float64
	qPrice := fmt.Sprintf("SELECT %s FROM schedules WHERE id = ?", col)
	if err := tx.QueryRowContext(ctx, qPrice, scheduleID).Scan(&newHarga); err != nil {
		return nil, fmt.Errorf("booking.UpdatePaxRoomType lookup price: %w", err)
	}

	hargaSebelum, err := jumlahHargaPaxTx(ctx, tx, bookingID)
	if err != nil {
		return nil, err
	}

	// 4. Update booking_pax
	_, err = tx.ExecContext(ctx, `UPDATE booking_pax SET room_type = ?, harga_pax = ? WHERE id = ?`, newRoomType, newHarga, paxID)
	if err != nil {
		return nil, fmt.Errorf("booking.UpdatePaxRoomType update pax: %w", err)
	}
	// Pindah ke kamar yang lebih murah tidak boleh membuat diskon melewati batas.
	if err := cekBatasDiskonSetelahHargaTurunTx(ctx, tx, bookingID, hargaSebelum, bolehDiskonBesar); err != nil {
		return nil, err
	}

	// 5. Recalculate total_harga
	if err := r.recalculateTotalTx(komisi.DenganSebabBatal(ctx, komisi.SebabGantiKamar), tx, bookingID); err != nil {
		return nil, fmt.Errorf("booking.UpdatePaxRoomType recalc: %w", err)
	}
	if err := ensureTotalCoversPaidTx(ctx, tx, bookingID); err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.UpdatePaxRoomType commit: %w", err)
	}

	return r.GetByID(ctx, bookingID, brandID)
}

// ─── UpdateBookingStatus ──────────────────────────────────────────────────────

// UpdateBookingStatus mengubah status booking + logika seat_sisa.
func (r *Repository) UpdateBookingStatus(ctx context.Context, bookingID int64, newStatus string) (*Booking, error) {
	return r.UpdateBookingStatusGuarded(ctx, bookingID, newStatus, nil)
}

// StatusGuard dijalankan di dalam transaksi SETELAH baris booking dikunci (FOR UPDATE); error
// darinya membatalkan perubahan. Dipakai pembatalan oleh pelanggan agar syarat (status, belum ada
// pembayaran) diperiksa ulang secara atomik (tanpa celah TOCTOU).
type StatusGuard func(ctx context.Context, tx *sql.Tx) error

// UpdateBookingStatusGuarded sama dengan UpdateBookingStatus dengan pemeriksaan tambahan guard.
func (r *Repository) UpdateBookingStatusGuarded(ctx context.Context, bookingID int64, newStatus string, guard StatusGuard) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.UpdateStatus tx: %w", err)
	}
	defer tx.Rollback()
	if err := updateBookingStatusTx(ctx, tx, bookingID, newStatus, guard); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.UpdateStatus commit: %w", err)
	}
	return r.GetByID(ctx, bookingID, nil)
}

func updateBookingStatusTx(ctx context.Context, tx *sql.Tx, bookingID int64, newStatus string, guard StatusGuard) error {
	// 1. Ambil booking existing (status lama + schedule_id)
	var oldStatus string
	var isSeatBlocked bool
	var scheduleID int64
	var seatCount int
	err := tx.QueryRowContext(ctx,
		`SELECT status, schedule_id, is_seat_blocked, seat_count FROM bookings WHERE id=? FOR UPDATE`, bookingID,
	).Scan(&oldStatus, &scheduleID, &isSeatBlocked, &seatCount)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("booking.UpdateStatus get old: %w", err)
	}
	if oldStatus == "draft" && newStatus == "batal" {
		return errDraftTidakDibatalkan
	}
	if guard != nil {
		if err := guard(ctx, tx); err != nil {
			return err
		}
	}

	// 2. Hitung jumlah pax reguler aktif
	var activeRegularPax int
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM booking_pax 
		WHERE booking_id = ? AND counts_for_seat = TRUE AND pax_status = 'aktif'`, bookingID).Scan(&activeRegularPax)
	if err != nil {
		return fmt.Errorf("booking.UpdateStatus count regular pax: %w", err)
	}

	// 3. Lock schedule row untuk cek/ubah seat_sisa
	var seatSisa int
	var scheduleBrandID int64
	err = tx.QueryRowContext(ctx,
		`SELECT seat_sisa, brand_id FROM schedules WHERE id=? FOR UPDATE`, scheduleID,
	).Scan(&seatSisa, &scheduleBrandID)
	if err != nil {
		return fmt.Errorf("booking.UpdateStatus lock schedule: %w", err)
	}

	// 4. Logic seat_sisa
	newIsLocked := lockedStatuses[newStatus]

	if newStatus == "batal" {
		if isSeatBlocked {
			seatsToRestore := activeRegularPax
			if seatsToRestore <= 0 {
				seatsToRestore = seatCount
			}
			if err = shared.RestoreSeats(ctx, tx, scheduleID, seatsToRestore); err != nil {
				return fmt.Errorf("booking.UpdateStatus restore seat: %w", err)
			}
			_, err = tx.ExecContext(ctx, `UPDATE bookings SET is_seat_blocked=FALSE,seat_hold_expires_at=NULL,seat_hold_key=NULL WHERE id=?`, bookingID)
			if err != nil {
				return fmt.Errorf("booking.UpdateStatus clear seat block: %w", err)
			}
		}
		// Pax ikut batal walau kursinya sudah dilepas lebih dulu (lepas blokir manual atau hold habis),
		// supaya booking batal tidak menyisakan pax aktif yang masih bisa diberi progress atau perlengkapan.
		// Perlengkapan pax aktif diperlakukan sama dengan batal per pax (audit T-06): log dihapus, stok brand
		// kembali hanya bila booking belum dibayar (baru atau draft).
		kembalikanStok := oldStatus == "baru" || oldStatus == "draft"
		paxBerperlengkapan, err := paxAktifBerperlengkapanTx(ctx, tx, bookingID)
		if err != nil {
			return err
		}
		for _, paxID := range paxBerperlengkapan {
			if err := returPerlengkapanPaxTx(ctx, tx, scheduleBrandID, paxID, kembalikanStok); err != nil {
				return err
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE booking_pax SET pax_status = 'batal', `+sqlResetPerlengkapanPax+` WHERE booking_id = ? AND pax_status = 'aktif'`, bookingID)
		if err != nil {
			return fmt.Errorf("booking.UpdateStatus cancel pax: %w", err)
		}
	} else if newIsLocked && oldStatus == "baru" && !isSeatBlocked {
		if seatSisa < activeRegularPax {
			return ErrSeatHabis
		}
		if activeRegularPax > 0 {
			_, err = tx.ExecContext(ctx,
				`UPDATE schedules SET seat_sisa = seat_sisa - ? WHERE id=?`, activeRegularPax, scheduleID)
			if err != nil {
				return fmt.Errorf("booking.UpdateStatus decrement seat: %w", err)
			}
			_, err = tx.ExecContext(ctx, `UPDATE bookings SET is_seat_blocked=TRUE WHERE id=?`, bookingID)
			if err != nil {
				return fmt.Errorf("booking.UpdateStatus mark seat block: %w", err)
			}
			if err = shared.SimpanSeatCountTx(ctx, tx, bookingID, activeRegularPax); err != nil {
				return fmt.Errorf("booking.UpdateStatus seat_count: %w", err)
			}
		}
	}
	// DP/Lunas mengubah hold sementara menjadi reservasi tanpa kedaluwarsa.
	if newIsLocked {
		if _, err = tx.ExecContext(ctx, `UPDATE bookings SET seat_hold_expires_at=NULL,seat_hold_key=NULL WHERE id=?`, bookingID); err != nil {
			return fmt.Errorf("booking.UpdateStatus clear seat expiry: %w", err)
		}
	}

	// 5. Update status booking
	_, err = tx.ExecContext(ctx,
		`UPDATE bookings SET status=? WHERE id=?`, newStatus, bookingID)
	if err != nil {
		return fmt.Errorf("booking.UpdateStatus update: %w", err)
	}

	return nil
}

// CancelSeatBlock melepaskan kursi tanpa mengubah status maupun data booking.
func (r *Repository) CancelSeatBlock(ctx context.Context, bookingID int64) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.CancelSeatBlock tx: %w", err)
	}
	defer tx.Rollback()
	if err := cancelSeatBlockTx(ctx, tx, bookingID); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.CancelSeatBlock commit: %w", err)
	}
	return r.GetByID(ctx, bookingID, nil)
}

// cancelSeatBlockTx menjalankan CancelSeatBlock di dalam transaksi pemanggil.
func cancelSeatBlockTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	var scheduleID int64
	var isBlocked bool
	var seatCount int
	var status string
	err := tx.QueryRowContext(ctx, `SELECT schedule_id, is_seat_blocked, seat_count, status FROM bookings WHERE id=? FOR UPDATE`, bookingID).Scan(&scheduleID, &isBlocked, &seatCount, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("booking.CancelSeatBlock find: %w", err)
	}
	if !isBlocked {
		return ErrSeatBelumDiblokir
	}
	// Seat terkonfirmasi: jamaah yang sudah membayar tidak boleh kehilangan seat tanpa pembatalan
	// (keputusan 11 November 2026). Pelepasan manual hanya untuk booking yang belum dibayar.
	if seatTerkonfirmasi(status) {
		return ErrSeatTerkonfirmasi
	}
	var activeRegularPax int
	err = tx.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM booking_pax
		WHERE booking_id = ? AND counts_for_seat = TRUE AND pax_status = 'aktif'`, bookingID).Scan(&activeRegularPax)
	if err != nil {
		return fmt.Errorf("booking.CancelSeatBlock count regular pax: %w", err)
	}

	seatsToRestore := activeRegularPax
	if seatsToRestore <= 0 {
		seatsToRestore = seatCount
	}

	if err = shared.RestoreSeats(ctx, tx, scheduleID, seatsToRestore); err != nil {
		return fmt.Errorf("booking.CancelSeatBlock restore seat: %w", err)
	}
	if _, err = tx.ExecContext(ctx, `UPDATE bookings SET is_seat_blocked=FALSE,seat_hold_expires_at=NULL,seat_hold_key=NULL WHERE id=?`, bookingID); err != nil {
		return fmt.Errorf("booking.CancelSeatBlock update: %w", err)
	}
	return nil
}

// BlockSeat menahan seluruh seat_count booking baru dengan idempotency key.
func (r *Repository) BlockSeat(ctx context.Context, bookingID int64, expiresAt *time.Time, idempotencyKey string) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.BlockSeat tx: %w", err)
	}
	defer tx.Rollback()
	if err := blockSeatTx(ctx, tx, bookingID, expiresAt, idempotencyKey); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.BlockSeat commit: %w", err)
	}
	return r.GetByID(ctx, bookingID, nil)
}

// blockSeatTx menjalankan BlockSeat di dalam transaksi pemanggil. Kunci ulang dengan
// idempotency key yang sama tidak mengubah apa pun.
func blockSeatTx(ctx context.Context, tx *sql.Tx, bookingID int64, expiresAt *time.Time, idempotencyKey string) error {
	var scheduleID int64
	var seatCount int
	var status string
	var isBlocked bool
	var existingKey sql.NullString
	err := tx.QueryRowContext(ctx,
		`SELECT schedule_id,seat_count,status,is_seat_blocked,seat_hold_key FROM bookings WHERE id=? FOR UPDATE`, bookingID,
	).Scan(&scheduleID, &seatCount, &status, &isBlocked, &existingKey)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("booking.BlockSeat find: %w", err)
	}
	// Booking berbayar yang kursinya pernah dilepas manual boleh dikunci ulang;
	// kuncinya permanen karena reservasi sudah dibayar (UI-02).
	if status != "baru" && status != "dp" && status != "booking_seat" && status != "lunas" {
		return ErrInvalidStatus
	}
	if status != "baru" {
		expiresAt = nil
	} else if expiresAt != nil {
		// Booking 'baru' yang sudah menerima pembayaran terkonfirmasi (di bawah DP) memegang seat tanpa
		// batas waktu, sama dengan aturan di sinkron status pembayaran.
		dibayar, err := adaPembayaranTerkonfirmasiTx(ctx, tx, bookingID)
		if err != nil {
			return err
		}
		if dibayar {
			expiresAt = nil
		}
	}
	if isBlocked {
		if !existingKey.Valid || existingKey.String != idempotencyKey {
			return ErrSeatSudahDiblokir
		}
		return nil
	}

	var seatRemaining int
	if err := tx.QueryRowContext(ctx, `SELECT seat_sisa FROM schedules WHERE id=? FOR UPDATE`, scheduleID).Scan(&seatRemaining); err != nil {
		return fmt.Errorf("booking.BlockSeat lock schedule: %w", err)
	}
	if seatRemaining < seatCount {
		return ErrSeatHabis
	}
	if _, err := tx.ExecContext(ctx, `UPDATE schedules SET seat_sisa=seat_sisa-? WHERE id=?`, seatCount, scheduleID); err != nil {
		return fmt.Errorf("booking.BlockSeat reserve: %w", err)
	}
	var expVal interface{}
	if expiresAt != nil {
		expVal = expiresAt.UTC()
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE bookings SET is_seat_blocked=TRUE,seat_hold_expires_at=?,seat_hold_key=? WHERE id=?`,
		expVal, idempotencyKey, bookingID,
	); err != nil {
		return fmt.Errorf("booking.BlockSeat update: %w", err)
	}
	return nil
}

// ─── Addons & Diskon ──────────────────────────────────────────────────────────

// lockNotBatalTx mengunci baris booking dan menolak perubahan tagihan/progress
// pada booking yang sudah dibatalkan (JB-06).
func lockNotBatalTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	var status string
	err := tx.QueryRowContext(ctx, `SELECT status FROM bookings WHERE id = ? FOR UPDATE`, bookingID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("booking.lockNotBatal: %w", err)
	}
	if status == "batal" {
		return ErrBookingBatal
	}
	return nil
}

// ensureTotalCoversPaidTx menolak perubahan yang membuat total tagihan lebih
// kecil dari pembayaran terkonfirmasi (JB-07). Dipanggil setelah recalculate
// di transaksi yang sama, sehingga penolakan membatalkan seluruh perubahan.
// wajibTotalDiAtasNolTx menolak perubahan yang membuat total booking Rp 0 (keputusan 2026-11-26): booking
// bertotal 0 tidak pernah lunas, komisi tidak tercatat, dan hold self-booking-nya dilepas.
func wajibTotalDiAtasNolTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	return totalDiAtasNolTx(ctx, tx, bookingID, "Diskon tidak boleh membuat total booking Rp 0.")
}

// totalDiAtasNolTx menolak total booking Rp 0 dengan pesan pesan.
func totalDiAtasNolTx(ctx context.Context, tx *sql.Tx, bookingID int64, pesan string) error {
	var total float64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(total_harga,0) FROM bookings WHERE id=?`, bookingID).Scan(&total); err != nil {
		return fmt.Errorf("booking: baca total %d: %w", bookingID, err)
	}
	if total <= 0 {
		return bizErr("%s", pesan)
	}
	return nil
}

// adaPembayaranTerkonfirmasiTx: booking sudah menerima uang (pembayaran confirmed).
func adaPembayaranTerkonfirmasiTx(ctx context.Context, tx *sql.Tx, bookingID int64) (bool, error) {
	var ada bool
	if err := tx.QueryRowContext(ctx,
		`SELECT EXISTS(SELECT 1 FROM payments WHERE booking_id=? AND status='confirmed')`, bookingID).Scan(&ada); err != nil {
		return false, fmt.Errorf("booking: cek pembayaran terkonfirmasi %d: %w", bookingID, err)
	}
	return ada, nil
}

func ensureTotalCoversPaidTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	var total, paid float64
	err := tx.QueryRowContext(ctx, `
		SELECT COALESCE(b.total_harga, 0),
		       (SELECT COALESCE(SUM(p.jumlah), 0) FROM payments p WHERE p.booking_id = b.id AND p.status = 'confirmed')
		FROM bookings b WHERE b.id = ?`, bookingID).Scan(&total, &paid)
	if err != nil {
		return fmt.Errorf("booking.ensureTotalCoversPaid: %w", err)
	}
	if total < paid {
		return bizErr("Total tidak boleh di bawah pembayaran %s.", formatRupiah(paid))
	}
	return nil
}

// formatRupiah menulis nominal untuk pesan pengguna, mis. 36000000 -> "Rp 36.000.000".
func formatRupiah(v float64) string {
	s := fmt.Sprintf("%.0f", v)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "Rp -" + b.String()
	}
	return "Rp " + b.String()
}

func (r *Repository) recalculateTotalTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	const q = `
		UPDATE bookings
		SET total_harga = GREATEST(0, (
			SELECT COALESCE(SUM(harga_pax), 0) FROM booking_pax WHERE booking_id = ?
		) + (
			SELECT COALESCE(SUM(nominal), 0) FROM booking_layanan WHERE booking_id = ?
		) - (
			SELECT COALESCE(SUM(nominal), 0) FROM booking_discounts WHERE booking_id = ?
		))
		WHERE id = ?`
	if _, err := tx.ExecContext(ctx, q, bookingID, bookingID, bookingID, bookingID); err != nil {
		return err
	}

	return payment.SyncBookingStatusTx(ctx, tx, bookingID)
}

// ListDiscounts mengambil daftar diskon untuk sebuah booking.
func (r *Repository) ListDiscounts(ctx context.Context, bookingID int64) ([]BookingDiscount, error) {
	const q = `SELECT id, booking_id, nama, nominal, created_at FROM booking_discounts WHERE booking_id=? ORDER BY id ASC`
	rows, err := r.db.QueryContext(ctx, q, bookingID)
	if err != nil {
		return nil, fmt.Errorf("booking.ListDiscounts: %w", err)
	}
	defer rows.Close()

	items := make([]BookingDiscount, 0)
	for rows.Next() {
		var a BookingDiscount
		if err := rows.Scan(&a.ID, &a.BookingID, &a.Nama, &a.Nominal, &a.CreatedAt); err != nil {
			return nil, fmt.Errorf("booking.ListDiscounts scan: %w", err)
		}
		items = append(items, a)
	}
	return items, rows.Err()
}

// BatasDiskonPersen: total diskon satu booking di atas persentase ini dari jumlah harga pax hanya boleh
// ditambahkan oleh pemegang izin booking.diskon.besar (audit 10 November 2026, T-02). Diskon besar bisa
// membuat booking lunas tanpa uang masuk, dan komisi yang tercatat saat lunas tidak dibalik.
const BatasDiskonPersen = 10

// melebihiBatasDiskon: apakah total diskon melewati BatasDiskonPersen dari jumlah harga pax.
func melebihiBatasDiskon(hargaPax, totalDiskon float64) bool {
	return totalDiskon*100 > hargaPax*BatasDiskonPersen
}

// seatTerkonfirmasi: booking yang sudah dibayar (dp, booking_seat, atau lunas) memegang seat secara tetap.
func seatTerkonfirmasi(status string) bool {
	return status == "dp" || status == "booking_seat" || status == "lunas"
}

// jumlahHargaPaxTx menjumlahkan harga_pax semua pax sebuah booking.
func jumlahHargaPaxTx(ctx context.Context, tx *sql.Tx, bookingID int64) (float64, error) {
	var harga float64
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(harga_pax), 0) FROM booking_pax WHERE booking_id = ?`, bookingID).Scan(&harga); err != nil {
		return 0, fmt.Errorf("booking: jumlah harga pax: %w", err)
	}
	return harga, nil
}

// cekBatasDiskonSetelahHargaTurunTx menolak perubahan yang menurunkan jumlah harga pax sampai total diskon
// melewati batas (keputusan 11 November 2026). Batas diskon dulu hanya diperiksa saat diskon ditambahkan,
// sehingga membatalkan pax atau pindah ke kamar lebih murah sesudahnya menaikkan persentase diskon tanpa
// pemeriksaan. hargaSebelum: jumlah harga pax sebelum perubahan; perubahan yang tidak menurunkan harga
// tidak diperiksa, supaya booking berdiskon besar yang sah tidak terkunci. Pemegang izin diskon besar lolos.
func cekBatasDiskonSetelahHargaTurunTx(ctx context.Context, tx *sql.Tx, bookingID int64, hargaSebelum float64, bolehDiskonBesar bool) error {
	if bolehDiskonBesar {
		return nil
	}
	var hargaPax, totalDiskon float64
	err := tx.QueryRowContext(ctx, `
		SELECT (SELECT COALESCE(SUM(harga_pax), 0) FROM booking_pax WHERE booking_id = ?),
		       (SELECT COALESCE(SUM(nominal), 0) FROM booking_discounts WHERE booking_id = ?)`, bookingID, bookingID).Scan(&hargaPax, &totalDiskon)
	if err != nil {
		return fmt.Errorf("booking.cekBatasDiskonSetelahHargaTurun: %w", err)
	}
	if hargaPax >= hargaSebelum || !melebihiBatasDiskon(hargaPax, totalDiskon) {
		return nil
	}
	return bizErr("total diskon (%s) akan melebihi batas %d%% dari harga (%s). Hapus atau kecilkan diskon lebih dulu, atau minta pengguna dengan izin diskon besar",
		formatRupiah(totalDiskon), BatasDiskonPersen, formatRupiah(hargaPax))
}

// cekBatasDiskonTx menolak total diskon di atas batas. Dipanggil setelah diskon baru disisipkan, di dalam
// transaksi yang sama, sehingga penolakan membatalkan penyisipan itu.
func cekBatasDiskonTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	var hargaPax, totalDiskon float64
	err := tx.QueryRowContext(ctx, `
		SELECT (SELECT COALESCE(SUM(harga_pax), 0) FROM booking_pax WHERE booking_id = ?),
		       (SELECT COALESCE(SUM(nominal), 0) FROM booking_discounts WHERE booking_id = ?)`, bookingID, bookingID).Scan(&hargaPax, &totalDiskon)
	if err != nil {
		return fmt.Errorf("booking.cekBatasDiskon: %w", err)
	}
	if melebihiBatasDiskon(hargaPax, totalDiskon) {
		return bizErr("total diskon (%s) melebihi batas %d%% dari harga (%s); diskon sebesar ini hanya dapat ditambahkan oleh pengguna dengan izin diskon besar",
			formatRupiah(totalDiskon), BatasDiskonPersen, formatRupiah(hargaPax))
	}
	return nil
}

// AddDiscount menambahkan diskon baru dan menghitung ulang total_harga.
// bolehDiskonBesar: pemanggil memegang izin booking.diskon.besar.
func (r *Repository) AddDiscount(ctx context.Context, bookingID int64, nama string, nominal float64, bolehDiskonBesar bool) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := lockNotBatalTx(ctx, tx, bookingID); err != nil {
		return err
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO booking_discounts (booking_id, nama, nominal) VALUES (?, ?, ?)`, bookingID, nama, nominal)
	if err != nil {
		return fmt.Errorf("booking.AddDiscount insert: %w", err)
	}
	if !bolehDiskonBesar {
		if err := cekBatasDiskonTx(ctx, tx, bookingID); err != nil {
			return err
		}
	}

	if err := r.recalculateTotalTx(ctx, tx, bookingID); err != nil {
		return fmt.Errorf("booking.AddDiscount recalc: %w", err)
	}
	if err := wajibTotalDiAtasNolTx(ctx, tx, bookingID); err != nil {
		return err
	}
	if err := ensureTotalCoversPaidTx(ctx, tx, bookingID); err != nil {
		return err
	}

	return tx.Commit()
}

// DeleteDiscount menghapus diskon dan menghitung ulang total_harga.
func (r *Repository) DeleteDiscount(ctx context.Context, bookingID int64, discountID int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := lockNotBatalTx(ctx, tx, bookingID); err != nil {
		return err
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM booking_discounts WHERE id=? AND booking_id=?`, discountID, bookingID)
	if err != nil {
		return fmt.Errorf("booking.DeleteDiscount delete: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}

	if err := r.recalculateTotalTx(komisi.DenganSebabBatal(ctx, komisi.SebabDiskonDihapus), tx, bookingID); err != nil {
		return fmt.Errorf("booking.DeleteDiscount recalc: %w", err)
	}

	return tx.Commit()
}

// ─── Layanan tambahan (SPEK-LAYANAN-TAMBAHAN-BOOKING-2026-11-27) ─────────────

// ListLayanan mengambil layanan tambahan sebuah booking beserta nama admin penambahnya.
func (r *Repository) ListLayanan(ctx context.Context, bookingID int64) ([]BookingLayanan, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT l.id, l.booking_id, l.nama, l.nominal, COALESCE(NULLIF(a.display_name,''), a.email, ''), l.created_at
		FROM booking_layanan l LEFT JOIN admin_users a ON a.id = l.dibuat_oleh
		WHERE l.booking_id = ? ORDER BY l.id ASC`, bookingID)
	if err != nil {
		return nil, fmt.Errorf("booking.ListLayanan: %w", err)
	}
	defer rows.Close()

	items := make([]BookingLayanan, 0)
	for rows.Next() {
		var l BookingLayanan
		if err := rows.Scan(&l.ID, &l.BookingID, &l.Nama, &l.Nominal, &l.DibuatOlehNama, &l.CreatedAt); err != nil {
			return nil, fmt.Errorf("booking.ListLayanan scan: %w", err)
		}
		items = append(items, l)
	}
	return items, rows.Err()
}

// AddLayanan menambahkan layanan ke booking dan menghitung ulang total. Booking lunas bisa turun ke DP;
// komisinya batal dan dicatat ulang saat lunas lagi (K25).
func (r *Repository) AddLayanan(ctx context.Context, bookingID int64, nama string, nominal float64, adminID int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.addLayananTx(ctx, tx, bookingID, nama, nominal, adminID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) addLayananTx(ctx context.Context, tx *sql.Tx, bookingID int64, nama string, nominal float64, adminID int64) error {
	if err := lockNotBatalTx(ctx, tx, bookingID); err != nil {
		return err
	}
	var dibuatOleh any
	if adminID > 0 {
		dibuatOleh = adminID
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO booking_layanan (booking_id, nama, nominal, dibuat_oleh) VALUES (?, ?, ?, ?)`,
		bookingID, nama, nominal, dibuatOleh); err != nil {
		return fmt.Errorf("booking.AddLayanan insert: %w", err)
	}
	if err := r.recalculateTotalTx(komisi.DenganSebabBatal(ctx, komisi.SebabLayananDitambah), tx, bookingID); err != nil {
		return fmt.Errorf("booking.AddLayanan recalc: %w", err)
	}
	return nil
}

// DeleteLayanan menghapus layanan dan menghitung ulang total. Ditolak bila total menjadi Rp 0 atau di
// bawah pembayaran terkonfirmasi; penolakan membatalkan seluruh perubahan.
func (r *Repository) DeleteLayanan(ctx context.Context, bookingID, layananID int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := r.deleteLayananTx(ctx, tx, bookingID, layananID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *Repository) deleteLayananTx(ctx context.Context, tx *sql.Tx, bookingID, layananID int64) error {
	if err := lockNotBatalTx(ctx, tx, bookingID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM booking_layanan WHERE id=? AND booking_id=?`, layananID, bookingID)
	if err != nil {
		return fmt.Errorf("booking.DeleteLayanan delete: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if err := r.recalculateTotalTx(ctx, tx, bookingID); err != nil {
		return fmt.Errorf("booking.DeleteLayanan recalc: %w", err)
	}
	if err := totalDiAtasNolTx(ctx, tx, bookingID, "Total booking tidak boleh Rp 0."); err != nil {
		return err
	}
	return ensureTotalCoversPaidTx(ctx, tx, bookingID)
}

// ─── Existence checks ─────────────────────────────────────────────────────────

// ScheduleExistsForBrand memeriksa apakah schedule_id ada.
func (r *Repository) ScheduleExistsForBrand(ctx context.Context, scheduleID int64, brandID *int64) (bool, error) {
	q := `SELECT COUNT(*) FROM schedules WHERE id=?`
	var args []interface{}
	args = append(args, scheduleID)
	if brandID != nil {
		q += " AND brand_id=?"
		args = append(args, *brandID)
	}
	var count int
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&count)
	return count > 0, err
}

// ScheduleBrandID mengembalikan brand pemilik paket.
func (r *Repository) ScheduleBrandID(ctx context.Context, scheduleID int64) (int64, error) {
	var brandID int64
	err := r.db.QueryRowContext(ctx, `SELECT brand_id FROM schedules WHERE id=?`, scheduleID).Scan(&brandID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("booking.ScheduleBrandID: %w", err)
	}
	return brandID, nil
}

// JamaahExistsForBrand memeriksa apakah jamaah_id ada.
func (r *Repository) JamaahExistsForBrand(ctx context.Context, jamaahID int64, brandID *int64) (bool, error) {
	q := `SELECT COUNT(*) FROM jamaah WHERE id=?`
	var args []interface{}
	args = append(args, jamaahID)
	if brandID != nil {
		q += " AND brand_id=?"
		args = append(args, *brandID)
	}
	var count int
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&count)
	return count > 0, err
}

// GetScheduleHarga mengambil harga sesuai room_type dari schedule.
func (r *Repository) GetScheduleHarga(ctx context.Context, scheduleID int64, roomType string) (*float64, error) {
	var col string
	switch roomType {
	case "Quad":
		col = "harga_quad"
	case "Triple":
		col = "harga_triple"
	case "Double":
		col = "harga_double"
	default:
		return nil, bizErr("room_type tidak valid: %s", roomType)
	}
	q := fmt.Sprintf("SELECT %s FROM schedules WHERE id=?", col)
	var harga float64
	err := r.db.QueryRowContext(ctx, q, scheduleID).Scan(&harga)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("booking.GetScheduleHarga: %w", err)
	}
	return &harga, nil
}

// UpdateProgress melakukan update terhadap kolom progress header (tiket, hotel, land_arrangement).
func (r *Repository) UpdateProgress(ctx context.Context, bookingID int64, brandID *int64, updates map[string]bool) (*Booking, error) {
	if len(updates) == 0 {
		return r.GetByID(ctx, bookingID, brandID)
	}

	// Verify existence and brand
	existing, err := r.GetByID(ctx, bookingID, brandID)
	if err != nil {
		return nil, err
	}
	if existing.Status == "batal" {
		return nil, ErrBookingBatal
	}

	if err := simpanProgressBooking(ctx, r.db, bookingID, existing.ProgressTiket, updates); err != nil {
		return nil, err
	}

	return r.GetByID(ctx, bookingID, brandID)
}

// simpanProgressBooking menyimpan penanda progres per booking (tiket, hotel, land arrangement). Tiket juga menyimpan
// tanggal selesai tahap Tiket (tetap saat dicentang ulang, kosong saat dicabut) dan memberi notifikasi saat pertama kali
// selesai. tiketLama: nilai progress_tiket sebelum diubah.
func simpanProgressBooking(ctx context.Context, q notifikasi.Querier, bookingID int64, tiketLama bool, updates map[string]bool) error {
	var setClauses []string
	var args []interface{}
	for key, val := range updates {
		colName, ok := AllowedHeaderProgressFields[key]
		if !ok {
			return bizErr("item progress '%s' tidak valid atau gunakan endpoint progress per-pax untuk item ini", key)
		}
		setClauses = append(setClauses, fmt.Sprintf("%s = ?", colName))
		args = append(args, val)
		if key == "tiket" {
			setClauses = append(setClauses, "progress_tiket_at = IF(?, COALESCE(progress_tiket_at, NOW()), NULL)")
			args = append(args, val)
		}
	}
	if len(setClauses) == 0 {
		return nil
	}
	args = append(args, bookingID)
	qHeader := fmt.Sprintf("UPDATE bookings SET %s WHERE id = ? AND status <> 'batal'", strings.Join(setClauses, ", "))
	if _, err := q.ExecContext(ctx, qHeader, args...); err != nil {
		return fmt.Errorf("booking.UpdateProgress: %w", err)
	}
	if updates["tiket"] && !tiketLama {
		notifikasi.Tahapan(ctx, q, bookingID, 0, "tiket")
	}
	return nil
}

// UpdatePaxProgress melakukan update terhadap kolom progress individual pax (visa, siskopatuh, vaksin_meningitis).
// Penanda "sudah manasik" hanya diisi absensi di menu Manasik (keputusan Q6 audit 2026-11-26), bukan dari sini.
func (r *Repository) UpdatePaxProgress(ctx context.Context, bookingID int64, paxID int64, brandID *int64, adminID int64, updates map[string]bool) (*Booking, error) {
	if len(updates) == 0 {
		return r.GetByID(ctx, bookingID, brandID)
	}

	// Verify booking existence & brand
	existing, err := r.GetByID(ctx, bookingID, brandID)
	if err != nil {
		return nil, err
	}
	if existing.Status == "batal" {
		return nil, ErrBookingBatal
	}

	if err := simpanProgressPax(ctx, r.db, bookingID, paxID, adminID, updates); err != nil {
		return nil, err
	}

	return r.GetByID(ctx, bookingID, brandID)
}

// simpanProgressPax menyimpan penanda progres satu pax aktif (visa, SISKOPATUH, vaksin). Visa dan SISKOPATUH juga
// menyimpan tanggal selesai tahap (tetap saat dicentang ulang, kosong saat dicabut) dan memberi notifikasi saat pertama
// kali selesai.
func simpanProgressPax(ctx context.Context, q notifikasi.Querier, bookingID, paxID, adminID int64, updates map[string]bool) error {
	var paxType, paxStatus string
	var visaLama, siskoLama bool
	err := q.QueryRowContext(ctx, `SELECT pax_type, pax_status, progress_visa, progress_siskopatuh FROM booking_pax WHERE id = ? AND booking_id = ?`, paxID, bookingID).
		Scan(&paxType, &paxStatus, &visaLama, &siskoLama)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("booking.UpdatePaxProgress verify pax: %w", err)
	}
	if paxStatus != "aktif" {
		return ErrPaxBatal
	}

	var setClauses []string
	var args []interface{}
	for key, val := range updates {
		colName, ok := AllowedPaxProgressFields[key]
		if !ok {
			return bizErr("item progress pax '%s' tidak valid", key)
		}
		setClauses = append(setClauses, fmt.Sprintf("%s = ?", colName))
		args = append(args, val)
		if key == "visa" || key == "siskopatuh" {
			setClauses = append(setClauses, fmt.Sprintf("%s_at = IF(?, COALESCE(%s_at, NOW()), NULL)", colName, colName))
			args = append(args, val)
		}
	}
	if len(setClauses) == 0 {
		return nil
	}
	args = append(args, paxID, bookingID)
	qUpdate := fmt.Sprintf("UPDATE booking_pax SET %s WHERE id = ? AND booking_id = ?", strings.Join(setClauses, ", "))
	if _, err := q.ExecContext(ctx, qUpdate, args...); err != nil {
		return fmt.Errorf("booking.UpdatePaxProgress update: %w", err)
	}
	if updates["visa"] && !visaLama {
		notifikasi.Tahapan(ctx, q, bookingID, paxID, "visa")
	}
	if updates["siskopatuh"] && !siskoLama {
		notifikasi.Tahapan(ctx, q, bookingID, paxID, "siskopatuh")
	}
	return nil
}

// statusPaspor: disetujui = dokumen paspor jamaah sudah disetujui admin (dasar progress_paspor, keputusan
// 2026-11-25); terunggah = berkas paspor ada, apa pun statusnya.
func statusPaspor(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, jamaahID int64) (disetujui, terunggah bool, err error) {
	err = q.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(status = 'approved'), FALSE), COUNT(*) > 0
		FROM dokumen_jamaah
		WHERE jamaah_id = ? AND jenis = 'paspor' AND file_url IS NOT NULL AND file_url != ''
	`, jamaahID).Scan(&disetujui, &terunggah)
	if err != nil {
		return false, false, fmt.Errorf("booking.statusPaspor: %w", err)
	}
	return disetujui, terunggah, nil
}

// terapkanTahapan memasang tahapan umroh per pax (sama dengan yang dilihat jamaah dan agen) dan menghitung siap
// berangkat: ada pax aktif dan semua tahap setiap pax selesai, termasuk tiket. Keputusan 2026-11-24: vaksin, hotel,
// land arrangement, dan manasik tidak lagi menentukan siap berangkat.
func terapkanTahapan(b *Booking, semua []tahapan.Pax) {
	perPax := make(map[int64][]tahapan.Tahap, len(semua))
	for _, p := range semua {
		perPax[p.PaxID] = p.Tahapan
	}
	siap := len(semua) > 0
	for i := range b.Pax {
		t, ada := perPax[b.Pax[i].ID]
		if !ada {
			continue
		}
		b.Pax[i].Tahapan = t
		for _, x := range t {
			if x.Status != tahapan.Selesai {
				siap = false
			}
		}
	}
	b.SiapBerangkat = siap
}

// ─── Internal scan helper ─────────────────────────────────────────────────────

func scanBookingRow(rows *sql.Rows) (*Booking, error) {
	var itineraryID sql.NullInt64
	var b Booking
	var idBooking sql.NullString
	var picJamaahID sql.NullInt64
	var namaJamaah sql.NullString
	var primaryJamaahID sql.NullInt64
	var totalHarga sql.NullFloat64
	var hargaDasar sql.NullFloat64
	var createdBy sql.NullInt64
	var berangkatTanggal sql.NullString
	var seatHoldExpiresAt sql.NullTime
	var roomType sql.NullString

	err := rows.Scan(
		&b.ID, &idBooking, &b.ScheduleID, &b.BrandID, &b.JadwalNama, &berangkatTanggal, &itineraryID,
		&picJamaahID, &namaJamaah,
		&roomType, &hargaDasar,
		&b.SeatCount, &b.Status, &b.IsSeatBlocked, &seatHoldExpiresAt,
		&totalHarga,
		&b.ProgressVisa, &b.ProgressTiket, &b.ProgressHotel, &b.ProgressLandArrangement,
		&b.ProgressManasik, &b.ProgressSiskopatuh, &b.ProgressVaksinMeningitis,
		&createdBy, &b.CreatedAt,
		&primaryJamaahID,
		&b.PaxCount,
		&b.RegularPaxCount,
		&b.InfantPaxCount,
		&b.TotalDibayar,
		&b.TotalRefund,
		&b.TenggatBookingSeat, &b.TenggatPelunasan, &b.LewatTenggat,
	)
	if err != nil {
		return nil, fmt.Errorf("booking.scanRow: %w", err)
	}
	b.PerluRefund = b.Status == "batal" && b.TotalDibayar > b.TotalRefund
	if roomType.Valid && strings.TrimSpace(roomType.String) != "" {
		b.RoomType = &roomType.String
	}
	if idBooking.Valid && strings.TrimSpace(idBooking.String) != "" {
		b.IDBooking = &idBooking.String
	}
	if picJamaahID.Valid && picJamaahID.Int64 > 0 {
		b.PicJamaahID = &picJamaahID.Int64
	}
	if primaryJamaahID.Valid && primaryJamaahID.Int64 > 0 {
		b.JamaahID = &primaryJamaahID.Int64
	}
	if namaJamaah.Valid && strings.TrimSpace(namaJamaah.String) != "" {
		b.NamaJamaah = &namaJamaah.String
	}
	if itineraryID.Valid && itineraryID.Int64 > 0 {
		b.ItineraryID = &itineraryID.Int64
	}
	if berangkatTanggal.Valid {
		b.BerangkatTanggal = &berangkatTanggal.String
	}
	if hargaDasar.Valid && hargaDasar.Float64 > 0 {
		b.HargaDasar = &hargaDasar.Float64
	}
	if totalHarga.Valid {
		b.TotalHarga = &totalHarga.Float64
	}
	if seatHoldExpiresAt.Valid {
		value := seatHoldExpiresAt.Time.UTC().Format(time.RFC3339)
		b.SeatHoldExpiresAt = &value
	}
	if createdBy.Valid {
		b.CreatedBy = &createdBy.Int64
	}
	b.Pax = make([]BookingPax, 0)
	return &b, nil
}

// ─── Perlengkapan Distribusi ──────────────────────────────────────────────────

// tolakPerlengkapanUntukStatus menjelaskan mengapa perlengkapan tidak boleh diserahkan pada status
// booking tertentu ("" = boleh).
func tolakPerlengkapanUntukStatus(status string) string {
	switch status {
	case "draft":
		return "Booking masih draft."
	case "batal":
		return "Booking sudah batal."
	}
	return ""
}

// MarkPerlengkapanDiberikan mendistribusikan perlengkapan sesuai template set brand untuk satu jamaah (pax).
// adminID: petugas yang menyerahkan; id dan namanya dicatat untuk log yang dilihat jamaah (0 = tidak diketahui).
func (r *Repository) MarkPerlengkapanDiberikan(ctx context.Context, bookingID int64, paxID int64, brandID *int64, adminID int64) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan tx: %w", err)
	}
	defer tx.Rollback()

	// 1. Ambil booking existing & brand_id
	var scheduleBrandID int64
	var bookingStatus string
	qBooking := `
		SELECT s.brand_id, b.status
		FROM bookings b
		JOIN schedules s ON s.id = b.schedule_id
		WHERE b.id = ?
		FOR UPDATE OF b
	`
	err = tx.QueryRowContext(ctx, qBooking, bookingID).Scan(&scheduleBrandID, &bookingStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan find booking: %w", err)
	}

	if brandID != nil && *brandID != scheduleBrandID {
		return nil, ErrNotFound
	}
	// Draft bisa disimpan ulang atau dihapus (pax dan log distribusinya ikut terhapus tanpa retur stok),
	// dan booking batal tidak lagi berhak atas perlengkapan.
	if msg := tolakPerlengkapanUntukStatus(bookingStatus); msg != "" {
		return nil, bizErr("%s", msg)
	}

	// 2. Lock and get pax status
	var paxStatus, perlengkapanStatus, paxType string
	err = tx.QueryRowContext(ctx, `
		SELECT pax_status, perlengkapan_status, pax_type
		FROM booking_pax 
		WHERE id = ? AND booking_id = ? FOR UPDATE`, paxID, bookingID).Scan(&paxStatus, &perlengkapanStatus, &paxType)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan find pax: %w", err)
	}

	if paxStatus != "aktif" {
		return nil, bizErr("jamaah tidak aktif")
	}
	if paxType == "infant" {
		return nil, bizErr("infant tidak dapat jatah perlengkapan")
	}
	if perlengkapanStatus == "sudah_diberikan" {
		return nil, ErrPerlengkapanSudahDiberikan
	}

	// 3. Isi perlengkapan yang berlaku untuk paket booking ini
	//    (set khusus paket -> set kategori -> set global), disaring menurut jenis kelamin jamaah.
	type setItemRow struct {
		ItemID       uint64
		Qty          int
		Nama         string
		StokTersedia int
	}

	var scheduleID int64
	var perlengkapanCustom bool
	var categoryID sql.NullInt64
	if err := tx.QueryRowContext(ctx, `
		SELECT s.id, s.perlengkapan_custom, s.category_id
		FROM bookings b JOIN schedules s ON s.id = b.schedule_id
		WHERE b.id = ?`, bookingID).Scan(&scheduleID, &perlengkapanCustom, &categoryID); err != nil {
		return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan paket: %w", err)
	}

	var gender sql.NullString
	if err := tx.QueryRowContext(ctx, `
		SELECT j.jenis_kelamin
		FROM booking_pax bp JOIN jamaah j ON j.id = bp.jamaah_id
		WHERE bp.id = ?`, paxID).Scan(&gender); err != nil {
		return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan jenis kelamin: %w", err)
	}

	type rawSet struct {
		ItemID uint64
		Qty    int
		Untuk  string
	}
	loadSet := func(query string, args ...any) ([]rawSet, error) {
		rs, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, err
		}
		defer rs.Close()
		var out []rawSet
		for rs.Next() {
			var x rawSet
			if err := rs.Scan(&x.ItemID, &x.Qty, &x.Untuk); err != nil {
				return nil, err
			}
			out = append(out, x)
		}
		return out, rs.Err()
	}

	var rawItems []rawSet
	if perlengkapanCustom {
		rawItems, err = loadSet(`SELECT perlengkapan_item_id, qty, untuk FROM schedule_perlengkapan WHERE schedule_id = ?`, scheduleID)
	} else {
		if categoryID.Valid {
			rawItems, err = loadSet(`SELECT perlengkapan_item_id, qty, untuk FROM package_category_perlengkapan WHERE category_id = ?`, categoryID.Int64)
		}
		if err == nil && len(rawItems) == 0 {
			rawItems, err = loadSet(`SELECT perlengkapan_item_id, qty, 'semua' FROM perlengkapan_set_template`)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan set: %w", err)
	}

	var setItems []setItemRow
	needGender := false
	for _, it := range rawItems {
		if it.Untuk != "semua" {
			if !gender.Valid || gender.String == "" {
				needGender = true
				continue
			}
			if (it.Untuk == "pria" && gender.String != "L") || (it.Untuk == "wanita" && gender.String != "P") {
				continue
			}
		}
		setItems = append(setItems, setItemRow{ItemID: it.ItemID, Qty: it.Qty})
	}
	if needGender {
		return nil, bizErr("Jenis kelamin jamaah belum diisi.")
	}
	if len(setItems) == 0 {
		return nil, ErrTemplatePerlengkapanBelumDiatur
	}

	// Kunci baris stok brand untuk tiap item, lalu cek kecukupan.
	for i := range setItems {
		if err := tx.QueryRowContext(ctx, `
			SELECT i.nama, COALESCE(s.stok_tersedia, 0)
			FROM perlengkapan_items i
			LEFT JOIN perlengkapan_stok s ON s.perlengkapan_item_id = i.id AND s.brand_id = ?
			WHERE i.id = ? FOR UPDATE`, scheduleBrandID, setItems[i].ItemID).Scan(&setItems[i].Nama, &setItems[i].StokTersedia); err != nil {
			return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan stok: %w", err)
		}
	}

	// 4. Cek apakah ada stok yang kurang untuk kebutuhan
	var kurangItems []string
	for _, item := range setItems {
		butuh := item.Qty
		if item.StokTersedia < butuh {
			kurangItems = append(kurangItems, fmt.Sprintf("%s (tersedia %d, butuh %d)", item.Nama, item.StokTersedia, butuh))
		}
	}
	if len(kurangItems) > 0 {
		return nil, &ErrStokKurang{
			Message: "stok tidak cukup untuk: " + strings.Join(kurangItems, ", "),
		}
	}

	// 5. Potong stok dan catat ke logs
	for _, item := range setItems {
		butuh := item.Qty
		if err := perlengkapan.ApplyBrandDelta(ctx, tx, uint64(scheduleBrandID), item.ItemID, -butuh, "distribusi", "booking_pax", uint64(paxID), adminID); err != nil {
			return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan potong stok: %w", err)
		}

		_, err = tx.ExecContext(ctx, "INSERT INTO booking_pax_perlengkapan_logs (booking_pax_id, perlengkapan_item_id, qty) VALUES (?, ?, ?)", paxID, item.ItemID, butuh)
		if err != nil {
			return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan insert log: %w", err)
		}
	}

	// 6. Update status perlengkapan pax
	qUpdatePax := `
		UPDATE booking_pax
		SET perlengkapan_status = 'sudah_diberikan',
		    perlengkapan_tanggal = CURDATE(),
		    perlengkapan_diserahkan_at = NOW(),
		    perlengkapan_diserahkan_oleh = NULLIF(?, 0),
		    perlengkapan_diserahkan_nama = (SELECT COALESCE(NULLIF(TRIM(display_name),''), email) FROM admin_users WHERE id = ?),
		    perlengkapan_diterima_at = NULL,
		    perlengkapan_diterima_oleh = NULL
		WHERE id = ?
	`
	if _, err := tx.ExecContext(ctx, qUpdatePax, adminID, adminID, paxID); err != nil {
		return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan update pax: %w", err)
	}
	// Di transaksi yang sama: notifikasi ikut batal bila serah terima gagal di-commit.
	notifikasi.Tahapan(ctx, tx, bookingID, paxID, "perlengkapan")

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.MarkPerlengkapanDiberikan commit: %w", err)
	}

	return r.GetByID(ctx, bookingID, brandID)
}

// BatalkanPerlengkapan membatalkan status perlengkapan pax dan mengembalikan stok item (jika booking_status baru/draft).
func (r *Repository) BatalkanPerlengkapan(ctx context.Context, bookingID int64, paxID int64, brandID *int64, adminID int64) (*Booking, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("booking.BatalkanPerlengkapan tx: %w", err)
	}
	defer tx.Rollback()

	// 1. Ambil booking existing & brand_id
	var scheduleBrandID int64
	var bookingStatus string
	qBooking := `
		SELECT b.status, s.brand_id
		FROM bookings b
		JOIN schedules s ON s.id = b.schedule_id
		WHERE b.id = ?
		FOR UPDATE OF b
	`
	err = tx.QueryRowContext(ctx, qBooking, bookingID).Scan(&bookingStatus, &scheduleBrandID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("booking.BatalkanPerlengkapan find booking: %w", err)
	}

	if brandID != nil && *brandID != scheduleBrandID {
		return nil, ErrNotFound
	}

	// 2. Cek status pax
	var perlengkapanStatus string
	var diterima sql.NullTime
	err = tx.QueryRowContext(ctx, `SELECT perlengkapan_status, perlengkapan_diterima_at FROM booking_pax WHERE id = ? AND booking_id = ? FOR UPDATE`, paxID, bookingID).Scan(&perlengkapanStatus, &diterima)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("booking.BatalkanPerlengkapan find pax: %w", err)
	}

	if perlengkapanStatus != "sudah_diberikan" {
		return nil, ErrPerlengkapanBelumDiberikan
	}
	if diterima.Valid {
		return nil, ErrPerlengkapanSudahDiterima
	}

	// 3. Ambil log barang yang sudah dikeluarkan
	qLog := `SELECT id, perlengkapan_item_id, qty FROM booking_pax_perlengkapan_logs WHERE booking_pax_id = ? FOR UPDATE`
	rows, err := tx.QueryContext(ctx, qLog, paxID)
	if err != nil {
		return nil, fmt.Errorf("booking.BatalkanPerlengkapan get logs: %w", err)
	}
	defer rows.Close()

	type logRow struct {
		ID     int64
		ItemID uint64
		Qty    int
	}
	var logs []logRow
	for rows.Next() {
		var l logRow
		if err := rows.Scan(&l.ID, &l.ItemID, &l.Qty); err != nil {
			return nil, fmt.Errorf("booking.BatalkanPerlengkapan scan log: %w", err)
		}
		logs = append(logs, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("booking.BatalkanPerlengkapan rows: %w", err)
	}

	// 4. Kembalikan stok (karena ini aksi eksplisit pembatalan distribusi/undo)
	for _, l := range logs {
		err := perlengkapan.ApplyBrandDelta(ctx, tx, uint64(scheduleBrandID), l.ItemID, l.Qty, "retur", "booking_pax", uint64(paxID), adminID)
		if err != nil {
			return nil, fmt.Errorf("booking.BatalkanPerlengkapan restore stok: %w", err)
		}
	}

	// 5. Hapus logs dan reset status perlengkapan
	if _, err := tx.ExecContext(ctx, "DELETE FROM booking_pax_perlengkapan_logs WHERE booking_pax_id = ?", paxID); err != nil {
		return nil, fmt.Errorf("booking.BatalkanPerlengkapan delete logs: %w", err)
	}

	qUpdatePax := `
		UPDATE booking_pax
		SET perlengkapan_status = 'belum_diberikan',
		    perlengkapan_tanggal = NULL,
		    perlengkapan_diserahkan_at = NULL,
		    perlengkapan_diserahkan_oleh = NULL,
		    perlengkapan_diserahkan_nama = NULL
		WHERE id = ?
	`
	if _, err := tx.ExecContext(ctx, qUpdatePax, paxID); err != nil {
		return nil, fmt.Errorf("booking.BatalkanPerlengkapan update pax: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("booking.BatalkanPerlengkapan commit: %w", err)
	}

	return r.GetByID(ctx, bookingID, brandID)
}

// ListDailyBrandPax mengambil agregasi pax DP+ (pax aktif di booking dp atau lunas) selama 30 hari
// terakhir per brand, menurut tanggal pax dibuat. Definisinya sama dengan kartu Pax per channel (analitik).
func (r *Repository) ListDailyBrandPax(ctx context.Context, brandID *int64) ([]DailyBrandPax, error) {
	q := `
		SELECT DATE_FORMAT(bp.created_at, '%Y-%m-%d') AS reg_date,
			s.brand_id,
			COUNT(*) AS pax_count
		FROM booking_pax bp
		JOIN bookings b ON b.id = bp.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		WHERE bp.pax_status = 'aktif'
			AND b.status IN ('dp', 'booking_seat', 'lunas')
			AND DATE(bp.created_at) BETWEEN CURDATE() - INTERVAL 29 DAY AND CURDATE()`
	var args []any
	if brandID != nil {
		q += " AND s.brand_id = ?"
		args = append(args, *brandID)
	}
	q += `
		GROUP BY reg_date, s.brand_id
		ORDER BY reg_date ASC, s.brand_id ASC`

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("booking.ListDailyBrandPax: %w", err)
	}
	defer rows.Close()

	items := make([]DailyBrandPax, 0)
	for rows.Next() {
		var item DailyBrandPax
		if err := rows.Scan(&item.Date, &item.BrandID, &item.PaxCount); err != nil {
			return nil, fmt.Errorf("booking.ListDailyBrandPax scan: %w", err)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// DeleteDraft menghapus booking berstatus draft secara permanen.
func (r *Repository) DeleteDraft(ctx context.Context, id int64, brandID *int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("booking.DeleteDraft tx: %w", err)
	}
	defer tx.Rollback()

	// 1. Ambil status dan brand_id untuk validasi scoping dan status
	var status string
	var scheduleBrandID int64
	q := `
		SELECT b.status, s.brand_id
		FROM bookings b
		JOIN schedules s ON s.id = b.schedule_id
		WHERE b.id = ? FOR UPDATE`
	err = tx.QueryRowContext(ctx, q, id).Scan(&status, &scheduleBrandID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("booking.DeleteDraft check: %w", err)
	}

	// 2. Scoping brand (Super Admin bebas, Brand Admin hanya brand sendiri)
	if brandID != nil && *brandID != scheduleBrandID {
		return ErrNotFound
	}

	// 3. Validasi status harus draft
	if status != "draft" {
		return ErrOnlyDraftCanBeDeleted
	}

	// 4. Hard delete booking (booking_pax & booking_addons terhapus otomatis via CASCADE)
	res, err := tx.ExecContext(ctx, `DELETE FROM bookings WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("booking.DeleteDraft delete: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("booking.DeleteDraft rows: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}

	return tx.Commit()
}

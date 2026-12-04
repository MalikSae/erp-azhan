package category

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"erp-azhan/api/internal/brand"
	"erp-azhan/api/internal/shared"
)


var (
	ErrNotFound      = errors.New("kategori tidak ditemukan")
	ErrSlugDuplicate = errors.New("slug kategori sudah digunakan")
	// ErrDipakai: kategori masih dipakai paket sehingga tidak bisa dihapus (409).
	ErrDipakai = errors.New("Tidak bisa dihapus, masih dipakai oleh paket umroh.")
	// ErrDPMelebihiHarga: DP kategori lebih besar dari harga kamar termurah salah satu paketnya (409).
	ErrDPMelebihiHarga = errors.New("DP minimal melebihi harga kamar paket di kategori ini.")
)

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

// List mengambil daftar kategori, opsional filter brandID dan activeOnly.
// ListPublik: kategori aktif satu brand untuk situs publik. package_count hanya menghitung paket brand itu
// yang tayang (published dan berangkat 30 hari lagi atau lebih), sama dengan aturan daftar paket publik.
func (r *Repository) ListPublik(ctx context.Context, brandID int64) ([]CategoryListItem, error) {
	return r.list(ctx, &brandID, true, true)
}

func (r *Repository) List(ctx context.Context, brandID *int64, activeOnly bool) ([]CategoryListItem, error) {
	return r.list(ctx, brandID, activeOnly, false)
}

func (r *Repository) list(ctx context.Context, brandID *int64, activeOnly, hanyaTayang bool) ([]CategoryListItem, error) {
	// syaratTayang membatasi hitungan paket untuk jawaban publik.
	syaratTayang := ""
	var args []interface{}
	if hanyaTayang && brandID != nil {
		syaratTayang = " AND s.brand_id = ? AND s.status = 'published' AND s.berangkat_tanggal >= DATE_ADD(CURDATE(), INTERVAL 30 DAY)"
		args = append(args, *brandID)
	}
	q := `
		SELECT 
			c.id, c.name, c.slug, c.seo_tier, c.minimal_dp, c.minimal_booking_seat, c.batas_booking_seat_hari, c.batas_pelunasan_hari,
			c.nominal_komisi_langsung, c.nominal_komisi_pelunasan, c.nominal_bonus_pembinaan,
			c.description, c.badge_color, c.is_active,
			c.created_at, c.updated_at,
			(
				SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT('id', b.id, 'name', b.name, 'primary_color', b.primary_color)), '[]')
				FROM category_brands cb
				JOIN brands b ON b.id = cb.brand_id
				WHERE cb.category_id = c.id
			) AS brands,
			(
				SELECT COUNT(*) 
				FROM schedules s 
				WHERE s.category_id = c.id` + syaratTayang + `
			) AS package_count
		FROM package_categories c
		WHERE 1=1`

	if activeOnly {
		q += " AND c.is_active = TRUE"
	}
	if brandID != nil && *brandID > 0 {
		q += " AND EXISTS (SELECT 1 FROM category_brands cb WHERE cb.category_id = c.id AND cb.brand_id = ?)"
		args = append(args, *brandID)
	}

	q += " ORDER BY c.name ASC"

	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("category.List: %w", err)
	}
	defer rows.Close()

	items := make([]CategoryListItem, 0)
	for rows.Next() {
		var item CategoryListItem
		var brandsJSON []byte
		var ketentuan KetentuanPaket
		if err := rows.Scan(
			&item.ID, &item.Name, &item.Slug, &item.SEOTier,
			&ketentuan.MinimalDP, &ketentuan.MinimalBookingSeat, &ketentuan.BatasBookingSeatHari, &ketentuan.BatasPelunasanHari,
			&ketentuan.NominalKomisiLangsung, &ketentuan.NominalKomisiPelunasan, &ketentuan.NominalBonusPembinaan,
			&item.Description, &item.BadgeColor, &item.IsActive,
			&item.CreatedAt, &item.UpdatedAt,
			&brandsJSON, &item.PackageCount,
		); err != nil {
			return nil, fmt.Errorf("category.List scan: %w", err)
		}
		// Komisi agen tidak untuk publik: daftar kategori publik tidak membawa DP dan komisi.
		if !hanyaTayang {
			item.KetentuanPaket = ketentuan
		}

		item.Brands = make([]BrandRef, 0)
		if len(brandsJSON) > 0 {
			_ = json.Unmarshal(brandsJSON, &item.Brands)
		}
		items = append(items, item)
	}

	return items, rows.Err()
}

// GetByID mengambil detail kategori berdasarkan ID.
func (r *Repository) GetByID(ctx context.Context, id int64) (*Category, error) {
	q := `
		SELECT 
			c.id, c.name, c.slug, c.seo_tier, c.minimal_dp, c.minimal_booking_seat, c.batas_booking_seat_hari, c.batas_pelunasan_hari,
			c.nominal_komisi_langsung, c.nominal_komisi_pelunasan, c.nominal_bonus_pembinaan,
			c.description, c.badge_color, c.is_active,
			c.created_at, c.updated_at,
			(
				SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT('id', b.id, 'name', b.name, 'primary_color', b.primary_color)), '[]')
				FROM category_brands cb
				JOIN brands b ON b.id = cb.brand_id
				WHERE cb.category_id = c.id
			) AS brands
		FROM package_categories c
		WHERE c.id = ?`

	var cat Category
	var brandsJSON []byte
	err := r.db.QueryRowContext(ctx, q, id).Scan(
		&cat.ID, &cat.Name, &cat.Slug, &cat.SEOTier,
		&cat.MinimalDP, &cat.MinimalBookingSeat, &cat.BatasBookingSeatHari, &cat.BatasPelunasanHari,
		&cat.NominalKomisiLangsung, &cat.NominalKomisiPelunasan, &cat.NominalBonusPembinaan,
		&cat.Description, &cat.BadgeColor, &cat.IsActive,
		&cat.CreatedAt, &cat.UpdatedAt,
		&brandsJSON,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("category.GetByID: %w", err)
	}

	cat.Brands = make([]BrandRef, 0)
	if len(brandsJSON) > 0 {
		_ = json.Unmarshal(brandsJSON, &cat.Brands)
	}

	return &cat, nil
}

// CheckSlugExists memeriksa apakah slug sudah dipakai.
func (r *Repository) CheckSlugExists(ctx context.Context, slug string, excludeID *int64) (bool, error) {
	q := "SELECT COUNT(*) FROM package_categories WHERE slug = ?"
	args := []interface{}{slug}
	if excludeID != nil {
		q += " AND id != ?"
		args = append(args, *excludeID)
	}

	var count int
	if err := r.db.QueryRowContext(ctx, q, args...).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

// ValidateBrandIDs memastikan semua ID brand yang dikirim valid dan aktif di DB.
func (r *Repository) ValidateBrandIDs(ctx context.Context, brandIDs []int64) (bool, error) {
	if len(brandIDs) == 0 {
		return true, nil
	}

	for _, id := range brandIDs {
		var exists bool
		err := r.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM brands WHERE id = ?)", id).Scan(&exists)
		if err != nil {
			return false, err
		}
		if !exists {
			return false, nil
		}
	}
	return true, nil
}

// samaNullable membandingkan dua nominal yang boleh kosong.
func samaNullable(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// samaHari membandingkan dua batas hari yang boleh kosong.
func samaHari(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// catatKetentuanTx mencatat perubahan DP, Booking Seat, batas hari, dan komisi kategori ke
// package_category_ketentuan_log bila ada yang berubah; adminID 0 dicatat sebagai NULL (pola brand_komisi_log).
func catatKetentuanTx(ctx context.Context, tx *sql.Tx, id int64, lama, baru KetentuanPaket, adminID int64) error {
	if samaNullable(lama.MinimalDP, baru.MinimalDP) &&
		samaNullable(lama.MinimalBookingSeat, baru.MinimalBookingSeat) &&
		samaHari(lama.BatasBookingSeatHari, baru.BatasBookingSeatHari) &&
		samaHari(lama.BatasPelunasanHari, baru.BatasPelunasanHari) &&
		samaNullable(lama.NominalKomisiLangsung, baru.NominalKomisiLangsung) &&
		samaNullable(lama.NominalKomisiPelunasan, baru.NominalKomisiPelunasan) &&
		samaNullable(lama.NominalBonusPembinaan, baru.NominalBonusPembinaan) {
		return nil
	}
	var oleh any
	if adminID > 0 {
		oleh = adminID
	}
	_, err := tx.ExecContext(ctx, `
		INSERT INTO package_category_ketentuan_log
		  (category_id, minimal_dp_lama, minimal_dp_baru, minimal_booking_seat_lama, minimal_booking_seat_baru,
		   batas_booking_seat_hari_lama, batas_booking_seat_hari_baru, batas_pelunasan_hari_lama, batas_pelunasan_hari_baru,
		   komisi_langsung_lama, komisi_langsung_baru, komisi_pelunasan_lama, komisi_pelunasan_baru,
		   bonus_pembinaan_lama, bonus_pembinaan_baru, diubah_oleh)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, lama.MinimalDP, baru.MinimalDP, lama.MinimalBookingSeat, baru.MinimalBookingSeat,
		lama.BatasBookingSeatHari, baru.BatasBookingSeatHari, lama.BatasPelunasanHari, baru.BatasPelunasanHari,
		lama.NominalKomisiLangsung, baru.NominalKomisiLangsung, lama.NominalKomisiPelunasan, baru.NominalKomisiPelunasan,
		lama.NominalBonusPembinaan, baru.NominalBonusPembinaan, oleh)
	if err != nil {
		return fmt.Errorf("catat log ketentuan kategori: %w", err)
	}
	return nil
}

// Create menyisipkan kategori baru beserta relasi brand-nya.
func (r *Repository) Create(ctx context.Context, req CreateCategoryRequest, adminID int64) (*Category, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("category.Create tx: %w", err)
	}
	defer tx.Rollback()

	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}

	res, err := tx.ExecContext(ctx,
		`INSERT INTO package_categories (name, slug, seo_tier, minimal_dp, minimal_booking_seat, batas_booking_seat_hari,
			batas_pelunasan_hari, nominal_komisi_langsung, nominal_komisi_pelunasan, nominal_bonus_pembinaan,
			description, badge_color, is_active) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		req.Name, req.Slug, req.SEOTier, req.MinimalDP, req.MinimalBookingSeat, req.BatasBookingSeatHari,
		req.BatasPelunasanHari, req.NominalKomisiLangsung, req.NominalKomisiPelunasan, req.NominalBonusPembinaan,
		req.Description, req.BadgeColor, isActive,
	)
	if err != nil {
		return nil, fmt.Errorf("category.Create insert: %w", err)
	}
	if pesan, err := tahapBayarBentrokTx(ctx, tx, req.KetentuanPaket, req.BrandIDs); err != nil {
		return nil, fmt.Errorf("category.Create cek tahap bayar: %w", err)
	} else if pesan != "" {
		return nil, tahapBayarError(pesan)
	}

	catID, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("category.Create lastInsertId: %w", err)
	}
	if err := catatKetentuanTx(ctx, tx, catID, KetentuanPaket{}, req.KetentuanPaket, adminID); err != nil {
		return nil, err
	}

	for _, brandID := range req.BrandIDs {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO category_brands (category_id, brand_id) VALUES (?, ?)`,
			catID, brandID,
		)
		if err != nil {
			return nil, fmt.Errorf("category.Create brand link: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("category.Create commit: %w", err)
	}

	return r.GetByID(ctx, catID)
}

// ErrConflict: perubahan kategori ditolak karena aturan bisnis; pesannya ditampilkan ke pengguna (409).
var ErrConflict = errors.New("perubahan kategori ditolak")

// ErrTahapBayar: nilai tahap bayar melanggar urutan ADR 0008; pesannya ditampilkan ke pengguna (400, sama dengan
// pemeriksaan di modul brand).
var ErrTahapBayar = errors.New("tahap bayar tidak valid")

// tahapBayarError: penolakan ErrTahapBayar yang pesannya tampil apa adanya.
type tahapBayarError string

func (e tahapBayarError) Error() string { return string(e) }
func (e tahapBayarError) Unwrap() error { return ErrTahapBayar }


// ErrForbidden: admin yang terikat satu brand mencoba mengubah kategori yang bukan khusus brand-nya (403).
var ErrForbidden = errors.New("Kategori ini dipakai brand lain.")

// BrandIDs mengembalikan brand yang ditautkan ke kategori. Kategori wajib punya brand; kosong hanya untuk data lama.
func (r *Repository) BrandIDs(ctx context.Context, id int64) ([]int64, error) {
	var ada bool
	if err := r.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM package_categories WHERE id = ?)", id).Scan(&ada); err != nil {
		return nil, err
	}
	if !ada {
		return nil, ErrNotFound
	}
	rows, err := r.db.QueryContext(ctx, "SELECT brand_id FROM category_brands WHERE category_id = ? ORDER BY brand_id", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var b int64
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// paketDiLuarBrandTx menghitung paket yang memakai kategori ini tetapi brand-nya tidak ada di daftar brand
// baru. Kategori wajib punya brand: daftar kosong berarti semua paket kategori ini tertinggal.
func paketDiLuarBrandTx(ctx context.Context, tx *sql.Tx, id int64, brandIDs []int64) (int, error) {
	q := "SELECT COUNT(*) FROM schedules WHERE category_id = ?"
	if len(brandIDs) > 0 {
		q += " AND brand_id NOT IN (?" + strings.Repeat(",?", len(brandIDs)-1) + ")"
	}
	args := make([]any, 0, len(brandIDs)+1)
	args = append(args, id)
	for _, b := range brandIDs {
		args = append(args, b)
	}
	var n int
	err := tx.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

// Update memperbarui data kategori dan relasi brand-nya (replace-all).
// Description nil berarti deskripsi tidak diubah; string kosong menghapusnya (audit menu Paket S-07).
// Melepas brand dari kategori yang masih dipakai paket brand itu ditolak (S-08).
// DP kategori yang melebihi harga kamar termurah salah satu paketnya ditolak; perubahan DP dan komisi dicatat.
func (r *Repository) Update(ctx context.Context, id int64, req UpdateCategoryRequest, adminID int64) (*Category, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("category.Update tx: %w", err)
	}
	defer tx.Rollback()

	var lama KetentuanPaket
	err = tx.QueryRowContext(ctx, `SELECT minimal_dp, minimal_booking_seat, batas_booking_seat_hari, batas_pelunasan_hari,
		nominal_komisi_langsung, nominal_komisi_pelunasan, nominal_bonus_pembinaan
		FROM package_categories WHERE id = ? FOR UPDATE`, id).
		Scan(&lama.MinimalDP, &lama.MinimalBookingSeat, &lama.BatasBookingSeatHari, &lama.BatasPelunasanHari,
			&lama.NominalKomisiLangsung, &lama.NominalKomisiPelunasan, &lama.NominalBonusPembinaan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	// Selalu dicek: DP kosong membuat paket kategori ini beralih ke DP brand masing-masing.
	n, err := paketDiBawahDPTx(ctx, tx, id, req.MinimalDP)
	if err != nil {
		return nil, fmt.Errorf("category.Update cek DP paket: %w", err)
	}
	if n > 0 {
		return nil, ErrDPMelebihiHarga
	}

	tertinggal, err := paketDiLuarBrandTx(ctx, tx, id, req.BrandIDs)
	if err != nil {
		return nil, fmt.Errorf("category.Update cek paket brand: %w", err)
	}
	if tertinggal > 0 {
		return nil, fmt.Errorf("%w: %d paket dari brand yang dilepas masih memakai kategori ini; pindahkan paketnya dulu", ErrConflict, tertinggal)
	}
	if pesan, err := tahapBayarBentrokTx(ctx, tx, req.KetentuanPaket, req.BrandIDs); err != nil {
		return nil, fmt.Errorf("category.Update cek tahap bayar: %w", err)
	} else if pesan != "" {
		return nil, tahapBayarError(pesan)
	}

	ubahDeskripsi := req.Description != nil
	var deskripsi *string
	if ubahDeskripsi {
		if t := strings.TrimSpace(*req.Description); t != "" {
			deskripsi = &t
		}
	}

	// is_active yang tidak dikirim berarti tidak diubah. Dulu dianggap aktif, sehingga menyimpan ulang
	// kategori nonaktif tanpa field itu menghidupkannya lagi.
	ubahAktif := req.IsActive != nil
	isActive := false
	if ubahAktif {
		isActive = *req.IsActive
	}

	_, err = tx.ExecContext(ctx,
		`UPDATE package_categories SET name = ?, slug = ?, seo_tier = ?,
			minimal_dp = ?, minimal_booking_seat = ?, batas_booking_seat_hari = ?, batas_pelunasan_hari = ?,
			nominal_komisi_langsung = ?, nominal_komisi_pelunasan = ?, nominal_bonus_pembinaan = ?,
			description = IF(?, ?, description), badge_color = ?, is_active = IF(?, ?, is_active) WHERE id = ?`,
		req.Name, req.Slug, req.SEOTier, req.MinimalDP, req.MinimalBookingSeat, req.BatasBookingSeatHari,
		req.BatasPelunasanHari, req.NominalKomisiLangsung, req.NominalKomisiPelunasan, req.NominalBonusPembinaan,
		ubahDeskripsi, deskripsi, req.BadgeColor, ubahAktif, isActive, id,
	)
	if err != nil {
		return nil, fmt.Errorf("category.Update update: %w", err)
	}
	if err := catatKetentuanTx(ctx, tx, id, lama, req.KetentuanPaket, adminID); err != nil {
		return nil, err
	}

	// Replace-all relasi brand
	if _, err := tx.ExecContext(ctx, "DELETE FROM category_brands WHERE category_id = ?", id); err != nil {
		return nil, fmt.Errorf("category.Update delete brands: %w", err)
	}

	for _, brandID := range req.BrandIDs {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO category_brands (category_id, brand_id) VALUES (?, ?)`,
			id, brandID,
		)
		if err != nil {
			return nil, fmt.Errorf("category.Update brand link: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("category.Update commit: %w", err)
	}

	return r.GetByID(ctx, id)
}

// tahapBayarBentrokTx memeriksa nilai efektif tahap bayar untuk setiap brand kategori (nilai kategori, atau nilai
// brand bila kosong), ADR 0008: Booking Seat harus di atas DP dan batas Booking Seat lebih awal dari batas
// pelunasan. Mengembalikan pesan untuk pengguna, atau string kosong bila aman.
func tahapBayarBentrokTx(ctx context.Context, tx *sql.Tx, k KetentuanPaket, brandIDs []int64) (string, error) {
	if len(brandIDs) == 0 {
		if k.MinimalDP != nil && k.MinimalBookingSeat != nil && *k.MinimalBookingSeat <= *k.MinimalDP {
			return "Booking Seat harus lebih besar dari DP.", nil
		}
		if k.BatasBookingSeatHari != nil && k.BatasPelunasanHari != nil && *k.BatasBookingSeatHari <= *k.BatasPelunasanHari {
			return "Batas Booking Seat harus lebih awal dari batas pelunasan.", nil
		}
		return "", nil
	}
	nilaiBrand, err := brand.NilaiTahapBayarBrand(ctx, tx, brandIDs)
	if err != nil {
		return "", err
	}
	var seatRendah, batasTerbalik bool
	for _, b := range nilaiBrand {
		n := k.timpa(b)
		seatRendah = seatRendah || n.SeatTidakDiAtasDP()
		batasTerbalik = batasTerbalik || n.BatasTerbalik()
	}
	if seatRendah {
		return "Booking Seat harus lebih besar dari DP.", nil
	}
	if batasTerbalik {
		return "Batas Booking Seat harus lebih awal dari batas pelunasan.", nil
	}
	return "", nil
}

// timpa: nilai efektif tahap bayar, yaitu nilai kategori yang diisi, selebihnya nilai brand.
func (k KetentuanPaket) timpa(b shared.NilaiTahapBayar) shared.NilaiTahapBayar {
	if k.MinimalDP != nil {
		b.DP = *k.MinimalDP
	}
	if k.MinimalBookingSeat != nil {
		b.BookingSeat = *k.MinimalBookingSeat
	}
	if k.BatasBookingSeatHari != nil {
		b.BatasBookingSeatHari = *k.BatasBookingSeatHari
	}
	if k.BatasPelunasanHari != nil {
		b.BatasPelunasanHari = *k.BatasPelunasanHari
	}
	return b
}

// TahapBayarBentrokBrand: nilai brand baru tidak boleh membuat kategori brand itu (yang mengisi sebagian nilai
// sendiri) melanggar urutan tahap bayar (ADR 0008). Dipanggil modul brand sebelum menyimpan. Mengembalikan pesan
// untuk pengguna, atau string kosong bila aman.
func (r *Repository) TahapBayarBentrokBrand(ctx context.Context, brandID uint64, nilaiBrand shared.NilaiTahapBayar) (string, error) {
	return tahapBayarBentrokBrand(ctx, r.db, brandID, nilaiBrand)
}

func tahapBayarBentrokBrand(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, brandID uint64, nilaiBrand shared.NilaiTahapBayar) (string, error) {
	rows, err := q.QueryContext(ctx, `

		SELECT pc.minimal_dp, pc.minimal_booking_seat, pc.batas_booking_seat_hari, pc.batas_pelunasan_hari
		FROM category_brands cb JOIN package_categories pc ON pc.id = cb.category_id
		WHERE cb.brand_id = ?`, brandID)
	if err != nil {
		return "", fmt.Errorf("category: baca tahap bayar kategori brand: %w", err)
	}
	defer rows.Close()
	var seatRendah, batasTerbalik bool
	for rows.Next() {
		var k KetentuanPaket
		if err := rows.Scan(&k.MinimalDP, &k.MinimalBookingSeat, &k.BatasBookingSeatHari, &k.BatasPelunasanHari); err != nil {
			return "", fmt.Errorf("category: baca tahap bayar kategori brand: %w", err)
		}
		n := k.timpa(nilaiBrand)
		seatRendah = seatRendah || n.SeatTidakDiAtasDP()
		batasTerbalik = batasTerbalik || n.BatasTerbalik()
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if seatRendah {
		return "Booking Seat kategori harus lebih besar dari DP.", nil
	}
	if batasTerbalik {
		return "Batas Booking Seat kategori harus lebih awal dari batas pelunasan.", nil
	}
	return "", nil
}

// Delete menghapus kategori paket.
func (r *Repository) Delete(ctx context.Context, id int64) error {
	var count int
	err := r.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM schedules WHERE category_id = ?", id).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return ErrDipakai
	}

	res, err := r.db.ExecContext(ctx, "DELETE FROM package_categories WHERE id = ?", id)
	if err != nil {
		return err
	}
	rowsAff, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAff == 0 {
		return ErrNotFound
	}
	return nil
}

// paketDiBawahDPTx menghitung paket kategori ini yang harga kamar termurahnya di bawah DP yang akan berlaku:
// DP baru kategori, atau DP brand paket bila DP kategori dikosongkan (nil).
func paketDiBawahDPTx(ctx context.Context, tx *sql.Tx, id int64, dp *float64) (int, error) {
	var n int
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedules s JOIN brands br ON br.id = s.brand_id
		WHERE s.category_id = ? AND LEAST(s.harga_quad, s.harga_triple, s.harga_double) < COALESCE(?, br.minimal_dp, 0)`, id, dp).Scan(&n)
	return n, err
}

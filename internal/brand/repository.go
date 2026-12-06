package brand

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"erp-azhan/api/internal/shared"

)

var ErrNotFound = errors.New("brand tidak ditemukan")
var ErrInUse = errors.New("tidak bisa dihapus, masih dipakai oleh paket lain")

type Repository struct {
	db *sql.DB
}

func NewRepository(db *sql.DB) *Repository {
	return &Repository{db: db}
}

const selectCols = `id, kode_brand, jamaah_counter, name, domain, whatsapp_number, email, phone, address, city, province, gmaps_url, jam_kantor, legalitas, ppiu_number, pihk_number, akreditasi, bank_name, bank_account_number, bank_account_holder, social_facebook, social_instagram, social_tiktok, social_youtube, logo_url, icon_url, primary_color, meta_title, meta_description, og_image_url, google_verification_code, minimal_dp, minimal_booking_seat, batas_pelunasan_hari, batas_booking_seat_hari, ketentuan_pembatalan, cashback_alumni, biaya_pendaftaran_agen, ujroh_closing, ujroh_pelunasan, ujroh_pembinaan, ujroh_repeat_booking, syarat_ketentuan_agen, gambar_rekrutmen_agen, benefit_agen, mou_agen, no_wa_admin_travel, pencairan_hari_proses, created_at`

func scanBrand(scanner interface{ Scan(dest ...any) error }, b *Brand) error {
	return scanner.Scan(
		&b.ID,
		&b.KodeBrand,
		&b.JamaahCounter,
		&b.Name,
		&b.Domain,
		&b.WhatsappNumber,
		&b.Email,
		&b.Phone,
		&b.Address,
		&b.City,
		&b.Province,
		&b.GmapsURL,
		&b.JamKantor,
		&b.Legalitas,
		&b.PPIUNumber,
		&b.PIHKNumber,
		&b.Akreditasi,
		&b.BankName,
		&b.BankAccountNumber,
		&b.BankAccountHolder,
		&b.SocialFacebook,
		&b.SocialInstagram,
		&b.SocialTiktok,
		&b.SocialYoutube,
		&b.LogoURL,
		&b.IconURL,
		&b.PrimaryColor,
		&b.MetaTitle,
		&b.MetaDescription,
		&b.OgImageURL,
		&b.GoogleVerificationCode,
		&b.MinimalDP,
		&b.MinimalBookingSeat,
		&b.BatasPelunasanHari,
		&b.BatasBookingSeatHari,
		&b.KetentuanPembatalan,
		&b.CashbackAlumni,
		&b.BiayaPendaftaranAgen,
		&b.UjrohClosing,
		&b.UjrohPelunasan,
		&b.UjrohPembinaan,
		&b.UjrohRepeatBooking,
		&b.SyaratKetentuanAgen,
		&b.GambarRekrutmenAgen,
		&b.BenefitAgen,
		&b.MouAgen,
		&b.NoWAAdminTravel,
		&b.PencairanHariProses,
		&b.CreatedAt,
	)
}

func (r *Repository) List(ctx context.Context) ([]Brand, error) {
	q := fmt.Sprintf(`SELECT %s FROM brands ORDER BY name ASC`, selectCols)
	rows, err := r.db.QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("brand.List Query: %w", err)
	}
	defer rows.Close()

	var result []Brand
	for rows.Next() {
		var b Brand
		if err := scanBrand(rows, &b); err != nil {
			return nil, fmt.Errorf("brand.List Scan: %w", err)
		}
		result = append(result, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("brand.List Rows: %w", err)
	}

	if result == nil {
		result = []Brand{}
	}

	return result, nil
}

func (r *Repository) GetByID(ctx context.Context, id uint64) (*Brand, error) {
	q := fmt.Sprintf(`SELECT %s FROM brands WHERE id = ?`, selectCols)
	var b Brand
	err := scanBrand(r.db.QueryRowContext(ctx, q, id), &b)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("brand.GetByID: %w", err)
	}
	return &b, nil
}

func (r *Repository) GetByDomain(ctx context.Context, domain string) (*Brand, error) {
	q := fmt.Sprintf(`SELECT %s FROM brands WHERE domain = ?`, selectCols)
	var b Brand
	err := scanBrand(r.db.QueryRowContext(ctx, q, domain), &b)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil // return nil (bukan error) kalau tidak ketemu
		}
		return nil, fmt.Errorf("brand.GetByDomain: %w", err)
	}
	return &b, nil
}

func (r *Repository) GetByKodeBrand(ctx context.Context, kode string) (*Brand, error) {
	q := fmt.Sprintf(`SELECT %s FROM brands WHERE UPPER(kode_brand) = UPPER(?)`, selectCols)
	var b Brand
	err := scanBrand(r.db.QueryRowContext(ctx, q, kode), &b)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil // return nil if not found
		}
		return nil, fmt.Errorf("brand.GetByKodeBrand: %w", err)
	}
	return &b, nil
}

func (r *Repository) Create(ctx context.Context, req CreateBrandRequest) (*Brand, error) {
	const q = `
		INSERT INTO brands (
			kode_brand, name, domain, whatsapp_number, email, phone, address, city, province, gmaps_url, jam_kantor, legalitas, ppiu_number, pihk_number, akreditasi,
			bank_name, bank_account_number, bank_account_holder,
			social_facebook, social_instagram, social_tiktok, social_youtube,
			logo_url, icon_url, primary_color,
			meta_title, meta_description, og_image_url, google_verification_code, minimal_dp, minimal_booking_seat,
			batas_pelunasan_hari, batas_booking_seat_hari, ketentuan_pembatalan, cashback_alumni,
			biaya_pendaftaran_agen, ujroh_closing, ujroh_pelunasan, ujroh_pembinaan, ujroh_repeat_booking, syarat_ketentuan_agen, gambar_rekrutmen_agen, benefit_agen, mou_agen, no_wa_admin_travel, pencairan_hari_proses
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	res, err := r.db.ExecContext(ctx, q,
		req.KodeBrand, req.Name, req.Domain, req.WhatsappNumber, req.Email, req.Phone, req.Address, req.City, req.Province, req.GmapsURL, req.JamKantor, req.Legalitas, req.PPIUNumber, req.PIHKNumber, req.Akreditasi,
		req.BankName, req.BankAccountNumber, req.BankAccountHolder,
		req.SocialFacebook, req.SocialInstagram, req.SocialTiktok, req.SocialYoutube,
		req.LogoURL, req.IconURL, req.PrimaryColor,
		req.MetaTitle, req.MetaDescription, req.OgImageURL, req.GoogleVerificationCode, req.MinimalDP, req.MinimalBookingSeat,
		req.BatasPelunasanHari, req.BatasBookingSeatHari, req.KetentuanPembatalan, req.CashbackAlumni,
		req.BiayaPendaftaranAgen, req.UjrohClosing, req.UjrohPelunasan, req.UjrohPembinaan, req.UjrohRepeatBooking, req.SyaratKetentuanAgen, req.GambarRekrutmenAgen, req.BenefitAgen, req.MouAgen, req.NoWAAdminTravel, req.PencairanHariProses,
	)
	if err != nil {
		return nil, fmt.Errorf("brand.Create Exec: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("brand.Create LastInsertId: %w", err)
	}

	return r.GetByID(ctx, uint64(id))
}

// Update menyimpan brand. Bila komisi bawaan (ujroh_closing, ujroh_pembinaan) berubah, perubahannya
// dicatat di brand_komisi_log dalam transaksi yang sama; adminID 0 dicatat sebagai NULL.
func (r *Repository) Update(ctx context.Context, id uint64, req UpdateBrandRequest, adminID int64) (*Brand, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("brand.Update Begin: %w", err)
	}
	defer tx.Rollback()

	var langsungLama, pelunasanLama, pembinaanLama float64
	err = tx.QueryRowContext(ctx, `SELECT ujroh_closing, ujroh_pelunasan, ujroh_pembinaan FROM brands WHERE id = ? FOR UPDATE`, id).
		Scan(&langsungLama, &pelunasanLama, &pembinaanLama)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("brand.Update baca komisi lama: %w", err)
	}

	const q = `
		UPDATE brands 
		SET kode_brand = ?, name = ?, domain = ?, whatsapp_number = ?, email = ?, phone = ?, address = ?, city = ?, province = ?, gmaps_url = ?, jam_kantor = ?, legalitas = ?, ppiu_number = ?, pihk_number = ?, akreditasi = ?,
		    bank_name = ?, bank_account_number = ?, bank_account_holder = ?,
		    social_facebook = ?, social_instagram = ?, social_tiktok = ?, social_youtube = ?,
		    logo_url = ?, icon_url = ?, primary_color = ?,
		    meta_title = ?, meta_description = ?, og_image_url = ?, google_verification_code = ?, minimal_dp = ?, minimal_booking_seat = ?,
		    batas_pelunasan_hari = ?, batas_booking_seat_hari = ?, ketentuan_pembatalan = ?, cashback_alumni = ?,
		    biaya_pendaftaran_agen = ?, ujroh_closing = ?, ujroh_pelunasan = ?, ujroh_pembinaan = ?, ujroh_repeat_booking = ?, syarat_ketentuan_agen = ?, gambar_rekrutmen_agen = ?, benefit_agen = ?, mou_agen = ?, no_wa_admin_travel = ?, pencairan_hari_proses = ?
		WHERE id = ?
	`
	_, err = tx.ExecContext(ctx, q,
		req.KodeBrand, req.Name, req.Domain, req.WhatsappNumber, req.Email, req.Phone, req.Address, req.City, req.Province, req.GmapsURL, req.JamKantor, req.Legalitas, req.PPIUNumber, req.PIHKNumber, req.Akreditasi,
		req.BankName, req.BankAccountNumber, req.BankAccountHolder,
		req.SocialFacebook, req.SocialInstagram, req.SocialTiktok, req.SocialYoutube,
		req.LogoURL, req.IconURL, req.PrimaryColor,
		req.MetaTitle, req.MetaDescription, req.OgImageURL, req.GoogleVerificationCode, req.MinimalDP, req.MinimalBookingSeat,
		req.BatasPelunasanHari, req.BatasBookingSeatHari, req.KetentuanPembatalan, req.CashbackAlumni,
		req.BiayaPendaftaranAgen, req.UjrohClosing, req.UjrohPelunasan, req.UjrohPembinaan, req.UjrohRepeatBooking, req.SyaratKetentuanAgen, req.GambarRekrutmenAgen, req.BenefitAgen, req.MouAgen, req.NoWAAdminTravel, req.PencairanHariProses,
		id,
	)
	if err != nil {
		return nil, fmt.Errorf("brand.Update Exec: %w", err)
	}

	if langsungLama != req.UjrohClosing || pelunasanLama != req.UjrohPelunasan || pembinaanLama != req.UjrohPembinaan {
		var oleh any
		if adminID > 0 {
			oleh = adminID
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO brand_komisi_log
			  (brand_id, komisi_langsung_lama, komisi_langsung_baru, komisi_pelunasan_lama, komisi_pelunasan_baru, bonus_pembinaan_lama, bonus_pembinaan_baru, diubah_oleh)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			id, langsungLama, req.UjrohClosing, pelunasanLama, req.UjrohPelunasan, pembinaanLama, req.UjrohPembinaan, oleh); err != nil {
			return nil, fmt.Errorf("brand.Update catat log komisi: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("brand.Update Commit: %w", err)
	}

	return r.GetByID(ctx, id)
}

func (r *Repository) Delete(ctx context.Context, id uint64) error {
	const q = `DELETE FROM brands WHERE id = ?`
	res, err := r.db.ExecContext(ctx, q, id)
	if err != nil {
		if shared.IsFKDipakai(err) {
			return ErrInUse
		}
		return fmt.Errorf("brand.Delete Exec: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// NilaiTahapBayarBrand membaca nilai tahap bayar brand yang disebut (urutan tidak dijamin), untuk modul kategori yang
// memeriksa nilai efektifnya (ADR 0008). q boleh transaksi pemanggil.
func NilaiTahapBayarBrand(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, ids []int64) ([]shared.NilaiTahapBayar, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := q.QueryContext(ctx, `SELECT minimal_dp, minimal_booking_seat, batas_booking_seat_hari, batas_pelunasan_hari
		FROM brands WHERE id IN (?`+strings.Repeat(",?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, fmt.Errorf("brand: baca tahap bayar: %w", err)
	}
	defer rows.Close()
	var out []shared.NilaiTahapBayar
	for rows.Next() {
		var n shared.NilaiTahapBayar
		if err := rows.Scan(&n.DP, &n.BookingSeat, &n.BatasBookingSeatHari, &n.BatasPelunasanHari); err != nil {
			return nil, fmt.Errorf("brand: baca tahap bayar: %w", err)
		}
		out = append(out, n)
	}
	return out, rows.Err()
}


func (r *Repository) ValidateMinimalDP(ctx context.Context, id uint64, dp float64) (bool, error) {
	var invalid int
	// Hanya paket yang DP-nya ikut brand: tanpa kategori, atau kategorinya tidak mengisi DP (migrasi 170).
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schedules s LEFT JOIN package_categories pc ON pc.id = s.category_id
		WHERE s.brand_id=? AND pc.minimal_dp IS NULL AND LEAST(s.harga_quad,s.harga_triple,s.harga_double) < ?`, id, dp).Scan(&invalid)
	return invalid == 0, err
}

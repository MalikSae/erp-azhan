package landingpage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/go-sql-driver/mysql"

	"erp-azhan/api/internal/metacapi"
)

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

const kolom = `l.id, l.brand_id, b.name, b.domain, l.nama, l.slug, l.kategori, l.status, l.jadi_default,
	l.tombol_teks, l.tombol_url, l.tombol_warna, l.tombol_warna_teks, l.tombol_warna_latar, l.tombol_sticky,
	DATE_FORMAT(l.updated_at, '%Y-%m-%dT%H:%i:%s'),
	a.id, a.nama_lengkap, a.kode_referral, a.status_agen,
	(SELECT COUNT(*) FROM landing_page_section s WHERE s.landing_page_id = l.id)`

const dari = ` FROM landing_pages l
	JOIN brands b ON b.id = l.brand_id
	LEFT JOIN customer_accounts a ON a.id = l.agen_akun_id`

func scan(sc interface{ Scan(...any) error }) (*LandingPage, error) {
	var l LandingPage
	var domain, teks, alamat, agenNama, agenKode, agenStatus sql.NullString
	var jadiDefault, agenID sql.NullInt64
	err := sc.Scan(&l.ID, &l.BrandID, &l.BrandNama, &domain, &l.Nama, &l.Slug, &l.Kategori, &l.Status, &jadiDefault,
		&teks, &alamat, &l.Tombol.Warna, &l.Tombol.WarnaTeks, &l.Tombol.WarnaLatar, &l.Tombol.Sticky, &l.UpdatedAt,
		&agenID, &agenNama, &agenKode, &agenStatus, &l.JumlahSection)
	if err != nil {
		return nil, err
	}
	l.JadiDefault = jadiDefault.Valid
	l.Tombol.Teks, l.Tombol.URL = teks.String, alamat.String
	if agenID.Valid {
		l.Agen = &Agen{ID: agenID.Int64, Nama: agenNama.String, Aktif: agenStatus.String == "aktif"}
		if agenKode.Valid && agenKode.String != "" {
			l.Agen.Kode = &agenKode.String
		}
	}
	if d := strings.TrimSpace(domain.String); d != "" {
		t := "https://" + d + "/landing/" + l.Slug
		l.Tautan = &t
	}
	l.Section = []Section{}
	return &l, nil
}

// Daftar: landing page satu brand (brandID 0 = semua brand), terbaru diubah dulu. Tanpa isi section.
func Daftar(ctx context.Context, q querier, brandID int64) ([]LandingPage, error) {
	query, args := `SELECT `+kolom+dari, []any{}
	if brandID > 0 {
		query += ` WHERE l.brand_id = ?`
		args = append(args, brandID)
	}
	rows, err := q.QueryContext(ctx, query+` ORDER BY l.updated_at DESC, l.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []LandingPage{}
	for rows.Next() {
		l, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *l)
	}
	return items, rows.Err()
}

func bacaSection(ctx context.Context, q querier, id int64) ([]Section, error) {
	rows, err := q.QueryContext(ctx, `SELECT gambar_url, lebar, tinggi FROM landing_page_section WHERE landing_page_id = ? ORDER BY urutan, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Section{}
	for rows.Next() {
		var s Section
		if err := rows.Scan(&s.GambarURL, &s.Lebar, &s.Tinggi); err != nil {
			return nil, err
		}
		items = append(items, s)
	}
	return items, rows.Err()
}

// Ambil: satu landing page lengkap dengan section dan pengaturan Meta. scope = brand admin brand (nil = holding).
func Ambil(ctx context.Context, q querier, id int64, scope *int64) (*LandingPage, error) {
	query, args := `SELECT `+kolom+dari+` WHERE l.id = ?`, []any{id}
	if scope != nil {
		query += ` AND l.brand_id = ?`
		args = append(args, *scope)
	}
	l, err := scan(q.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTidakAda
	}
	if err != nil {
		return nil, err
	}
	if l.Section, err = bacaSection(ctx, q, id); err != nil {
		return nil, err
	}
	if l.Meta, err = metacapi.BacaKonfigLanding(ctx, q, id); err != nil {
		return nil, err
	}
	return l, nil
}

// galatBentrok: dua admin menyimpan default di brand yang sama pada saat bersamaan. Keduanya lolos cekDefault (belum ada
// baris untuk dikunci), lalu MySQL membatalkan salah satunya (deadlock 1213). Yang batal dijawab 409 seperti default kedua.
func galatBentrok(err error, in Input) error {
	var me *mysql.MySQLError
	if in.JadiDefault && errors.As(err, &me) && me.Number == 1213 {
		return konflik("Sudah ada landing page default. Lepas centangnya dulu.")
	}
	return err
}

func galatUnik(err error) error {
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1062 {
		if strings.Contains(me.Message, "uq_landing_pages_default") {
			return konflik("Sudah ada landing page default. Lepas centangnya dulu.")
		}
		return galat("Slug sudah dipakai landing page lain.")
	}
	return err
}

func galatMeta(err error) error {
	var g *metacapi.GalatIsian
	if errors.As(err, &g) {
		return galat(g.Pesan)
	}
	return err
}

func nullTeks(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullID(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func nullAdmin(id int64) any {
	if id > 0 {
		return id
	}
	return nil
}

// satuAtauNull: kolom jadi_default bernilai 1 atau NULL (indeks unik per brand).
func satuAtauNull(v bool) any {
	if v {
		return 1
	}
	return nil
}

// cekDefault menolak default kedua di brand yang sama (L3). Baris default dikunci sampai transaksi selesai.
func cekDefault(ctx context.Context, tx *sql.Tx, brandID, kecuali int64) error {
	var nama string
	err := tx.QueryRowContext(ctx, `SELECT nama FROM landing_pages WHERE brand_id = ? AND jadi_default = 1 AND id <> ? FOR UPDATE`,
		brandID, kecuali).Scan(&nama)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return konflik(fmt.Sprintf("Default sudah dipakai %s. Lepas centangnya dulu.", nama))
}

// cekAgen: agen aktif di brand yang sama (L5).
func cekAgen(ctx context.Context, q querier, brandID, akunID int64) error {
	var aktif bool
	err := q.QueryRowContext(ctx, `SELECT status_agen = 'aktif' FROM customer_accounts WHERE id = ? AND brand_id = ? AND dihapus_at IS NULL`,
		akunID, brandID).Scan(&aktif)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !aktif) {
		return galat("Pilih agen aktif.")
	}
	return err
}

func isiSection(dirUnggah string, in *Input) error {
	for i := range in.Section {
		lebar, tinggi, err := BacaGambar(dirUnggah, in.Section[i].GambarURL)
		if err != nil {
			return err
		}
		in.Section[i].Lebar, in.Section[i].Tinggi = lebar, tinggi
	}
	return nil
}

func simpanSection(ctx context.Context, tx *sql.Tx, id int64, section []Section) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM landing_page_section WHERE landing_page_id = ?`, id); err != nil {
		return err
	}
	for i, s := range section {
		if _, err := tx.ExecContext(ctx, `INSERT INTO landing_page_section (landing_page_id, urutan, gambar_url, lebar, tinggi) VALUES (?, ?, ?, ?, ?)`,
			id, i+1, s.GambarURL, s.Lebar, s.Tinggi); err != nil {
			return err
		}
	}
	return nil
}

// Buat menyimpan landing page baru beserta section dan pengaturan Meta dalam satu transaksi.
func Buat(ctx context.Context, db *sql.DB, dirUnggah string, adminID int64, in Input) (int64, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	id, err := buat(ctx, tx, dirUnggah, adminID, in)
	if err != nil {
		return 0, galatBentrok(err, in)
	}
	return id, tx.Commit()
}

func buat(ctx context.Context, tx *sql.Tx, dirUnggah string, adminID int64, in Input) (int64, error) {
	if err := in.validasi(); err != nil {
		return 0, err
	}
	if err := isiSection(dirUnggah, &in); err != nil {
		return 0, err
	}
	if in.AgenAkunID != nil {
		if err := cekAgen(ctx, tx, in.BrandID, *in.AgenAkunID); err != nil {
			return 0, err
		}
	}
	if in.JadiDefault {
		if err := cekDefault(ctx, tx, in.BrandID, 0); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO landing_pages (brand_id, nama, slug, kategori, status, jadi_default, agen_akun_id,
			tombol_teks, tombol_url, tombol_warna, tombol_warna_teks, tombol_warna_latar, tombol_sticky, dibuat_oleh)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.BrandID, in.Nama, in.Slug, in.Kategori, in.Status, satuAtauNull(in.JadiDefault), nullID(in.AgenAkunID),
		nullTeks(in.Tombol.Teks), nullTeks(in.Tombol.URL), in.Tombol.Warna, in.Tombol.WarnaTeks, in.Tombol.WarnaLatar, in.Tombol.Sticky, nullAdmin(adminID))
	if err != nil {
		return 0, galatUnik(err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := simpanSection(ctx, tx, id, in.Section); err != nil {
		return 0, err
	}
	if err := metacapi.SimpanKonfigLanding(ctx, tx, id, in.BrandID, adminID, in.Meta); err != nil {
		return 0, galatMeta(err)
	}
	return id, nil
}

// Ubah memperbarui landing page; section diganti seluruhnya. Brand tidak bisa dipindah.
func Ubah(ctx context.Context, db *sql.DB, dirUnggah string, id int64, scope *int64, adminID int64, in Input) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := ubah(ctx, tx, dirUnggah, id, scope, adminID, in); err != nil {
		return galatBentrok(err, in)
	}
	return tx.Commit()
}

func ubah(ctx context.Context, tx *sql.Tx, dirUnggah string, id int64, scope *int64, adminID int64, in Input) error {
	if err := in.validasi(); err != nil {
		return err
	}
	if err := isiSection(dirUnggah, &in); err != nil {
		return err
	}
	var brandID int64
	var agenLama sql.NullInt64
	query, args := `SELECT brand_id, agen_akun_id FROM landing_pages WHERE id = ?`, []any{id}
	if scope != nil {
		query += ` AND brand_id = ?`
		args = append(args, *scope)
	}
	err := tx.QueryRowContext(ctx, query+` FOR UPDATE`, args...).Scan(&brandID, &agenLama)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTidakAda
	}
	if err != nil {
		return err
	}
	// Agen yang sudah terpasang boleh tetap walau kini nonaktif; agen baru harus aktif.
	if in.AgenAkunID != nil && (!agenLama.Valid || agenLama.Int64 != *in.AgenAkunID) {
		if err := cekAgen(ctx, tx, brandID, *in.AgenAkunID); err != nil {
			return err
		}
	}
	if in.JadiDefault {
		if err := cekDefault(ctx, tx, brandID, id); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE landing_pages SET nama = ?, slug = ?, kategori = ?, status = ?, jadi_default = ?, agen_akun_id = ?,
			tombol_teks = ?, tombol_url = ?, tombol_warna = ?, tombol_warna_teks = ?, tombol_warna_latar = ?, tombol_sticky = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?`,
		in.Nama, in.Slug, in.Kategori, in.Status, satuAtauNull(in.JadiDefault), nullID(in.AgenAkunID),
		nullTeks(in.Tombol.Teks), nullTeks(in.Tombol.URL), in.Tombol.Warna, in.Tombol.WarnaTeks, in.Tombol.WarnaLatar, in.Tombol.Sticky, id)
	if err != nil {
		return galatUnik(err)
	}
	if err := simpanSection(ctx, tx, id, in.Section); err != nil {
		return err
	}
	if err := metacapi.SimpanKonfigLanding(ctx, tx, id, brandID, adminID, in.Meta); err != nil {
		return galatMeta(err)
	}
	return nil
}

// Hapus menghapus landing page beserta section dan pengaturan Meta-nya.
func Hapus(ctx context.Context, q querier, id int64, scope *int64) error {
	query, args := `DELETE FROM landing_pages WHERE id = ?`, []any{id}
	if scope != nil {
		query += ` AND brand_id = ?`
		args = append(args, *scope)
	}
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTidakAda
	}
	return nil
}

func publik(ctx context.Context, q querier, syarat string, args ...any) (*Publik, error) {
	l, err := scan(q.QueryRowContext(ctx, `SELECT `+kolom+dari+` WHERE l.status = 'tayang' AND `+syarat, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrTidakAda
	}
	if err != nil {
		return nil, err
	}
	p := &Publik{ID: l.ID, Nama: l.Nama, Slug: l.Slug, Kategori: l.Kategori, JadiDefault: l.JadiDefault}
	if p.Section, err = bacaSection(ctx, q, l.ID); err != nil {
		return nil, err
	}
	if l.Tombol.Teks != "" {
		t := l.Tombol
		p.Tombol = &t
	}
	if l.Agen != nil && l.Agen.Aktif && l.Agen.Kode != nil {
		p.KodeAgen = *l.Agen.Kode
	}
	if p.PixelIDs, err = metacapi.PixelIDLanding(ctx, q, l.ID); err != nil {
		return nil, err
	}
	return p, nil
}

// AmbilPublik: landing page Tayang menurut slug.
func AmbilPublik(ctx context.Context, q querier, brandID int64, slug string) (*Publik, error) {
	return publik(ctx, q, `l.brand_id = ? AND l.slug = ?`, brandID, slug)
}

// AmbilDefault: landing page Rekrutmen Agen default yang Tayang (pengganti /jadi-agen).
func AmbilDefault(ctx context.Context, q querier, brandID int64) (*Publik, error) {
	return publik(ctx, q, `l.brand_id = ? AND l.jadi_default = 1`, brandID)
}

// idTayang: id landing page Tayang milik brand, untuk event CAPI. 0 bila tidak ada.
func idTayang(ctx context.Context, q querier, brandID, id int64) (int64, error) {
	var ada int64
	err := q.QueryRowContext(ctx, `SELECT id FROM landing_pages WHERE id = ? AND brand_id = ? AND status = 'tayang'`, id, brandID).Scan(&ada)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return ada, err
}

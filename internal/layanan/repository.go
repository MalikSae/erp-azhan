package layanan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"erp-azhan/api/internal/notifikasi"

	"github.com/go-sql-driver/mysql"
)

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Buat menyimpan layanan baru. Gambar diperiksa di disk.
func Buat(ctx context.Context, q querier, dirUnggah string, adminID int64, in Input) (int64, error) {
	if err := in.validasi(); err != nil {
		return 0, err
	}
	if err := CekGambar(dirUnggah, in.GambarURL); err != nil {
		return 0, err
	}
	res, err := q.ExecContext(ctx, `INSERT INTO layanan
		(brand_id, nama, slug, gambar_url, deskripsi, harga, stok, instruksi_catatan, catatan_wajib, komisi_agen, status, tampil_katalog, dibuat_oleh)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.BrandID, in.Nama, in.Slug, in.GambarURL, in.Deskripsi, in.Harga, nullStok(in.Stok), nullTeks(in.InstruksiCatatan),
		in.CatatanWajib, nullFloat(in.KomisiAgen), in.Status, in.TampilKatalog, nolNull(adminID))
	if err != nil {
		return 0, galatUnik(err)
	}
	return res.LastInsertId()
}

// Ubah memperbarui layanan. Brand tidak bisa dipindah. scope: brand admin (nil = holding).
func Ubah(ctx context.Context, q querier, dirUnggah string, id int64, scope *int64, in Input) error {
	lama, err := Ambil(ctx, q, id, scope)
	if err != nil {
		return err
	}
	in.BrandID = lama.BrandID
	if in.Slug == "" {
		in.Slug = lama.Slug // slug tidak ikut berubah saat nama diganti
	}
	if err := in.validasi(); err != nil {
		return err
	}
	if in.GambarURL != lama.GambarURL {
		if err := CekGambar(dirUnggah, in.GambarURL); err != nil {
			return err
		}
	}
	_, err = q.ExecContext(ctx, `UPDATE layanan SET nama=?, slug=?, gambar_url=?, deskripsi=?, harga=?, stok=?,
		instruksi_catatan=?, catatan_wajib=?, komisi_agen=?, status=?, tampil_katalog=? WHERE id=?`,
		in.Nama, in.Slug, in.GambarURL, in.Deskripsi, in.Harga, nullStok(in.Stok), nullTeks(in.InstruksiCatatan),
		in.CatatanWajib, nullFloat(in.KomisiAgen), in.Status, in.TampilKatalog, id)
	return galatUnik(err)
}

// Hapus menghapus layanan yang belum pernah dipesan.
func Hapus(ctx context.Context, q querier, id int64, scope *int64) error {
	l, err := Ambil(ctx, q, id, scope)
	if err != nil {
		return err
	}
	if l.JumlahPesanan > 0 {
		return konflik("Layanan sudah pernah dipesan. Ubah status ke Draf.")
	}
	_, err = q.ExecContext(ctx, `DELETE FROM layanan WHERE id = ?`, id)
	var me *mysql.MySQLError
	if errors.As(err, &me) && me.Number == 1451 {
		return konflik("Layanan sudah pernah dipesan. Ubah status ke Draf.")
	}
	return err
}

const kolomLayanan = `l.id, l.brand_id, b.name, l.nama, l.slug, l.gambar_url, l.deskripsi, l.harga, l.stok, l.instruksi_catatan,
	l.catatan_wajib, l.komisi_agen, l.status, l.tampil_katalog, l.created_at, b.domain,
	(SELECT COUNT(*) FROM pesanan_layanan p WHERE p.layanan_id = l.id)`

func scanLayanan(sc interface{ Scan(...any) error }) (Layanan, error) {
	var l Layanan
	var stok sql.NullInt64
	var instruksi, domain sql.NullString
	var komisi sql.NullFloat64
	err := sc.Scan(&l.ID, &l.BrandID, &l.BrandNama, &l.Nama, &l.Slug, &l.GambarURL, &l.Deskripsi, &l.Harga, &stok, &instruksi,
		&l.CatatanWajib, &komisi, &l.Status, &l.TampilKatalog, &l.CreatedAt, &domain, &l.JumlahPesanan)
	if err != nil {
		return l, err
	}
	if stok.Valid {
		l.Stok = &stok.Int64
	}
	if instruksi.Valid {
		l.InstruksiCatatan = &instruksi.String
	}
	if komisi.Valid {
		l.KomisiAgen = &komisi.Float64
	}
	if d := strings.TrimSpace(domain.String); d != "" {
		t := "https://" + d + "/layanan/" + l.Slug
		l.Tautan = &t
	}
	return l, nil
}

// Ambil satu layanan untuk admin. scope: brand admin (nil = holding).
func Ambil(ctx context.Context, q querier, id int64, scope *int64) (Layanan, error) {
	query := `SELECT ` + kolomLayanan + ` FROM layanan l JOIN brands b ON b.id = l.brand_id WHERE l.id = ?`
	args := []any{id}
	if scope != nil {
		query += ` AND l.brand_id = ?`
		args = append(args, *scope)
	}
	l, err := scanLayanan(q.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrTidakAda
	}
	return l, err
}

// Daftar layanan untuk admin, terbaru dulu. brandID 0 = semua brand (holding).
func Daftar(ctx context.Context, q querier, brandID int64, cari string) ([]Layanan, error) {
	query := `SELECT ` + kolomLayanan + ` FROM layanan l JOIN brands b ON b.id = l.brand_id WHERE 1=1`
	args := []any{}
	if brandID > 0 {
		query += ` AND l.brand_id = ?`
		args = append(args, brandID)
	}
	if c := strings.TrimSpace(cari); c != "" {
		query += ` AND l.nama LIKE ?`
		args = append(args, "%"+c+"%")
	}
	query += ` ORDER BY l.created_at DESC, l.id DESC`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("layanan: daftar: %w", err)
	}
	defer rows.Close()
	out := []Layanan{}
	for rows.Next() {
		l, err := scanLayanan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// sqlKatalog: layanan yang tampil di katalog (tayang, tampil di katalog, stok tersedia); alias l.
const sqlKatalog = `l.status = 'tayang' AND l.tampil_katalog = TRUE AND (l.stok IS NULL OR l.stok > 0)`

// Katalog: layanan tayang yang tampil di katalog brand, terbaru dulu. Tanpa deskripsi.
func Katalog(ctx context.Context, q querier, brandID int64) ([]Publik, error) {
	rows, err := q.QueryContext(ctx, `SELECT l.id, l.nama, l.slug, l.gambar_url, l.harga, l.stok
		FROM layanan l WHERE l.brand_id = ? AND `+sqlKatalog+` ORDER BY l.created_at DESC, l.id DESC`, brandID)
	if err != nil {
		return nil, fmt.Errorf("layanan: katalog: %w", err)
	}
	defer rows.Close()
	out := []Publik{}
	for rows.Next() {
		p := Publik{TampilKatalog: true}
		var stok sql.NullInt64
		if err := rows.Scan(&p.ID, &p.Nama, &p.Slug, &p.GambarURL, &p.Harga, &stok); err != nil {
			return nil, err
		}
		if stok.Valid {
			p.SisaStok = &stok.Int64
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DetailPublik: layanan tayang menurut slug, termasuk yang tidak tampil di katalog (tautan langsung) dan yang habis.
// Komisi agen dikembalikan terpisah; pemanggil hanya meneruskannya ke agen aktif.
func DetailPublik(ctx context.Context, q querier, brandID int64, slug string) (Publik, *float64, error) {
	var p Publik
	var stok sql.NullInt64
	var instruksi sql.NullString
	var komisi sql.NullFloat64
	err := q.QueryRowContext(ctx, `SELECT l.id, l.nama, l.slug, l.gambar_url, l.deskripsi, l.harga, l.instruksi_catatan,
			l.catatan_wajib, l.stok, l.tampil_katalog, l.komisi_agen
		FROM layanan l WHERE l.brand_id = ? AND l.slug = ? AND l.status = 'tayang'`, brandID, strings.ToLower(strings.TrimSpace(slug))).
		Scan(&p.ID, &p.Nama, &p.Slug, &p.GambarURL, &p.Deskripsi, &p.Harga, &instruksi, &p.CatatanWajib, &stok, &p.TampilKatalog, &komisi)
	if errors.Is(err, sql.ErrNoRows) {
		return p, nil, ErrTidakAda
	}
	if err != nil {
		return p, nil, err
	}
	if instruksi.Valid {
		p.InstruksiCatatan = &instruksi.String
	}
	if stok.Valid {
		p.SisaStok = &stok.Int64
		p.Habis = stok.Int64 <= 0
	}
	var k *float64
	if komisi.Valid {
		k = &komisi.Float64
	}
	return p, k, nil
}

type txStarter interface {
	BeginTx(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error)
}

func denganTx(ctx context.Context, db txStarter, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// kodeBaru mengambil nomor urut berikutnya untuk brand dan bulan itu: {KODE BRAND}-L{YYMM}{urut 4 digit}.
func kodeBaru(ctx context.Context, tx *sql.Tx, brandID int64, now time.Time) (string, error) {
	var kodeBrand sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT kode_brand FROM brands WHERE id = ?`, brandID).Scan(&kodeBrand); err != nil {
		return "", err
	}
	kb := strings.ToUpper(strings.TrimSpace(kodeBrand.String))
	if kb == "" {
		return "", konflik("Kode brand belum diatur.")
	}
	per := periode(now)
	if _, err := tx.ExecContext(ctx, `INSERT INTO pesanan_layanan_nomor (brand_id, periode, nomor) VALUES (?, ?, 1)
		ON DUPLICATE KEY UPDATE nomor = nomor + 1`, brandID, per); err != nil {
		return "", err
	}
	var nomor int
	if err := tx.QueryRowContext(ctx, `SELECT nomor FROM pesanan_layanan_nomor WHERE brand_id = ? AND periode = ?`, brandID, per).Scan(&nomor); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s-L%s%04d", kb, per, nomor), nil
}

func kunciLayanan(ctx context.Context, tx *sql.Tx, id int64) (layananTerkunci, error) {
	var l layananTerkunci
	err := tx.QueryRowContext(ctx, `SELECT id, brand_id, nama, status, harga, stok, instruksi_catatan, catatan_wajib, komisi_agen
		FROM layanan WHERE id = ? FOR UPDATE`, id).
		Scan(&l.id, &l.brandID, &l.nama, &l.status, &l.harga, &l.stok, &l.instruksi, &l.catatanWajib, &l.komisi)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrTidakAda
	}
	return l, err
}

// buatPesananTx membuat pesanan: brandAkun = brand akun pembeli; mandiri = checkout akun (batas bayar 24 jam).
func buatPesananTx(ctx context.Context, tx *sql.Tx, akunID, brandAkun int64, in InputPesanan, mandiri bool, adminID int64, now time.Time) (int64, error) {
	if in.Jumlah < 1 || int64(in.Jumlah) > maksJumlahKolom {
		return 0, galat("Jumlah tidak valid.")
	}
	l, err := kunciLayanan(ctx, tx, in.LayananID)
	if err != nil {
		return 0, err
	}
	if l.brandID != brandAkun || l.status != StatusTayang { // Draft tidak bisa dibeli, juga lewat admin
		return 0, ErrTidakAda
	}
	if l.harga*float64(in.Jumlah) > MaksTotal {
		return 0, galat("Total terlalu besar.")
	}
	catatan := teksOpsional(in.Catatan)
	if !l.instruksi.Valid {
		catatan = nil // kolom catatan tidak tampil
	}
	switch {
	case l.catatanWajib && catatan == nil:
		return 0, galat("Catatan wajib diisi.")
	case catatan != nil && utf8.RuneCountInString(*catatan) > MaksCatatan:
		return 0, galat("Catatan maksimal 2.000 karakter.")
	}
	stokDikurangi := false
	if l.stok.Valid {
		if l.stok.Int64 <= 0 {
			return 0, konflik("Stok habis.")
		}
		if int64(in.Jumlah) > l.stok.Int64 {
			return 0, konflik(fmt.Sprintf("Sisa stok %d.", l.stok.Int64))
		}
		if _, err := tx.ExecContext(ctx, `UPDATE layanan SET stok = stok - ? WHERE id = ?`, in.Jumlah, l.id); err != nil {
			return 0, err
		}
		stokDikurangi = true
	}
	kode, err := kodeBaru(ctx, tx, l.brandID, now)
	if err != nil {
		return 0, err
	}
	var batas any
	if mandiri {
		batas = now.Add(BatasBayar).UTC()
	}
	var komisi any
	if l.komisi.Valid {
		komisi = l.komisi.Float64
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO pesanan_layanan
		(kode, brand_id, layanan_id, akun_id, nama_layanan, harga, jumlah, total, komisi_per_unit, catatan, status,
		 stok_dikurangi, batas_bayar, dicatat_oleh)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		kode, l.brandID, l.id, akunID, l.nama, l.harga, in.Jumlah, l.harga*float64(in.Jumlah), komisi, nullTeks(catatan),
		PesananMenunggu, stokDikurangi, batas, nolNull(adminID))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// BuatMandiri: checkout akun pembeli di web atau app.
func BuatMandiri(ctx context.Context, db txStarter, akunID, brandAkun int64, in InputPesanan, now time.Time) (int64, error) {
	var id int64
	err := denganTx(ctx, db, func(tx *sql.Tx) error {
		var err error
		id, err = buatPesananTx(ctx, tx, akunID, brandAkun, in, true, 0, now)
		return err
	})
	return id, err
}

// BuatAdmin: pesanan yang dicatat admin untuk akun pembeli (mis. dari WA), tanpa batas bayar. Bila Dibayar,
// pesanan langsung diproses (bukti opsional, sudah divalidasi pemanggil). scope: brand admin (nil = holding).
func BuatAdmin(ctx context.Context, db txStarter, scope *int64, adminID int64, in InputPesanan, now time.Time) (int64, error) {
	var id int64
	err := denganTx(ctx, db, func(tx *sql.Tx) error {
		var brandAkun int64
		err := tx.QueryRowContext(ctx, `SELECT brand_id FROM customer_accounts WHERE id = ? AND dihapus_at IS NULL`, in.AkunID).Scan(&brandAkun)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && scope != nil && brandAkun != *scope) {
			return galat("Pilih akun pembeli.")
		}
		if err != nil {
			return err
		}
		if id, err = buatPesananTx(ctx, tx, in.AkunID, brandAkun, in, false, adminID, now); err != nil {
			return err
		}
		if in.Dibayar {
			return prosesTx(ctx, tx, id, adminID, teksOpsional(in.BuktiURL), now)
		}
		return nil
	})
	return id, err
}

func kunciPesanan(ctx context.Context, tx *sql.Tx, id int64, scope *int64) (pesananTerkunci, error) {
	var p pesananTerkunci
	query := `SELECT id, brand_id, akun_id, layanan_id, kode, nama_layanan, status, jumlah, stok_dikurangi, bukti_url, batas_bayar,
			komisi_per_unit, komisi_akun_id
		FROM pesanan_layanan WHERE id = ?`
	args := []any{id}
	if scope != nil {
		query += ` AND brand_id = ?`
		args = append(args, *scope)
	}
	err := tx.QueryRowContext(ctx, query+` FOR UPDATE`, args...).Scan(&p.id, &p.brandID, &p.akunID, &p.layananID, &p.kode, &p.nama,
		&p.status, &p.jumlah, &p.stokDikurangi, &p.bukti, &p.batas, &p.komisiPerUnit, &p.komisiAkun)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrPesananTidakAda
	}
	return p, err
}

func notif(ctx context.Context, tx *sql.Tx, p pesananTerkunci, judul, isi string) {
	notifikasi.KirimAman(ctx, tx, p.akunID, notifikasi.Notif{
		Jenis: notifikasi.JenisPesananLayanan, Judul: judul, Isi: notifikasi.Gabung(p.kode, isi),
		RefTipe: notifikasi.RefPesananLayanan, RefID: p.id,
		Kunci: fmt.Sprintf("layanan:%d:%s", p.id, strings.ToLower(judul)),
	})
}

// penerimaKomisi: upline akun pembeli bila agen aktif, mengikuti aturan penerima komisi booking (agen yang
// membeli sendiri tidak menerima komisi; komisinya ke upline agen itu). 0 = tanpa penerima.
func penerimaKomisi(ctx context.Context, tx *sql.Tx, akunID int64) (int64, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT u.id FROM customer_accounts a
		JOIN customer_accounts u ON u.id = a.upline_akun_id AND u.status_agen = 'aktif' AND u.dihapus_at IS NULL
		WHERE a.id = ? AND u.id <> a.id`, akunID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// prosesTx: pembayaran diterima, pesanan masuk diproses, komisi tercatat. buktiAdmin mengganti bukti bila diisi.
func prosesTx(ctx context.Context, tx *sql.Tx, id, adminID int64, buktiAdmin *string, now time.Time) error {
	p, err := kunciPesanan(ctx, tx, id, nil)
	if err != nil {
		return err
	}
	if p.status != PesananMenunggu {
		return konflik("Pesanan tidak menunggu pembayaran.")
	}
	var penerima int64
	var komisi any
	if p.komisiPerUnit.Valid && p.komisiPerUnit.Float64 > 0 {
		if penerima, err = penerimaKomisi(ctx, tx, p.akunID); err != nil {
			return err
		}
		if penerima > 0 {
			komisi = p.komisiPerUnit.Float64 * float64(p.jumlah)
		}
	}
	query := `UPDATE pesanan_layanan SET status = ?, diproses_at = ?, diverifikasi_oleh = ?, batas_bayar = NULL,
		bukti_ditolak_alasan = NULL, komisi_akun_id = ?, komisi_nominal = ?`
	args := []any{PesananDiproses, now.UTC(), nolNull(adminID), nolNull(penerima), komisi}
	if buktiAdmin != nil {
		query += `, bukti_url = ?, bukti_at = ?`
		args = append(args, *buktiAdmin, now.UTC())
	}
	if _, err := tx.ExecContext(ctx, query+` WHERE id = ?`, append(args, id)...); err != nil {
		return err
	}
	notif(ctx, tx, p, "Pesanan diproses", p.nama)
	return nil
}

// Verifikasi: admin menerima atau menolak bukti transfer. Menolak wajib beralasan; pembeli mengunggah ulang dan
// batas bayar diperpanjang 24 jam dari sekarang.
func Verifikasi(ctx context.Context, db txStarter, id int64, scope *int64, adminID int64, terima bool, alasan string, now time.Time) error {
	return denganTx(ctx, db, func(tx *sql.Tx) error {
		p, err := kunciPesanan(ctx, tx, id, scope)
		if err != nil {
			return err
		}
		if p.status != PesananMenunggu {
			return konflik("Pesanan tidak menunggu pembayaran.")
		}
		if !p.bukti.Valid {
			return konflik("Belum ada bukti transfer.")
		}
		if terima {
			return prosesTx(ctx, tx, id, adminID, nil, now)
		}
		alasan = strings.TrimSpace(alasan)
		switch {
		case alasan == "":
			return galat("Alasan penolakan wajib diisi.")
		case utf8.RuneCountInString(alasan) > MaksAlasan:
			return galat("Alasan maksimal 255 karakter.")
		}
		var batas any
		if p.batas.Valid {
			b := now.Add(BatasBayar)
			if p.batas.Time.After(b) {
				b = p.batas.Time
			}
			batas = b.UTC()
		}
		_, err = tx.ExecContext(ctx, `UPDATE pesanan_layanan SET bukti_url = NULL, bukti_at = NULL, bukti_ditolak_alasan = ?,
			batas_bayar = ? WHERE id = ?`, alasan, batas, id)
		return err
	})
}

// CatatBayar: admin mencatat pembayaran pesanan yang menunggu (bukti opsional, sudah divalidasi pemanggil).
func CatatBayar(ctx context.Context, db txStarter, id int64, scope *int64, adminID int64, bukti *string, now time.Time) error {
	return denganTx(ctx, db, func(tx *sql.Tx) error {
		if _, err := kunciPesanan(ctx, tx, id, scope); err != nil {
			return err
		}
		return prosesTx(ctx, tx, id, adminID, teksOpsional(bukti), now)
	})
}

// KirimBukti: pembeli mengunggah bukti transfer (berkas sudah divalidasi pemanggil).
func KirimBukti(ctx context.Context, db txStarter, id, akunID int64, bukti string, now time.Time) error {
	return denganTx(ctx, db, func(tx *sql.Tx) error {
		p, err := kunciPesanan(ctx, tx, id, nil)
		if err != nil {
			return err
		}
		if p.akunID != akunID {
			return ErrPesananTidakAda
		}
		if p.status != PesananMenunggu {
			return konflik("Pesanan tidak menunggu pembayaran.")
		}
		_, err = tx.ExecContext(ctx, `UPDATE pesanan_layanan SET bukti_url = ?, bukti_at = ?, bukti_ditolak_alasan = NULL WHERE id = ?`,
			bukti, now.UTC(), id)
		return err
	})
}

// Selesaikan: pesanan diproses ditandai selesai; komisi menjadi tersedia.
func Selesaikan(ctx context.Context, db txStarter, id int64, scope *int64, in InputSelesai, now time.Time) error {
	if err := in.validasi(); err != nil {
		return err
	}
	return denganTx(ctx, db, func(tx *sql.Tx) error {
		p, err := kunciPesanan(ctx, tx, id, scope)
		if err != nil {
			return err
		}
		if p.status != PesananDiproses {
			return konflik("Hanya pesanan diproses yang bisa diselesaikan.")
		}
		var jenis, hasil any
		if in.HasilURL != "" {
			jenis, hasil = in.HasilJenis, in.HasilURL
		}
		if _, err := tx.ExecContext(ctx, `UPDATE pesanan_layanan SET status = ?, selesai_at = ?, hasil_jenis = ?, hasil_url = ? WHERE id = ?`,
			PesananSelesai, now.UTC(), jenis, hasil, id); err != nil {
			return err
		}
		notif(ctx, tx, p, "Pesanan selesai", p.nama)
		return nil
	})
}

// batalTx membatalkan pesanan dan mengembalikan stok. adminID 0 = pembeli atau sistem. Komisi yang tercatat gugur
// dengan sendirinya (saldo hanya menghitung pesanan diproses dan selesai).
func batalTx(ctx context.Context, tx *sql.Tx, p pesananTerkunci, adminID int64, alasan string, beriTahu bool, now time.Time) error {
	if p.stokDikurangi {
		if _, err := tx.ExecContext(ctx, `UPDATE layanan SET stok = stok + ? WHERE id = ? AND stok IS NOT NULL`, p.jumlah, p.layananID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE pesanan_layanan SET status = ?, batal_at = ?, batal_alasan = ?, dibatalkan_oleh = ?,
		batas_bayar = NULL WHERE id = ?`, PesananBatal, now.UTC(), nullTeks(teksOpsional(&alasan)), nolNull(adminID), p.id); err != nil {
		return err
	}
	if beriTahu {
		notif(ctx, tx, p, "Pesanan dibatalkan", alasan)
	}
	return nil
}

// BatalAkun: pembeli membatalkan pesanannya sendiri, hanya saat menunggu pembayaran.
func BatalAkun(ctx context.Context, db txStarter, id, akunID int64, now time.Time) error {
	return denganTx(ctx, db, func(tx *sql.Tx) error {
		p, err := kunciPesanan(ctx, tx, id, nil)
		if err != nil {
			return err
		}
		if p.akunID != akunID {
			return ErrPesananTidakAda
		}
		if p.status != PesananMenunggu {
			return konflik("Pesanan tidak bisa dibatalkan.")
		}
		if p.bukti.Valid { // bukti terkirim: tunggu verifikasi admin
			return konflik("Bukti sudah dikirim.")
		}
		return batalTx(ctx, tx, p, 0, "", false, now)
	})
}

// BatalAdmin: admin membatalkan pesanan yang menunggu pembayaran atau diproses, wajib beralasan.
func BatalAdmin(ctx context.Context, db txStarter, id int64, scope *int64, adminID int64, alasan string, now time.Time) error {
	alasan = strings.TrimSpace(alasan)
	switch {
	case alasan == "":
		return galat("Alasan pembatalan wajib diisi.")
	case utf8.RuneCountInString(alasan) > MaksAlasan:
		return galat("Alasan maksimal 255 karakter.")
	}
	return denganTx(ctx, db, func(tx *sql.Tx) error {
		p, err := kunciPesanan(ctx, tx, id, scope)
		if err != nil {
			return err
		}
		if p.status != PesananMenunggu && p.status != PesananDiproses {
			return konflik("Pesanan tidak bisa dibatalkan.")
		}
		return batalTx(ctx, tx, p, adminID, alasan, true, now)
	})
}

// UbahCatatan: admin mengubah catatan pesanan yang belum selesai.
func UbahCatatan(ctx context.Context, db txStarter, id int64, scope *int64, catatan *string) error {
	c := teksOpsional(catatan)
	if c != nil && utf8.RuneCountInString(*c) > MaksCatatan {
		return galat("Catatan maksimal 2.000 karakter.")
	}
	return denganTx(ctx, db, func(tx *sql.Tx) error {
		p, err := kunciPesanan(ctx, tx, id, scope)
		if err != nil {
			return err
		}
		if p.status == PesananSelesai || p.status == PesananBatal {
			return konflik("Catatan pesanan selesai atau batal tidak bisa diubah.")
		}
		_, err = tx.ExecContext(ctx, `UPDATE pesanan_layanan SET catatan = ? WHERE id = ?`, nullTeks(c), id)
		return err
	})
}

// BatalkanLewatBatas membatalkan checkout mandiri yang lewat batas bayar tanpa bukti transfer yang menunggu
// verifikasi. Satu transaksi per pesanan dengan pemeriksaan ulang di bawah kunci baris.
func BatalkanLewatBatas(ctx context.Context, db *sql.DB, now time.Time) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT id FROM pesanan_layanan
		WHERE status = ? AND batas_bayar IS NOT NULL AND batas_bayar < ? AND bukti_url IS NULL LIMIT 200`, PesananMenunggu, now.UTC())
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	n := 0
	for _, id := range ids {
		err := denganTx(ctx, db, func(tx *sql.Tx) error {
			p, err := kunciPesanan(ctx, tx, id, nil)
			if err != nil {
				return err
			}
			if p.status != PesananMenunggu || p.bukti.Valid || !p.batas.Valid || !p.batas.Time.Before(now) {
				return nil
			}
			n++
			return batalTx(ctx, tx, p, 0, alasanLewat, true, now)
		})
		if err != nil {
			log.Printf("[WARN] pesanan layanan %d lewat batas: %v", id, err)
		}
	}
	return n, nil
}

// JalankanBatalOtomatis: worker tiap menit (lihat cmd/api mulaiWorker).
func JalankanBatalOtomatis(ctx context.Context, db *sql.DB, jeda time.Duration) {
	jalan := func() {
		if n, err := BatalkanLewatBatas(ctx, db, time.Now()); err != nil {
			log.Printf("[WARN] batal otomatis pesanan layanan: %v", err)
		} else if n > 0 {
			log.Printf("[INFO] %d pesanan layanan dibatalkan (lewat batas bayar)", n)
		}
	}
	jalan()
	t := time.NewTicker(jeda)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			jalan()
		}
	}
}

const kolomPesanan = `p.id, p.kode, p.brand_id, b.name, p.layanan_id, l.slug, l.gambar_url, p.nama_layanan, l.instruksi_catatan,
	p.harga, p.jumlah, p.total, p.catatan, p.status, p.batas_bayar, p.bukti_url, p.bukti_at, p.bukti_ditolak_alasan,
	p.diproses_at, p.selesai_at, p.hasil_jenis, p.hasil_url, p.batal_at, p.batal_alasan, p.created_at,
	p.akun_id, a.nama_lengkap, a.no_hp, p.komisi_per_unit, p.komisi_nominal, p.komisi_akun_id, ka.nama_lengkap,
	uc.display_name, uv.display_name, ub.display_name`

const joinPesanan = ` FROM pesanan_layanan p
	JOIN brands b ON b.id = p.brand_id
	JOIN layanan l ON l.id = p.layanan_id
	JOIN customer_accounts a ON a.id = p.akun_id
	LEFT JOIN customer_accounts ka ON ka.id = p.komisi_akun_id
	LEFT JOIN admin_users uc ON uc.id = p.dicatat_oleh
	LEFT JOIN admin_users uv ON uv.id = p.diverifikasi_oleh
	LEFT JOIN admin_users ub ON ub.id = p.dibatalkan_oleh`

func ptrTeks(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func ptrWaktu(v sql.NullTime) *time.Time {
	if !v.Valid {
		return nil
	}
	t := v.Time
	return &t
}

func ptrFloat(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

func scanPesanan(sc interface{ Scan(...any) error }) (Pesanan, error) {
	var p Pesanan
	var instruksi, catatan, bukti, tolak, hasilJenis, hasilURL, alasan, noHP, komisiNama, dicatat, diverifikasi, dibatalkan sql.NullString
	var batas, buktiAt, diproses, selesai, batal sql.NullTime
	var komisiUnit, komisiNominal sql.NullFloat64
	var komisiAkun sql.NullInt64
	err := sc.Scan(&p.ID, &p.Kode, &p.BrandID, &p.BrandNama, &p.LayananID, &p.LayananSlug, &p.LayananGambar, &p.NamaLayanan, &instruksi,
		&p.Harga, &p.Jumlah, &p.Total, &catatan, &p.Status, &batas, &bukti, &buktiAt, &tolak,
		&diproses, &selesai, &hasilJenis, &hasilURL, &batal, &alasan, &p.CreatedAt,
		&p.AkunID, &p.AkunNama, &noHP, &komisiUnit, &komisiNominal, &komisiAkun, &komisiNama,
		&dicatat, &diverifikasi, &dibatalkan)
	if err != nil {
		return p, err
	}
	p.InstruksiCatatan, p.Catatan, p.BuktiURL, p.BuktiDitolakAlasan = ptrTeks(instruksi), ptrTeks(catatan), ptrTeks(bukti), ptrTeks(tolak)
	p.HasilJenis, p.HasilURL, p.BatalAlasan, p.AkunNoHP = ptrTeks(hasilJenis), ptrTeks(hasilURL), ptrTeks(alasan), ptrTeks(noHP)
	p.BatasBayar, p.BuktiAt, p.DiprosesAt, p.SelesaiAt, p.BatalAt = ptrWaktu(batas), ptrWaktu(buktiAt), ptrWaktu(diproses), ptrWaktu(selesai), ptrWaktu(batal)
	p.KomisiPerUnit, p.KomisiNominal, p.KomisiAkunNama = ptrFloat(komisiUnit), ptrFloat(komisiNominal), ptrTeks(komisiNama)
	if komisiAkun.Valid {
		v := komisiAkun.Int64
		p.KomisiAkunID = &v
	}
	p.DicatatOleh, p.DiverifikasiOleh, p.DibatalkanOleh = ptrTeks(dicatat), ptrTeks(diverifikasi), ptrTeks(dibatalkan)
	return p, nil
}

// DaftarPesanan untuk admin, terbaru dulu (maks 500).
func DaftarPesanan(ctx context.Context, q querier, f FilterPesanan) ([]Pesanan, error) {
	query := `SELECT ` + kolomPesanan + joinPesanan + ` WHERE 1=1`
	args := []any{}
	if f.BrandID > 0 {
		query += ` AND p.brand_id = ?`
		args = append(args, f.BrandID)
	}
	switch f.Status {
	case PesananMenunggu, PesananDiproses, PesananSelesai, PesananBatal:
		query += ` AND p.status = ?`
		args = append(args, f.Status)
	}
	if c := strings.TrimSpace(f.Cari); c != "" {
		query += ` AND (p.kode LIKE ? OR p.nama_layanan LIKE ? OR a.nama_lengkap LIKE ? OR a.no_hp LIKE ?)`
		pola := "%" + c + "%"
		args = append(args, pola, pola, pola, pola)
	}
	query += ` ORDER BY p.created_at DESC, p.id DESC LIMIT 500`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("layanan: daftar pesanan: %w", err)
	}
	defer rows.Close()
	out := []Pesanan{}
	for rows.Next() {
		p, err := scanPesanan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// AmbilPesanan untuk admin. scope: brand admin (nil = holding).
func AmbilPesanan(ctx context.Context, q querier, id int64, scope *int64) (Pesanan, error) {
	query := `SELECT ` + kolomPesanan + joinPesanan + ` WHERE p.id = ?`
	args := []any{id}
	if scope != nil {
		query += ` AND p.brand_id = ?`
		args = append(args, *scope)
	}
	p, err := scanPesanan(q.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrPesananTidakAda
	}
	return p, err
}

// PesananAkun: daftar pesanan milik akun, terbaru dulu.
func PesananAkun(ctx context.Context, q querier, akunID int64) ([]Pesanan, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+kolomPesanan+joinPesanan+` WHERE p.akun_id = ? ORDER BY p.created_at DESC, p.id DESC LIMIT 200`, akunID)
	if err != nil {
		return nil, fmt.Errorf("layanan: pesanan akun: %w", err)
	}
	defer rows.Close()
	out := []Pesanan{}
	for rows.Next() {
		p, err := scanPesanan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p.untukAkun())
	}
	return out, rows.Err()
}

// SatuPesananAkun: pesanan milik akun (ErrPesananTidakAda bila bukan miliknya). mentah = tanpa untukAkun.
func SatuPesananAkun(ctx context.Context, q querier, id, akunID int64) (Pesanan, error) {
	p, err := scanPesanan(q.QueryRowContext(ctx, `SELECT `+kolomPesanan+joinPesanan+` WHERE p.id = ? AND p.akun_id = ?`, id, akunID))
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrPesananTidakAda
	}
	return p, err
}

// CariAkun: akun aktif di brand menurut nama, WA, atau email (maks 20).
func CariAkun(ctx context.Context, q querier, brandID int64, cari string) ([]AkunPilihan, error) {
	out := []AkunPilihan{}
	c := strings.TrimSpace(cari)
	if brandID <= 0 || len([]rune(c)) < 2 {
		return out, nil
	}
	pola := "%" + c + "%"
	rows, err := q.QueryContext(ctx, `SELECT id, nama_lengkap, no_hp FROM customer_accounts
		WHERE brand_id = ? AND dihapus_at IS NULL AND (nama_lengkap LIKE ? OR no_hp LIKE ? OR email LIKE ?)
		ORDER BY nama_lengkap LIMIT 20`, brandID, pola, pola, pola)
	if err != nil {
		return nil, fmt.Errorf("layanan: cari akun: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var a AkunPilihan
		var hp sql.NullString
		if err := rows.Scan(&a.ID, &a.Nama, &hp); err != nil {
			return nil, err
		}
		a.NoHP = ptrTeks(hp)
		out = append(out, a)
	}
	return out, rows.Err()
}

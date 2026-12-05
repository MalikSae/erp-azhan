package layanan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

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

// untukAkun membuang data internal (akun, komisi, admin) dari pesanan yang dikirim ke pembeli.
func (p Pesanan) untukAkun() Pesanan {
	p.AkunID, p.AkunNama, p.AkunNoHP = 0, "", nil
	p.KomisiPerUnit, p.KomisiNominal, p.KomisiAkunID, p.KomisiAkunNama = nil, nil, nil, nil
	p.DicatatOleh, p.DiverifikasiOleh, p.DibatalkanOleh = nil, nil, nil
	p.BrandNama = ""
	if p.HasilJenis != nil && *p.HasilJenis == HasilFile {
		p.HasilURL = nil // diunduh lewat endpoint akun
	}
	return p
}

// FilterPesanan: penyaring daftar pesanan admin. BrandID 0 = semua brand.
type FilterPesanan struct {
	BrandID int64
	Status  string
	Cari    string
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

// AkunPilihan: akun pembeli untuk form pesanan admin.
type AkunPilihan struct {
	ID   int64   `json:"id"`
	Nama string  `json:"nama"`
	NoHP *string `json:"no_hp"`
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

package layanan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"erp-azhan/api/internal/notifikasi"
)

// Status pesanan.
const (
	PesananMenunggu = "menunggu_pembayaran"
	PesananDiproses = "diproses"
	PesananSelesai  = "selesai"
	PesananBatal    = "batal"

	HasilFile   = "file"
	HasilTautan = "tautan"

	// BatasBayar: checkout mandiri batal otomatis bila belum dibayar dalam waktu ini.
	BatasBayar  = 24 * time.Hour
	MaksCatatan = 2000
	MaksAlasan  = 255
	MaksJumlah  = 1000
	alasanLewat = "Lewat batas bayar"
	zonaPeriode = "Asia/Jakarta"
)

var zonaWIB = func() *time.Location {
	if l, err := time.LoadLocation(zonaPeriode); err == nil {
		return l
	}
	return time.FixedZone("WIB", 7*3600)
}()

// Pesanan: satu pesanan layanan.
type Pesanan struct {
	ID                 int64      `json:"id"`
	Kode               string     `json:"kode"`
	BrandID            int64      `json:"brand_id"`
	BrandNama          string     `json:"brand_nama,omitempty"`
	LayananID          int64      `json:"layanan_id"`
	LayananSlug        string     `json:"layanan_slug"`
	LayananGambar      string     `json:"layanan_gambar"`
	NamaLayanan        string     `json:"nama_layanan"`
	InstruksiCatatan   *string    `json:"instruksi_catatan"`
	Harga              float64    `json:"harga"`
	Jumlah             int        `json:"jumlah"`
	Total              float64    `json:"total"`
	Catatan            *string    `json:"catatan"`
	Status             string     `json:"status"`
	BatasBayar         *time.Time `json:"batas_bayar"`
	BuktiURL           *string    `json:"bukti_url"`
	BuktiAt            *time.Time `json:"bukti_at"`
	BuktiDitolakAlasan *string    `json:"bukti_ditolak_alasan"`
	DiprosesAt         *time.Time `json:"diproses_at"`
	SelesaiAt          *time.Time `json:"selesai_at"`
	HasilJenis         *string    `json:"hasil_jenis"`
	HasilURL           *string    `json:"hasil_url,omitempty"`
	BatalAt            *time.Time `json:"batal_at"`
	BatalAlasan        *string    `json:"batal_alasan"`
	CreatedAt          time.Time  `json:"created_at"`
	// Admin saja.
	AkunID           int64    `json:"akun_id,omitempty"`
	AkunNama         string   `json:"akun_nama,omitempty"`
	AkunNoHP         *string  `json:"akun_no_hp,omitempty"`
	KomisiPerUnit    *float64 `json:"komisi_per_unit,omitempty"`
	KomisiNominal    *float64 `json:"komisi_nominal,omitempty"`
	KomisiAkunID     *int64   `json:"komisi_akun_id,omitempty"`
	KomisiAkunNama   *string  `json:"komisi_akun_nama,omitempty"`
	DicatatOleh      *string  `json:"dicatat_oleh,omitempty"`
	DiverifikasiOleh *string  `json:"diverifikasi_oleh,omitempty"`
	DibatalkanOleh   *string  `json:"dibatalkan_oleh,omitempty"`
}

// InputPesanan: isian pesanan baru.
type InputPesanan struct {
	LayananID int64   `json:"layanan_id"`
	Jumlah    int     `json:"jumlah"`
	Catatan   *string `json:"catatan"`
	// Admin saja.
	AkunID   int64   `json:"akun_id"`
	BuktiURL *string `json:"bukti_url"`
	Dibayar  bool    `json:"dibayar"`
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

// periode: YYMM waktu Indonesia Barat.
func periode(now time.Time) string { return now.In(zonaWIB).Format("0601") }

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

// layananTerkunci: data layanan yang dibutuhkan pesanan, baris dikunci FOR UPDATE.
type layananTerkunci struct {
	id, brandID  int64
	nama, status string
	harga        float64
	stok         sql.NullInt64
	instruksi    sql.NullString
	catatanWajib bool
	komisi       sql.NullFloat64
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
	if in.Jumlah < 1 || in.Jumlah > MaksJumlah {
		return 0, galat("Jumlah tidak valid.")
	}
	l, err := kunciLayanan(ctx, tx, in.LayananID)
	if err != nil {
		return 0, err
	}
	if l.brandID != brandAkun || (mandiri && l.status != StatusTayang) {
		return 0, ErrTidakAda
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

type pesananTerkunci struct {
	id, brandID, akunID, layananID int64
	kode, nama, status             string
	jumlah                         int
	stokDikurangi                  bool
	bukti                          sql.NullString
	batas                          sql.NullTime
	komisiPerUnit                  sql.NullFloat64
	komisiAkun                     sql.NullInt64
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

// InputSelesai: lampiran hasil opsional, satu berkas (URL unggahan, sudah divalidasi pemanggil) atau satu tautan https.
type InputSelesai struct {
	HasilJenis string `json:"hasil_jenis"`
	HasilURL   string `json:"hasil_url"`
}

func (in *InputSelesai) validasi() error {
	in.HasilJenis = strings.TrimSpace(in.HasilJenis)
	in.HasilURL = strings.TrimSpace(in.HasilURL)
	if in.HasilURL == "" {
		in.HasilJenis = ""
		return nil
	}
	switch in.HasilJenis {
	case HasilFile:
	case HasilTautan:
		u, err := url.Parse(in.HasilURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || len(in.HasilURL) > 500 {
			return galat("Tautan harus diawali https://.")
		}
	default:
		return galat("Jenis hasil tidak valid.")
	}
	return nil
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

package ulasangoogle

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"erp-azhan/api/internal/shared"
)

const kolomKonfig = `brand_id, tempat_id, aktif, kunci_akhir, kunci_enc, rating, jumlah, tautan, diambil_at, galat_terakhir, galat_at`

func scanKonfig(sc interface{ Scan(...any) error }) (*konfig, error) {
	var k konfig
	err := sc.Scan(&k.BrandID, &k.TempatID, &k.Aktif, &k.KunciAkhir, &k.kunciEnc, &k.Rating, &k.Jumlah, &k.Tautan,
		&k.DiambilAt, &k.GalatTerakhir, &k.GalatAt)
	return &k, err
}

// bacaKonfig: baris kosong (belum pernah disimpan) dikembalikan sebagai konfig nol, bukan galat.
func bacaKonfig(ctx context.Context, q dbq, brandID int64) (*konfig, error) {
	k, err := scanKonfig(q.QueryRowContext(ctx, `SELECT `+kolomKonfig+` FROM ulasan_google_brand WHERE brand_id = ?`, brandID))
	if errors.Is(err, sql.ErrNoRows) {
		return &konfig{BrandID: brandID}, nil
	}
	return k, err
}

func brandAda(ctx context.Context, q dbq, brandID int64) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM brands WHERE id = ?`, brandID).Scan(&n)
	return n > 0, err
}

// kunciUlasan identitas stabil satu ulasan: dari tautannya (memuat ID ulasan Google), atau nama|tanggal.
// Dipakai untuk menyimpan tanpa duplikat, berhenti di ulasan tersimpan, dan daftar sembunyi.
func kunciUlasan(u Ulasan) string {
	sumber := u.Tautan
	if sumber == "" {
		sumber = u.Nama + "|" + u.Tanggal
	}
	h := sha256.Sum256([]byte(sumber))
	return hex.EncodeToString(h[:])[:16]
}

// kunciTersimpan kunci semua ulasan tersimpan satu brand.
func kunciTersimpan(ctx context.Context, q dbq, brandID int64) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT kunci FROM ulasan_google_item WHERE brand_id = ?`, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var kunci string
		if err := rows.Scan(&kunci); err != nil {
			return nil, err
		}
		out[kunci] = true
	}
	return out, rows.Err()
}

// simpanUlasan menambah ulasan baru dan memperbarui yang sudah ada (foto dan teks bisa berubah di Google).
func simpanUlasan(ctx context.Context, q dbq, brandID int64, daftar []Ulasan, now time.Time) error {
	for _, u := range daftar {
		_, err := q.ExecContext(ctx, `INSERT INTO ulasan_google_item (brand_id, kunci, nama, foto, rating, teks, tanggal, tautan, diambil_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON DUPLICATE KEY UPDATE nama = VALUES(nama), foto = VALUES(foto), rating = VALUES(rating), teks = VALUES(teks),
				tanggal = VALUES(tanggal), tautan = VALUES(tautan), diambil_at = VALUES(diambil_at)`,
			brandID, kunciUlasan(u), u.Nama, u.Foto, u.Rating, u.Teks, u.Tanggal, u.Tautan, now)
		if err != nil {
			return err
		}
	}
	return nil
}

// simpanRingkasan menyimpan rating dan jumlah ulasan Google, waktu ambil, dan mengosongkan galat.
func simpanRingkasan(ctx context.Context, q dbq, brandID int64, rating *float64, jumlah int, tautan string, now time.Time) error {
	_, err := q.ExecContext(ctx, `UPDATE ulasan_google_brand SET rating = ?, jumlah = ?, tautan = ?, diambil_at = ?,
		galat_terakhir = NULL, galat_at = NULL WHERE brand_id = ?`, rating, jumlah, tautan, now, brandID)
	return err
}

// catatGalat menyimpan galat terakhir; ulasan tersimpan tetap dipakai.
func catatGalat(ctx context.Context, q dbq, brandID int64, pesan string, now time.Time) error {
	_, err := q.ExecContext(ctx, `UPDATE ulasan_google_brand SET galat_terakhir = ?, galat_at = ? WHERE brand_id = ?`,
		potong(pesan, 400), now, brandID)
	return err
}

// hapusUlasanBrand membuang ulasan tersimpan dan daftar sembunyi (tempat diganti).
func hapusUlasanBrand(ctx context.Context, q dbq, brandID int64) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM ulasan_google_item WHERE brand_id = ?`, brandID); err != nil {
		return err
	}
	_, err := q.ExecContext(ctx, `DELETE FROM ulasan_google_sembunyi WHERE brand_id = ?`, brandID)
	return err
}

// hitungUlasan: semua ulasan tersimpan dan yang tampil (tidak disembunyikan).
func hitungUlasan(ctx context.Context, q dbq, brandID int64) (tersimpan, tampil int, err error) {
	err = q.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(s.kunci IS NULL), 0)
		FROM ulasan_google_item i
		LEFT JOIN ulasan_google_sembunyi s ON s.brand_id = i.brand_id AND s.kunci = i.kunci
		WHERE i.brand_id = ?`, brandID).Scan(&tersimpan, &tampil)
	return
}

const urutUlasan = ` ORDER BY i.tanggal DESC, i.kunci`

// ulasanTampil ulasan yang tidak disembunyikan, terbaru dulu.
func ulasanTampil(ctx context.Context, q dbq, brandID int64, lewati, batas int) ([]Ulasan, error) {
	rows, err := q.QueryContext(ctx, `SELECT i.nama, i.foto, i.rating, i.teks, i.tanggal, i.tautan
		FROM ulasan_google_item i
		LEFT JOIN ulasan_google_sembunyi s ON s.brand_id = i.brand_id AND s.kunci = i.kunci
		WHERE i.brand_id = ? AND s.kunci IS NULL`+urutUlasan+` LIMIT ? OFFSET ?`, brandID, batas, lewati)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Ulasan{}
	for rows.Next() {
		var u Ulasan
		if err := rows.Scan(&u.Nama, &u.Foto, &u.Rating, &u.Teks, &u.Tanggal, &u.Tautan); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ulasanSemua semua ulasan tersimpan beserta status sembunyi, terbaru dulu (dashboard).
func ulasanSemua(ctx context.Context, q dbq, brandID int64, lewati, batas int) ([]ulasanAdmin, error) {
	rows, err := q.QueryContext(ctx, `SELECT i.kunci, i.nama, i.foto, i.rating, i.teks, i.tanggal, i.tautan, s.kunci IS NOT NULL
		FROM ulasan_google_item i
		LEFT JOIN ulasan_google_sembunyi s ON s.brand_id = i.brand_id AND s.kunci = i.kunci
		WHERE i.brand_id = ?`+urutUlasan+` LIMIT ? OFFSET ?`, brandID, batas, lewati)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ulasanAdmin{}
	for rows.Next() {
		var u ulasanAdmin
		if err := rows.Scan(&u.Kunci, &u.Nama, &u.Foto, &u.Rating, &u.Teks, &u.Tanggal, &u.Tautan, &u.Tersembunyi); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// namaUlasan nama penulis ulasan tersimpan; ok=false bila kunci tidak ada.
func namaUlasan(ctx context.Context, q dbq, brandID int64, kunci string) (string, bool, error) {
	var nama string
	err := q.QueryRowContext(ctx, `SELECT nama FROM ulasan_google_item WHERE brand_id = ? AND kunci = ?`, brandID, kunci).Scan(&nama)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return nama, err == nil, err
}

func (k *konfig) view(tersimpan, tampil int, sedang bool) *konfigView {
	v := &konfigView{
		TempatID: k.TempatID, Aktif: k.Aktif, KunciTersimpan: len(k.kunciEnc) > 0, KunciAkhir: k.KunciAkhir,
		KunciServer: shared.KunciServerTersedia(), Jumlah: k.Jumlah, JumlahTersimpan: tersimpan, JumlahTampil: tampil,
		SedangDiambil: sedang,
	}
	// Tautan profil tempat tersimpan, ditampilkan di kolom "Tautan Google Maps" dashboard.
	if k.TempatID != "" {
		v.Tautan = tautanMaps(k.TempatID)
	}
	if k.Rating.Valid {
		r := k.Rating.Float64
		v.Rating = &r
	}
	if k.DiambilAt.Valid {
		t := k.DiambilAt.Time
		v.DiambilAt = &t
	}
	if k.GalatTerakhir.Valid {
		g := k.GalatTerakhir.String
		v.GalatTerakhir = &g
	}
	if k.GalatAt.Valid {
		t := k.GalatAt.Time
		v.GalatAt = &t
	}
	return v
}

// tayang: bagian tampil di web dan app hanya bila aktif dan pernah berhasil diambil.
func (k *konfig) tayang() bool { return k.Aktif && k.DiambilAt.Valid }

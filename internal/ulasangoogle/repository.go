package ulasangoogle

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"time"

	"erp-azhan/api/internal/shared"
)

const kolomKonfig = `brand_id, tempat_id, aktif, kunci_akhir, kunci_enc, rating, jumlah, tautan, ulasan, diambil_at, galat_terakhir, galat_at`

func scanKonfig(sc interface{ Scan(...any) error }) (*konfig, error) {
	var k konfig
	err := sc.Scan(&k.BrandID, &k.TempatID, &k.Aktif, &k.KunciAkhir, &k.kunciEnc, &k.Rating, &k.Jumlah, &k.Tautan,
		&k.UlasanJSON, &k.DiambilAt, &k.GalatTerakhir, &k.GalatAt)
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

func (k *konfig) ulasan() []Ulasan {
	out := []Ulasan{}
	if k.UlasanJSON.Valid && k.UlasanJSON.String != "" {
		if err := json.Unmarshal([]byte(k.UlasanJSON.String), &out); err != nil {
			log.Printf("[WARN] ulasangoogle brand=%d: salinan ulasan rusak: %v", k.BrandID, err)
			return []Ulasan{}
		}
	}
	return out
}

// kunciUlasan identitas stabil satu ulasan: dari tautannya (memuat ID ulasan Google), atau nama|tanggal.
// Dihitung ulang dari salinan, jadi tetap cocok setelah ulasan diambil ulang.
func kunciUlasan(u Ulasan) string {
	sumber := u.Tautan
	if sumber == "" {
		sumber = u.Nama + "|" + u.Tanggal
	}
	h := sha256.Sum256([]byte(sumber))
	return hex.EncodeToString(h[:])[:16]
}

// bacaSembunyi kunci ulasan yang disembunyikan admin untuk satu brand.
func bacaSembunyi(ctx context.Context, q dbq, brandID int64) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT kunci FROM ulasan_google_sembunyi WHERE brand_id = ?`, brandID)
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

func (k *konfig) view(sembunyi map[string]bool) *konfigView {
	v := &konfigView{
		TempatID: k.TempatID, Aktif: k.Aktif, KunciTersimpan: len(k.kunciEnc) > 0, KunciAkhir: k.KunciAkhir,
		KunciServer: shared.KunciServerTersedia(), Jumlah: k.Jumlah, Ulasan: []ulasanAdmin{},
	}
	for _, u := range k.ulasan() {
		kunci := kunciUlasan(u)
		v.Ulasan = append(v.Ulasan, ulasanAdmin{Ulasan: u, Kunci: kunci, Tersembunyi: sembunyi[kunci]})
		if !sembunyi[kunci] {
			v.JumlahTampil++
		}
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

// publik: salinan untuk web dan app, tanpa ulasan yang disembunyikan admin. Nonaktif atau belum ada salinan =
// ulasan kosong (bagian disembunyikan).
func (k *konfig) publik(sembunyi map[string]bool) Salinan {
	kosong := Salinan{Ulasan: []Ulasan{}}
	if !k.Aktif || !k.DiambilAt.Valid {
		return kosong
	}
	s := Salinan{Jumlah: k.Jumlah, Tautan: k.Tautan, Ulasan: []Ulasan{}}
	for _, u := range k.ulasan() {
		if !sembunyi[kunciUlasan(u)] {
			s.Ulasan = append(s.Ulasan, u)
		}
	}
	if k.Rating.Valid {
		r := k.Rating.Float64
		s.Rating = &r
	}
	return s
}

// simpanSalinan menimpa salinan dan mengosongkan galat.
func simpanSalinan(ctx context.Context, q dbq, brandID int64, s *Salinan, now time.Time) error {
	raw, err := json.Marshal(s.Ulasan)
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `UPDATE ulasan_google_brand SET rating = ?, jumlah = ?, tautan = ?, ulasan = ?, diambil_at = ?,
		galat_terakhir = NULL, galat_at = NULL WHERE brand_id = ?`, s.Rating, s.Jumlah, s.Tautan, string(raw), now, brandID)
	return err
}

// catatGalat menyimpan galat terakhir; salinan lama tetap dipakai.
func catatGalat(ctx context.Context, q dbq, brandID int64, pesan string, now time.Time) error {
	_, err := q.ExecContext(ctx, `UPDATE ulasan_google_brand SET galat_terakhir = ?, galat_at = ? WHERE brand_id = ?`,
		potong(pesan, 400), now, brandID)
	return err
}

// perluDiambil: brand aktif yang salinannya lebih tua dari batas segar, dan tidak gagal dalam jeda coba ulang.
func perluDiambil(ctx context.Context, q dbq, segarSejak, cobaUlangSejak time.Time) ([]int64, error) {
	rows, err := q.QueryContext(ctx, `SELECT brand_id FROM ulasan_google_brand
		WHERE aktif = 1 AND tempat_id <> '' AND kunci_enc IS NOT NULL
		  AND (diambil_at IS NULL OR diambil_at < ?)
		  AND (galat_at IS NULL OR galat_at < ?)
		ORDER BY brand_id`, segarSejak, cobaUlangSejak)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

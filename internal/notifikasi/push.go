package notifikasi

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"os"
	"strings"
	"time"
)

// Push notifikasi app (spek docs/spek/SPEK-PUSH-NOTIF-APP-2026-11-28.md). Tabel notifikasi adalah outbox: setiap
// baris kotak masuk dikirim sekali sebagai push ke semua token akun. Kode pembuat notifikasi tidak tahu soal push.
//
// Satu putaran: baris yang jadwal kirimnya sudah tiba diklaim dalam transaksi pendek (push_at diisi, FOR UPDATE SKIP
// LOCKED sehingga dua instance API tidak mengklaim baris yang sama), lalu dikirim di luar transaksi supaya kunci baris
// tidak tertahan selama request ke Expo. Galat sementara mengembalikan push_at ke NULL agar dicoba lagi, sampai basi.

const (
	// Jam tenang 21.00–06.00 WIB: push ditahan sampai 06.00; baris kotak masuk tetap langsung ada.
	JamTenangMulai   = 21
	JamTenangSelesai = 6
	// PushBatasBasi: push yang terlambat lebih dari ini dari jadwal kirimnya tidak dikirim.
	PushBatasBasi = 30 * time.Minute
	// pushJendela: baris lebih tua dari ini tidak mungkin masih layak kirim (jam tenang 9 jam + batas basi).
	pushJendela   = 10 * time.Hour
	pushMaksBaris = 500
	// Tiket dicek setelah 15 menit (saran Expo) dan dibuang setelah 24 jam (tanda terima tidak tersedia lagi).
	tiketSiapSetelah = 15 * time.Minute
	tiketKedaluwarsa = 24 * time.Hour
	jedaTandaTerima  = 15 * time.Minute
	kanalAndroid     = "umum"
)

// jenisTanpaJamTenang: dikirim saat itu juga walau jam tenang. Hold seat bisa lepas sebelum 06.00; jam pengingat
// tabungan dipilih sendiri oleh akun.
var jenisTanpaJamTenang = []string{JenisHoldSeat, JenisProspekHold, JenisTabunganPengingat}

func tanpaJamTenang(jenis string) bool {
	for _, j := range jenisTanpaJamTenang {
		if j == jenis {
			return true
		}
	}
	return false
}

// dalamJamTenang: true bila t (WIB) berada di 21.00–06.00.
func dalamJamTenang(t time.Time) bool {
	h := t.In(ZonaWIB).Hour()
	return h >= JamTenangMulai || h < JamTenangSelesai
}

// JadwalKirim: waktu push boleh dikirim. Notifikasi yang dibuat saat jam tenang dijadwalkan pukul 06.00 WIB berikutnya,
// kecuali jenisTanpaJamTenang.
func JadwalKirim(dibuat time.Time, jenis string) time.Time {
	if tanpaJamTenang(jenis) || !dalamJamTenang(dibuat) {
		return dibuat
	}
	w := dibuat.In(ZonaWIB)
	pagi := time.Date(w.Year(), w.Month(), w.Day(), JamTenangSelesai, 0, 0, 0, ZonaWIB)
	if w.Hour() >= JamTenangMulai {
		pagi = pagi.AddDate(0, 0, 1)
	}
	return pagi
}

// awalJamTenang: mulai jam tenang yang sedang berjalan (21.00 WIB terakhir), ok=false di luar jam tenang. Notifikasi
// biasa yang dibuat sejak waktu ini belum boleh dikirim; yang dibuat sebelumnya jadwalnya sudah lewat.
func awalJamTenang(now time.Time) (time.Time, bool) {
	if !dalamJamTenang(now) {
		return time.Time{}, false
	}
	w := now.In(ZonaWIB)
	mulai := time.Date(w.Year(), w.Month(), w.Day(), JamTenangMulai, 0, 0, 0, ZonaWIB)
	if w.Hour() < JamTenangMulai {
		mulai = mulai.AddDate(0, 0, -1)
	}
	return mulai, true
}

// basi: jadwal kirim sudah lewat lebih dari PushBatasBasi (contoh: API mati beberapa jam).
func basi(dibuat time.Time, jenis string, now time.Time) bool {
	return now.Sub(JadwalKirim(dibuat, jenis)) > PushBatasBasi
}

// PushAktif: PUSH_AKTIF=true menyalakan pengiriman; bawaan mati supaya dev tidak mengirim ke HP sungguhan.
func PushAktif() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("PUSH_AKTIF")))
	return v == "true" || v == "1" || v == "on"
}

// Pengirim push: satu per proses API.
type Pengirim struct {
	db   *sql.DB
	expo *klienExpo
	now  func() time.Time
	// saringAkun: hanya untuk tes, membatasi worker ke akun uji supaya baris lain di database bersama tidak tersentuh.
	saringAkun []int64
}

// saring: tambahan WHERE untuk saringAkun pada kolom akun.
func (p *Pengirim) saring(kolom string) (string, []any) {
	if len(p.saringAkun) == 0 {
		return "", nil
	}
	return " AND " + kolom + " IN (" + tandaTanya(len(p.saringAkun)) + ")", unikInt(p.saringAkun)
}

// NewPengirim: token akses dari EXPO_ACCESS_TOKEN (boleh kosong bila enhanced push security di akun Expo mati).
func NewPengirim(db *sql.DB) *Pengirim {
	return &Pengirim{db: db, expo: newKlienExpo(strings.TrimSpace(os.Getenv("EXPO_ACCESS_TOKEN"))), now: time.Now}
}

// Jalankan: loop latar pengiriman (tiap jeda) dan pengecekan tanda terima (tiap 15 menit). Berhenti saat ctx selesai.
func (p *Pengirim) Jalankan(ctx context.Context, jeda time.Duration) {
	var cekTerakhir time.Time
	jalan := func() {
		if err := p.KirimPutaran(ctx); err != nil {
			log.Printf("[ERROR] push kirim: %v", err)
		}
		if now := p.now(); now.Sub(cekTerakhir) >= jedaTandaTerima {
			if err := p.CekTandaTerima(ctx); err != nil {
				log.Printf("[ERROR] push tanda terima: %v", err)
				return
			}
			cekTerakhir = now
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

type barisPush struct {
	id, akun, brand int64
	jenis           string
	judul, isi      string
	refTipe         sql.NullString
	refID           sql.NullInt64
	dibuat          time.Time
}

type tokenPush struct {
	id    int64
	token string
}

// KirimPutaran: satu putaran klaim + kirim.
func (p *Pengirim) KirimPutaran(ctx context.Context) error {
	now := p.now()
	// Baris di luar jendela tidak mungkin dikirim lagi; tandai tanpa diklaim satu per satu.
	sw, sa := p.saring("akun_id")
	if _, err := p.db.ExecContext(ctx, `UPDATE notifikasi SET push_at = ? WHERE push_at IS NULL AND dibuat_at < ?`+sw,
		append([]any{now, now.Add(-pushJendela)}, sa...)...); err != nil {
		return err
	}
	baris, err := p.klaim(ctx, now)
	if err != nil || len(baris) == 0 {
		return err
	}
	var kirim []barisPush
	for _, b := range baris {
		if !basi(b.dibuat, b.jenis, now) {
			kirim = append(kirim, b)
		}
	}
	if len(kirim) == 0 {
		return nil
	}
	akun := make([]int64, 0, len(kirim))
	for _, b := range kirim {
		akun = append(akun, b.akun)
	}
	token, err := p.tokenAkun(ctx, akun)
	if err != nil {
		p.lepas(ctx, kirim)
		return err
	}
	badge, err := p.belumDibaca(ctx, akun, now)
	if err != nil {
		p.lepas(ctx, kirim)
		return err
	}
	// Kelompok per brand (satu brand = satu app/project Expo), lalu potong per expoMaksPesan tanpa memecah pesan satu
	// notifikasi: bila satu potongan gagal sementara, hanya notifikasi di potongan itu yang dicoba ulang.
	type potongan struct {
		pesan  []pesanExpo
		asal   []int64 // perangkat_id per pesan
		notif  []int64 // notifikasi_id per pesan
		barisP []barisPush
	}
	perBrand := map[int64][]*potongan{}
	var urutBrand []int64
	for _, b := range kirim {
		tk := token[b.akun]
		if len(tk) == 0 {
			continue
		}
		daftar, ada := perBrand[b.brand]
		if !ada {
			urutBrand = append(urutBrand, b.brand)
		}
		if len(daftar) == 0 || len(daftar[len(daftar)-1].pesan)+len(tk) > expoMaksPesan {
			daftar = append(daftar, &potongan{})
			perBrand[b.brand] = daftar
		}
		pt := daftar[len(daftar)-1]
		for _, t := range tk {
			pt.pesan = append(pt.pesan, susunPesan(b, t.token, badge[b.akun]))
			pt.asal = append(pt.asal, t.id)
			pt.notif = append(pt.notif, b.id)
		}
		pt.barisP = append(pt.barisP, b)
	}
	var galat error
	for _, brand := range urutBrand {
		for _, pt := range perBrand[brand] {
			tiket, err := p.expo.kirim(ctx, pt.pesan)
			if err != nil {
				if errors.Is(err, errCobaLagi) {
					p.lepas(ctx, pt.barisP)
				}
				galat = errors.Join(galat, err)
				continue
			}
			for i, t := range tiket {
				switch {
				case t.Status == "ok" && t.ID != "":
					if _, err := p.db.ExecContext(ctx, `INSERT INTO push_tiket (notifikasi_id, perangkat_id, tiket, dibuat_at) VALUES (?,?,?,?)`,
						pt.notif[i], pt.asal[i], t.ID, now); err != nil {
						galat = errors.Join(galat, err)
					}
				case t.Details.Error == galatTokenMati:
					if err := hapusTokenMati(ctx, p.db, pt.pesan[i].To); err != nil {
						galat = errors.Join(galat, err)
					}
				default:
					log.Printf("[WARN] push ditolak notifikasi=%d: %s %s", pt.notif[i], t.Details.Error, t.Message)
				}
			}
		}
	}
	return galat
}

// klaim: ambil dan tandai baris yang jadwal kirimnya sudah tiba. Saat jam tenang hanya jenisTanpaJamTenang dan baris
// yang dibuat sebelum jam tenang dimulai, supaya baris yang ditahan tidak memenuhi LIMIT.
func (p *Pengirim) klaim(ctx context.Context, now time.Time) ([]barisPush, error) {
	q := `SELECT n.id, n.akun_id, a.brand_id, n.jenis, COALESCE(pg.judul, n.judul), COALESCE(pg.isi, n.isi),
			n.ref_tipe, n.ref_id, n.dibuat_at
		FROM notifikasi n
		JOIN customer_accounts a ON a.id = n.akun_id
		LEFT JOIN pengumuman pg ON pg.id = n.pengumuman_id
		WHERE n.push_at IS NULL AND n.dibuat_at >= ?`
	args := []any{now.Add(-pushJendela)}
	sw, sa := p.saring("n.akun_id")
	q += sw
	args = append(args, sa...)
	if mulai, ok := awalJamTenang(now); ok {
		q += ` AND (n.jenis IN (` + tandaTanya(len(jenisTanpaJamTenang)) + `) OR n.dibuat_at < ?)`
		for _, j := range jenisTanpaJamTenang {
			args = append(args, j)
		}
		args = append(args, mulai)
	}
	q += ` ORDER BY n.id LIMIT ? FOR UPDATE OF n SKIP LOCKED`
	args = append(args, pushMaksBaris)

	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	var out []barisPush
	for rows.Next() {
		var b barisPush
		if err := rows.Scan(&b.id, &b.akun, &b.brand, &b.jenis, &b.judul, &b.isi, &b.refTipe, &b.refID, &b.dibuat); err != nil {
			rows.Close()
			return nil, err
		}
		if b.jenis == JenisPengumuman {
			b.isi = ringkas(b.isi, 140)
		}
		out = append(out, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(out) == 0 {
		return nil, err
	}
	ids := make([]any, 0, len(out)+1)
	ids = append(ids, now)
	for _, b := range out {
		ids = append(ids, b.id)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE notifikasi SET push_at = ? WHERE id IN (`+tandaTanya(len(out))+`)`, ids...); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}

// lepas: kembalikan klaim supaya dicoba lagi pada putaran berikutnya (sampai basi).
func (p *Pengirim) lepas(ctx context.Context, baris []barisPush) {
	if len(baris) == 0 {
		return
	}
	ids := make([]any, 0, len(baris))
	for _, b := range baris {
		ids = append(ids, b.id)
	}
	if _, err := p.db.ExecContext(ctx, `UPDATE notifikasi SET push_at = NULL WHERE id IN (`+tandaTanya(len(ids))+`)`, ids...); err != nil {
		log.Printf("[ERROR] push lepas klaim: %v", err)
	}
}

func (p *Pengirim) tokenAkun(ctx context.Context, akun []int64) (map[int64][]tokenPush, error) {
	unik := unikInt(akun)
	rows, err := p.db.QueryContext(ctx, `SELECT id, akun_id, token FROM perangkat_push WHERE akun_id IN (`+tandaTanya(len(unik))+`)
		ORDER BY id`, unik...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]tokenPush{}
	for rows.Next() {
		var t tokenPush
		var a int64
		if err := rows.Scan(&t.id, &a, &t.token); err != nil {
			return nil, err
		}
		out[a] = append(out[a], t)
	}
	return out, rows.Err()
}

// belumDibaca: angka badge ikon app per akun, sama dengan angka di lonceng.
func (p *Pengirim) belumDibaca(ctx context.Context, akun []int64, now time.Time) (map[int64]int, error) {
	unik := unikInt(akun)
	args := append(unik, batasLama(now))
	rows, err := p.db.QueryContext(ctx, `SELECT akun_id, COUNT(*) FROM notifikasi
		WHERE akun_id IN (`+tandaTanya(len(unik))+`) AND dibaca_at IS NULL AND dibuat_at >= ? GROUP BY akun_id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var a int64
		var n int
		if err := rows.Scan(&a, &n); err != nil {
			return nil, err
		}
		out[a] = n
	}
	return out, rows.Err()
}

func susunPesan(b barisPush, token string, badge int) pesanExpo {
	data := map[string]any{"notifikasi_id": b.id, "jenis": b.jenis, "ref_tipe": nil, "ref_id": nil}
	if b.refTipe.Valid {
		data["ref_tipe"] = b.refTipe.String
	}
	if b.refID.Valid {
		data["ref_id"] = b.refID.Int64
	}
	return pesanExpo{To: token, Title: b.judul, Body: b.isi, Data: data, Sound: "default", ChannelID: kanalAndroid,
		Priority: "high", Badge: badge}
}

// CekTandaTerima: tanda terima tiket berumur 15 menit ke atas; token yang dilaporkan mati dihapus (tiketnya ikut
// terhapus lewat CASCADE). Tiket yang sudah dijawab dan tiket lebih dari 24 jam dihapus.
func (p *Pengirim) CekTandaTerima(ctx context.Context) error {
	now := p.now()
	sw, sa := p.saring("pp.akun_id")
	if _, err := p.db.ExecContext(ctx, `DELETE t FROM push_tiket t JOIN perangkat_push pp ON pp.id = t.perangkat_id
		WHERE t.dibuat_at < ?`+sw, append([]any{now.Add(-tiketKedaluwarsa)}, sa...)...); err != nil {
		return err
	}
	rows, err := p.db.QueryContext(ctx, `SELECT t.id, t.tiket, pp.token FROM push_tiket t
		JOIN perangkat_push pp ON pp.id = t.perangkat_id
		WHERE t.dibuat_at <= ?`+sw+` ORDER BY t.id LIMIT ?`, append(append([]any{now.Add(-tiketSiapSetelah)}, sa...), expoMaksTiket)...)
	if err != nil {
		return err
	}
	type tk struct {
		id           int64
		tiket, token string
	}
	var daftar []tk
	for rows.Next() {
		var t tk
		if err := rows.Scan(&t.id, &t.tiket, &t.token); err != nil {
			rows.Close()
			return err
		}
		daftar = append(daftar, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil || len(daftar) == 0 {
		return err
	}
	ids := make([]string, 0, len(daftar))
	for _, t := range daftar {
		ids = append(ids, t.tiket)
	}
	terima, err := p.expo.tandaTerima(ctx, ids)
	if err != nil {
		return err
	}
	var selesai []any
	var galat error
	for _, t := range daftar {
		r, ada := terima[t.tiket]
		if !ada {
			continue // belum siap; dicek lagi nanti sampai kedaluwarsa
		}
		if r.Status == "error" {
			if r.Details.Error == galatTokenMati {
				if err := hapusTokenMati(ctx, p.db, t.token); err != nil {
					galat = errors.Join(galat, err)
				}
				continue
			}
			log.Printf("[WARN] push tanda terima tiket=%s: %s %s", t.tiket, r.Details.Error, r.Message)
		}
		selesai = append(selesai, t.id)
	}
	if len(selesai) > 0 {
		if _, err := p.db.ExecContext(ctx, `DELETE FROM push_tiket WHERE id IN (`+tandaTanya(len(selesai))+`)`, selesai...); err != nil {
			galat = errors.Join(galat, err)
		}
	}
	return galat
}

func tandaTanya(n int) string {
	if n <= 0 {
		return "NULL"
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func unikInt(v []int64) []any {
	lihat := map[int64]bool{}
	out := make([]any, 0, len(v))
	for _, x := range v {
		if !lihat[x] {
			lihat[x] = true
			out = append(out, x)
		}
	}
	return out
}

package ulasangoogle

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"
)

const (
	// segarSelama: salinan diambil ulang setelah sehari (±30 pencarian SerpApi per brand per bulan).
	segarSelama = 24 * time.Hour
	// jedaCobaUlang: setelah gagal, worker menunggu sebelum mencoba lagi agar kuota tidak terkuras.
	jedaCobaUlang = 6 * time.Hour
	// jedaPerbaruiManual: tautan Perbarui di dashboard tidak memanggil SerpApi lebih sering dari ini.
	jedaPerbaruiManual = 5 * time.Minute
)

var errBelumLengkap = errors.New("Isi tautan Google Maps dan kunci SerpApi dulu.")

// ambil mengambil ulasan satu brand dari SerpApi lalu menyimpan salinan, atau mencatat galat bila gagal
// (salinan lama tetap tampil). Galat SerpApi dikembalikan setelah dicatat.
func ambil(ctx context.Context, q dbq, brandID int64, now time.Time) error {
	k, err := bacaKonfig(ctx, q, brandID)
	if err != nil {
		return err
	}
	if k.TempatID == "" || len(k.kunciEnc) == 0 {
		return errBelumLengkap
	}
	kunci, err := dekripsi(k.kunciEnc)
	if err != nil {
		pesan := "Kunci SerpApi tersimpan tidak bisa dibuka. Isi ulang kunci."
		if e := catatGalat(ctx, q, brandID, pesan, now); e != nil {
			return e
		}
		return &galatSerpApi{Pesan: pesan}
	}
	s, err := ambilSerpApi(ctx, kunci, k.TempatID)
	if err != nil {
		if e := catatGalat(ctx, q, brandID, err.Error(), now); e != nil {
			return e
		}
		return err
	}
	return simpanSalinan(ctx, q, brandID, s, now)
}

// JalankanWorker memeriksa tiap interval brand yang salinannya sudah basi. Aman saat API sering dinyalakan
// ulang: yang diambil hanya brand yang belum diambil dalam 24 jam, jadi restart tidak menambah pemakaian kuota.
func JalankanWorker(ctx context.Context, db *sql.DB, interval time.Duration) {
	jalan := func() {
		now := time.Now()
		ids, err := perluDiambil(ctx, db, now.Add(-segarSelama), now.Add(-jedaCobaUlang))
		if err != nil {
			log.Printf("[WARN] ulasangoogle: gagal membaca brand: %v", err)
			return
		}
		for _, id := range ids {
			c, batal := context.WithTimeout(ctx, 45*time.Second)
			err := ambil(c, db, id, time.Now())
			batal()
			if err != nil {
				log.Printf("[WARN] ulasangoogle brand=%d: %v", id, err)
				continue
			}
			log.Printf("[INFO] ulasangoogle brand=%d: salinan diperbarui", id)
		}
	}
	jalan()
	t := time.NewTicker(interval)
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

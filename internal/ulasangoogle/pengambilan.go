package ulasangoogle

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"sync"
	"time"
)

const (
	// jedaPerbaruiManual: ikon perbarui di dashboard tidak memanggil SerpApi lebih sering dari ini.
	jedaPerbaruiManual = 5 * time.Minute
	// batasWaktuAmbil: pengambilan pertama bisa puluhan halaman (Alsha ±28), jadi berjalan di latar.
	batasWaktuAmbil = 10 * time.Minute
)

var errBelumLengkap = errors.New("Isi tautan Google Maps dan kunci SerpApi dulu.")

// sedangDiambil brand yang pengambilannya sedang berjalan (satu proses API, modular monolith).
var sedangDiambil sync.Map

func sedangBerjalan(brandID int64) bool {
	_, ada := sedangDiambil.Load(brandID)
	return ada
}

// hasilAmbil ringkasan satu pengambilan, untuk log.
type hasilAmbil struct {
	Halaman  int
	Diterima int
	Baru     int
}

// ambil mengambil ulasan satu brand dari SerpApi. Belum ada ulasan tersimpan: semua halaman dibaca (sampai
// maksHalamanSerpApi). Sudah ada: berhenti di halaman yang memuat ulasan tersimpan (admin klik perbarui ±sebulan
// sekali). Semua halaman dikumpulkan dulu lalu disimpan sekaligus; gagal di tengah = tidak ada yang disimpan,
// galat dicatat, ulasan lama tetap tampil.
func ambil(ctx context.Context, q dbq, brandID int64, now time.Time) (hasilAmbil, error) {
	var hasil hasilAmbil
	k, err := bacaKonfig(ctx, q, brandID)
	if err != nil {
		return hasil, err
	}
	if k.TempatID == "" || len(k.kunciEnc) == 0 {
		return hasil, errBelumLengkap
	}
	gagal := func(e error) (hasilAmbil, error) {
		if err := catatGalat(ctx, q, brandID, e.Error(), time.Now()); err != nil {
			return hasil, err
		}
		return hasil, e
	}
	kunci, err := dekripsi(k.kunciEnc)
	if err != nil {
		return gagal(&galatSerpApi{Pesan: "Kunci SerpApi tersimpan tidak bisa dibuka. Isi ulang kunci."})
	}
	tersimpan, err := kunciTersimpan(ctx, q, brandID)
	if err != nil {
		return hasil, err
	}
	semua := len(tersimpan) == 0
	var rating *float64
	jumlah := 0
	kumpulan := []Ulasan{}
	token := ""
	for hasil.Halaman < maksHalamanSerpApi {
		h, err := ambilSerpApi(ctx, kunci, k.TempatID, token)
		if err != nil {
			return gagal(err)
		}
		if hasil.Halaman == 0 {
			rating, jumlah = h.Rating, h.Jumlah
		}
		hasil.Halaman++
		bertemu := false
		for _, u := range h.Ulasan {
			if tersimpan[kunciUlasan(u)] {
				bertemu = true
			} else {
				hasil.Baru++
			}
		}
		kumpulan = append(kumpulan, h.Ulasan...)
		if (!semua && bertemu) || h.Berikutnya == "" {
			break
		}
		token = h.Berikutnya
	}
	hasil.Diterima = len(kumpulan)

	tulis := q
	var tx *sql.Tx
	if db, ok := q.(*sql.DB); ok {
		if tx, err = db.BeginTx(ctx, nil); err != nil {
			return hasil, err
		}
		defer tx.Rollback()
		tulis = tx
	}
	if err := simpanUlasan(ctx, tulis, brandID, kumpulan, now); err != nil {
		return hasil, err
	}
	if err := simpanRingkasan(ctx, tulis, brandID, rating, jumlah, tautanMaps(k.TempatID), now); err != nil {
		return hasil, err
	}
	if tx != nil {
		if err := tx.Commit(); err != nil {
			return hasil, err
		}
	}
	return hasil, nil
}

// mulaiAmbil menjalankan ambil untuk satu brand, di latar bila h.latar (API) atau langsung (tes). false = sedang
// berjalan.
func (h *Handler) mulaiAmbil(brandID int64) bool {
	if _, ada := sedangDiambil.LoadOrStore(brandID, true); ada {
		return false
	}
	jalan := func() {
		defer sedangDiambil.Delete(brandID)
		ctx, batal := context.WithTimeout(context.Background(), batasWaktuAmbil)
		defer batal()
		hasil, err := ambil(ctx, h.q, brandID, time.Now())
		if err != nil {
			log.Printf("[WARN] ulasangoogle brand=%d halaman=%d: %v", brandID, hasil.Halaman, err)
			return
		}
		log.Printf("[INFO] ulasangoogle brand=%d: %d halaman, %d ulasan diterima, %d baru", brandID, hasil.Halaman, hasil.Diterima, hasil.Baru)
	}
	if h.latar {
		go jalan()
	} else {
		jalan()
	}
	return true
}

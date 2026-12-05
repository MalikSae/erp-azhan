package notifikasi

import (
	"context"
	"database/sql"
	"log"
	"time"

	"erp-azhan/api/internal/shared"
)


// JamPengingat: pengingat harian dikirim mulai pukul 08.00 WIB. Loop berjalan tiap menit; kunci unik
// membuat tiap pengingat hanya terkirim sekali.
const JamPengingat = 8

// JalankanPengingat menjalankan loop latar: pengingat berbasis waktu, pengiriman pengumuman, dan
// pembersihan notifikasi lama. Berhenti saat ctx selesai.
//
// Hold seat dan pengumuman dicek tiap putaran. Pengingat harian dan pembersihan cukup sekali sehari setelah
// pukul 08.00 WIB: dulu diulang tiap menit (±960 kali sehari) dengan scan tabel bookings/payments/transaksi_komisi
// yang mengunci baris sumber. Gagal = dicoba lagi putaran berikut; restart di siang hari menjalankannya lagi
// sekali, aman karena kunci unik (INSERT IGNORE).
func JalankanPengingat(ctx context.Context, db *sql.DB, jeda time.Duration) {
	var hariTerakhir string
	jalan := func() {
		now := time.Now()
		if err := PengingatSering(ctx, db, now); err != nil {
			log.Printf("[ERROR] notifikasi pengingat: %v", err)
		}
		if hari, ok := hariPengingat(now); ok && hari != hariTerakhir {
			if err := PengingatHarian(ctx, db, now); err != nil {
				log.Printf("[ERROR] notifikasi pengingat harian: %v", err)
				return
			}
			hariTerakhir = hari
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

// hariPengingat: tanggal WIB untuk pengingat harian, ok=false sebelum pukul JamPengingat.
func hariPengingat(now time.Time) (string, bool) {
	w := now.In(ZonaWIB)
	return w.Format("2006-01-02"), w.Hour() >= JamPengingat
}

// Pengingat menjalankan satu putaran lengkap (tes dan pemanggilan manual). now menentukan "hari ini" (WIB)
// dan jam pengingat harian.
func Pengingat(ctx context.Context, db Querier, now time.Time) error {
	if err := PengingatSering(ctx, db, now); err != nil {
		return err
	}
	return PengingatHarian(ctx, db, now)
}

// PengingatSering: yang bergantung pada jam (hold seat berakhir 3 jam lagi, pengumuman terjadwal).
func PengingatSering(ctx context.Context, db Querier, now time.Time) error {
	if err := holdSeat(ctx, db, now); err != nil {
		return err
	}
	return KirimPengumuman(ctx, db, now)
}

// PengingatHarian: pelunasan, keberangkatan, komisi tersedia, manasik besok (mulai pukul 08.00 WIB),
// lalu hapus notifikasi lama.
func PengingatHarian(ctx context.Context, db Querier, now time.Time) error {
	if hari, ok := hariPengingat(now); ok {
		for _, f := range []func(context.Context, Execer, string) error{pelunasan, pelunasanJamaah, berangkat, komisiTersedia, manasikBesok} {
			if err := f(ctx, db, hari); err != nil {
				return err
			}
		}
	}
	return Bersihkan(ctx, db, now)
}

// holdSeat: booking baru yang kursinya ditahan dan hold-nya berakhir dalam 3 jam. Kunci memuat waktu
// berakhir, sehingga hold yang diperpanjang mendapat pengingat baru.
func holdSeat(ctx context.Context, db Execer, now time.Time) error {
	_, err := db.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id, kunci)
		SELECT b.customer_account_id, ?, 'Hold seat berakhir 3 jam lagi', LEFT(CONCAT(s.jadwal_nama, ' · Bayar DP'), 300), ?, b.id,
		       CONCAT('hold:', b.id, ':', DATE_FORMAT(b.seat_hold_expires_at, '%Y%m%d%H%i'))
		FROM bookings b JOIN schedules s ON s.id = b.schedule_id
		WHERE b.status = 'baru' AND b.is_seat_blocked AND b.customer_account_id IS NOT NULL
		  AND b.seat_hold_expires_at > ? AND b.seat_hold_expires_at <= ?`,
		JenisHoldSeat, RefBooking, now, now.Add(3*time.Hour))
	if err != nil {
		return err
	}
	// Agen perekrut akun pemesan juga diingatkan (prospek agen), kecuali booking buatan agen itu sendiri.
	_, err = db.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id, kunci)
		SELECT a.upline_akun_id, ?, 'Hold berakhir 3 jam lagi', LEFT(CONCAT(a.nama_lengkap, ' · ', s.jadwal_nama), 300), ?, b.id,
		       CONCAT('hold-agen:', b.id, ':', DATE_FORMAT(b.seat_hold_expires_at, '%Y%m%d%H%i'))
		FROM bookings b
		JOIN schedules s ON s.id = b.schedule_id
		JOIN customer_accounts a ON a.id = b.customer_account_id
		JOIN customer_accounts ag ON ag.id = a.upline_akun_id AND ag.status_agen = 'aktif' AND ag.dihapus_at IS NULL
		WHERE b.status = 'baru' AND b.is_seat_blocked
		  AND (b.dibuat_oleh_agen_akun_id IS NULL OR b.dibuat_oleh_agen_akun_id <> a.upline_akun_id)
		  AND b.seat_hold_expires_at > ? AND b.seat_hold_expires_at <= ?`,
		JenisProspekHold, RefAgen, now, now.Add(3*time.Hour))
	return err
}

// pelunasan: pengingat ke pemesan 7 hari dan 1 hari sebelum tiap tenggat bayar (ADR 0008). Booking self-booking yang
// tidak memenuhi tahap sampai tenggat dibatalkan otomatis, jadi pengingat terakhir datang sehari sebelumnya.
//   - Booking Seat: booking dp yang tenggat Booking Seat-nya dekat dan Booking Seat di bawah total.
//   - Pelunasan: booking dp/booking_seat dengan sisa tagihan. Batas dari snapshot booking, lalu checkout, lalu tanggal
//     berangkat dikurangi batas pelunasan brand (booking lama).
func pelunasan(ctx context.Context, db Execer, hari string) error {
	terbayar := `COALESCE((SELECT SUM(p.jumlah) FROM payments p WHERE p.booking_id = b.id AND p.status = 'confirmed'), 0)`
	// Tahap Booking Seat yang sama dengan total dilewati (target 0), sama dengan shared.HitungTahapBayar.
	seat := shared.SQLBookingSeatBooking
	tahapSeat := tahapPengingat{status: "b.status = 'dp'", batas: "b.tenggat_booking_seat",
		target: "IF(" + seat + " < b.total_harga, " + seat + ", 0)", awal: "Kurang Rp"}
	tahapLunas := tahapPengingat{status: "b.status IN ('dp','booking_seat')", batas: sqlBatasPelunasan,
		target: "b.total_harga", awal: "Sisa Rp"}
	for _, h := range []struct {
		hari  int
		judul string
		kunci string // H-7 pelunasan memakai kunci lama, supaya pengingat yang sudah terkirim tidak terkirim dua kali
		tahapPengingat
	}{
		{7, "Booking Seat H-7", "booking-seat:", tahapSeat},
		{1, "Booking Seat besok", "booking-seat-besok:", tahapSeat},
		{7, "Pelunasan H-7", "pelunasan:", tahapLunas},
		{1, "Pelunasan besok", "pelunasan-besok:", tahapLunas},
	} {
		_, err := db.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id, kunci)
			SELECT x.akun, ?, ?, LEFT(CONCAT(?, FORMAT(x.sisa, 0, 'id_ID'), ' · ', x.paket), 300), ?, x.id,
			       CONCAT(?, x.id, ':', x.batas)
			FROM (
				SELECT b.id, b.customer_account_id AS akun, s.jadwal_nama AS paket, `+h.batas+` AS batas,
				       COALESCE(`+h.target+`, 0) - `+terbayar+` AS sisa
				FROM bookings b
				JOIN schedules s ON s.id = b.schedule_id
				JOIN brands br ON br.id = s.brand_id
				LEFT JOIN booking_checkout c ON c.booking_id = b.id
				WHERE `+h.status+` AND b.customer_account_id IS NOT NULL
			) x
			WHERE x.sisa > 0 AND x.batas = DATE_ADD(?, INTERVAL ? DAY)`,
			JenisPelunasan, h.judul, h.awal, RefBooking, h.kunci, hari, h.hari)
		if err != nil {
			return err
		}
	}
	return nil
}

// pelunasanJamaah: pengingat ke agen (upline jamaah, status agen aktif) 7 hari sebelum tenggat pelunasan booking
// jamaahnya yang masih bersisa (spek komisi agen K5). Satu per agen per booking; agen yang juga pemesan booking sudah
// mendapat pengingat pelunasan biasa, jadi dilewati.
func pelunasanJamaah(ctx context.Context, db Execer, hari string) error {
	terbayar := `COALESCE((SELECT SUM(p.jumlah) FROM payments p WHERE p.booking_id = b.id AND p.status = 'confirmed'), 0)`
	_, err := db.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id, kunci)
		SELECT x.agen, ?, 'Pelunasan jamaah H-7', LEFT(CONCAT(x.nama, ' · Sisa Rp', FORMAT(x.sisa, 0, 'id_ID')), 300), ?, x.id,
		       CONCAT('lunas-jamaah:', x.id, ':', x.batas)
		FROM (
			SELECT b.id, j.upline_akun_id AS agen, MIN(j.nama_lengkap) AS nama, `+sqlBatasPelunasan+` AS batas,
			       b.total_harga - `+terbayar+` AS sisa
			FROM bookings b
			JOIN schedules s ON s.id = b.schedule_id
			JOIN brands br ON br.id = s.brand_id
			LEFT JOIN booking_checkout c ON c.booking_id = b.id
			JOIN booking_pax bp ON bp.booking_id = b.id AND bp.pax_status = 'aktif'
			JOIN jamaah j ON j.id = bp.jamaah_id
			JOIN customer_accounts ag ON ag.id = j.upline_akun_id AND ag.status_agen = 'aktif' AND ag.dihapus_at IS NULL
			WHERE b.status IN ('dp','booking_seat') AND (b.customer_account_id IS NULL OR b.customer_account_id <> j.upline_akun_id)
			GROUP BY b.id, j.upline_akun_id
		) x
		WHERE x.sisa > 0 AND x.batas = DATE_ADD(?, INTERVAL 7 DAY)`,
		JenisPelunasanJamaah, RefAgen, hari)
	return err
}

// tahapPengingat: tahap bayar yang diingatkan, berupa potongan SQL atas booking beralias b.
type tahapPengingat struct {
	status string // booking yang masih di bawah tahap ini
	batas  string // tanggal tenggat
	target string // nominal yang harus tercapai sampai batas
	awal   string // awalan teks nominal kurang
}

const sqlBatasPelunasan =
 `COALESCE(b.tenggat_pelunasan, DATE(c.due_at), DATE_SUB(s.berangkat_tanggal, INTERVAL br.batas_pelunasan_hari DAY))`

// berangkat: booking dp/lunas yang berangkat 7 hari lagi atau besok.
func berangkat(ctx context.Context, db Execer, hari string) error {
	for _, h := range []struct {
		hari  int
		judul string
	}{{7, "Berangkat 7 hari lagi"}, {1, "Berangkat besok"}} {
		_, err := db.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id, kunci)
			SELECT b.customer_account_id, ?, ?, LEFT(CONCAT(s.jadwal_nama, ' · ', CONCAT(DAY(s.berangkat_tanggal), ' ', ELT(MONTH(s.berangkat_tanggal), 'Jan','Feb','Mar','Apr','Mei','Jun','Jul','Agu','Sep','Okt','Nov','Des'), ' ', YEAR(s.berangkat_tanggal))), 300), ?, b.id,
			       CONCAT('berangkat', ?, ':', b.id)
			FROM bookings b JOIN schedules s ON s.id = b.schedule_id
			WHERE b.status IN ('dp','booking_seat','lunas') AND b.customer_account_id IS NOT NULL
			  AND s.berangkat_tanggal = DATE_ADD(?, INTERVAL ? DAY)`,
			JenisBerangkat, h.judul, RefPerjalanan, h.hari, hari, h.hari)
		if err != nil {
			return err
		}
	}
	return nil
}

// komisiTersedia: komisi aktif (bukan cashback, bukan komisi langsung yang dikabarkan saat DP) yang mulai bisa
// dicairkan, yaitu H+3 setelah tanggal berangkat (komisi.SQLTersediaMulai). Jendela 3 hari menutup jeda bila server sempat mati, tanpa
// membanjiri agen dengan komisi lama. Status booking tidak disaring, sama dengan saldo (komisi.HitungSaldo):
// booking yang dibatalkan setelah lunas tetap memberi komisi (K20), sedangkan turun dari lunas membatalkan
// komisinya lewat dibatalkan_at. Jendela ditulis sebagai tanggal berangkat H-6..H-3 agar idx_schedules_berangkat terpakai.
func komisiTersedia(ctx context.Context, db Execer, hari string) error {
	_, err := db.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, kunci)
		SELECT t.akun_penerima_id, ?, 'Komisi tersedia', LEFT(CONCAT('Rp', FORMAT(t.nominal, 0, 'id_ID'), ' · ', j.nama_lengkap), 300), ?,
		       CONCAT('komisi:', t.id)
		FROM transaksi_komisi t
		JOIN bookings b ON b.id = t.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		JOIN booking_pax bp ON bp.id = t.booking_pax_id
		JOIN jamaah j ON j.id = bp.jamaah_id
		WHERE t.dibatalkan_at IS NULL AND t.jenis NOT IN ('cashback','langsung')
		  AND s.berangkat_tanggal BETWEEN DATE_SUB(?, INTERVAL 6 DAY) AND DATE_SUB(?, INTERVAL 3 DAY)`,
		JenisKomisiTersedia, RefDompet, hari, hari)
	return err
}

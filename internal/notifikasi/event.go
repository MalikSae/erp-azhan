package notifikasi

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"erp-azhan/api/internal/shared"
)

// Fungsi di file ini dipanggil paket lain tepat setelah perubahan data, di transaksi yang sama bila ada.
// Semuanya "aman": kegagalan hanya dicatat di log supaya perubahan utama tetap tersimpan.

// RefJamaah: ref_id = jamaah id (data jamaah di app).
const RefJamaah = "jamaah"

// labelDokumen: peta label bersama (termasuk vaksin meningitis), sama dengan portal pelanggan.
var labelDokumen = shared.LabelDokumen

func catat(jenis string, err error) {
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("[WARN] notifikasi %s: %v", jenis, err)
	}
}

// infoBooking: pemilik booking dan nama jadwalnya.
func infoBooking(ctx context.Context, q Querier, bookingID int64) (akun int64, paket string, berangkat time.Time, err error) {
	var a sql.NullInt64
	err = q.QueryRowContext(ctx, `SELECT b.customer_account_id, s.jadwal_nama, s.berangkat_tanggal
		FROM bookings b JOIN schedules s ON s.id = b.schedule_id WHERE b.id = ?`, bookingID).Scan(&a, &paket, &berangkat)
	return a.Int64, paket, berangkat, err
}

// Pembayaran: pembayaran diverifikasi (diterima) atau ditolak admin.
func Pembayaran(ctx context.Context, q Querier, bookingID int64, diterima bool, jumlah float64) {
	akun, paket, _, err := infoBooking(ctx, q, bookingID)
	if err != nil {
		catat("pembayaran", err)
		return
	}
	n := Notif{Jenis: JenisPembayaranDiterima, Judul: "Pembayaran diterima", RefTipe: RefBooking, RefID: bookingID,
		Isi: Gabung(Rupiah(jumlah), paket)}
	if !diterima {
		n.Jenis, n.Judul = JenisPembayaranDitolak, "Pembayaran ditolak"
	}
	KirimAman(ctx, q, akun, n)
}

// BookingBatalJatuhTempo: booking dibatalkan otomatis karena lewat tenggat Booking Seat atau pelunasan.
func BookingBatalJatuhTempo(ctx context.Context, q Querier, bookingID int64) {
	akun, paket, _, err := infoBooking(ctx, q, bookingID)
	if err != nil {
		catat("booking batal", err)
		return
	}
	KirimAman(ctx, q, akun, Notif{Jenis: JenisBookingBatal, Judul: "Booking dibatalkan", RefTipe: RefBooking, RefID: bookingID,
		Isi: Gabung(paket, "Lewat batas pembayaran"), Kunci: "batal:" + strconv.FormatInt(bookingID, 10)})
}


// StatusBooking: dipanggil saat status booking berubah dari dari ke ke. Lunas memberi tahu pemilik
// booking; naik ke dp/lunas pertama kali memberi tahu agen perekrut tiap jamaah ("Jamaah baru").
func StatusBooking(ctx context.Context, q Querier, bookingID int64, dari, ke string) {
	if dari == ke {
		return
	}
	akun, paket, berangkat, err := infoBooking(ctx, q, bookingID)
	if err != nil {
		catat("status booking", err)
		return
	}
	if ke == "lunas" {
		KirimAman(ctx, q, akun, Notif{Jenis: JenisBookingLunas, Judul: "Booking lunas", RefTipe: RefBooking, RefID: bookingID,
			Isi: Gabung(paket, Tanggal(berangkat))})
	}
	if shared.SudahDP(ke) && !shared.SudahDP(dari) {
		_, err := q.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, kunci)
			SELECT j.upline_akun_id, ?, 'Jamaah baru', LEFT(CONCAT(j.nama_lengkap, ' · ', ?), 300), ?, CONCAT('referral:', bp.id)
			FROM booking_pax bp
			JOIN jamaah j ON j.id = bp.jamaah_id
			JOIN customer_accounts a ON a.id = j.upline_akun_id AND a.status_agen = 'aktif' AND a.dihapus_at IS NULL
			WHERE bp.booking_id = ? AND bp.pax_status = 'aktif'`, JenisJamaahReferral, paket, RefAgen, bookingID)
		catat("jamaah referral", err)
	}
}

// Dokumen: dokumen jamaah diverifikasi atau ditolak. Penerima: akun pembuat data jamaah dan setiap akun
// yang punya booking aktif berisi jamaah itu, serta akun tertaut ke jamaah itu (peran jamaah, ADR 0006) bila
// jamaah itu punya booking aktif. UNION mencegah notifikasi ganda.
func Dokumen(ctx context.Context, q Querier, jamaahID int64, jenisDok string, diverifikasi bool) {
	jenis, judul := JenisDokumenDiverifikasi, "Dokumen diverifikasi"
	if !diverifikasi {
		jenis, judul = JenisDokumenDitolak, "Dokumen ditolak"
	}
	label := labelDokumen[jenisDok]
	if label == "" {
		label = jenisDok
	}
	_, err := q.ExecContext(ctx, `INSERT INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id)
		SELECT x.akun, ?, ?, LEFT(CONCAT(?, ' · ', j.nama_lengkap), 300), ?, j.id
		FROM (
			SELECT dibuat_oleh_akun_id AS akun FROM jamaah WHERE id = ? AND dibuat_oleh_akun_id IS NOT NULL
			UNION
			SELECT b.customer_account_id FROM booking_pax bp JOIN bookings b ON b.id = bp.booking_id
			WHERE bp.jamaah_id = ? AND bp.pax_status = 'aktif' AND b.status NOT IN ('draft','batal') AND b.customer_account_id IS NOT NULL
			UNION
			SELECT a2.id FROM customer_accounts a2 WHERE a2.jamaah_id = ? AND a2.dihapus_at IS NULL AND EXISTS (
				SELECT 1 FROM booking_pax bp2 JOIN bookings b2 ON b2.id = bp2.booking_id
				WHERE bp2.jamaah_id = a2.jamaah_id AND bp2.pax_status = 'aktif' AND b2.status NOT IN ('draft','batal')
				  AND (b2.status <> 'baru' OR (b2.is_seat_blocked AND (b2.seat_hold_expires_at IS NULL OR b2.seat_hold_expires_at > NOW()))))
		) x
		JOIN jamaah j ON j.id = ?
		JOIN customer_accounts a ON a.id = x.akun AND a.dihapus_at IS NULL`,
		jenis, judul, label, RefJamaah, jamaahID, jamaahID, jamaahID, jamaahID)
	catat("dokumen", err)
}

// PerubahanData: pengajuan perubahan data jamaah disetujui atau ditolak.
func PerubahanData(ctx context.Context, q Querier, akunID, jamaahID int64, disetujui bool) {
	var nama string
	if err := q.QueryRowContext(ctx, `SELECT nama_lengkap FROM jamaah WHERE id = ?`, jamaahID).Scan(&nama); err != nil {
		catat("perubahan data", err)
		return
	}
	n := Notif{Jenis: JenisPerubahanDisetujui, Judul: "Perubahan data disetujui", Isi: nama, RefTipe: RefJamaah, RefID: jamaahID}
	if !disetujui {
		n.Jenis, n.Judul = JenisPerubahanDitolak, "Perubahan data ditolak"
	}
	KirimAman(ctx, q, akunID, n)
}

// AgenDisetujui: akun resmi jadi agen; upline-nya (bila ada) mendapat "Agen binaan baru".
func AgenDisetujui(ctx context.Context, q Querier, akunID int64) {
	var nama string
	var kode sql.NullString
	var upline sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT nama_lengkap, kode_referral, upline_akun_id FROM customer_accounts WHERE id = ?`, akunID).
		Scan(&nama, &kode, &upline); err != nil {
		catat("agen disetujui", err)
		return
	}
	isi := ""
	if kode.String != "" {
		isi = "Kode " + kode.String
	}
	KirimAman(ctx, q, akunID, Notif{Jenis: JenisAgenDisetujui, Judul: "Anda resmi jadi agen", Isi: isi, RefTipe: RefAgen,
		Kunci: "agen-disetujui"})
	if upline.Valid && upline.Int64 != akunID {
		KirimAman(ctx, q, upline.Int64, Notif{Jenis: JenisAgenBinaan, Judul: "Agen binaan baru", Isi: nama, RefTipe: RefAgen,
			Kunci: "binaan:" + strconv.FormatInt(akunID, 10)})
	}
}

// Pencairan: pengajuan pencairan komisi diproses (disetujui) atau ditolak.
func Pencairan(ctx context.Context, q Querier, pencairanID int64, diproses bool) {
	var agenID int64
	var nominal float64
	var bukti bool
	if err := q.QueryRowContext(ctx, `SELECT akun_agen_id, nominal_diajukan, bukti_transfer_keluar_url IS NOT NULL
		FROM pengajuan_pencairan WHERE id = ?`, pencairanID).Scan(&agenID, &nominal, &bukti); err != nil {
		catat("pencairan", err)
		return
	}
	n := Notif{Jenis: JenisPencairanDiproses, Judul: "Pencairan diproses", Isi: Rupiah(nominal), RefTipe: RefDompet}
	if bukti {
		n.Judul = "Komisi ditransfer"
	}
	if !diproses {
		n.Jenis, n.Judul = JenisPencairanDitolak, "Pencairan ditolak"
	}
	KirimAman(ctx, q, agenID, n)
}

// KomisiBatal: dipanggil sebelum komisi aktif sebuah booking dibatalkan. Satu notifikasi per penerima
// per jamaah. Cashback tidak diberitahukan.
// jenis kosong = semua jenis (selain cashback).
func KomisiBatal(ctx context.Context, q Querier, bookingID int64, jenis ...string) {
	_, err := q.ExecContext(ctx, `INSERT INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe)
		SELECT t.akun_penerima_id, ?, 'Komisi batal', LEFT(CONCAT(?, FORMAT(SUM(t.nominal), 0, 'id_ID'), ' · ', MAX(j.nama_lengkap)), 300), ?
		FROM transaksi_komisi t
		JOIN booking_pax bp ON bp.id = t.booking_pax_id
		JOIN jamaah j ON j.id = bp.jamaah_id
		WHERE t.booking_id = ? AND t.dibatalkan_at IS NULL AND t.jenis <> 'cashback' AND (? = '' OR FIND_IN_SET(t.jenis, ?))
		GROUP BY t.akun_penerima_id, t.booking_pax_id`, JenisKomisiBatal, "Rp", RefDompet, bookingID, strings.Join(jenis, ","), strings.Join(jenis, ","))
	catat("komisi batal", err)
}

// JamaahAktivasi: jamaah milik agen (upline jamaah) mengaktifkan akunnya.
func JamaahAktivasi(ctx context.Context, q Execer, pemilikAkunID, jamaahID int64, nama string) {
	KirimAman(ctx, q, pemilikAkunID, Notif{Jenis: JenisJamaahAktivasi, Judul: "Akun jamaah aktif", RefTipe: RefAgen,
		Isi: "Jamaah " + nama + " sudah mengaktifkan akun.", Kunci: "aktivasi:" + strconv.FormatInt(jamaahID, 10)})
}

var labelTahap = map[string]string{
	"perlengkapan": "Perlengkapan",
	"siskopatuh":   "SISKOPATUH",
	"visa":         "Visa",
	"tiket":        "Tiket",
}

// Tahapan: satu tahap umroh selesai (bukan paspor: verifikasi paspor sudah memberi notifikasi Dokumen). paxID > 0 untuk
// tahap per jamaah (perlengkapan, SISKOPATUH, visa); 0 untuk tahap per booking (tiket). Penerima: pemilik booking dan
// akun yang tertaut ke jamaah terkait (peran jamaah). Kunci per tahap per pax (atau per booking untuk tiket), jadi
// mencabut lalu mencentang lagi tidak mengirim notifikasi kedua. Booking draft dan batal tidak diberi notifikasi (tidak
// tampil di portal), sama dengan notifikasi Dokumen.
func Tahapan(ctx context.Context, q Querier, bookingID, paxID int64, kunci string) {
	label := labelTahap[kunci]
	if label == "" {
		return
	}
	k := "tahap:" + kunci + ":"
	if paxID > 0 {
		k += strconv.FormatInt(paxID, 10)
	} else {
		k += "b" + strconv.FormatInt(bookingID, 10)
	}
	_, err := q.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id, kunci)
		SELECT x.akun, ?, ?, LEFT(CONCAT_WS(' · ', x.nama, s.jadwal_nama), 300), ?, b.id, ?
		FROM (
			SELECT b0.customer_account_id AS akun, IF(? > 0, j0.nama_lengkap, NULL) AS nama
			FROM bookings b0
			LEFT JOIN booking_pax bp0 ON bp0.id = ? AND bp0.booking_id = b0.id
			LEFT JOIN jamaah j0 ON j0.id = bp0.jamaah_id
			WHERE b0.id = ? AND b0.customer_account_id IS NOT NULL
			UNION
			SELECT a1.id, IF(? > 0, j1.nama_lengkap, NULL)
			FROM booking_pax bp1
			JOIN jamaah j1 ON j1.id = bp1.jamaah_id
			JOIN customer_accounts a1 ON a1.jamaah_id = bp1.jamaah_id
			WHERE bp1.booking_id = ? AND bp1.pax_status = 'aktif' AND (? = 0 OR bp1.id = ?)
		) x
		JOIN bookings b ON b.id = ? AND b.status NOT IN ('draft', 'batal')
		JOIN schedules s ON s.id = b.schedule_id
		JOIN customer_accounts a ON a.id = x.akun AND a.dihapus_at IS NULL`,
		JenisTahapan, label+" selesai", RefBooking, k,
		paxID, paxID, bookingID,
		paxID, bookingID, paxID, paxID,
		bookingID)
	catat("tahapan", err)
}

// ProspekBaru: akun yang daftar lewat tautan agen membuat booking (spek prospek agen). Penerima: agen aktif yang
// mengikat akun itu (customer_accounts.upline_akun_id). Booking buatan agen sendiri tidak dikabarkan.
func ProspekBaru(ctx context.Context, q Execer, bookingID int64) {
	_, err := q.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, ref_id, kunci)
		SELECT a.upline_akun_id, ?, 'Prospek baru', LEFT(CONCAT(a.nama_lengkap, ' · ', s.jadwal_nama), 300), ?, b.id,
		       CONCAT('prospek:', b.id)
		FROM bookings b
		JOIN customer_accounts a ON a.id = b.customer_account_id
		JOIN customer_accounts ag ON ag.id = a.upline_akun_id AND ag.status_agen = 'aktif' AND ag.dihapus_at IS NULL
		JOIN schedules s ON s.id = b.schedule_id
		WHERE b.id = ? AND b.status = 'baru'
		  AND (b.dibuat_oleh_agen_akun_id IS NULL OR b.dibuat_oleh_agen_akun_id <> a.upline_akun_id)`,
		JenisProspekBaru, RefAgen, bookingID)
	catat("prospek baru", err)
}

// sqlTanggalPendek: tanggal SQL ber-alias x jadi "25 Des".
func sqlTanggalPendek(x string) string {
	return "CONCAT(DAY(" + x + "), ' ', ELT(MONTH(" + x + "), 'Jan','Feb','Mar','Apr','Mei','Jun','Jul','Agu','Sep','Okt','Nov','Des'))"
}

// KomisiMasuk: komisi pelunasan atau bonus pembinaan booking ini baru tercatat saat lunas; cair H+3 setelah berangkat
// (komisi.HariTahanSetelahBerangkat). Isi tanpa nama jamaah, karena jamaah binaan bukan milik penerima bonus. Kunci per
// baris komisi, jadi lunas ulang hanya mengabarkan baris yang baru.
func KomisiMasuk(ctx context.Context, q Querier, bookingID int64) {
	_, err := q.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, kunci)
		SELECT t.akun_penerima_id, ?, 'Komisi masuk',
		       LEFT(CONCAT('Rp', FORMAT(t.nominal, 0, 'id_ID'), ' · Cair ', `+sqlTanggalPendek("DATE_ADD(s.berangkat_tanggal, INTERVAL 3 DAY)")+`), 300), ?,
		       CONCAT('masuk:', t.id)
		FROM transaksi_komisi t
		JOIN bookings b ON b.id = t.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		WHERE t.booking_id = ? AND t.jenis IN ('pelunasan','pembinaan') AND t.dibatalkan_at IS NULL`,
		JenisKomisiMasuk, RefDompet, bookingID)
	catat("komisi masuk", err)
}

// KomisiLangsungTersedia: komisi langsung booking ini baru tercatat saat DP dan langsung bisa dicairkan (ADR 0008).
// Kunci sama dengan pengingat harian komisi tersedia, jadi tiap baris komisi hanya diberitahukan sekali.
func KomisiLangsungTersedia(ctx context.Context, q Querier, bookingID int64) {
	_, err := q.ExecContext(ctx, `INSERT IGNORE INTO notifikasi (akun_id, jenis, judul, isi, ref_tipe, kunci)
		SELECT t.akun_penerima_id, ?, 'Komisi tersedia', LEFT(CONCAT('Rp', FORMAT(t.nominal, 0, 'id_ID'), ' · ', j.nama_lengkap), 300), ?,
		       CONCAT('komisi:', t.id)
		FROM transaksi_komisi t
		JOIN jamaah j ON j.id = t.jamaah_sumber_id
		WHERE t.booking_id = ? AND t.jenis = 'langsung' AND t.dibatalkan_at IS NULL`,
		JenisKomisiTersedia, RefDompet, bookingID)
	catat("komisi langsung tersedia", err)
}

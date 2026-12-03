package customer

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"erp-azhan/api/internal/akses"
	"erp-azhan/api/internal/booking"
	"erp-azhan/api/internal/dokumen"
	"erp-azhan/api/internal/media"
	"erp-azhan/api/internal/payment"
	"erp-azhan/api/internal/shared"
	"erp-azhan/api/internal/surat"
	"github.com/go-chi/chi/v5"
)

// Orders melayani halaman "Pesanan Saya": daftar, detail, pembatalan, dan pembayaran
// milik akun yang sedang login. Semua query dibatasi customer_account_id akun itu.
type Orders struct {
	db          *sql.DB
	bookingRepo *booking.Repository
	paymentRepo *payment.Repository
	dokumen     *dokumen.Repository
	surat       *surat.Repository
}

func NewOrders(db *sql.DB, b *booking.Repository, p *payment.Repository) *Orders {
	return &Orders{db: db, bookingRepo: b, paymentRepo: p, dokumen: dokumen.NewRepository(db), surat: surat.NewRepository(db)}
}

type orderSummary struct {
	ID               int64  `json:"id"`
	BookingCode      string `json:"booking_code"`
	Status           string `json:"status"`
	Tab              string `json:"tab"` // menunggu | sebagian | lunas | batal
	ScheduleID       int64  `json:"schedule_id"`
	JadwalNama       string `json:"jadwal_nama"`
	BerangkatTanggal string `json:"berangkat_tanggal"`
	PulangTanggal    string `json:"pulang_tanggal"`
	// Rute: bandara asal dan tujuan penerbangan berangkat, misalnya "CGK → JED"; kosong bila jadwal belum mengisinya.
	Rute string `json:"rute"`
	// BatasPelunasan: tenggat lunas yang disimpan saat booking dibuat (berangkat dikurangi batas_pelunasan_hari brand, tidak
	// lebih awal dari hari booking dibuat); booking tanpa checkout memakai hitungan yang sama. Lewat hari ini tanpa lunas,
	// booking dibatalkan otomatis.
	BatasPelunasan string `json:"batas_pelunasan"`
	// BatasBookingSeat dan MinimalBookingSeat: tenggat dan nominal (total, dibatasi total harga) tahap Booking Seat,
	// ADR 0008. Booking yang dibuat sesudah tenggat Booking Seat memakai MinimalDP = MinimalBookingSeat; sesudah
	// tenggat pelunasan keduanya = total. BatasBookingSeat kosong pada booking lama tanpa snapshot.
	BatasBookingSeat   string  `json:"batas_booking_seat"`
	MinimalBookingSeat float64 `json:"minimal_booking_seat"`
	// JumlahJamaah: jamaah aktif termasuk bayi (bayi tidak memakai seat, jadi bisa lebih dari seat_count).
	JumlahJamaah int `json:"jumlah_jamaah"`
	// PemesanIkut: pemilik akun ikut berangkat; null pada booking lama yang belum mencatatnya. JamaahPertama: nama
	// jamaah pertama (PIC), pembeda booking di daftar bila satu akun memesan untuk beberapa keluarga.
	PemesanIkut        *bool      `json:"pemesan_ikut"`
	JamaahPertama      string     `json:"jamaah_pertama"`
	SeatCount          int        `json:"seat_count"`
	TotalHarga         float64    `json:"total_harga"`
	MinimalDP          float64    `json:"minimal_dp"`
	DPPerPax           float64    `json:"dp_per_pax"`
	FullPayment        bool       `json:"full_payment"`
	Terbayar           float64    `json:"terbayar"`
	MenungguVerifikasi float64    `json:"menunggu_verifikasi"`
	Sisa               float64    `json:"sisa"`
	DueAt              *time.Time `json:"due_at"`
	SeatHoldExpiresAt  *time.Time `json:"seat_hold_expires_at"`
	Expired            bool       `json:"expired"`
	CanPay             bool       `json:"can_pay"`
	CanCancel          bool       `json:"can_cancel"`
	CreatedAt          time.Time  `json:"created_at"`
	// Peran: pemesan (booking milik akun) | jamaah (booking orang lain yang memuat jamaah tertaut ke akun ini).
	// Peran jamaah melihat booking utuh, boleh membayar, tetapi tidak boleh membatalkan; aksi per jamaah
	// (dokumen, data diri, surat, perlengkapan) hanya untuk jamaah tertaut (bolehJamaah).
	Peran string `json:"peran"`
	// DibuatOleh: pembuat booking, hanya untuk peran jamaah. Kontak WhatsApp memakai agen pembuat; bila
	// agen tidak aktif atau booking dibuat admin, memakai WhatsApp brand.
	DibuatOleh *pembuatBooking `json:"dibuat_oleh,omitempty"`
	// JamaahSaya: id jamaah tertaut ke akun, hanya untuk peran jamaah (klien menampilkan data dan dokumen dirinya).
	JamaahSaya int64 `json:"jamaah_saya,omitempty"`
	// Kelengkapan: ringkasan data dan dokumen per jamaah aktif, hanya di daftar (GET /bookings) untuk booking yang sudah
	// DP dan tidak batal (kelengkapan_daftar.go). Tidak ada = klien memuatnya per booking seperti sebelumnya.
	Kelengkapan []kelengkapanJamaah `json:"kelengkapan,omitempty"`

	pemilikID sql.NullInt64
}

type pembuatBooking struct {
	Nama     string `json:"nama"`
	Kontak   string `json:"kontak"` // agen | admin
	WhatsApp string `json:"whatsapp"`
}

// bolehJamaah: akun boleh bertindak atas jamaah ini di booking ini (pemesan: semua; peran jamaah: dirinya).
func (o *orderSummary) bolehJamaah(jamaahID int64) bool {
	return o.Peran == peranPemesan || jamaahID == o.JamaahSaya
}

const (
	peranPemesan = "pemesan"
	peranJamaah  = "jamaah"
)

const orderSelect = `
	SELECT b.id, b.id_booking, b.status, b.schedule_id, s.jadwal_nama, DATE_FORMAT(s.berangkat_tanggal,'%Y-%m-%d'),
	       DATE_FORMAT(s.pulang_tanggal,'%Y-%m-%d'), COALESCE(s.berangkat_bandara_asal,''), COALESCE(s.berangkat_bandara_tujuan,''),
	       COALESCE(DATE_FORMAT(b.tenggat_pelunasan,'%Y-%m-%d'), DATE_FORMAT(c.due_at,'%Y-%m-%d'), DATE_FORMAT(DATE_SUB(s.berangkat_tanggal, INTERVAL COALESCE(br.batas_pelunasan_hari,0) DAY),'%Y-%m-%d')),
	       (SELECT COUNT(*) FROM booking_pax bpx WHERE bpx.booking_id = b.id AND bpx.pax_status = 'aktif'),
	       b.seat_count, COALESCE(b.total_harga,0), b.is_seat_blocked, b.seat_hold_expires_at,
	       c.due_at, COALESCE(c.dp_per_pax,0), COALESCE(c.full_payment,FALSE), b.created_at,
	       COALESCE(DATE_FORMAT(b.tenggat_booking_seat,'%Y-%m-%d'),''),
	       COALESCE(b.booking_seat_per_pax, pc.minimal_booking_seat, br.minimal_booking_seat, 0),
	       COALESCE(b.tenggat_booking_seat <= DATE(b.created_at), FALSE),
	       COALESCE(COALESCE(b.tenggat_pelunasan, DATE(c.due_at)) <= DATE(b.created_at), FALSE),
	       COALESCE(SUM(CASE WHEN p.status='confirmed' THEN p.jumlah END),0),
	       COALESCE(SUM(CASE WHEN p.status='pending' THEN p.jumlah END),0),
	       COUNT(CASE WHEN p.status IN ('pending','confirmed') THEN 1 END),
	       b.pemesan_ikut,
	       COALESCE((SELECT j.nama_lengkap FROM jamaah j WHERE j.id = b.pic_jamaah_id), ''),
	       b.customer_account_id
	FROM bookings b
	JOIN schedules s ON s.id = b.schedule_id
	LEFT JOIN brands br ON br.id = s.brand_id
	LEFT JOIN package_categories pc ON pc.id = s.category_id
	LEFT JOIN booking_checkout c ON c.booking_id = b.id
	LEFT JOIN payments p ON p.booking_id = b.id
	WHERE b.status <> 'draft' AND (b.customer_account_id = ? OR b.id IN (
		SELECT bpj.booking_id FROM booking_pax bpj
		JOIN customer_accounts caj ON caj.jamaah_id = bpj.jamaah_id
		JOIN bookings bj ON bj.id = bpj.booking_id
		JOIN schedules sj ON sj.id = bj.schedule_id
		WHERE caj.id = ? AND caj.dihapus_at IS NULL AND bpj.pax_status = 'aktif' AND sj.brand_id = caj.brand_id))`

func scanOrder(row interface{ Scan(...any) error }) (*orderSummary, int, error) {
	var o orderSummary
	var blocked bool
	var hold, due sql.NullTime
	var dpPerPax float64
	var seatPerPax float64
	var lewatSeat, lewatLunas bool
	var paymentCount int
	var asal, tujuan string
	var ikut sql.NullBool
	if err := row.Scan(&o.ID, &o.BookingCode, &o.Status, &o.ScheduleID, &o.JadwalNama, &o.BerangkatTanggal,
		&o.PulangTanggal, &asal, &tujuan, &o.BatasPelunasan, &o.JumlahJamaah,
		&o.SeatCount, &o.TotalHarga, &blocked, &hold, &due, &dpPerPax, &o.FullPayment, &o.CreatedAt,
		&o.BatasBookingSeat, &seatPerPax, &lewatSeat, &lewatLunas,
		&o.Terbayar, &o.MenungguVerifikasi, &paymentCount, &ikut, &o.JamaahPertama, &o.pemilikID); err != nil {
		return nil, 0, err
	}
	if ikut.Valid {
		v := ikut.Bool
		o.PemesanIkut = &v
	}
	o.Rute = susunRute(asal, tujuan)
	if hold.Valid {
		t := hold.Time
		o.SeatHoldExpiresAt = &t
	}
	if due.Valid {
		t := due.Time
		o.DueAt = &t
	}
	now := time.Now()
	// Reservasi aktif = kursi masih ditahan dan belum lewat batas.
	holdActive := blocked && (hold.Valid == false || hold.Time.After(now))
	o.Expired = o.Status == "baru" && !holdActive
	o.MinimalDP = o.TotalHarga
	o.DPPerPax = dpPerPax
	o.MinimalBookingSeat = o.TotalHarga
	if !o.FullPayment && !lewatLunas {
		o.MinimalDP = minFloat(o.TotalHarga, dpPerPax*float64(o.SeatCount))
		o.MinimalBookingSeat = minFloat(o.TotalHarga, maxFloat(seatPerPax, dpPerPax)*float64(o.SeatCount))
		if lewatSeat && o.MinimalBookingSeat < o.TotalHarga {
			o.MinimalDP = o.MinimalBookingSeat
		}
	}
	o.Sisa = maxFloat(0, o.TotalHarga-o.Terbayar)

	switch {
	case o.Status == "batal" || o.Expired:
		o.Tab = "batal"
	case o.Status == "lunas" || o.Status == "dokumen_lengkap" || o.Status == "siap_berangkat" || (o.TotalHarga > 0 && o.Terbayar >= o.TotalHarga):
		o.Tab = "lunas"
	case o.Terbayar > 0 || o.Status == "dp" || o.Status == "booking_seat":
		o.Tab = "sebagian"
	default:
		o.Tab = "menunggu"
	}
	o.CanPay = (o.Tab == "menunggu" || o.Tab == "sebagian") && o.Sisa > 0 && (holdActive || o.Status == "dp" || o.Status == "booking_seat")
	o.CanCancel = o.Status == "baru" && !o.Expired && paymentCount == 0
	return &o, paymentCount, nil
}

// susunRute menggabungkan bandara asal dan tujuan; kosong bila salah satunya belum diisi.
func susunRute(asal, tujuan string) string {
	asal, tujuan = strings.TrimSpace(asal), strings.TrimSpace(tujuan)
	if asal == "" || tujuan == "" {
		return ""
	}
	return asal + " → " + tujuan
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
func maxFloat(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

// List GET /api/account/bookings?tab=
func (o *Orders) List(w http.ResponseWriter, r *http.Request) {
	acc := FromContext(r.Context())
	tab := strings.TrimSpace(r.URL.Query().Get("tab"))
	items, err := daftarOrder(r.Context(), o.db, acc.ID, tab)
	if err != nil {
		log.Printf("[ERROR] account list bookings: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal mengambil daftar booking.")
		return
	}
	// Ringkasan gagal dihitung tidak menggagalkan daftar: klien lalu memuat kelengkapan per booking seperti dulu.
	if err := isiKelengkapan(r.Context(), o.db, acc.ID, items); err != nil {
		log.Printf("[ERROR] account list bookings kelengkapan: %v", err)
		for _, it := range items {
			it.Kelengkapan = nil
		}
	}
	writeJSON(w, http.StatusOK, items)
}

// daftarOrder: booking milik akun dan booking orang lain yang memuat jamaah tertaut, terbaru dulu.
func daftarOrder(ctx context.Context, q dbq, accountID int64, tab string) ([]*orderSummary, error) {
	rows, err := q.QueryContext(ctx, orderSelect+` GROUP BY b.id ORDER BY b.id DESC LIMIT 200`, accountID, accountID)
	if err != nil {
		return nil, err
	}
	items := []*orderSummary{}
	for rows.Next() {
		it, _, err := scanOrder(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if tab == "" || tab == it.Tab {
			items = append(items, it)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	jamaahSaya := int64(-1) // dibaca sekali untuk semua booking peran jamaah
	for _, it := range items {
		if err := tandaiPeranDengan(ctx, q, it, accountID, &jamaahSaya); err != nil {
			return nil, err
		}
	}
	return items, nil
}

// tandaiPeran mengisi Peran; untuk peran jamaah juga jamaah tertaut, pembuat booking, dan menutup pembatalan.
func tandaiPeran(ctx context.Context, q dbq, o *orderSummary, accountID int64) error {
	jamaahSaya := int64(-1)
	return tandaiPeranDengan(ctx, q, o, accountID, &jamaahSaya)
}

// tandaiPeranDengan: tandaiPeran dengan id jamaah tertaut yang disimpan di *jamaahSaya (-1 = belum dibaca).
func tandaiPeranDengan(ctx context.Context, q dbq, o *orderSummary, accountID int64, jamaahSaya *int64) error {
	if o.pemilikID.Valid && o.pemilikID.Int64 == accountID {
		o.Peran = peranPemesan
		return nil
	}
	o.Peran = peranJamaah
	o.CanCancel = false
	if *jamaahSaya < 0 {
		id, _, err := jamaahTertaut(ctx, q, accountID)
		if err != nil {
			return err
		}
		*jamaahSaya = id
	}
	jid := *jamaahSaya
	o.JamaahSaya = jid
	var nama, hp, statusAgen, brandNama, brandWA string
	err := q.QueryRowContext(ctx, `
		SELECT COALESCE(ca.nama_lengkap,''), COALESCE(ca.no_hp,''), COALESCE(ca.status_agen,''),
		       COALESCE(br.name,''), COALESCE(br.whatsapp_number,'')
		FROM bookings b
		JOIN schedules s ON s.id = b.schedule_id
		LEFT JOIN brands br ON br.id = s.brand_id
		LEFT JOIN customer_accounts ca ON ca.id = b.customer_account_id AND ca.dihapus_at IS NULL
		WHERE b.id = ?`, o.ID).Scan(&nama, &hp, &statusAgen, &brandNama, &brandWA)
	if err != nil {
		return err
	}
	o.DibuatOleh = susunPembuat(nama, hp, statusAgen, brandNama, brandWA)
	return nil
}

// susunPembuat: agen aktif dihubungi langsung; selain itu (agen nonaktif, akun biasa, atau booking admin)
// kontaknya admin brand. Booking tanpa akun pembuat ditampilkan atas nama brand.
func susunPembuat(nama, hp, statusAgen, brandNama, brandWA string) *pembuatBooking {
	p := &pembuatBooking{Nama: strings.TrimSpace(nama), Kontak: "admin", WhatsApp: strings.TrimSpace(brandWA)}
	if p.Nama == "" {
		p.Nama = strings.TrimSpace(brandNama)
	}
	if statusAgen == "aktif" && strings.TrimSpace(hp) != "" {
		p.Kontak, p.WhatsApp = "agen", strings.TrimSpace(hp)
	}
	return p
}

type paxView struct {
	JamaahID int64   `json:"jamaah_id"`
	Nama     string  `json:"nama"`
	PaxType  string  `json:"pax_type"`
	RoomType *string `json:"room_type"`
	Harga    float64 `json:"harga"`
	Status   string  `json:"status"`
	// PerlengkapanStatus: belum_diberikan | sudah_diberikan (diisi petugas saat perlengkapan diambil).
	PerlengkapanStatus string `json:"perlengkapan_status"`
}

// kantorView: kantor brand untuk pengambilan perlengkapan (alamat, link Google Maps, jam kantor).
type kantorView struct {
	Alamat    *string `json:"alamat"`
	GmapsURL  *string `json:"gmaps_url"`
	JamKantor *string `json:"jam_kantor"`
}

// barisNominal: satu baris rincian booking selain jamaah: layanan tambahan (booking_layanan, menambah total) atau
// diskon/cashback (booking_discounts, mengurangi total).
type barisNominal struct {
	Nama    string  `json:"nama"`
	Nominal float64 `json:"nominal"`
}

const (
	sqlLayananBooking = `SELECT nama, nominal FROM booking_layanan WHERE booking_id=? ORDER BY id`
	sqlDiskonBooking  = `SELECT nama, nominal FROM booking_discounts WHERE booking_id=? ORDER BY id`
)

// daftarBarisNominal membaca baris rincian dengan kueri q (sqlLayananBooking atau sqlDiskonBooking).
// Hasil kosong berupa [] (bukan null) di JSON.
func daftarBarisNominal(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, q string, bookingID int64) ([]barisNominal, error) {
	rows, err := db.QueryContext(ctx, q, bookingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []barisNominal{}
	for rows.Next() {
		var b barisNominal
		if err := rows.Scan(&b.Nama, &b.Nominal); err != nil {
			return nil, err
		}
		items = append(items, b)
	}
	return items, rows.Err()
}

type bankView struct {
	ID            int64   `json:"id"`
	BankName      string  `json:"bank_name"`
	LogoURL       *string `json:"logo_url"`
	AccountNumber string  `json:"account_number"`
	AccountHolder string  `json:"account_holder"`
	Instructions  *string `json:"instructions"`
}

func (o *Orders) banks(ctx context.Context, brandID int64) ([]bankView, error) {
	rows, err := o.db.QueryContext(ctx, `SELECT id, bank_name, logo_url, account_number, account_holder, instructions FROM bank_accounts WHERE brand_id=? AND is_active=TRUE ORDER BY sort_order, id`, brandID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []bankView{}
	for rows.Next() {
		var b bankView
		var logo sql.NullString
		if err := rows.Scan(&b.ID, &b.BankName, &logo, &b.AccountNumber, &b.AccountHolder, &b.Instructions); err != nil {
			return nil, err
		}
		if logo.Valid && strings.TrimSpace(logo.String) != "" {
			b.LogoURL = &logo.String
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// owned memuat ringkasan pesanan yang boleh diakses akun (pemesan, atau peran jamaah); ErrNotFound bila tidak.
// Pemanggil yang bertindak atas jamaah tertentu wajib memeriksa bolehJamaah.
func (o *Orders) owned(ctx context.Context, accountID, bookingID int64) (*orderSummary, int, error) {
	return ownedQ(ctx, o.db, accountID, bookingID)
}

// ownedQ: isi owned() dengan pelaksana query yang bisa diganti transaksi (tes).
func ownedQ(ctx context.Context, q dbq, accountID, bookingID int64) (*orderSummary, int, error) {
	row := q.QueryRowContext(ctx, orderSelect+` AND b.id = ? GROUP BY b.id`, accountID, accountID, bookingID)
	it, n, err := scanOrder(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if err := tandaiPeran(ctx, q, it, accountID); err != nil {
		return nil, 0, err
	}
	return it, n, nil
}

func bookingIDParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "ID booking tidak valid.")
		return 0, false
	}
	return id, true
}

// Detail GET /api/account/bookings/{id}
func (o *Orders) Detail(w http.ResponseWriter, r *http.Request) {
	acc := FromContext(r.Context())
	id, ok := bookingIDParam(w, r)
	if !ok {
		return
	}
	order, _, err := o.owned(r.Context(), acc.ID, id)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "Booking tidak ditemukan.")
		return
	}
	if err != nil {
		log.Printf("[ERROR] account booking detail: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal mengambil booking.")
		return
	}
	pax := []paxView{}
	rows, err := o.db.QueryContext(r.Context(), `SELECT j.id, j.nama_lengkap, bp.pax_type, bp.room_type, bp.harga_pax, bp.pax_status, COALESCE(bp.perlengkapan_status,'belum_diberikan') FROM booking_pax bp JOIN jamaah j ON j.id=bp.jamaah_id WHERE bp.booking_id=? ORDER BY bp.id`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var p paxView
			if rows.Scan(&p.JamaahID, &p.Nama, &p.PaxType, &p.RoomType, &p.Harga, &p.Status, &p.PerlengkapanStatus) == nil {
				pax = append(pax, p)
			}
		}
	}
	// Total sudah memuat layanan dan diskon; tanpa barisnya rincian tidak menjumlah, jadi galat tidak didiamkan.
	layanan, err := daftarBarisNominal(r.Context(), o.db, sqlLayananBooking, id)
	if err != nil {
		log.Printf("[ERROR] account booking layanan: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal mengambil rincian booking.")
		return
	}
	discounts, err := daftarBarisNominal(r.Context(), o.db, sqlDiskonBooking, id)
	if err != nil {
		log.Printf("[ERROR] account booking diskon: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal mengambil rincian booking.")
		return
	}
	payments, err := o.paymentRepo.ListByBookingID(r.Context(), id, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Gagal mengambil riwayat pembayaran.")
		return
	}
	payments = pembayaranUntukPelanggan(payments)
	banks, err := o.banks(r.Context(), acc.BrandID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Gagal mengambil rekening.")
		return
	}
	var kantor kantorView
	if err := o.db.QueryRowContext(r.Context(), `SELECT NULLIF(TRIM(address),''), NULLIF(TRIM(gmaps_url),''), NULLIF(TRIM(jam_kantor),'') FROM brands WHERE id=?`, acc.BrandID).Scan(&kantor.Alamat, &kantor.GmapsURL, &kantor.JamKantor); err != nil && !errors.Is(err, sql.ErrNoRows) {
		log.Printf("[ERROR] account booking kantor: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal mengambil data kantor.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": order, "pax": pax, "layanan": layanan, "discounts": discounts, "payments": payments, "bank_accounts": banks, "kantor": kantor})
}

// Cancel POST /api/account/bookings/{id}/cancel: hanya sebelum ada pembayaran tercatat.
func (o *Orders) Cancel(w http.ResponseWriter, r *http.Request) {
	acc := FromContext(r.Context())
	id, ok := bookingIDParam(w, r)
	if !ok {
		return
	}
	order, _, err := o.owned(r.Context(), acc.ID, id)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "Booking tidak ditemukan.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Gagal mengambil booking.")
		return
	}
	if !order.CanCancel {
		writeError(w, http.StatusConflict, "Booking ini tidak bisa dibatalkan sendiri. Hubungi admin.")
		return
	}
	// Syarat diperiksa ulang di dalam transaksi setelah baris booking dikunci (FOR UPDATE): pembayaran
	// yang masuk di antara pengecekan di atas dan pembatalan tidak bisa terlewat (TOCTOU).
	if _, err = o.bookingRepo.UpdateBookingStatusGuarded(r.Context(), id, "batal", cancelGuard(acc.ID, id)); err != nil {
		status, pesan := galatBatalMandiri(err)
		if status == http.StatusInternalServerError {
			log.Printf("[ERROR] account cancel booking %d: %v", id, err)
		}
		writeError(w, status, pesan)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "batal"})
}

// galatBatalMandiri memetakan galat pembatalan ke jawaban HTTP. Bentrok kunci (deadlock 1213 / lock wait 1205)
// sudah di-rollback dan aman dicoba lagi, jadi dijawab 409, bukan 500.
func galatBatalMandiri(err error) (int, string) {
	switch {
	case errors.Is(err, errTidakBisaBatal):
		return http.StatusConflict, "Booking ini tidak bisa dibatalkan sendiri. Hubungi admin."
	case akses.IsConcurrencyErr(err):
		return http.StatusConflict, "Booking sedang diproses. Coba lagi."
	default:
		return http.StatusInternalServerError, "Gagal membatalkan booking."
	}
}

var errTidakBisaBatal = errors.New("booking tidak memenuhi syarat batal mandiri")

// cancelGuard: booking milik akun, masih 'baru' dengan seat tertahan yang belum lewat batas, dan
// belum ada pembayaran yang menunggu atau terkonfirmasi (yang ditolak/void tidak menghalangi). Dijalankan di dalam transaksi pembatalan.
func cancelGuard(accountID, bookingID int64) booking.StatusGuard {
	return func(ctx context.Context, tx *sql.Tx) error {
		var ok bool
		err := tx.QueryRowContext(ctx, `
			SELECT EXISTS(
				SELECT 1 FROM bookings b
				WHERE b.id=? AND b.customer_account_id=? AND b.status='baru' AND b.is_seat_blocked=TRUE
				  AND (b.seat_hold_expires_at IS NULL OR b.seat_hold_expires_at > ?)
				  AND NOT EXISTS (SELECT 1 FROM payments p WHERE p.booking_id=b.id AND p.status IN ('pending','confirmed'))
			)`, bookingID, accountID, time.Now()).Scan(&ok)
		if err != nil {
			return err
		}
		if !ok {
			return errTidakBisaBatal
		}
		return nil
	}
}

// ListPayments GET /api/account/bookings/{id}/payments
func (o *Orders) ListPayments(w http.ResponseWriter, r *http.Request) {
	acc := FromContext(r.Context())
	id, ok := bookingIDParam(w, r)
	if !ok {
		return
	}
	if _, _, err := o.owned(r.Context(), acc.ID, id); errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "Booking tidak ditemukan.")
		return
	} else if err != nil {
		log.Printf("[ERROR] account list payments: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal mengambil booking.")
		return
	}
	payments, err := o.paymentRepo.ListByBookingID(r.Context(), id, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Gagal mengambil riwayat pembayaran.")
		return
	}
	payments = pembayaranUntukPelanggan(payments)
	writeJSON(w, http.StatusOK, payments)
}

// CreatePayment POST /api/account/bookings/{id}/payments: konfirmasi transfer manual.
func (o *Orders) CreatePayment(w http.ResponseWriter, r *http.Request) {
	acc := FromContext(r.Context())
	id, ok := bookingIDParam(w, r)
	if !ok {
		return
	}
	order, _, err := o.owned(r.Context(), acc.ID, id)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "Booking tidak ditemukan.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Gagal mengambil booking.")
		return
	}
	if !order.CanPay {
		writeError(w, http.StatusConflict, "Booking ini tidak bisa menerima pembayaran. Hubungi admin.")
		return
	}
	var req payment.CreatePaymentRequest
	if !decode(w, r, &req) {
		return
	}
	// Kolom yang hanya diisi admin tidak diterima dari portal: sumber, metode, penerima tunai, catatan.
	req.Source = payment.SourcePortal
	metode := metodeTransfer
	req.Metode, req.ReceivedBy, req.Notes = &metode, nil, nil
	if req.Tanggal == nil {
		writeError(w, http.StatusBadRequest, "Tanggal transfer wajib diisi.")
		return
	}
	tanggal := strings.TrimSpace(*req.Tanggal)
	if !shared.TanggalTidakDiMasaDepan(tanggal) {
		writeError(w, http.StatusBadRequest, "Tanggal transfer tidak valid atau berada di masa depan.")
		return
	}
	req.Tanggal = &tanggal
	if req.Jumlah <= 0 || req.BankAccountID == nil || req.SenderName == nil || strings.TrimSpace(*req.SenderName) == "" || req.BuktiURL == nil || strings.TrimSpace(*req.BuktiURL) == "" {
		writeError(w, http.StatusBadRequest, "Rekening tujuan, nominal, nama pengirim, dan bukti transfer wajib diisi.")
		return
	}
	if !shared.RupiahBulat(req.Jumlah) {
		writeError(w, http.StatusBadRequest, "Nominal harus bilangan bulat rupiah.")
		return
	}
	if msg := rapikanPengirim(&req); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := media.ValidateCustomerUpload(r.Context(), o.db, *req.BuktiURL, acc.ID); err != nil {
		writeError(w, http.StatusBadRequest, "Bukti transfer harus berupa unggahan akun Anda yang masih tersedia.")
		return
	}
	var accountBrand int64
	if err := o.db.QueryRowContext(r.Context(), `SELECT brand_id FROM bank_accounts WHERE id=? AND is_active=TRUE`, *req.BankAccountID).Scan(&accountBrand); err != nil || accountBrand != acc.BrandID {
		writeError(w, http.StatusBadRequest, "Rekening tujuan tidak tersedia untuk brand ini.")
		return
	}
	if req.Jumlah > order.Sisa {
		writeError(w, http.StatusBadRequest, "Nominal melebihi sisa tagihan.")
		return
	}
	// Konfirmasi yang masih menunggu verifikasi ikut dihitung, supaya tumpukan konfirmasi tidak melebihi tagihan.
	var menunggu float64
	if err := o.db.QueryRowContext(r.Context(), `SELECT COALESCE(SUM(jumlah),0) FROM payments WHERE booking_id=? AND status='pending'`, id).Scan(&menunggu); err != nil {
		log.Printf("[ERROR] account create payment cek menunggu: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal menyimpan konfirmasi pembayaran.")
		return
	}
	if msg := pesanMelebihiMenunggu(req.Jumlah, menunggu, order.Sisa); msg != "" {
		writeError(w, http.StatusConflict, msg)
		return
	}
	if msg := pesanKurangDP(req.Jumlah, order.MinimalDP, order.Terbayar, menunggu); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	item, err := o.paymentRepo.Create(r.Context(), id, &req, nil)
	if err != nil {
		if errors.Is(err, payment.ErrBookingClosed) || errors.Is(err, payment.ErrOverpayment) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		log.Printf("[ERROR] account create payment: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal menyimpan konfirmasi pembayaran.")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

// BankAccounts GET /api/account/bank-accounts
func (o *Orders) BankAccounts(w http.ResponseWriter, r *http.Request) {
	banks, err := o.banks(r.Context(), FromContext(r.Context()).BrandID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Gagal mengambil rekening.")
		return
	}
	writeJSON(w, http.StatusOK, banks)
}

type travelerView struct {
	ID           int64   `json:"id"`
	NamaLengkap  string  `json:"nama_lengkap"`
	JenisKelamin string  `json:"jenis_kelamin"`
	NoHP         *string `json:"no_hp"`
	TanggalLahir *string `json:"tanggal_lahir"`
	// NIK tidak pernah dikirim utuh: hanya empat digit terakhir sebagai petunjuk.
	NIKMasked string `json:"nik_masked"`
}

// Travelers GET /api/account/travelers
func (o *Orders) Travelers(w http.ResponseWriter, r *http.Request) {
	rows, err := o.db.QueryContext(r.Context(), `SELECT id, nama_lengkap, jenis_kelamin, no_hp, DATE_FORMAT(tanggal_lahir,'%Y-%m-%d'), nik FROM customer_travelers WHERE account_id=? ORDER BY id DESC LIMIT 300`, FromContext(r.Context()).ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "Gagal mengambil jamaah tersimpan.")
		return
	}
	defer rows.Close()
	out := []travelerView{}
	for rows.Next() {
		var t travelerView
		var nik sql.NullString
		if err := rows.Scan(&t.ID, &t.NamaLengkap, &t.JenisKelamin, &t.NoHP, &t.TanggalLahir, &nik); err != nil {
			log.Printf("[ERROR] account travelers scan: %v", err)
			writeError(w, http.StatusInternalServerError, "Gagal mengambil jamaah tersimpan.")
			return
		}
		t.NIKMasked = nikTersamar(nik.String)
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		log.Printf("[ERROR] account travelers: %v", err)
		writeError(w, http.StatusInternalServerError, "Gagal mengambil jamaah tersimpan.")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

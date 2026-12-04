// Package testdb menyediakan fixture untuk integration test yang butuh MySQL.
//
// Test memakai database dari .env (biasanya erp_azhan_dev) di dalam satu
// transaksi yang SELALU di-rollback, jadi tidak meninggalkan data. Test
// dilewati kecuali ERP_TEST_DB=1:
//
//	$env:ERP_TEST_DB = '1'; go test ./internal/...
package testdb

import (
	"context"
	"crypto/rand"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"erp-azhan/api/internal/shared"
	"github.com/joho/godotenv"
)

// Tx membuka koneksi dan transaksi yang di-rollback saat test selesai.
func Tx(t *testing.T) (*sql.DB, *sql.Tx) {
	t.Helper()
	if os.Getenv("ERP_TEST_DB") != "1" {
		t.Skip("integration test dilewati: set ERP_TEST_DB=1 untuk menjalankan")
	}
	_, file, _, _ := runtime.Caller(0)
	_ = godotenv.Load(filepath.Join(filepath.Dir(file), "..", "..", ".env"))

	db, err := shared.NewDB(shared.LoadConfig())
	if err != nil {
		t.Fatalf("koneksi database: %v", err)
	}
	// Fixture memakai baris bersama (jadwal pertama, brand-nya); paket uji Go berjalan
	// paralel, jadi transaksi uji saling mengunci baris itu dan deadlock. Kunci bernama
	// menyerialkan semua test Tx lintas paket.
	serializeFixture(t, db)
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback()
		_ = db.Close()
	})
	// Exercise the new checkout schema without applying a persistent migration
	// or backfilling existing bookings. A connection-local temporary table shadows
	// any real table and disappears when this fixture closes its connection.
	migration, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "migrations", "065_booking_checkout.sql"))
	if err != nil {
		t.Fatal(err)
	}
	// Checkout Windows (core.autocrlf) memakai CRLF; samakan agar penghapusan FK di bawah cocok.
	source := strings.ReplaceAll(string(migration), "\r\n", "\n")
	start := strings.Index(source, "CREATE TABLE")
	end := strings.Index(source[start:], ";") + start
	ddl := strings.Replace(source[start:end], "CREATE TABLE IF NOT EXISTS", "CREATE TEMPORARY TABLE", 1)
	ddl = strings.Replace(ddl, ",\n FOREIGN KEY (booking_id) REFERENCES bookings(id) ON DELETE CASCADE", "", 1)
	if _, err = tx.ExecContext(context.Background(), ddl); err != nil {
		t.Fatalf("temporary checkout fixture: %v", err)
	}
	return db, tx
}

// DB membuka koneksi untuk integration test atas repository yang membuka
// transaksinya sendiri (mis. adminuser, orgunit) sehingga tidak bisa dibungkus
// Tx. Data yang dibuat test WAJIB dibersihkan sendiri lewat t.Cleanup.
func DB(t *testing.T) *sql.DB {
	t.Helper()
	if os.Getenv("ERP_TEST_DB") != "1" {
		t.Skip("integration test dilewati: set ERP_TEST_DB=1 untuk menjalankan")
	}
	_, file, _, _ := runtime.Caller(0)
	_ = godotenv.Load(filepath.Join(filepath.Dir(file), "..", "..", ".env"))
	db, err := shared.NewDB(shared.LoadConfig())
	if err != nil {
		t.Fatalf("koneksi database: %v", err)
	}
	// Test yang meng-commit data (bukan transaksi rollback) memakai kunci fixture yang sama dengan Tx supaya
	// tidak berebut baris dan celah indeks unik dengan test Tx di paket lain (deadlock 1213 acak).
	serializeFixture(t, db)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// Serialize memegang named lock MySQL selama test berjalan. Paket uji Go
// berjalan paralel; test yang menyentuh baris bersama (pengguna, unit, role)
// di paket berbeda dikunci dengan nama yang sama agar tidak saling menghapus
// data atau deadlock. Panggil SEBELUM fixture lain supaya dilepas paling akhir.
func Serialize(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("koneksi lock: %v", err)
	}
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, `SELECT GET_LOCK(?, 120)`, name).Scan(&got); err != nil || got.Int64 != 1 {
		_ = conn.Close()
		t.Fatalf("GET_LOCK %q: hasil=%v err=%v", name, got, err)
	}
	t.Cleanup(func() {
		_, _ = conn.ExecContext(ctx, `SELECT RELEASE_LOCK(?)`, name)
		_ = conn.Close()
	})
}

// Booking adalah fixture booking satu pax di jadwal pertama yang brand-nya
// punya kode_brand. Minimal DP jadwal di-set ke MinimalDP lewat kategori uji dan kuota kursi
// ditambah 100 (semua di dalam transaksi, ikut di-rollback).
type Booking struct {
	ID         int64
	ScheduleID int64
	JamaahID   int64
	PaxID      int64
}

type BookingOpts struct {
	Status     string  // baru | dp | lunas | batal
	TotalHarga float64 // total tagihan
	MinimalDP  float64 // minimal DP per pax (package_categories.minimal_dp kategori uji)
	Blocked    bool    // is_seat_blocked
}

func NewBooking(t *testing.T, tx *sql.Tx, o BookingOpts) Booking {
	t.Helper()
	ctx := context.Background()
	var b Booking
	var brandID int64
	if err := tx.QueryRowContext(ctx, `
		SELECT s.id, s.brand_id FROM schedules s JOIN brands br ON br.id = s.brand_id
		WHERE br.kode_brand IS NOT NULL ORDER BY s.id LIMIT 1`).Scan(&b.ScheduleID, &brandID); err != nil {
		t.Fatalf("fixture schedule: %v", err)
	}
	Ketentuan(t, tx, b.ScheduleID, Nominal(o.MinimalDP), nil, nil)
	mustExec(t, tx, `UPDATE schedules SET seat_sisa=seat_sisa+100 WHERE id=?`, b.ScheduleID)

	// Akhiran dari uniq() seperti fixture lain. id_booking hanya VARCHAR(6), jadi prefiksnya satu huruf.
	u := uniq()
	res := mustExec(t, tx, `INSERT INTO jamaah (brand_id, id_jamaah, kode_jamaah, nama_lengkap) VALUES (?,?,?,?)`,
		brandID, "TST-"+u, "T"+u, "Jamaah Uji "+u)
	b.JamaahID, _ = res.LastInsertId()

	res = mustExec(t, tx, `INSERT INTO bookings (id_booking, schedule_id, pic_jamaah_id, seat_count, status, is_seat_blocked, total_harga)
		VALUES (?,?,?,1,?,?,?)`, "S"+u, b.ScheduleID, b.JamaahID, o.Status, o.Blocked, o.TotalHarga)
	b.ID, _ = res.LastInsertId()

	res = mustExec(t, tx, `INSERT INTO booking_pax (booking_id, jamaah_id, pax_type, room_type, harga_pax, counts_for_seat, pax_status)
		VALUES (?,?,'reguler','Quad',?,TRUE,'aktif')`, b.ID, b.JamaahID, o.TotalHarga)
	b.PaxID, _ = res.LastInsertId()
	return b
}

// uniq menghasilkan akhiran 5 karakter untuk kolom UNIQUE global (id_jamaah, kode_jamaah, id_booking). Acak
// huruf-angka (60 juta kemungkinan): paket tes berjalan paralel di proses terpisah, dan akhiran 5 digit dari jam
// yang dulu dipakai sesekali kembar (Duplicate entry 'B14344', 'TS3400').
func uniq() string {
	return acak(hurufAngka, 5)
}

// ScheduleOpts mengatur jadwal fixture. Nominal nil = tidak ikut program Syiar.
type ScheduleOpts struct {
	KomisiLangsung   *float64
	BonusPembinaan   *float64
	KomisiPelunasan  *float64 // kosong = 0 (tanpa komisi pelunasan)
	BerangkatTanggal string   // YYYY-MM-DD
}

// Schedule memakai jadwal pertama yang brand-nya punya kode_brand, lalu
// mengatur nominal komisi, tanggal berangkat, minimal DP 0, dan menambah kuota.
func Schedule(t *testing.T, tx *sql.Tx, o ScheduleOpts) (scheduleID, brandID int64) {
	t.Helper()
	if err := tx.QueryRowContext(context.Background(), `
		SELECT s.id, s.brand_id FROM schedules s JOIN brands br ON br.id = s.brand_id
		WHERE br.kode_brand IS NOT NULL ORDER BY s.id LIMIT 1`).Scan(&scheduleID, &brandID); err != nil {
		t.Fatalf("fixture schedule: %v", err)
	}
	Ketentuan(t, tx, scheduleID, Nominal(0), o.KomisiLangsung, o.BonusPembinaan)
	if o.KomisiPelunasan != nil {
		mustExec(t, tx, `UPDATE package_categories pc JOIN schedules s ON s.category_id = pc.id SET pc.nominal_komisi_pelunasan=? WHERE s.id=?`, *o.KomisiPelunasan, scheduleID)
	}
	mustExec(t, tx, `UPDATE schedules SET berangkat_tanggal=?, seat_sisa=seat_sisa+100 WHERE id=?`,
		o.BerangkatTanggal, scheduleID)
	// Komisi bawaan brand dinolkan supaya nominal kategori di atas satu-satunya sumber; test yang menguji
	// bawaan brand mengisinya sendiri.
	mustExec(t, tx, `UPDATE brands SET ujroh_closing=0, ujroh_pembinaan=0 WHERE id=?`, brandID)
	return scheduleID, brandID
}

// Nominal mengembalikan pointer nominal rupiah untuk isian yang boleh kosong.
func Nominal(v float64) *float64 { return &v }

// Ketentuan mengatur DP minimal dan komisi paket lewat kategori uji baru (migrasi 170): kategori dibuat untuk
// brand paket, diisi nilai yang diberikan (nil = ikut brand), lalu dipasang ke paket. Mengembalikan id kategori.
// TanpaBookingSeat: Booking Seat kategori uji bawaan, di atas total booking mana pun, jadi tahap Booking Seat
// dilewati (ADR 0008). Tes tahap Booking Seat mengisi nilainya sendiri.
const TanpaBookingSeat = 999_999_999_999

func Ketentuan(t *testing.T, tx *sql.Tx, scheduleID int64, dp, komisiLangsung, bonusPembinaan *float64) int64 {
	t.Helper()
	u := uniq()
	res := mustExec(t, tx, `INSERT INTO package_categories (name, slug, minimal_dp, minimal_booking_seat, nominal_komisi_langsung, nominal_komisi_pelunasan, nominal_bonus_pembinaan)
		VALUES (?,?,?,?,?,0,?)`, "Kategori Uji "+u, "uji-"+strings.ToLower(u), dp, TanpaBookingSeat, komisiLangsung, bonusPembinaan)
	id, _ := res.LastInsertId()
	mustExec(t, tx, `INSERT INTO category_brands (category_id, brand_id) SELECT ?, brand_id FROM schedules WHERE id=?`, id, scheduleID)
	mustExec(t, tx, `UPDATE schedules SET category_id=? WHERE id=?`, id, scheduleID)
	return id
}

// UbahKetentuan menjalankan "UPDATE package_categories SET <set>" pada kategori uji paket. Paket yang belum
// memakai kategori uji sendiri (termasuk salinan CloneSchedule) dipindah dulu ke kategori uji baru berisi
// nilai kategori lamanya, supaya paket lain tidak ikut berubah. Contoh: UbahKetentuan(t, tx, id, "nominal_komisi_langsung=?", 750000).
func UbahKetentuan(t *testing.T, tx *sql.Tx, scheduleID int64, set string, args ...any) {
	t.Helper()
	var catID sql.NullInt64
	var slug sql.NullString
	var dipakaiLain int
	var dp, langsung, pembinaan sql.NullFloat64
	if err := tx.QueryRowContext(context.Background(), `
		SELECT pc.id, pc.slug, pc.minimal_dp, pc.nominal_komisi_langsung, pc.nominal_bonus_pembinaan,
		       (SELECT COUNT(*) FROM schedules o WHERE o.category_id = s.category_id AND o.id <> s.id)
		FROM schedules s LEFT JOIN package_categories pc ON pc.id = s.category_id WHERE s.id = ?`, scheduleID).
		Scan(&catID, &slug, &dp, &langsung, &pembinaan, &dipakaiLain); err != nil {
		t.Fatalf("UbahKetentuan baca kategori paket %d: %v", scheduleID, err)
	}
	id := catID.Int64
	if !catID.Valid || !strings.HasPrefix(slug.String, "uji-") || dipakaiLain > 0 {
		ptr := func(n sql.NullFloat64) *float64 {
			if !n.Valid {
				return nil
			}
			return &n.Float64
		}
		id = Ketentuan(t, tx, scheduleID, ptr(dp), ptr(langsung), ptr(pembinaan))
	}
	mustExec(t, tx, `UPDATE package_categories SET `+set+` WHERE id=?`, append(args, id)...)
}

// AkunOpts mengatur akun fixture. Upline (id akun agen) 0 = NULL. Akun berstatus agen aktif
// otomatis mendapat kode referral unik.
type AkunOpts struct {
	Nama       string
	StatusAgen string // default tidak_aktif
	Upline     int64  // upline_akun_id
}

// NewAkun membuat akun pelanggan fixture (email, WA, dan kode referral unik).
func NewAkun(t *testing.T, tx *sql.Tx, brandID int64, o AkunOpts) int64 {
	t.Helper()
	if o.StatusAgen == "" {
		o.StatusAgen = "tidak_aktif"
	}
	var upline, kode any
	if o.Upline > 0 {
		upline = o.Upline
	}
	// Acak, bukan uniq(): paket tes berjalan paralel di proses terpisah, dan 5 digit uniq() sesekali kembar di
	// indeks unik email, no_hp, dan kode_referral (Duplicate entry 't80638@uji.test'). Kode agen tetap 6 karakter.
	u := acak(digit, 10)
	if o.StatusAgen == "aktif" || o.StatusAgen == "nonaktif" {
		kode = "K" + acak(hurufAngka, 5)
	}
	// no_hp unik per brand: 0877 + 10 digit acak.
	res := mustExec(t, tx, `INSERT INTO customer_accounts (brand_id, nama_lengkap, email, email_normal, no_hp, password_hash,
		status_agen, kode_referral, upline_akun_id) VALUES (?,?,?,?,?,?,?,?,?)`,
		brandID, o.Nama+" (uji)", "t"+u+"@uji.test", "t"+u+"@uji.test", hpUji(u), "x",
		o.StatusAgen, kode, upline)
	id, _ := res.LastInsertId()
	return id
}

// JamaahOpts mengatur jamaah fixture. Bawaan (Upline 0, TanpaAgen false) = jamaah baru: tanpa_agen dengan
// kaitan_sumber kosong, jadi masih terikat otomatis ke agen yang membawanya (keputusan 2026-11-24).
type JamaahOpts struct {
	Nama      string
	Upline    int64 // akun agen upline jamaah
	TanpaAgen bool  // tanpa_agen yang ditetapkan admin (kaitan_sumber jalur3): tidak terikat otomatis
	NIK       string
}

func NewJamaah(t *testing.T, tx *sql.Tx, brandID int64, o JamaahOpts) int64 {
	t.Helper()
	kaitan := "tanpa_agen"
	var upline, nik, sumber any
	if o.Upline > 0 {
		upline, kaitan = o.Upline, "terikat_agen"
	} else if o.TanpaAgen {
		sumber = "jalur3"
	}
	if o.NIK != "" {
		nik = o.NIK
	}
	u := uniq()
	res := mustExec(t, tx, `INSERT INTO jamaah (brand_id, id_jamaah, kode_jamaah, nama_lengkap,
		nik, upline_akun_id, kaitan_status, kaitan_sumber) VALUES (?,?,?,?,?,?,?,?)`,
		brandID, "TST-"+u, "T"+u, o.Nama+" (uji)", nik, upline, kaitan, sumber)
	id, _ := res.LastInsertId()
	return id
}

// Pax dalam booking fixture.
type Pax struct {
	JamaahID int64
	Batal    bool
}

// NewBookingPax membuat booking berisi beberapa pax di jadwal tertentu.
// Mengembalikan ID booking dan ID booking_pax sesuai urutan input.
func NewBookingPax(t *testing.T, tx *sql.Tx, scheduleID int64, status string, total float64, paxes ...Pax) (int64, []int64) {
	t.Helper()
	res := mustExec(t, tx, `INSERT INTO bookings (id_booking, schedule_id, pic_jamaah_id, seat_count, status, is_seat_blocked, total_harga)
		VALUES (?,?,?,?,?,TRUE,?)`, "B"+uniq(), scheduleID, paxes[0].JamaahID, len(paxes), status, total)
	bookingID, _ := res.LastInsertId()
	var paxIDs []int64
	for _, p := range paxes {
		st := "aktif"
		if p.Batal {
			st = "batal"
		}
		r := mustExec(t, tx, `INSERT INTO booking_pax (booking_id, jamaah_id, pax_type, room_type, harga_pax, counts_for_seat, pax_status)
			VALUES (?,?,'reguler','Quad',?,TRUE,?)`, bookingID, p.JamaahID, total/float64(len(paxes)), st)
		id, _ := r.LastInsertId()
		paxIDs = append(paxIDs, id)
	}
	return bookingID, paxIDs
}

// AddPayment menambah pembayaran dengan status tertentu, mengembalikan ID-nya.
func AddPayment(t *testing.T, tx *sql.Tx, bookingID int64, jumlah float64, status string) int64 {
	t.Helper()
	res := mustExec(t, tx, `INSERT INTO payments (booking_id, jumlah, status) VALUES (?,?,?)`, bookingID, jumlah, status)
	id, _ := res.LastInsertId()
	return id
}

// Status membaca status booking saat ini.
func Status(t *testing.T, tx *sql.Tx, bookingID int64) string {
	t.Helper()
	var s string
	if err := tx.QueryRowContext(context.Background(), `SELECT status FROM bookings WHERE id=?`, bookingID).Scan(&s); err != nil {
		t.Fatalf("baca status: %v", err)
	}
	return s
}

// Exec menjalankan query di transaksi test.
func Exec(t *testing.T, tx *sql.Tx, q string, args ...any) {
	t.Helper()
	mustExec(t, tx, q, args...)
}

func mustExec(t *testing.T, tx *sql.Tx, q string, args ...any) sql.Result {
	t.Helper()
	res, err := tx.ExecContext(context.Background(), q, args...)
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
	return res
}

// hpUji membentuk nomor WA fixture dari 10 digit acak.
func hpUji(u string) string { return "0877" + u }

const (
	digit      = "0123456789"
	hurufAngka = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
)

// acak: n karakter acak kriptografis dari alfabet, untuk nilai unik fixture lintas proses tes.
func acak(alfabet string, n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	for i := range b {
		b[i] = alfabet[int(b[i])%len(alfabet)]
	}
	return string(b)
}

const kunciFixture = "erp_test_tx_fixture"

var (
	fixtureMu   sync.Mutex
	fixtureHeld = map[*testing.T]bool{}
)

// serializeFixture memegang kunci fixture bersama sekali per test, jadi test yang memanggil DB dan Tx
// sekaligus tidak mengunci dirinya sendiri.
func serializeFixture(t *testing.T, db *sql.DB) {
	t.Helper()
	fixtureMu.Lock()
	if fixtureHeld[t] {
		fixtureMu.Unlock()
		return
	}
	fixtureHeld[t] = true
	fixtureMu.Unlock()
	t.Cleanup(func() {
		fixtureMu.Lock()
		delete(fixtureHeld, t)
		fixtureMu.Unlock()
	})
	Serialize(t, db, kunciFixture)
}

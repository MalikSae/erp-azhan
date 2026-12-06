package komisi

import (
	"context"
	"database/sql"
	"fmt"
)

// RowQuerier dipenuhi *sql.DB dan *sql.Tx.
type RowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Saldo seorang akun agen (agen-azhan.md 7.7 dan 7.13, keputusan D4 & D6).
type Saldo struct {
	// Tersedia: komisi aktif (tanpa cashback) yang sudah tersedia (SQLTersediaMulai: komisi langsung sejak tercatat,
	// lainnya HariTahanSetelahBerangkat hari dari tanggal berangkat), dikurangi pencairan yang disetujui maupun masih pending. Bisa negatif:
	// komisi yang sudah dicairkan lalu batal, atau jadwal yang diundur, menjadi utang yang tertutup komisi
	// berikutnya (K27). Selama negatif, pencairan baru tertolak dengan sendirinya.
	Tersedia float64 `json:"saldo_tersedia"`
	// Tertahan: komisi aktif (tanpa cashback) yang belum melewati batas hari itu.
	Tertahan float64 `json:"saldo_tertahan"`
	// Total: Tersedia + Tertahan, saldo yang masih dipegang agen (setelah dikurangi pencairan).
	Total float64 `json:"saldo_total"`
	// TotalPeraihan: seluruh komisi aktif yang pernah diraih (tanpa cashback), termasuk yang sudah dicairkan, ditambah
	// komisi pesanan layanan yang tidak batal. Inilah "Total komisi" di dompet web dan app (koreksi pemilik 2026-12-06).
	TotalPeraihan float64 `json:"total_peraihan"`
	// KreditCashback: cashback yang belum dipakai. Tidak bisa dicairkan,
	// hanya untuk potongan booking berikutnya.
	KreditCashback float64 `json:"kredit_cashback"`
}

// SQLTersediaMulai: tanggal sebuah komisi (alias tk) menjadi tersedia, untuk jadwal beralias s (ADR 0008): komisi
// langsung sejak tercatat (saat DP), jenis lain HariTahanSetelahBerangkat hari setelah tanggal berangkat.
var SQLTersediaMulai = fmt.Sprintf("IF(tk.jenis = '%s', DATE(tk.created_at), DATE_ADD(s.berangkat_tanggal, INTERVAL %d DAY))",
	JenisLangsung, HariTahanSetelahBerangkat)

// qSaldo: lima angka untuk Saldo. Hanya cashback yang dipisahkan dari komisi yang bisa dicairkan; selama
// KomisiRepeatCashbackAktif mati, yang tercatat hanya komisi langsung dan bonus pembinaan (spek 5.3). Bila
// repeat order dinyalakan, komisinya ikut saldo tersedia: putuskan lagi saat itu.
var qSaldo = `
SELECT
  COALESCE((SELECT SUM(tk.nominal) FROM transaksi_komisi tk
            JOIN bookings b ON b.id = tk.booking_id
            JOIN schedules s ON s.id = b.schedule_id
            WHERE tk.akun_penerima_id = ? AND tk.jenis <> '` + JenisCashback + `' AND tk.dibatalkan_at IS NULL
              AND ` + SQLTersediaMulai + ` <= CURRENT_DATE), 0),
  COALESCE((SELECT SUM(tk.nominal) FROM transaksi_komisi tk
            JOIN bookings b ON b.id = tk.booking_id
            JOIN schedules s ON s.id = b.schedule_id
            WHERE tk.akun_penerima_id = ? AND tk.jenis <> '` + JenisCashback + `' AND tk.dibatalkan_at IS NULL
              AND ` + SQLTersediaMulai + ` > CURRENT_DATE), 0),
  COALESCE((SELECT SUM(nominal_diajukan) FROM pengajuan_pencairan
            WHERE akun_agen_id = ? AND status IN ('disetujui','pending')), 0),
  COALESCE((SELECT SUM(nominal) FROM transaksi_komisi
            WHERE akun_penerima_id = ? AND jenis = '` + JenisCashback + `' AND dibatalkan_at IS NULL), 0),
  COALESCE((SELECT SUM(nominal) FROM pemakaian_cashback WHERE akun_id = ?), 0),` + qSaldoLayanan

// qSaldoLayanan: komisi pesanan layanan (spek Layanan 2026-12-05) disimpan di baris pesanan, bukan di
// transaksi_komisi (yang wajib punya pax booking). Tercatat saat diproses (tertahan), tersedia saat selesai,
// gugur saat batal.
const qSaldoLayanan = `
  COALESCE((SELECT SUM(komisi_nominal) FROM pesanan_layanan WHERE komisi_akun_id = ? AND status = 'selesai'), 0),
  COALESCE((SELECT SUM(komisi_nominal) FROM pesanan_layanan WHERE komisi_akun_id = ? AND status = 'diproses'), 0)`

// HitungSaldo menghitung saldo seorang akun agen. Untuk validasi pencairan,
// panggil dengan *sql.Tx setelah mengunci baris agen (7.6).
func HitungSaldo(ctx context.Context, q RowQuerier, akunID int64) (Saldo, error) {
	var tersediaKotor, tertahan, pencairan, cashback, cashbackDipakai, layananTersedia, layananTertahan float64
	err := q.QueryRowContext(ctx, qSaldo, akunID, akunID, akunID, akunID, akunID, akunID, akunID).
		Scan(&tersediaKotor, &tertahan, &pencairan, &cashback, &cashbackDipakai, &layananTersedia, &layananTertahan)
	if err != nil {
		return Saldo{}, fmt.Errorf("komisi: hitung saldo: %w", err)
	}
	s := Saldo{
		Tersedia:       tersediaKotor + layananTersedia - pencairan,
		Tertahan:       tertahan + layananTertahan,
		KreditCashback: cashback - cashbackDipakai,
	}
	s.Total = s.Tersedia + s.Tertahan
	s.TotalPeraihan = tersediaKotor + tertahan + layananTersedia + layananTertahan
	return s, nil
}

// PerkiraanCair: komisi tertahan (tanpa cashback) menurut bulan tersedianya, tanggal database (WIB). Komisi
// pesanan layanan tidak ikut: tanggal selesainya belum diketahui.
type PerkiraanCair struct {
	BulanIni   float64 `json:"bulan_ini"`
	BulanDepan float64 `json:"bulan_depan"`
}

var qPerkiraanCair = `
SELECT
  COALESCE(SUM(CASE WHEN m.mulai <= LAST_DAY(CURRENT_DATE) THEN m.nominal END), 0),
  COALESCE(SUM(CASE WHEN m.mulai > LAST_DAY(CURRENT_DATE) THEN m.nominal END), 0)
FROM (
  SELECT tk.nominal, ` + SQLTersediaMulai + ` AS mulai
  FROM transaksi_komisi tk
  JOIN bookings b ON b.id = tk.booking_id
  JOIN schedules s ON s.id = b.schedule_id
  WHERE tk.akun_penerima_id = ? AND tk.jenis <> '` + JenisCashback + `' AND tk.dibatalkan_at IS NULL
) m
WHERE m.mulai > CURRENT_DATE AND m.mulai <= LAST_DAY(CURRENT_DATE + INTERVAL 1 MONTH)`

func HitungPerkiraanCair(ctx context.Context, q RowQuerier, akunID int64) (PerkiraanCair, error) {
	var p PerkiraanCair
	if err := q.QueryRowContext(ctx, qPerkiraanCair, akunID).Scan(&p.BulanIni, &p.BulanDepan); err != nil {
		return p, fmt.Errorf("komisi: perkiraan cair akun %d: %w", akunID, err)
	}
	return p, nil
}

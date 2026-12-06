package agen

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"erp-azhan/api/internal/komisi"
)

// Rekap komisi agen per bulan atau per tahun dalam PDF (spek komisi agen K11). Isinya komisi yang tercatat di
// periode itu (termasuk yang kemudian batal), komisi pesanan layanan, dan pengajuan pencairan.

// ErrPeriodeRekap: ?tahun= atau ?bulan= di luar batas.
var ErrPeriodeRekap = errors.New("Periode rekap tidak valid.")

// maksBarisRekap: katup pengaman jumlah baris komisi satu rekap.
const maksBarisRekap = 2000

type RekapKomisi struct {
	Brand     string
	NamaAgen  string
	KodeAgen  string
	Periode   string // "Desember 2026" atau "Tahun 2026"
	Dibuat    time.Time
	Komisi    []BarisRekapKomisi
	Pencairan []BarisRekapPencairan
	// Masuk: komisi yang tidak batal; Batal: komisi batal; Dicairkan: pengajuan disetujui. Semuanya di periode ini.
	Masuk, Batal, Dicairkan float64
}

type BarisRekapKomisi struct {
	Tanggal time.Time
	Jenis   string // label: Langsung, Pelunasan, Pembinaan, Repeat order, Layanan
	Sumber  string // nama jamaah (tersamar untuk pembinaan) atau "layanan · kode pesanan"
	Paket   string
	Nominal float64
	Status  string     // Tertahan | Tersedia | Batal
	Cair    *time.Time // tanggal tersedia untuk komisi tertahan
}

type BarisRekapPencairan struct {
	Tanggal  time.Time
	Rekening string
	Nominal  float64
	Status   string // Diproses | Ditransfer | Disetujui | Ditolak
}

var labelJenisRekap = map[string]string{
	komisi.JenisLangsung:    "Langsung",
	komisi.JenisPelunasan:   "Pelunasan",
	komisi.JenisPembinaan:   "Pembinaan",
	komisi.JenisRepeatOrder: "Repeat order",
}

var namaBulan = []string{"Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"}

// rentangRekap: tanggal awal dan akhir (YYYY-MM-DD, inklusif) serta label periode. bulan 0 = setahun.
func rentangRekap(tahun, bulan int, now time.Time) (dari, sampai, label string, err error) {
	if tahun < 2024 || tahun > now.In(zonaWIB).Year()+1 || bulan < 0 || bulan > 12 {
		return "", "", "", ErrPeriodeRekap
	}
	if bulan == 0 {
		return fmt.Sprintf("%d-01-01", tahun), fmt.Sprintf("%d-12-31", tahun), fmt.Sprintf("Tahun %d", tahun), nil
	}
	awal := time.Date(tahun, time.Month(bulan), 1, 0, 0, 0, 0, zonaWIB)
	return awal.Format("2006-01-02"), awal.AddDate(0, 1, -1).Format("2006-01-02"), fmt.Sprintf("%s %d", namaBulan[bulan-1], tahun), nil
}

func getRekapKomisi(ctx context.Context, q querier, akunID int64, tahun, bulan int, now time.Time) (*RekapKomisi, error) {
	dari, sampai, label, err := rentangRekap(tahun, bulan, now)
	if err != nil {
		return nil, err
	}
	if _, err := requireAgenAktif(ctx, q, akunID); err != nil {
		return nil, err
	}
	r := &RekapKomisi{Periode: label, Dibuat: now.In(zonaWIB)}
	var kode sql.NullString
	if err := q.QueryRowContext(ctx, `SELECT a.nama_lengkap, a.kode_referral, COALESCE(br.name, '')
		FROM customer_accounts a LEFT JOIN brands br ON br.id = a.brand_id WHERE a.id = ?`, akunID).
		Scan(&r.NamaAgen, &kode, &r.Brand); err != nil {
		return nil, fmt.Errorf("agen: rekap identitas: %w", err)
	}
	r.KodeAgen = kode.String

	// Komisi booking, dibaca per halaman dari daftar yang sama dengan halaman Komisi portal.
	f := KomisiFilter{PenerimaID: akunID, Status: "semua", Dari: dari, Sampai: sampai, Limit: 200}
	for f.Offset < maksBarisRekap {
		items, err := listKomisi(ctx, q, f)
		if err != nil {
			return nil, err
		}
		for _, k := range samarkanSumberBinaan(items) {
			if k.Jenis == komisi.JenisCashback {
				continue
			}
			b := BarisRekapKomisi{Tanggal: k.CreatedAt, Jenis: labelJenisRekap[k.Jenis], Sumber: k.SumberNama, Paket: k.PaketNama, Nominal: k.Nominal}
			switch k.Ketersediaan {
			case "batal":
				b.Status = "Batal"
			case "tersedia":
				b.Status = "Tersedia"
			default:
				b.Status = "Tertahan"
				cair := k.TersediaMulai
				b.Cair = &cair
			}
			r.Komisi = append(r.Komisi, b)
		}
		if len(items) < f.Limit {
			break
		}
		f.Offset += f.Limit
	}

	// Komisi pesanan layanan: tercatat saat diproses, tersedia saat selesai, gugur saat batal.
	rows, err := q.QueryContext(ctx, `
		SELECT diproses_at, nama_layanan, kode, komisi_nominal, status, batal_at IS NOT NULL
		FROM pesanan_layanan
		WHERE komisi_akun_id = ? AND komisi_nominal IS NOT NULL AND diproses_at IS NOT NULL
		  AND diproses_at >= ? AND diproses_at < DATE_ADD(?, INTERVAL 1 DAY)
		ORDER BY diproses_at DESC, id DESC
		LIMIT ?`, akunID, dari, sampai, maksBarisRekap)
	if err != nil {
		return nil, fmt.Errorf("agen: rekap komisi layanan: %w", err)
	}
	for rows.Next() {
		var b BarisRekapKomisi
		var nama, kodePesanan, status string
		var batal bool
		if err := rows.Scan(&b.Tanggal, &nama, &kodePesanan, &b.Nominal, &status, &batal); err != nil {
			rows.Close()
			return nil, fmt.Errorf("agen: rekap komisi layanan: %w", err)
		}
		b.Jenis, b.Sumber = "Layanan", nama+" · "+kodePesanan
		switch {
		case batal:
			b.Status = "Batal"
		case status == "selesai":
			b.Status = "Tersedia"
		default:
			b.Status = "Tertahan"
		}
		r.Komisi = append(r.Komisi, b)
	}
	errRows := rows.Err()
	rows.Close()
	if errRows != nil {
		return nil, errRows
	}
	urutkanTerbaru(r.Komisi)
	for _, b := range r.Komisi {
		if b.Status == "Batal" {
			r.Batal += b.Nominal
		} else {
			r.Masuk += b.Nominal
		}
	}

	riwayat, err := listPencairanRiwayat(ctx, q, "akun_agen_id = ? AND diajukan_at >= ? AND diajukan_at < DATE_ADD(?, INTERVAL 1 DAY)", akunID, dari, sampai)
	if err != nil {
		return nil, err
	}
	for _, p := range riwayat {
		b := BarisRekapPencairan{Tanggal: p.DiajukanAt, Nominal: p.NominalDiajukan, Rekening: rekeningRingkas(p.Rekening)}
		switch p.Status {
		case pencairanPending:
			b.Status = "Diproses"
		case "disetujui":
			b.Status = "Disetujui"
			if p.PunyaBukti {
				b.Status = "Ditransfer"
			}
			r.Dicairkan += p.NominalDiajukan
		default:
			b.Status = "Ditolak"
		}
		r.Pencairan = append(r.Pencairan, b)
	}
	return r, nil
}

// urutkanTerbaru: komisi booking dan layanan digabung, terbaru dulu (insertion sort; daftar sudah hampir urut).
func urutkanTerbaru(b []BarisRekapKomisi) {
	for i := 1; i < len(b); i++ {
		for j := i; j > 0 && b[j].Tanggal.After(b[j-1].Tanggal); j-- {
			b[j], b[j-1] = b[j-1], b[j]
		}
	}
}

// rekeningRingkas: "BCA · ****1234 · Atas Nama".
func rekeningRingkas(r Rekening) string {
	nomor := strings.TrimSpace(r.Nomor)
	if len(nomor) > 4 {
		nomor = "****" + nomor[len(nomor)-4:]
	}
	bagian := []string{}
	for _, s := range []string{strings.TrimSpace(r.Bank), nomor, strings.TrimSpace(r.AtasNama)} {
		if s != "" {
			bagian = append(bagian, s)
		}
	}
	return strings.Join(bagian, " · ")
}

// GetRekapKomisi: bulan 0 = rekap setahun.
func (r *Repository) GetRekapKomisi(ctx context.Context, akunID int64, tahun, bulan int, now time.Time) (*RekapKomisi, error) {
	return getRekapKomisi(ctx, r.db, akunID, tahun, bulan, now)
}

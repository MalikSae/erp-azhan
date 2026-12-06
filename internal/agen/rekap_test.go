package agen

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"erp-azhan/api/internal/testdb"
)

func TestRentangRekap(t *testing.T) {
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, zonaWIB)
	for _, c := range []struct {
		tahun, bulan        int
		dari, sampai, label string
		galat               bool
	}{
		{2026, 2, "2026-02-01", "2026-02-28", "Februari 2026", false},
		{2024, 0, "2024-01-01", "2024-12-31", "Tahun 2024", false},
		{2027, 12, "2027-12-01", "2027-12-31", "Desember 2027", false},
		{2023, 1, "", "", "", true},
		{2028, 1, "", "", "", true},
		{2026, 13, "", "", "", true},
	} {
		dari, sampai, label, err := rentangRekap(c.tahun, c.bulan, now)
		if c.galat {
			if !errors.Is(err, ErrPeriodeRekap) {
				t.Errorf("%d-%d: mau galat, dapat %v", c.tahun, c.bulan, err)
			}
			continue
		}
		if err != nil || dari != c.dari || sampai != c.sampai || label != c.label {
			t.Errorf("%d-%d: %s %s %s %v", c.tahun, c.bulan, dari, sampai, label, err)
		}
	}
	if got := namaBerkasRekap("AB12/..", 2026, 3); got != "rekap-komisi-AB12-2026-03.pdf" {
		t.Errorf("nama berkas: %s", got)
	}
	if got := namaBerkasRekap("", 2026, 0); got != "rekap-komisi-agen-2026.pdf" {
		t.Errorf("nama berkas setahun: %s", got)
	}
}

// Spek komisi agen K11: rekap periode berisi komisi yang tercatat di periode itu (batal ikut, cashback tidak), nama jamaah
// pembinaan tersamar, dan pencairan dengan statusnya.
func TestRekapKomisi(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	jadwal, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-06-01"})
	agen := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "AgenRekapQzp", StatusAgen: "aktif"})
	binaan := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "BinaanRekapQzp", StatusAgen: "aktif", Upline: agen})
	j := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "JamaahRekapQzp", Upline: agen})
	jb := testdb.NewJamaah(t, tx, brand, testdb.JamaahOpts{Nama: "JamaahBinaanRekapQzp", Upline: binaan})
	b, pax := testdb.NewBookingPax(t, tx, jadwal, "lunas", 30_000_000, testdb.Pax{JamaahID: j})
	bb, paxB := testdb.NewBookingPax(t, tx, jadwal, "lunas", 30_000_000, testdb.Pax{JamaahID: jb})

	komisiBaris := func(jamaah, booking, paxID int64, jenis string, nominal int, dibuat string, batal bool) {
		t.Helper()
		var dibatalkan any
		if batal {
			dibatalkan = "2025-03-20 10:00:00"
		}
		testdb.Exec(t, tx, `INSERT INTO transaksi_komisi (brand_id, akun_penerima_id, jamaah_sumber_id, booking_id, booking_pax_id, jenis, nominal, created_at, dibatalkan_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, brand, agen, jamaah, booking, paxID, jenis, nominal, dibuat, dibatalkan)
	}
	komisiBaris(j, b, pax[0], "langsung", 500000, "2025-03-05 10:00:00", false)
	komisiBaris(j, b, pax[0], "pelunasan", 1000000, "2025-03-10 10:00:00", false)
	komisiBaris(jb, bb, paxB[0], "pembinaan", 150000, "2025-03-12 10:00:00", true)
	komisiBaris(j, b, pax[0], "cashback", 50000, "2025-03-12 10:00:00", false)
	komisiBaris(jb, bb, paxB[0], "pembinaan", 150000, "2025-04-01 10:00:00", false) // di luar periode

	cair := func(nominal int, status string, bukti any, tanggal string) {
		t.Helper()
		testdb.Exec(t, tx, `INSERT INTO pengajuan_pencairan (brand_id, akun_agen_id, nominal_diajukan, status, rekening_bank, rekening_nomor,
			rekening_atas_nama, bukti_transfer_keluar_url, diajukan_at) VALUES (?,?,?,?,'BCA','1234567890','Agen Rekap',?,?)`,
			brand, agen, nominal, status, bukti, tanggal)
	}
	cair(500000, "disetujui", "/uploads/payment-proofs/x.jpg", "2025-03-15 10:00:00")
	cair(600000, "pending", nil, "2025-03-25 10:00:00")
	cair(700000, "ditolak", nil, "2025-03-26 10:00:00")

	r, err := getRekapKomisi(ctx, tx, agen, 2025, 3, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Komisi) != 3 || r.Masuk != 1_500_000 || r.Batal != 150_000 || r.Dicairkan != 500_000 || r.Periode != "Maret 2025" {
		t.Fatalf("rekap: %+v", r)
	}
	if k := r.Komisi[0]; k.Jenis != "Pembinaan" || k.Status != "Batal" || !strings.Contains(k.Sumber, "*") {
		t.Errorf("pembinaan batal: %+v", k)
	}
	if k := r.Komisi[1]; k.Jenis != "Pelunasan" || k.Status != "Tertahan" || k.Cair == nil || k.Cair.Format("2006-01-02") != "2099-06-04" {
		t.Errorf("pelunasan tertahan: %+v", k)
	}
	if k := r.Komisi[2]; k.Jenis != "Langsung" || k.Status != "Tersedia" || k.Cair != nil {
		t.Errorf("langsung tersedia: %+v", k)
	}
	if len(r.Pencairan) != 3 || r.Pencairan[0].Status != "Ditolak" || r.Pencairan[1].Status != "Diproses" || r.Pencairan[2].Status != "Ditransfer" ||
		r.Pencairan[2].Rekening != "BCA · ****7890 · Agen Rekap" {
		t.Errorf("pencairan: %+v", r.Pencairan)
	}

	pdf, err := RenderRekapKomisi(r)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || len(pdf) < 1000 {
		t.Errorf("pdf tidak valid: %d byte", len(pdf))
	}

	// Periode tanpa data tetap menghasilkan PDF.
	kosong, err := getRekapKomisi(ctx, tx, agen, 2024, 0, time.Now())
	if err != nil || len(kosong.Komisi) != 0 || len(kosong.Pencairan) != 0 {
		t.Fatalf("rekap kosong: %+v %v", kosong, err)
	}
	if _, err := RenderRekapKomisi(kosong); err != nil {
		t.Fatal(err)
	}
}

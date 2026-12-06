package agen

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"github.com/go-pdf/fpdf"

	"erp-azhan/api/internal/shared"
)

const (
	rekapMargin = 15.0
	rekapLebar  = 210 - 2*rekapMargin
	rekapBaris  = 6.0
)

var bulanPendek = []string{"Jan", "Feb", "Mar", "Apr", "Mei", "Jun", "Jul", "Agu", "Sep", "Okt", "Nov", "Des"}

func tanggalPendek(t time.Time) string {
	t = t.In(zonaWIB)
	return fmt.Sprintf("%d %s %d", t.Day(), bulanPendek[t.Month()-1], t.Year())
}

type pdfRekap struct {
	pdf *fpdf.Fpdf
	tr  func(string) string
}

// sel menulis satu sel; teks yang lebih panjang dari lebar sel dipotong dengan "...".
func (p *pdfRekap) sel(w float64, s, ratas string, isi bool) {
	s = p.tr(s)
	if p.pdf.GetStringWidth(s) > w-2 {
		for len(s) > 0 && p.pdf.GetStringWidth(s+"...") > w-2 {
			s = s[:len(s)-1]
		}
		s += "..."
	}
	p.pdf.CellFormat(w, rekapBaris, s, "B", 0, ratas, isi, 0, "")
}

func (p *pdfRekap) kepalaTabel(kolom []float64, judul []string, ratas []string) {
	p.pdf.SetFont("Helvetica", "B", 8)
	p.pdf.SetFillColor(240, 240, 240)
	for i, w := range kolom {
		p.sel(w, judul[i], ratas[i], true)
	}
	p.pdf.Ln(-1)
	p.pdf.SetFont("Helvetica", "", 8)
}

func (p *pdfRekap) subjudul(s string) {
	p.pdf.Ln(4)
	p.pdf.SetFont("Helvetica", "B", 11)
	p.pdf.CellFormat(rekapLebar, 7, p.tr(s), "", 1, "L", false, 0, "")
}

// RenderRekapKomisi menyusun rekap komisi agen menjadi PDF A4.
func RenderRekapKomisi(r *RekapKomisi) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(rekapMargin, 15, rekapMargin)
	pdf.SetAutoPageBreak(true, 18)
	pdf.SetTitle("Rekap Komisi "+r.Periode, true)
	pdf.SetCreator(r.Brand, true)
	p := &pdfRekap{pdf: pdf, tr: pdf.UnicodeTranslatorFromDescriptor("")}
	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(120, 120, 120)
		pdf.CellFormat(rekapLebar/2, 5, p.tr(r.Brand+" · Dibuat "+tanggalPendek(r.Dibuat)), "", 0, "L", false, 0, "")
		pdf.CellFormat(rekapLebar/2, 5, fmt.Sprintf("Halaman %d", pdf.PageNo()), "", 0, "R", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AddPage()

	pdf.SetFont("Helvetica", "B", 15)
	pdf.CellFormat(rekapLebar, 8, p.tr(r.Brand), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 11)
	pdf.CellFormat(rekapLebar, 6, p.tr("Rekap Komisi · "+r.Periode), "", 1, "L", false, 0, "")
	pdf.SetFont("Helvetica", "", 9)
	agen := r.NamaAgen
	if r.KodeAgen != "" {
		agen += " · " + r.KodeAgen
	}
	pdf.CellFormat(rekapLebar, 5, p.tr(agen), "", 1, "L", false, 0, "")
	pdf.Ln(4)

	// Ringkasan: tiga kotak sejajar.
	kotak := rekapLebar / 3
	pdf.SetFillColor(246, 246, 246)
	for _, k := range []struct{ label, nilai string }{
		{"Komisi masuk", shared.FormatRupiah(r.Masuk)},
		{"Batal", shared.FormatRupiah(r.Batal)},
		{"Dicairkan", shared.FormatRupiah(r.Dicairkan)},
	} {
		x, y := pdf.GetXY()
		pdf.Rect(x, y, kotak-2, 16, "F")
		pdf.SetXY(x+3, y+2)
		pdf.SetFont("Helvetica", "", 8)
		pdf.CellFormat(kotak-8, 5, p.tr(k.label), "", 2, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 11)
		pdf.CellFormat(kotak-8, 7, p.tr(k.nilai), "", 0, "L", false, 0, "")
		pdf.SetXY(x+kotak, y)
	}
	pdf.Ln(18)

	p.subjudul("Komisi")
	kolom := []float64{19, 19, 38, 40, 26, 17, 21}
	ratas := []string{"L", "L", "L", "L", "R", "L", "L"}
	p.kepalaTabel(kolom, []string{"Tanggal", "Jenis", "Jamaah", "Paket", "Nominal", "Status", "Cair"}, ratas)
	if len(r.Komisi) == 0 {
		pdf.CellFormat(rekapLebar, rekapBaris, p.tr("Tidak ada komisi."), "B", 1, "L", false, 0, "")
	}
	for _, b := range r.Komisi {
		cair := ""
		if b.Cair != nil {
			cair = tanggalPendek(*b.Cair)
		}
		for i, s := range []string{tanggalPendek(b.Tanggal), b.Jenis, b.Sumber, b.Paket, shared.FormatRupiah(b.Nominal), b.Status, cair} {
			p.sel(kolom[i], s, ratas[i], false)
		}
		pdf.Ln(-1)
	}

	p.subjudul("Pencairan")
	kolomP := []float64{25, 85, 40, 30}
	ratasP := []string{"L", "L", "R", "L"}
	p.kepalaTabel(kolomP, []string{"Tanggal", "Rekening", "Nominal", "Status"}, ratasP)
	if len(r.Pencairan) == 0 {
		pdf.CellFormat(rekapLebar, rekapBaris, p.tr("Tidak ada pencairan."), "B", 1, "L", false, 0, "")
	}
	for _, b := range r.Pencairan {
		for i, s := range []string{tanggalPendek(b.Tanggal), b.Rekening, shared.FormatRupiah(b.Nominal), b.Status} {
			p.sel(kolomP[i], s, ratasP[i], false)
		}
		pdf.Ln(-1)
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("agen: render rekap: %w", err)
	}
	return buf.Bytes(), nil
}

// namaBerkasRekap: "rekap-komisi-KODE-2026-12.pdf" atau "rekap-komisi-KODE-2026.pdf".
func namaBerkasRekap(kode string, tahun, bulan int) string {
	kode = strings.Map(func(r rune) rune {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			return r
		}
		return -1
	}, kode)
	if kode == "" {
		kode = "agen"
	}
	if bulan == 0 {
		return fmt.Sprintf("rekap-komisi-%s-%d.pdf", kode, tahun)
	}
	return fmt.Sprintf("rekap-komisi-%s-%d-%02d.pdf", kode, tahun, bulan)
}

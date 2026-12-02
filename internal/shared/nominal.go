package shared

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// RupiahBulat: nominal rupiah harus bilangan bulat. Nominal disimpan sebagai float64, jadi pecahan
// ditolak di pintu masuk.
func RupiahBulat(v float64) bool {
	return v == float64(int64(v))
}

// TanggalTidakDiMasaDepan memeriksa teks tanggal YYYY-MM-DD: harus tanggal yang sah dan tidak lebih
// dari hari ini (WIB). Dipakai untuk tanggal pembayaran dan pengembalian dana, yang masuk laporan.
func TanggalTidakDiMasaDepan(s string) bool {
	s = strings.TrimSpace(s)
	tgl, err := time.Parse("2006-01-02", s)
	if err != nil {
		return false
	}
	return tgl.Format("2006-01-02") <= TodayWIB()
}

// FormatRupiah menulis nominal bulat dengan titik ribuan untuk pesan galat, misalnya "Rp 5.000.000".
func FormatRupiah(v float64) string {
	digit := strconv.FormatInt(int64(math.Abs(v)+0.5), 10)
	var b strings.Builder
	if v < 0 {
		b.WriteByte('-')
	}
	b.WriteString("Rp ")
	for i, c := range digit {
		if i > 0 && (len(digit)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	return b.String()
}

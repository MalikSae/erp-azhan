package metacapi

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"
)

// Normalisasi dan hash SHA-256 sesuai panduan Meta (huruf kecil, tanpa spasi; telepon hanya digit dengan kode negara).

func hashSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// hashEmail: kosong bila email tidak berbentuk email.
func hashEmail(email string) string {
	e := strings.ToLower(strings.TrimSpace(email))
	if e == "" || !strings.Contains(e, "@") {
		return ""
	}
	return hashSHA256(e)
}

// normalTelepon: hanya digit; awalan 0 menjadi 62 (Indonesia), awalan 62 dipertahankan. Kosong bila terlalu pendek.
func normalTelepon(hp string) string {
	var b strings.Builder
	for _, r := range hp {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if strings.HasPrefix(d, "0") {
		d = "62" + d[1:]
	} else if strings.HasPrefix(d, "8") {
		d = "62" + d
	}
	if len(d) < 9 {
		return ""
	}
	return d
}

func hashTelepon(hp string) string {
	if d := normalTelepon(hp); d != "" {
		return hashSHA256(d)
	}
	return ""
}

// hashExternalID: id akun dikaitkan dengan brand agar id yang sama di brand lain tidak tercampur.
func hashExternalID(brandID, akunID int64) string {
	return hashSHA256(fmt.Sprintf("%d:%d", brandID, akunID))
}

var negaraID = hashSHA256("id")

func satu(s string) []string {
	if s == "" {
		return nil
	}
	return []string{s}
}

package shared

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"os"
	"strings"
)

// Rahasia pihak ketiga per brand (token Meta CAPI, kunci SerpApi) disimpan terenkripsi AES-256-GCM. Kuncinya
// diturunkan (HKDF-SHA256) dari JWT_SECRET dengan label info per pemakai, jadi tidak ada pengaturan server
// tambahan dan isi database saja tidak cukup untuk membacanya. Mengganti JWT_SECRET membuat rahasia tersimpan
// tidak bisa dibuka: admin cukup mengisi ulang di halaman Brand.
// Format simpanan: nonce (12 byte) || ciphertext+tag.

var (
	ErrKunciServerTidakAda = errors.New("Kunci server belum diatur.")
	ErrRahasiaRusak        = errors.New("rahasia tersimpan tidak bisa dibuka")
)

// kunciRahasia dibaca setiap kali agar perubahan env saat tes langsung berlaku. Panjang JWT_SECRET sudah
// divalidasi saat API start.
func kunciRahasia(info string) ([]byte, error) {
	rahasia := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if rahasia == "" {
		return nil, ErrKunciServerTidakAda
	}
	return hkdf.Key(sha256.New, []byte(rahasia), nil, info, 32)
}

// KunciServerTersedia: false bila JWT_SECRET kosong (rahasia baru tidak bisa disimpan).
func KunciServerTersedia() bool {
	_, err := kunciRahasia("cek")
	return err == nil
}

func aeadRahasia(info string) (cipher.AEAD, error) {
	k, err := kunciRahasia(info)
	if err != nil {
		return nil, err
	}
	blok, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blok)
}

// EnkripsiRahasia mengenkripsi teks dengan kunci turunan untuk label info.
func EnkripsiRahasia(info, teks string) ([]byte, error) {
	gcm, err := aeadRahasia(info)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(teks), nil), nil
}

// DekripsiRahasia membuka hasil EnkripsiRahasia dengan label info yang sama.
func DekripsiRahasia(info string, data []byte) (string, error) {
	gcm, err := aeadRahasia(info)
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", ErrRahasiaRusak
	}
	teks, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return "", ErrRahasiaRusak
	}
	return string(teks), nil
}

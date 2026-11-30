package metacapi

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

// Token CAPI disimpan terenkripsi AES-256-GCM. Kuncinya diturunkan (HKDF-SHA256) dari JWT_SECRET, jadi tidak ada
// pengaturan server tambahan; token tetap tidak terbaca dari isi database saja. Mengganti JWT_SECRET membuat token
// tersimpan tidak bisa dibuka: admin cukup mengisi ulang token di halaman Brand.
// Format simpanan: nonce (12 byte) || ciphertext+tag.

const infoKunci = "erp-azhan meta-capi token v1"

var (
	errKunciTidakAda = errors.New("Kunci server belum diatur.")
	errTokenRusak    = errors.New("token tersimpan tidak bisa dibuka")
)

// kunciToken dibaca setiap kali agar perubahan env saat tes langsung berlaku. Panjang JWT_SECRET sudah divalidasi
// saat API start.
func kunciToken() ([]byte, error) {
	rahasia := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	if rahasia == "" {
		return nil, errKunciTidakAda
	}
	return hkdf.Key(sha256.New, []byte(rahasia), nil, infoKunci, 32)
}

func aead() (cipher.AEAD, error) {
	k, err := kunciToken()
	if err != nil {
		return nil, err
	}
	blok, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(blok)
}

func enkripsi(teks string) ([]byte, error) {
	gcm, err := aead()
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(teks), nil), nil
}

func dekripsi(data []byte) (string, error) {
	gcm, err := aead()
	if err != nil {
		return "", err
	}
	if len(data) < gcm.NonceSize() {
		return "", errTokenRusak
	}
	teks, err := gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], nil)
	if err != nil {
		return "", errTokenRusak
	}
	return string(teks), nil
}

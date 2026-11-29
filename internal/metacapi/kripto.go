package metacapi

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"strings"
)

// Token CAPI disimpan terenkripsi AES-256-GCM. Kunci 32 byte dari env META_CAPI_ENC_KEY (hex 64 karakter atau base64).
// Format simpanan: nonce (12 byte) || ciphertext+tag.

var (
	errKunciTidakAda = errors.New("Kunci enkripsi kode akses belum diatur di server (META_CAPI_ENC_KEY).")
	errKunciTidakSah = errors.New("Kunci enkripsi kode akses di server tidak valid (META_CAPI_ENC_KEY harus 32 byte).")
	errTokenRusak    = errors.New("token tersimpan tidak bisa dibuka")
)

// kunciEnv dibaca setiap kali agar perubahan env saat tes langsung berlaku.
func kunciEnv() ([]byte, error) {
	raw := strings.TrimSpace(os.Getenv("META_CAPI_ENC_KEY"))
	if raw == "" {
		return nil, errKunciTidakAda
	}
	if k, err := hex.DecodeString(raw); err == nil && len(k) == 32 {
		return k, nil
	}
	if k, err := base64.StdEncoding.DecodeString(raw); err == nil && len(k) == 32 {
		return k, nil
	}
	return nil, errKunciTidakSah
}

func enkripsi(teks string) ([]byte, error) {
	k, err := kunciEnv()
	if err != nil {
		return nil, err
	}
	blok, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blok)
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
	k, err := kunciEnv()
	if err != nil {
		return "", err
	}
	blok, err := aes.NewCipher(k)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(blok)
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

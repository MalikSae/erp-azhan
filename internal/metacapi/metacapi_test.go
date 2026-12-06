package metacapi

import (
	"strings"
	"testing"
)

// kunciUji dipakai sebagai JWT_SECRET di tes; kunci token diturunkan darinya.
const kunciUji = "rahasia-jwt-uji-minimal-32-karakter-0123456789"

func TestNormalTelepon(t *testing.T) {
	for in, want := range map[string]string{
		"0812-3456-7890":    "6281234567890",
		"+62 812 3456 7890": "6281234567890",
		"81234567890":       "6281234567890",
		"6281234567890":     "6281234567890",
		"123":               "",
		"":                  "",
	} {
		if got := normalTelepon(in); got != want {
			t.Errorf("%q: %q, mau %q", in, got, want)
		}
	}
}

func TestHashEmail(t *testing.T) {
	if hashEmail("  Budi@Contoh.ID ") != hashSHA256("budi@contoh.id") {
		t.Fatal("email harus dirapikan (trim, huruf kecil) sebelum di-hash")
	}
	if hashEmail("bukan-email") != "" || hashEmail("") != "" {
		t.Fatal("nilai bukan email harus kosong")
	}
	if len(hashEmail("a@b.c")) != 64 {
		t.Fatal("hash SHA-256 hex harus 64 karakter")
	}
}

func TestRapikanAtribusi(t *testing.T) {
	var kosong *Atribusi
	if kosong.Rapikan("1.2.3.4", "UA") != nil {
		t.Fatal("tanpa atribusi = tanpa event")
	}
	// Persetujuan bukan syarat (keputusan 2026-12-06), hanya dicatat.
	if b := (&Atribusi{Persetujuan: false, Sumber: "web"}).Rapikan("1.2.3.4", "UA"); b == nil || b.Persetujuan {
		t.Fatal("tanpa persetujuan tetap diterima dan dicatat sebagai tidak setuju")
	}
	if (&Atribusi{Persetujuan: true, Sumber: "lain"}).Rapikan("1.2.3.4", "UA") != nil {
		t.Fatal("sumber tidak dikenal ditolak")
	}
	w := (&Atribusi{Persetujuan: true, Sumber: "web", FBP: "fb.1.1700000000.123", FBC: "<script>", URL: "javascript:alert(1)", UserAgent: "Mozilla"}).Rapikan("1.2.3.4", "node")
	if w == nil || w.FBP != "fb.1.1700000000.123" || w.FBC != "" || w.URL != "" || w.UserAgent != "Mozilla" || w.ClientIP != "1.2.3.4" {
		t.Fatalf("web: %+v", w)
	}
	a := (&Atribusi{Persetujuan: true, Sumber: "app", FBP: "fb.1.1.1"}).Rapikan("5.6.7.8", "okhttp")
	if a == nil || a.FBP != "" || a.UserAgent != "okhttp" {
		t.Fatalf("app: cookie Meta dibuang, UA dari header: %+v", a)
	}
}

func TestEnkripsiToken(t *testing.T) {
	t.Setenv("JWT_SECRET", "")
	if _, err := enkripsi("x"); err != errKunciTidakAda {
		t.Fatalf("tanpa kunci: %v", err)
	}
	t.Setenv("JWT_SECRET", kunciUji)
	enc, err := enkripsi("EAAB-token-rahasia")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), "rahasia") {
		t.Fatal("token tersimpan tidak boleh terbaca")
	}
	enc2, _ := enkripsi("EAAB-token-rahasia")
	if string(enc) == string(enc2) {
		t.Fatal("nonce acak: dua enkripsi harus berbeda")
	}
	if got, err := dekripsi(enc); err != nil || got != "EAAB-token-rahasia" {
		t.Fatalf("dekripsi: %q %v", got, err)
	}
	// JWT_SECRET diganti: token tersimpan tidak bisa dibuka (admin isi ulang di halaman Brand).
	t.Setenv("JWT_SECRET", kunciUji+"-lain")
	if _, err := dekripsi(enc); err == nil {
		t.Fatal("JWT_SECRET lain tidak boleh membuka token")
	}
}

package ulasangoogle

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/testdb"
)

const jwtUji = "rahasia-jwt-uji-minimal-32-karakter-0123456789"

func panggil(t *testing.T, h http.HandlerFunc, method, pola, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	r := chi.NewRouter()
	r.MethodFunc(method, pola, h)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func brandUji(t *testing.T, tx *sql.Tx) int64 {
	t.Helper()
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-06-01"})
	// Brand fixture dipakai bersama: mulai dari kosong di dalam transaksi uji.
	if _, err := tx.Exec(`DELETE FROM ulasan_google_brand WHERE brand_id = ?`, brand); err != nil {
		t.Fatal(err)
	}
	return brand
}

func TestSimpanKunciTulisSajaDanAmbilLangsung(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	serverPalsu(t, 200, jawabContoh)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	pola := "/api/admin/brands/{id}/ulasan-google"
	p := "/api/admin/brands/" + strconv.FormatInt(brand, 10) + "/ulasan-google"

	// Gerbang berurutan: tautan salah, kunci salah, lalu aktif tanpa kunci.
	if rec, out := panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": "https://contoh.com/x", "aktif": false}); rec.Code != 400 || out["error"] != "Tautan Google Maps tidak dikenali. Salin dari tombol Bagikan di Google Maps." {
		t.Fatalf("tempat salah: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": "0x1:0x2", "kunci": "pendek"}); rec.Code != 400 || out["error"] != "Kunci SerpApi tidak valid." {
		t.Fatalf("kunci salah: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": "0x1:0x2", "aktif": true}); rec.Code != 400 || out["error"] != "Isi tautan Google Maps dan kunci SerpApi dulu." {
		t.Fatalf("aktif tanpa kunci: %d %v", rec.Code, out)
	}

	rec, out := panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": "0x2e69f23d5e21b489:0x12b4228a8a19f6df", "aktif": true, "kunci": kunciUji})
	if rec.Code != 200 || out["kunci_tersimpan"] != true || out["kunci_akhir"] != "8f90" || out["aktif"] != true {
		t.Fatalf("simpan: %d %v", rec.Code, out)
	}
	if strings.Contains(rec.Body.String(), kunciUji) || strings.Contains(rec.Body.String(), "kunci_enc") {
		t.Fatal("respons tidak boleh memuat kunci")
	}
	// Disimpan aktif dengan tempat baru: ulasan langsung diambil.
	if out["jumlah"] != float64(544) || out["jumlah_tampil"] != float64(2) || out["diambil_at"] == nil || out["galat_terakhir"] != nil {
		t.Fatalf("ambil langsung: %v", out)
	}
	var enc []byte
	if err := tx.QueryRow(`SELECT kunci_enc FROM ulasan_google_brand WHERE brand_id = ?`, brand).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), kunciUji) {
		t.Fatal("kunci tersimpan tanpa enkripsi")
	}

	// Simpan ulang dengan tautan yang ditampilkan dashboard, tanpa kunci: tempat dan kunci lama tetap, salinan tidak dibuang.
	tautan, _ := out["tautan"].(string)
	if tautan != "https://www.google.com/maps?cid=1347740166908409567" {
		t.Fatalf("tautan tempat tersimpan: %q", tautan)
	}
	rec, out = panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": tautan, "aktif": true})
	if rec.Code != 200 || out["kunci_tersimpan"] != true || out["jumlah_tampil"] != float64(2) || out["tempat_id"] != "0x2e69f23d5e21b489:0x12b4228a8a19f6df" {
		t.Fatalf("simpan ulang: %d %v", rec.Code, out)
	}

	// Publik: rating, jumlah, ulasan tanpa data rahasia.
	rec, out = panggil(t, h.Publik, http.MethodGet, "/api/public/v1/ulasan-google", "/api/public/v1/ulasan-google?brand_id="+strconv.FormatInt(brand, 10), nil)
	ul, _ := out["ulasan"].([]any)
	if rec.Code != 200 || out["rating"] != 4.8 || out["jumlah"] != float64(544) || len(ul) != 2 || strings.Contains(rec.Body.String(), "kunci") {
		t.Fatalf("publik: %d %s", rec.Code, rec.Body.String())
	}

	// Ganti tempat (nonaktif): salinan tempat lama dibuang, publik kosong.
	rec, out = panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": "ChIJibQhXj3yaS4R3_YZioooIhI", "aktif": false})
	if rec.Code != 200 || out["jumlah_tampil"] != float64(0) || out["diambil_at"] != nil {
		t.Fatalf("ganti tempat: %d %v", rec.Code, out)
	}
	rec, _ = panggil(t, h.Publik, http.MethodGet, "/api/public/v1/ulasan-google", "/api/public/v1/ulasan-google?brand_id="+strconv.FormatInt(brand, 10), nil)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"rating":null,"jumlah":0,"tautan":"","ulasan":[]}` {
		t.Fatalf("publik nonaktif: %d %s", rec.Code, rec.Body.String())
	}
}

func TestGalatMenyimpanSalinanLamaDanJedaPerbarui(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	serverPalsu(t, 200, jawabContoh)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	pola := "/api/admin/brands/{id}/ulasan-google"
	p := "/api/admin/brands/" + strconv.FormatInt(brand, 10) + "/ulasan-google"
	if rec, out := panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": "0x1:0x2", "aktif": true, "kunci": kunciUji}); rec.Code != 200 || out["jumlah_tampil"] != float64(2) {
		t.Fatalf("simpan: %d %v", rec.Code, out)
	}

	// Perbarui segera setelah diambil: ditolak jeda 5 menit, tanpa memanggil SerpApi.
	if rec, out := panggil(t, h.Perbarui, http.MethodPost, pola+"/perbarui", p+"/perbarui", nil); rec.Code != 429 || out["error"] != "Baru saja diperbarui. Coba lagi beberapa menit lagi." {
		t.Fatalf("jeda: %d %v", rec.Code, out)
	}

	// Mundurkan waktu ambil, lalu SerpApi gagal: galat dicatat, salinan lama tetap tampil.
	if _, err := tx.Exec(`UPDATE ulasan_google_brand SET diambil_at = ? WHERE brand_id = ?`, time.Now().Add(-48*time.Hour), brand); err != nil {
		t.Fatal(err)
	}
	serverPalsu(t, 401, `{"error": "Invalid API key."}`)
	rec, out := panggil(t, h.Perbarui, http.MethodPost, pola+"/perbarui", p+"/perbarui", nil)
	if rec.Code != 200 || out["galat_terakhir"] != "Invalid API key." || out["jumlah_tampil"] != float64(2) {
		t.Fatalf("perbarui gagal: %d %v", rec.Code, out)
	}
	rec, out = panggil(t, h.Publik, http.MethodGet, "/api/public/v1/ulasan-google", "/api/public/v1/ulasan-google?brand_id="+strconv.FormatInt(brand, 10), nil)
	if ul, _ := out["ulasan"].([]any); rec.Code != 200 || len(ul) != 2 {
		t.Fatalf("salinan lama harus tetap tampil: %d %s", rec.Code, rec.Body.String())
	}

	// Worker: brand yang baru gagal tidak diambil lagi sebelum jeda coba ulang; setelah jeda diambil.
	now := time.Now()
	ids, err := perluDiambil(t.Context(), tx, now.Add(-segarSelama), now.Add(-jedaCobaUlang))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		if id == brand {
			t.Fatal("brand yang baru gagal tidak boleh diambil ulang sebelum jeda")
		}
	}
	if _, err := tx.Exec(`UPDATE ulasan_google_brand SET galat_at = ? WHERE brand_id = ?`, now.Add(-7*time.Hour), brand); err != nil {
		t.Fatal(err)
	}
	ids, _ = perluDiambil(t.Context(), tx, now.Add(-segarSelama), now.Add(-jedaCobaUlang))
	ada := false
	for _, id := range ids {
		ada = ada || id == brand
	}
	if !ada {
		t.Fatal("setelah jeda coba ulang brand harus diambil lagi")
	}
}

func TestSembunyikanUlasan(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("JWT_SECRET", jwtUji)
	serverPalsu(t, 200, jawabContoh)
	brand := brandUji(t, tx)
	h := &Handler{q: tx}
	pola := "/api/admin/brands/{id}/ulasan-google"
	p := "/api/admin/brands/" + strconv.FormatInt(brand, 10) + "/ulasan-google"
	publik := "/api/public/v1/ulasan-google?brand_id=" + strconv.FormatInt(brand, 10)
	rec, out := panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": "0x1:0x2", "aktif": true, "kunci": kunciUji})
	ul, _ := out["ulasan"].([]any)
	if rec.Code != 200 || len(ul) != 2 {
		t.Fatalf("simpan: %d %v", rec.Code, out)
	}
	pertama, _ := ul[0].(map[string]any)
	kunci, _ := pertama["kunci"].(string)
	if len(kunci) != 16 || pertama["tersembunyi"] != false {
		t.Fatalf("ulasan admin: %v", pertama)
	}

	// Gerbang: kunci kosong, lalu kunci yang tidak ada di salinan.
	if rec, out := panggil(t, h.Sembunyi, http.MethodPut, pola+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": "", "sembunyi": true}); rec.Code != 400 || out["error"] != "Data tidak valid." {
		t.Fatalf("kunci kosong: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Sembunyi, http.MethodPut, pola+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": "0000000000000000", "sembunyi": true}); rec.Code != 404 || out["error"] != "Ulasan tidak ditemukan." {
		t.Fatalf("kunci asing: %d %v", rec.Code, out)
	}

	// Sembunyikan: admin tetap melihat ulasannya (tersembunyi), jumlah tampil dan publik berkurang.
	rec, out = panggil(t, h.Sembunyi, http.MethodPut, pola+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": kunci, "sembunyi": true})
	ul, _ = out["ulasan"].([]any)
	if rec.Code != 200 || out["jumlah_tampil"] != float64(1) || len(ul) != 2 || ul[0].(map[string]any)["tersembunyi"] != true {
		t.Fatalf("sembunyi: %d %v", rec.Code, out)
	}
	// Dua kali tidak galat.
	if rec, _ := panggil(t, h.Sembunyi, http.MethodPut, pola+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": kunci, "sembunyi": true}); rec.Code != 200 {
		t.Fatalf("sembunyi ulang: %d", rec.Code)
	}
	rec, out = panggil(t, h.Publik, http.MethodGet, "/api/public/v1/ulasan-google", publik, nil)
	pub, _ := out["ulasan"].([]any)
	if rec.Code != 200 || len(pub) != 1 || pub[0].(map[string]any)["nama"] == pertama["nama"] {
		t.Fatalf("publik tanpa yang disembunyikan: %d %s", rec.Code, rec.Body.String())
	}

	// Diambil ulang dengan ulasan yang sama: tetap tersembunyi.
	if _, err := tx.Exec(`UPDATE ulasan_google_brand SET diambil_at = ? WHERE brand_id = ?`, time.Now().Add(-48*time.Hour), brand); err != nil {
		t.Fatal(err)
	}
	if rec, out := panggil(t, h.Perbarui, http.MethodPost, pola+"/perbarui", p+"/perbarui", nil); rec.Code != 200 || out["jumlah_tampil"] != float64(1) {
		t.Fatalf("ambil ulang: %d %v", rec.Code, out)
	}

	// Tampilkan lagi.
	if rec, out := panggil(t, h.Sembunyi, http.MethodPut, pola+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": kunci, "sembunyi": false}); rec.Code != 200 || out["jumlah_tampil"] != float64(2) {
		t.Fatalf("tampilkan: %d %v", rec.Code, out)
	}

	// Ganti tempat: daftar sembunyi dikosongkan.
	panggil(t, h.Sembunyi, http.MethodPut, pola+"/sembunyi", p+"/sembunyi", map[string]any{"kunci": kunci, "sembunyi": true})
	if rec, _ := panggil(t, h.Put, http.MethodPut, pola, p, map[string]any{"tempat": "0x3:0x4", "aktif": false}); rec.Code != 200 {
		t.Fatalf("ganti tempat: %d", rec.Code)
	}
	var n int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM ulasan_google_sembunyi WHERE brand_id = ?`, brand).Scan(&n); err != nil || n != 0 {
		t.Fatalf("daftar sembunyi tersisa %d (%v)", n, err)
	}
}

func TestKunciUlasanStabil(t *testing.T) {
	a := kunciUlasan(Ulasan{Nama: "A", Tanggal: "2026-01-01", Tautan: "https://www.google.com/maps/reviews/data=x"})
	if a != kunciUlasan(Ulasan{Nama: "B", Tanggal: "2025-01-01", Tautan: "https://www.google.com/maps/reviews/data=x"}) {
		t.Fatal("tautan sama harus kunci sama")
	}
	if kunciUlasan(Ulasan{Nama: "A", Tanggal: "1"}) == kunciUlasan(Ulasan{Nama: "A", Tanggal: "2"}) {
		t.Fatal("tanpa tautan: nama|tanggal berbeda harus kunci berbeda")
	}
}

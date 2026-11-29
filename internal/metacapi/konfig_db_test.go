package metacapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/testdb"
)

// panggil menjalankan handler konfigurasi dengan transaksi uji (Handler.db diganti lewat dbTx).
func panggil(t *testing.T, h http.HandlerFunc, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	r := chi.NewRouter()
	r.MethodFunc(method, "/api/admin/brands/{id}/meta-capi", h)
	r.MethodFunc(method, "/api/admin/brands/{id}/meta-capi/uji", h)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestKonfigSimpanDanTokenTulisSaja(t *testing.T) {
	db, tx := testdb.Tx(t)
	_ = db
	t.Setenv("META_CAPI_ENC_KEY", kunciUji)
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-06-01"})
	h := &Handler{q: tx}
	p := "/api/admin/brands/" + strconv.FormatInt(brand, 10) + "/meta-capi"

	// Gerbang berurutan: Pixel salah, lalu aktif tanpa kode akses.
	if rec, out := panggil(t, h.Put, http.MethodPut, p, map[string]any{"pixel_id": "12ab", "aktif": false}); rec.Code != 400 || out["error"] != "Pixel ID harus 8 sampai 20 angka." {
		t.Fatalf("pixel salah: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Put, http.MethodPut, p, map[string]any{"pixel_id": "123456789012", "aktif": true}); rec.Code != 400 || out["error"] != "Isi Pixel ID dan kode akses sebelum mengaktifkan." {
		t.Fatalf("aktif tanpa kode: %d %v", rec.Code, out)
	}

	rec, out := panggil(t, h.Put, http.MethodPut, p, map[string]any{"pixel_id": "123456789012", "aktif": true, "token": tokenUji})
	if rec.Code != 200 || out["token_tersimpan"] != true || out["token_akhir"] != "7890" || out["aktif"] != true {
		t.Fatalf("simpan: %d %v", rec.Code, out)
	}
	if strings.Contains(rec.Body.String(), tokenUji) || strings.Contains(rec.Body.String(), "token_enc") {
		t.Fatal("respons tidak boleh memuat kode akses")
	}
	var enc []byte
	if err := tx.QueryRow(`SELECT token_enc FROM meta_capi_brand WHERE brand_id = ?`, brand).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte(tokenUji)) {
		t.Fatal("kode akses tersimpan tanpa enkripsi")
	}

	// Simpan ulang tanpa kode akses: kode lama dipertahankan.
	if rec, out := panggil(t, h.Put, http.MethodPut, p, map[string]any{"pixel_id": "123456789012", "aktif": false}); rec.Code != 200 || out["token_tersimpan"] != true {
		t.Fatalf("simpan ulang: %d %v", rec.Code, out)
	}
	// Hapus kode akses.
	if rec, out := panggil(t, h.Put, http.MethodPut, p, map[string]any{"pixel_id": "123456789012", "aktif": false, "hapus_token": true}); rec.Code != 200 || out["token_tersimpan"] != false {
		t.Fatalf("hapus: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Get, http.MethodGet, "/api/admin/brands/999999999/meta-capi", nil); rec.Code != 404 {
		t.Fatalf("brand tidak ada: %d %v", rec.Code, out)
	}
}

func TestKonfigEventUji(t *testing.T) {
	_, tx := testdb.Tx(t)
	t.Setenv("META_CAPI_ENC_KEY", kunciUji)
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-06-01"})
	aktifkanBrand(t, tx, brand, true)
	var dapat string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		dapat, _ = b["test_event_code"].(string)
		_, _ = w.Write([]byte(`{"events_received":1}`))
	}))
	defer srv.Close()
	lama := alamatGraph
	alamatGraph = srv.URL
	defer func() { alamatGraph = lama }()

	h := &Handler{q: tx}
	p := "/api/admin/brands/" + strconv.FormatInt(brand, 10) + "/meta-capi/uji"
	if rec, out := panggil(t, h.Uji, http.MethodPost, p, map[string]any{"test_event_code": ""}); rec.Code != 400 {
		t.Fatalf("tanpa kode uji: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Uji, http.MethodPost, p, map[string]any{"test_event_code": "TEST1234"}); rec.Code != 200 || out["diterima"] != float64(1) || dapat != "TEST1234" {
		t.Fatalf("event uji: %d %v kode=%q", rec.Code, out, dapat)
	}
	if n := jumlahDB(t, tx, brand); n != 0 {
		t.Fatalf("event uji tidak boleh masuk antrean: %d", n)
	}
}

func jumlahDB(t *testing.T, tx *sql.Tx, brand int64) int {
	t.Helper()
	var n int
	if err := tx.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM meta_capi_event WHERE brand_id = ?`, brand).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

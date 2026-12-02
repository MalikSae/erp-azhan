package versiapp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/go-chi/chi/v5"

	"erp-azhan/api/internal/testdb"
)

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

func TestVersiAppSimpanDanPublik(t *testing.T) {
	_, tx := testdb.Tx(t)
	_, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{BerangkatTanggal: "2099-06-01"})
	h := &Handler{q: tx, brandOleh: func(_ context.Context, domain string) (int64, error) {
		if domain == "hana.test" {
			return brand, nil
		}
		return 0, nil
	}}
	const polaAdmin = "/api/admin/brands/{id}/versi-app"
	p := "/api/admin/brands/" + strconv.FormatInt(brand, 10) + "/versi-app"
	publik := func(q string) (*httptest.ResponseRecorder, map[string]any) {
		return panggil(t, h.Publik, http.MethodGet, "/api/public/versi-app", "/api/public/versi-app?"+q, nil)
	}

	// Belum diatur: tanpa batas.
	if rec, out := publik("domain=hana.test&platform=android"); rec.Code != 200 || out["versi_minimum"] != "" {
		t.Fatalf("belum diatur: %d %v", rec.Code, out)
	}

	if rec, out := panggil(t, h.Put, http.MethodPut, polaAdmin, p, map[string]any{"android": "1.0.x", "ios": ""}); rec.Code != 400 || out["error"] != "Versi Android tidak valid. Contoh: 1.0.0." {
		t.Fatalf("versi salah: %d %v", rec.Code, out)
	}
	rec, out := panggil(t, h.Put, http.MethodPut, polaAdmin, p, map[string]any{"android": " 1.2.0 ", "ios": "1.1"})
	if rec.Code != 200 || out["android"] != "1.2.0" || out["ios"] != "1.1" {
		t.Fatalf("simpan: %d %v", rec.Code, out)
	}
	if rec, out := panggil(t, h.Get, http.MethodGet, polaAdmin, p, nil); rec.Code != 200 || out["android"] != "1.2.0" || out["ios"] != "1.1" {
		t.Fatalf("get: %d %v", rec.Code, out)
	}

	if rec, out := publik("domain=hana.test&platform=android"); rec.Code != 200 || out["versi_minimum"] != "1.2.0" || out["platform"] != "android" {
		t.Fatalf("publik android: %d %v", rec.Code, out)
	}
	if rec, out := publik("domain=HANA.test&platform=ios"); rec.Code != 200 || out["versi_minimum"] != "1.1" {
		t.Fatalf("publik ios: %d %v", rec.Code, out)
	}
	if rec, out := publik("domain=hana.test&platform=web"); rec.Code != 400 || out["error"] != "Platform harus android atau ios." {
		t.Fatalf("platform salah: %d %v", rec.Code, out)
	}
	if rec, _ := publik("domain=lain.test&platform=android"); rec.Code != 404 {
		t.Fatalf("brand tidak ada: %d", rec.Code)
	}

	// Kosong menghapus batas.
	if rec, out := panggil(t, h.Put, http.MethodPut, polaAdmin, p, map[string]any{"android": "", "ios": "1.1"}); rec.Code != 200 || out["android"] != "" {
		t.Fatalf("hapus batas: %d %v", rec.Code, out)
	}
	if rec, out := publik("domain=hana.test&platform=android"); rec.Code != 200 || out["versi_minimum"] != "" {
		t.Fatalf("setelah hapus: %d %v", rec.Code, out)
	}
}

func TestPolaVersi(t *testing.T) {
	for v, ok := range map[string]bool{"1": true, "1.0": true, "1.0.0": true, "10.20.300": true, "1.0.0.0": false, "1.a": false, "": false, "v1.0": false, "1.": false} {
		if polaVersi.MatchString(v) != ok {
			t.Errorf("%q: mau %v", v, ok)
		}
	}
}

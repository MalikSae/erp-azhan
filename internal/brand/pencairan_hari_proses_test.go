package brand

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Lama proses pencairan (spek komisi agen K7): kosong boleh, 1–30 hari; tidak dikirim = nilai lama tetap.
func TestPencairanHariProses(t *testing.T) {
	angka := func(v int) *int { return &v }
	for _, c := range []struct {
		hari *int
		ok   bool
	}{{nil, true}, {angka(1), true}, {angka(30), true}, {angka(0), false}, {angka(31), false}} {
		w := httptest.NewRecorder()
		var biaya float64
		var wa *string
		if got := normalizeAgenSettings(w, &biaya, &wa, c.hari); got != c.ok {
			t.Errorf("hari %v: ok=%v, mau %v", c.hari, got, c.ok)
		}
		if !c.ok && w.Code != http.StatusBadRequest {
			t.Errorf("hari %v: status %d", c.hari, w.Code)
		}
	}

	lama := &Brand{PencairanHariProses: angka(5)}
	var req UpdateBrandRequest
	if err := pertahankanNominalKosong([]byte(`{"name":"X"}`), &req, lama); err != nil {
		t.Fatal(err)
	}
	if req.PencairanHariProses == nil || *req.PencairanHariProses != 5 {
		t.Errorf("tidak dikirim harus tetap 5: %v", req.PencairanHariProses)
	}
	var req2 UpdateBrandRequest
	if err := pertahankanNominalKosong([]byte(`{"name":"X","pencairan_hari_proses":null}`), &req2, lama); err != nil {
		t.Fatal(err)
	}
	if req2.PencairanHariProses != nil {
		t.Errorf("null harus mengosongkan: %v", *req2.PencairanHariProses)
	}
}

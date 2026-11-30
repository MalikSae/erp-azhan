package notifikasi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"
	"erp-azhan/api/internal/testdb"
	"github.com/go-chi/chi/v5"
)

// Akun uji dibuat dengan commit karena handler membuka transaksinya sendiri.
func buatAkunCommit(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var brand int64
	if err := db.QueryRow(`SELECT id FROM brands ORDER BY id LIMIT 1`).Scan(&brand); err != nil {
		t.Fatal(err)
	}
	u := strconv.FormatInt(time.Now().UnixNano(), 10)
	email := "push-" + u + "@uji.test"
	res, err := db.Exec(`INSERT INTO customer_accounts (brand_id, nama_lengkap, email, email_normal, no_hp, password_hash, status_agen)
		VALUES (?,?,?,?,?,?, 'tidak_aktif')`, brand, "Push Uji", email, email, "0878"+u[len(u)-9:], "x")
	if err != nil {
		t.Fatal(err)
	}
	akun, _ := res.LastInsertId()
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM perangkat_push WHERE akun_id = ?`, akun)
		_, _ = db.Exec(`DELETE FROM customer_accounts WHERE id = ?`, akun)
	})
	return akun
}

// routerPerangkat meniru grup /api/account: akun dari header X-Akun, tanpa header 401.
func routerPerangkat(db *sql.DB) http.Handler {
	h := NewHandler(db)
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			id, err := strconv.ParseInt(req.Header.Get("X-Akun"), 10, 64)
			if err != nil || id <= 0 {
				shared.WriteError(w, http.StatusUnauthorized, "Masuk dulu.")
				return
			}
			next.ServeHTTP(w, req.WithContext(identity.WithCustomer(req.Context(), id, 1)))
		})
	})
	r.Put("/perangkat-push", h.SimpanPerangkat)
	r.Delete("/perangkat-push", h.HapusPerangkat)
	return r
}

func panggilPerangkat(t *testing.T, rt http.Handler, akun int64, method string, body any) int {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "/perangkat-push", &buf)
	if akun > 0 {
		req.Header.Set("X-Akun", strconv.FormatInt(akun, 10))
	}
	rec := httptest.NewRecorder()
	rt.ServeHTTP(rec, req)
	return rec.Code
}

func jumlahToken(t *testing.T, db *sql.DB, akun int64) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM perangkat_push WHERE akun_id = ?`, akun).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTokenValid(t *testing.T) {
	ok := []string{"ExponentPushToken[abc-DEF_123]", "ExpoPushToken[xyz]"}
	salah := []string{"", "abc", "ExponentPushToken[]", "ExponentPushToken[a b]", "ExponentPushToken[abc]x",
		"xExponentPushToken[abc]", "ExponentPushToken[abc", "FcmToken[abc]", "ExponentPushToken[" + strings.Repeat("a", 300) + "]"}
	for _, s := range ok {
		if !TokenValid(s) {
			t.Errorf("harus sah: %q", s)
		}
	}
	for _, s := range salah {
		if TokenValid(s) {
			t.Errorf("harus ditolak: %q", s)
		}
	}
}

func TestPerangkatPush(t *testing.T) {
	db := testdb.DB(t)
	rt := routerPerangkat(db)
	a := buatAkunCommit(t, db)
	b := buatAkunCommit(t, db)
	u := strconv.FormatInt(time.Now().UnixNano(), 10)
	tok := func(i int) string { return fmt.Sprintf("ExponentPushToken[uji%s-%d]", u, i) }
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM perangkat_push WHERE token LIKE ?`, "ExponentPushToken[uji"+u+"%") })

	for _, m := range []string{"PUT", "DELETE"} {
		if c := panggilPerangkat(t, rt, 0, m, nil); c != http.StatusUnauthorized {
			t.Errorf("%s tanpa sesi: %d, mau 401", m, c)
		}
	}

	// Format salah dan platform salah ditolak.
	for _, body := range []map[string]any{
		{"token": "bukan-token", "platform": "ios"},
		{"token": tok(0), "platform": "windows"},
		{"token": "", "platform": "ios"},
	} {
		if c := panggilPerangkat(t, rt, a, "PUT", body); c != 400 {
			t.Fatalf("%v: %d, mau 400", body, c)
		}
	}
	if jumlahToken(t, db, a) != 0 {
		t.Fatal("token salah tersimpan")
	}

	// Upsert: dua kali token sama tetap satu baris.
	for i := 0; i < 2; i++ {
		if c := panggilPerangkat(t, rt, a, "PUT", map[string]any{"token": tok(1), "platform": "ios"}); c != 204 {
			t.Fatalf("simpan: %d", c)
		}
	}
	if jumlahToken(t, db, a) != 1 {
		t.Fatalf("upsert: %d baris", jumlahToken(t, db, a))
	}

	// Satu HP, dua akun: token pindah ke akun yang terakhir login.
	if c := panggilPerangkat(t, rt, b, "PUT", map[string]any{"token": tok(1), "platform": "android"}); c != 204 {
		t.Fatalf("pindah: %d", c)
	}
	if jumlahToken(t, db, a) != 0 || jumlahToken(t, db, b) != 1 {
		t.Fatalf("pindah akun: a=%d b=%d", jumlahToken(t, db, a), jumlahToken(t, db, b))
	}

	// Akun A tidak bisa menghapus token milik B.
	if c := panggilPerangkat(t, rt, a, "DELETE", map[string]any{"token": tok(1)}); c != 204 {
		t.Fatalf("hapus token orang: %d", c)
	}
	if jumlahToken(t, db, b) != 1 {
		t.Fatal("token B terhapus oleh A")
	}
	if c := panggilPerangkat(t, rt, b, "DELETE", map[string]any{"token": tok(1)}); c != 204 || jumlahToken(t, db, b) != 0 {
		t.Fatalf("hapus token sendiri: %d", c)
	}

	// Maksimal 10 token per akun; yang terlama dihapus.
	for i := 1; i <= 11; i++ {
		if c := panggilPerangkat(t, rt, a, "PUT", map[string]any{"token": tok(i), "platform": "ios"}); c != 204 {
			t.Fatalf("token %d: %d", i, c)
		}
	}
	if n := jumlahToken(t, db, a); n != MaksTokenPerAkun {
		t.Fatalf("batas token: %d, mau %d", n, MaksTokenPerAkun)
	}
	var ada int
	_ = db.QueryRow(`SELECT COUNT(*) FROM perangkat_push WHERE token = ?`, tok(1)).Scan(&ada)
	if ada != 0 {
		t.Fatal("token terlama tidak dihapus")
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM perangkat_push WHERE token = ?`, tok(11)).Scan(&ada)
	if ada != 1 {
		t.Fatal("token terbaru hilang")
	}
}

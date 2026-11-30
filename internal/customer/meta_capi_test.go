package customer

import (
	"database/sql"
	"fmt"
	"testing"
)

// metaCapiAktif menyalakan Meta CAPI untuk brand selama tes (baris konfigurasi yang sudah ada tidak diubah) dan
// membersihkan event serta atribusi akun yang dibuat tes.
func metaCapiAktif(t *testing.T, db *sql.DB, brandID int64) {
	t.Helper()
	var ada int
	_ = db.QueryRow(`SELECT COUNT(*) FROM meta_capi_brand WHERE brand_id = ?`, brandID).Scan(&ada)
	if ada > 0 {
		t.Skip("brand sudah punya konfigurasi Meta CAPI; tes tidak mengubahnya")
	}
	if _, err := db.Exec(`INSERT INTO meta_capi_brand (brand_id, pixel_id, token_enc, token_akhir, aktif) VALUES (?, '123456789012', 'uji', 'uji1', 1)`, brandID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM meta_capi_brand WHERE brand_id = ? AND token_akhir = 'uji1'`, brandID)
	})
}

// cekEventDaftar memastikan tepat satu CompleteRegistration antre untuk akun, lalu menghapusnya.
func cekEventDaftar(t *testing.T, db *sql.DB, akunID int64) {
	t.Helper()
	var n int
	id := fmt.Sprintf("akun-%d-daftar", akunID)
	if err := db.QueryRow(`SELECT COUNT(*) FROM meta_capi_event WHERE event_id = ? AND event_name = 'CompleteRegistration'`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`DELETE FROM meta_capi_event WHERE event_id = ?`, id)
	_, _ = db.Exec(`DELETE FROM meta_atribusi WHERE akun_id = ?`, akunID)
	if n != 1 {
		t.Fatalf("event CompleteRegistration akun %d = %d, mau 1", akunID, n)
	}
}

var atribusiUji = map[string]any{"persetujuan_pemasaran": true, "sumber": "app"}

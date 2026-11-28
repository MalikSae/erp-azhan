package customer

import (
	"context"
	"database/sql"
	"testing"

	"erp-azhan/api/internal/testdb"
)

// perBookingLama menghitung ringkasan dengan jalur lama (endpoint /jamaah dan /dokumen per booking), sebagai pembanding.
func perBookingLama(t *testing.T, tx *sql.Tx, akun, booking int64) map[int64]kelengkapanJamaah {
	t.Helper()
	out := map[int64]kelengkapanJamaah{}
	rows, err := tx.Query(dataJamaahSelect+` ORDER BY bp.id`, akun, booking)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		d, err := scanDataJamaah(rows)
		if err != nil {
			t.Fatal(err)
		}
		out[d.JamaahID] = kelengkapanJamaah{JamaahID: d.JamaahID, PaxType: d.PaxType, AksesTerbatas: d.AksesTerbatas, DataTerisi: d.Terisi, DataTotal: d.Total}
	}
	rows.Close()
	for jid, k := range out {
		ada := map[string]dokumenItem{}
		drows, err := tx.Query(`SELECT jenis, status FROM dokumen_jamaah WHERE jamaah_id=?`, jid)
		if err != nil {
			t.Fatal(err)
		}
		for drows.Next() {
			var jenis, status string
			if err := drows.Scan(&jenis, &status); err != nil {
				t.Fatal(err)
			}
			ada[jenis] = dokumenItem{Status: status}
		}
		drows.Close()
		dok := susunDokumen(k.PaxType, ada)
		k.DokumenDisetujui, k.DokumenWajib = hitungWajibDisetujui(dok)
		for _, d := range dok {
			if d.Wajib && d.Status == "rejected" {
				k.AdaDitolak = true
			}
			if d.Wajib && (d.Status == "belum_upload" || d.Status == "rejected") {
				k.AdaBelumDiunggah = true
			}
		}
		out[jid] = k
	}
	return out
}

func TestKelengkapanDaftarSamaDenganPerBooking(t *testing.T) {
	_, tx := testdb.Tx(t)
	s := siapkanPeran(t, tx)
	ctx := context.Background()

	// Ahmad: paspor disetujui, KTP ditolak, pas foto belum; sebagian data terisi. Istri: semua dokumen wajib disetujui.
	testdb.Exec(t, tx, `INSERT INTO dokumen_jamaah (jamaah_id, jenis, status) VALUES (?, 'paspor', 'approved'), (?, 'ktp', 'rejected')`, s.ahmad, s.ahmad)
	testdb.Exec(t, tx, `INSERT INTO dokumen_jamaah (jamaah_id, jenis, status) VALUES (?, 'paspor', 'approved'), (?, 'ktp', 'approved'), (?, 'pas_foto', 'approved')`, s.istri, s.istri, s.istri)
	testdb.Exec(t, tx, `UPDATE jamaah SET tempat_lahir='Depok', alamat='Jl. Uji 1' WHERE id=?`, s.ahmad)
	// Booking baru (belum DP) milik akun yang sama: tidak diberi ringkasan.
	baru, _ := testdb.NewBookingPax(t, tx, s.jadwal, "baru", 1000000, testdb.Pax{JamaahID: s.istri})
	testdb.Exec(t, tx, `UPDATE bookings SET customer_account_id=? WHERE id=?`, s.ibrahim, baru)

	for _, akun := range []struct {
		nama string
		id   int64
	}{{"pemesan", s.ibrahim}, {"jamaah tertaut", s.ahmadAkun}} {
		items, err := daftarOrder(ctx, tx, akun.id, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := isiKelengkapan(ctx, tx, akun.id, items); err != nil {
			t.Fatalf("%s: %v", akun.nama, err)
		}
		var dicek bool
		for _, it := range items {
			if it.ID == baru {
				if it.Kelengkapan != nil {
					t.Fatalf("%s: booking baru tidak boleh punya kelengkapan", akun.nama)
				}
				continue
			}
			if it.ID != s.booking {
				continue
			}
			dicek = true
			lama := perBookingLama(t, tx, akun.id, s.booking)
			if len(it.Kelengkapan) != len(lama) || len(lama) != 2 {
				t.Fatalf("%s: %d baris, lama %d", akun.nama, len(it.Kelengkapan), len(lama))
			}
			for _, k := range it.Kelengkapan {
				if k != lama[k.JamaahID] {
					t.Fatalf("%s jamaah %d:\n baru %+v\n lama %+v", akun.nama, k.JamaahID, k, lama[k.JamaahID])
				}
			}
			ahmad := lama[s.ahmad]
			if !ahmad.AdaDitolak || !ahmad.AdaBelumDiunggah || ahmad.DokumenDisetujui != 1 || ahmad.DokumenWajib != 3 {
				t.Fatalf("%s: fixture Ahmad tidak sesuai: %+v", akun.nama, ahmad)
			}
			if istri := lama[s.istri]; istri.DokumenDisetujui != 3 || istri.AdaBelumDiunggah {
				t.Fatalf("%s: fixture istri tidak sesuai: %+v", akun.nama, istri)
			}
		}
		if !dicek {
			t.Fatalf("%s: booking uji tidak ada di daftar", akun.nama)
		}
	}
}

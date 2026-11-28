package customer

import (
	"context"
	"strings"
)

// Ringkasan kelengkapan per jamaah di daftar booking akun (GET /api/account/bookings, field `kelengkapan`).
// Dulu app dan web memanggil /bookings/{id}/jamaah dan /bookings/{id}/dokumen untuk setiap kartu booking (2 permintaan
// per kartu); sekarang dihitung untuk semua booking di daftar dengan dua query. Aturannya sama dengan kedua endpoint
// itu: data wajib (dataWajibJamaah / shared.DataWajibBerlaku) dan dokumen wajib yang disetujui (susunDokumen,
// hitungWajibDisetujui). Hanya angka, tanpa isi data, jadi aman juga untuk akses terbatas.

// kelengkapanJamaah: satu jamaah aktif booking.
type kelengkapanJamaah struct {
	JamaahID      int64  `json:"jamaah_id"`
	PaxType       string `json:"pax_type"`
	AksesTerbatas bool   `json:"akses_terbatas"`
	DataTerisi    int    `json:"data_terisi"`
	DataTotal     int    `json:"data_total"`
	// DokumenDisetujui dari DokumenWajib: hanya dokumen wajib berstatus approved yang dihitung (keputusan 2026-11-25).
	DokumenDisetujui int `json:"dokumen_disetujui"`
	DokumenWajib     int `json:"dokumen_wajib"`
	// AdaDitolak: ada dokumen wajib yang ditolak. AdaBelumDiunggah: ada dokumen wajib yang belum diunggah atau ditolak
	// (akun dengan akses terbatas pun boleh mengunggahnya).
	AdaDitolak       bool `json:"ada_ditolak"`
	AdaBelumDiunggah bool `json:"ada_belum_diunggah"`
}

// perluKelengkapan: booking yang kartunya menampilkan baris kelengkapan (sudah DP, tidak batal), sama dengan sudahDp di app.
func perluKelengkapan(o *orderSummary) bool {
	return o.Tab != "batal" && o.Status != "baru" && o.Status != "batal" && o.Status != "draft"
}

// isiKelengkapan mengisi Kelengkapan untuk booking yang perlu, dengan dua query untuk semua booking sekaligus.
func isiKelengkapan(ctx context.Context, q dbq, accountID int64, items []*orderSummary) error {
	ids := []any{}
	perBooking := map[int64]*orderSummary{}
	for _, it := range items {
		if perluKelengkapan(it) {
			ids = append(ids, it.ID)
			perBooking[it.ID] = it
		}
	}
	if len(ids) == 0 {
		return nil
	}
	tanda := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")

	// 1. Data jamaah aktif: dataJamaahSelect dengan booking_id di depan, lalu hitungKelengkapan yang sama.
	args := append([]any{accountID}, ids...)
	rows, err := q.QueryContext(ctx, `SELECT bp.booking_id, `+dataJamaahKolom+`
		FROM booking_pax bp JOIN jamaah j ON j.id = bp.jamaah_id
		WHERE bp.booking_id IN (`+tanda+`) AND bp.pax_status = 'aktif' ORDER BY bp.booking_id, bp.id`, args...)
	if err != nil {
		return err
	}
	type kunci struct{ booking, jamaah int64 }
	urut := map[int64][]int64{}
	baris := map[kunci]*kelengkapanJamaah{}
	jamaahIDs := map[int64]bool{}
	for rows.Next() {
		var bookingID int64
		d, err := scanDataJamaahDengan(rows, &bookingID)
		if err != nil {
			rows.Close()
			return err
		}
		k := kunci{bookingID, d.JamaahID}
		if _, ada := baris[k]; ada {
			continue
		}
		baris[k] = &kelengkapanJamaah{JamaahID: d.JamaahID, PaxType: d.PaxType, AksesTerbatas: d.AksesTerbatas, DataTerisi: d.Terisi, DataTotal: d.Total}
		urut[bookingID] = append(urut[bookingID], d.JamaahID)
		jamaahIDs[d.JamaahID] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	if len(jamaahIDs) == 0 {
		return nil
	}

	// 2. Status dokumen semua jamaah itu, disusun dengan aturan wajib per jenis pax.
	jids := make([]any, 0, len(jamaahIDs))
	for id := range jamaahIDs {
		jids = append(jids, id)
	}
	drows, err := q.QueryContext(ctx, `SELECT jamaah_id, jenis, status FROM dokumen_jamaah WHERE jamaah_id IN (`+
		strings.TrimSuffix(strings.Repeat("?,", len(jids)), ",")+`)`, jids...)
	if err != nil {
		return err
	}
	dokumenAda := map[int64]map[string]dokumenItem{}
	for drows.Next() {
		var jid int64
		var jenis, status string
		if err := drows.Scan(&jid, &jenis, &status); err != nil {
			drows.Close()
			return err
		}
		if dokumenAda[jid] == nil {
			dokumenAda[jid] = map[string]dokumenItem{}
		}
		dokumenAda[jid][jenis] = dokumenItem{Status: status}
	}
	if err := drows.Err(); err != nil {
		drows.Close()
		return err
	}
	drows.Close()

	for bookingID, urutan := range urut {
		out := make([]kelengkapanJamaah, 0, len(urutan))
		for _, jid := range urutan {
			k := baris[kunci{bookingID, jid}]
			dok := susunDokumen(k.PaxType, dokumenAda[jid])
			k.DokumenDisetujui, k.DokumenWajib = hitungWajibDisetujui(dok)
			for _, d := range dok {
				if !d.Wajib {
					continue
				}
				if d.Status == "rejected" {
					k.AdaDitolak = true
				}
				if d.Status == "belum_upload" || d.Status == "rejected" {
					k.AdaBelumDiunggah = true
				}
			}
			out = append(out, *k)
		}
		perBooking[bookingID].Kelengkapan = out
	}
	return nil
}

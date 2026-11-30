package tabungan

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	"erp-azhan/api/internal/notifikasi"
)

// KirimPengingat menulis notifikasi "Waktunya menabung" untuk akun yang pengingatnya aktif, pada tanggal dan jam (WIB)
// yang dipilih akun. Jam yang sudah lewat di hari yang sama tetap dikirim (contoh: API sempat mati); kunci
// "tabungan:YYYY-MM" membuat pengingat terkirim sekali sebulan. Target yang sudah tercapai tidak diingatkan.
// Push mengikuti lewat outbox notifikasi dan tidak ditahan jam tenang (jamnya dipilih sendiri oleh akun).
func KirimPengingat(ctx context.Context, q Querier, now time.Time) error {
	w := now.In(notifikasi.ZonaWIB)
	rows, err := q.QueryContext(ctx, `
		SELECT t.akun_id, t.target_total, COALESCE(SUM(c.jumlah), 0)
		FROM tabungan_target t
		JOIN customer_accounts a ON a.id = t.akun_id AND a.dihapus_at IS NULL
		LEFT JOIN tabungan_catatan c ON c.akun_id = t.akun_id
		WHERE t.pengingat_aktif = TRUE AND t.pengingat_tanggal = ? AND t.pengingat_jam <= ?
		GROUP BY t.akun_id, t.target_total`, w.Day(), w.Hour())
	if err != nil {
		return fmt.Errorf("tabungan: baca pengingat: %w", err)
	}
	type item struct{ akun, sisa int64 }
	var daftar []item
	for rows.Next() {
		var akun, target, tercatat int64
		if err := rows.Scan(&akun, &target, &tercatat); err != nil {
			rows.Close()
			return fmt.Errorf("tabungan: baca pengingat: %w", err)
		}
		if sisa := target - tercatat; sisa > 0 {
			daftar = append(daftar, item{akun, sisa})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	kunci := "tabungan:" + w.Format("2006-01")
	for _, it := range daftar {
		if err := notifikasi.Kirim(ctx, q, it.akun, notifikasi.Notif{
			Jenis: notifikasi.JenisTabunganPengingat, Judul: "Waktunya menabung", Isi: "Sisa " + notifikasi.Rupiah(float64(it.sisa)),
			RefTipe: notifikasi.RefTabungan, Kunci: kunci,
		}); err != nil {
			return fmt.Errorf("tabungan: kirim pengingat akun=%d: %w", it.akun, err)
		}
	}
	return nil
}

// JalankanPengingat: loop latar KirimPengingat tiap jeda. Berhenti saat ctx selesai.
func JalankanPengingat(ctx context.Context, db *sql.DB, jeda time.Duration) {
	jalan := func() {
		if err := KirimPengingat(ctx, db, time.Now()); err != nil {
			log.Printf("[ERROR] %v", err)
		}
	}
	jalan()
	t := time.NewTicker(jeda)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			jalan()
		}
	}
}

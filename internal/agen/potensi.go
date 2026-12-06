package agen

import (
	"context"
	"fmt"
	"time"

	"erp-azhan/api/internal/komisi"
)

// PotensiKomisi: satu jamaah terikat ke agen yang bookingnya belum lunas dan belum berangkat (spek komisi agen K5).
// KomisiPotensi = komisi langsung yang belum tercatat (booking belum DP) + komisi pelunasan yang belum tercatat, dari
// nominal komisi yang disalin ke booking saat dibuat. Masih bisa berubah (label "Perkiraan" di klien).
type PotensiKomisi struct {
	BookingID     int64   `json:"booking_id"`
	JamaahID      int64   `json:"jamaah_id"`
	Nama          string  `json:"nama"`
	KodeBooking   string  `json:"booking_code"`
	Paket         string  `json:"paket_nama"`
	Status        string  `json:"status"`        // belum_dp | dp | booking_seat
	TenggatLunas  *string `json:"tenggat_lunas"` // YYYY-MM-DD
	SisaBayar     float64 `json:"sisa_bayar"`
	KomisiPotensi float64 `json:"komisi_potensi"`
	WhatsAppURL   string  `json:"whatsapp_url"` // kosong bila jamaah tidak punya nomor
}

// listPotensiKomisi: hanya jamaah yang komisinya jatuh ke agen ini (upline jamaah = agen), dan hanya yang boleh agen
// lihat di menu Jamaah (sqlJamaahAgen: minimal DP, atau booking buatan agen sendiri). Urut tenggat terdekat.
func listPotensiKomisi(ctx context.Context, q querier, akunID int64, now time.Time) ([]PotensiKomisi, error) {
	hariIni := now.In(zonaWIB).Format("2006-01-02")
	rows, err := q.QueryContext(ctx, `
		SELECT b.id, j.id, j.nama_lengkap, b.id_booking, s.jadwal_nama, b.status,
		       DATE_FORMAT(`+sqlTenggatLunas+`, '%Y-%m-%d'),
		       GREATEST(0, b.total_harga - COALESCE((SELECT SUM(p.jumlah) FROM payments p WHERE p.booking_id = b.id AND p.status = 'confirmed'), 0)),
		       IF(NOT EXISTS (SELECT 1 FROM transaksi_komisi t WHERE t.booking_pax_id = bp.id AND t.jenis = ? AND t.dibatalkan_at IS NULL),
		          COALESCE(b.snapshot_komisi_langsung, 0), 0)
		       + IF(NOT EXISTS (SELECT 1 FROM transaksi_komisi t WHERE t.booking_pax_id = bp.id AND t.jenis = ? AND t.dibatalkan_at IS NULL),
		          COALESCE(b.snapshot_komisi_pelunasan, 0), 0),
		       COALESCE(j.no_hp_normal, '')
		FROM jamaah j
		JOIN booking_pax bp ON bp.jamaah_id = j.id AND bp.pax_status = 'aktif'
		JOIN bookings b ON b.id = bp.booking_id
		JOIN schedules s ON s.id = b.schedule_id
		JOIN brands br ON br.id = s.brand_id
		LEFT JOIN booking_checkout c ON c.booking_id = b.id
		WHERE j.upline_akun_id = ? AND b.status IN ('baru', 'dp', 'booking_seat') AND s.berangkat_tanggal > ?
		  AND `+sqlJamaahAgen+`
		ORDER BY `+sqlTenggatLunas+` IS NULL, `+sqlTenggatLunas+`, b.id, bp.id`,
		komisi.JenisLangsung, komisi.JenisPelunasan, akunID, hariIni, akunID, akunID)
	if err != nil {
		return nil, fmt.Errorf("agen: potensi komisi: %w", err)
	}
	defer rows.Close()
	out := []PotensiKomisi{}
	for rows.Next() {
		var it PotensiKomisi
		var hp string
		if err := rows.Scan(&it.BookingID, &it.JamaahID, &it.Nama, &it.KodeBooking, &it.Paket, &it.Status, &it.TenggatLunas,
			&it.SisaBayar, &it.KomisiPotensi, &hp); err != nil {
			return nil, fmt.Errorf("agen: potensi komisi: %w", err)
		}
		if it.Status == "baru" {
			it.Status = "belum_dp"
		}
		if hp != "" {
			it.WhatsAppURL = "https://wa.me/" + hp
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// sqlTenggatLunas: tenggat pelunasan booking b (snapshot booking, lalu checkout c, lalu berangkat dikurangi batas brand br),
// sama dengan pengingat pelunasan.
const sqlTenggatLunas = `COALESCE(b.tenggat_pelunasan, DATE(c.due_at), DATE_SUB(s.berangkat_tanggal, INTERVAL br.batas_pelunasan_hari DAY))`

func (r *Repository) ListPotensiKomisi(ctx context.Context, akunID int64, now time.Time) ([]PotensiKomisi, error) {
	if _, err := requireAgenAktif(ctx, r.db, akunID); err != nil {
		return nil, err
	}
	return listPotensiKomisi(ctx, r.db, akunID, now)
}

package komisi

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"erp-azhan/api/internal/notifikasi"
)

// Komisi pelunasan dan bonus pembinaan mengikuti lunas terakhir (spek keagenan K25, merevisi K20; ADR 0008). Booking
// yang turun dari 'lunas' (pembayaran dibatalkan, diskon dihapus, tipe kamar diganti ke yang lebih mahal) belum lunas,
// jadi keduanya batal. Komisi langsung mengikuti DP: batal hanya saat terbayar turun di bawah DP. Saat booking lunas lagi, ProcessBookingLunas mencatat baris baru dengan penerima
// saat itu. Pembatalan booking atau pax setelah lunas tidak membatalkan komisi. Void pembayaran pada booking
// yang sudah batal membatalkannya bila sisa pembayaran tidak lagi menutup total harga (payment.voidTx):
// void menyatakan pembayaran itu tidak pernah ada.
//
// Baris yang batal tidak dihapus: dibatalkan_at dan sebab_batal diisi, dan baris itu tidak lagi dihitung di
// saldo, total, dan peringkat. Kunci unik uq_komisi_pax_jenis_aktif menjamin hanya ada satu baris aktif per
// pax dan jenis komisi.

// HariTahanSetelahBerangkat: komisi pindah dari tertahan ke tersedia sekian hari kalender setelah tanggal
// berangkat jadwal (K26). Berangkat 20 Desember berarti tersedia mulai 23 Desember.
const HariTahanSetelahBerangkat = 3

// Sebab pembatalan komisi yang dicatat di transaksi_komisi.sebab_batal.
const (
	SebabStatusTurun     = "status_turun"
	SebabVoid            = "void_pembayaran"
	SebabDiskonDihapus   = "diskon_dihapus"
	SebabGantiKamar      = "ganti_kamar"
	SebabLayananDitambah = "layanan_ditambah"   // layanan tambahan membuat booking lunas turun ke DP
	SebabGantiKaitan     = "ganti_kaitan"       // bonus pembinaan tanpa penerima sah setelah kaitan jamaah diganti
	SebabAturanBaru      = "penyesuaian_aturan" // migrasi 126
)

// LabelSebabBatal: sebab pembatalan dalam kata-kata agen (mutasi portal). Sebab tak dikenal = "Booking berubah".
func LabelSebabBatal(sebab string) string {
	switch sebab {
	case SebabVoid:
		return "Pembayaran dibatalkan"
	case SebabStatusTurun:
		return "Booking turun status"
	case SebabDiskonDihapus:
		return "Diskon dihapus"
	case SebabGantiKamar:
		return "Kamar diganti"
	case SebabLayananDitambah:
		return "Biaya tambahan masuk"
	case SebabGantiKaitan:
		return "Agen jamaah diganti"
	case SebabAturanBaru:
		return "Penyesuaian aturan"
	}
	return "Booking berubah"
}

type kunciSebabBatal struct{}

// DenganSebabBatal menitipkan sebab pembatalan ke context, supaya pemanggil yang tahu penyebab turunnya
// status (void, hapus diskon, ganti kamar) tidak perlu mengubah tanda tangan sinkronisasi status booking.
func DenganSebabBatal(ctx context.Context, sebab string) context.Context {
	return context.WithValue(ctx, kunciSebabBatal{}, sebab)
}

// KarenaVoid: perubahan status booking ini terjadi karena pembayaran di-void. Hanya void yang membatalkan komisi
// langsung saat booking turun di bawah DP (keputusan 2026-12-04, ADR 0008).
func KarenaVoid(ctx context.Context) bool { return sebabBatal(ctx) == SebabVoid }

func sebabBatal(ctx context.Context) string {
	if s, ok := ctx.Value(kunciSebabBatal{}).(string); ok && s != "" {
		return s
	}
	return SebabStatusTurun
}

// BatalkanKomisiBookingTx menandai batal semua baris komisi aktif milik satu booking dan mengembalikan
// jumlah baris yang berubah. Dipanggil di transaksi yang sama dengan perubahan status booking.
//
// Baris komisi dikunci lebih dulu, lalu baris akun tiap penerimanya. Kunci akun membuat pembatalan ini
// berurutan dengan persetujuan pencairan (yang mengunci akun agen lalu menghitung saldo), sehingga saldo
// tidak diperiksa di tengah pembatalan. Urutan kunci komisi lalu akun sama dengan pemindahan komisi saat
// ganti kaitan, supaya keduanya tidak saling menunggu.
func BatalkanKomisiBookingTx(ctx context.Context, tx *sql.Tx, bookingID int64) (int64, error) {
	return batalkanKomisiJenisTx(ctx, tx, bookingID)
}

// batalkanKomisiJenisTx: seperti BatalkanKomisiBookingTx, hanya untuk jenis yang disebut (kosong = semua jenis).
func batalkanKomisiJenisTx(ctx context.Context, tx *sql.Tx, bookingID int64, jenis ...string) (int64, error) {
	if err := kunciPenerimaKomisiBookingTx(ctx, tx, bookingID); err != nil {
		return 0, err
	}
	notifikasi.KomisiBatal(ctx, tx, bookingID, jenis...)
	daftar := strings.Join(jenis, ",")
	res, err := tx.ExecContext(ctx, `
		UPDATE transaksi_komisi SET dibatalkan_at = NOW(), sebab_batal = ?
		WHERE booking_id = ? AND dibatalkan_at IS NULL AND (? = '' OR FIND_IN_SET(jenis, ?))`, sebabBatal(ctx), bookingID, daftar, daftar)
	if err != nil {
		return 0, fmt.Errorf("komisi: batalkan komisi booking %d: %w", bookingID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("komisi: jumlah komisi batal booking %d: %w", bookingID, err)
	}
	return n, nil
}

// OnBookingTurunDariLunas dipanggil setiap kali status booking turun dari 'lunas' tapi masih minimal DP. Komisi
// pelunasan dan bonus pembinaan batal; komisi langsung tetap karena DP masih terpenuhi (ADR 0008). Selama repeat
// order dan cashback menyala, komisi langsung juga tercatat saat lunas, jadi semuanya batal.
// Berupa variabel agar test bisa memverifikasi pemanggilannya. Jangan diganti di kode produksi.
var OnBookingTurunDariLunas = func(ctx context.Context, tx *sql.Tx, bookingID int64) (int64, error) {
	if KomisiRepeatCashbackAktif {
		return batalkanKomisiJenisTx(ctx, tx, bookingID)
	}
	return batalkanKomisiJenisTx(ctx, tx, bookingID, JenisPelunasan, JenisPembinaan, JenisRepeatOrder, JenisCashback)
}

// OnBookingTurunDariDP dipanggil saat booking turun ke 'baru' karena pembayaran di-void sehingga terbayar di bawah DP:
// semua komisi booking batal, termasuk komisi langsung. Saldo agen boleh negatif (ADR 0008).

var OnBookingTurunDariDP = BatalkanKomisiBookingTx

// kunciPenerimaKomisiBookingTx mengunci baris komisi aktif sebuah booking, lalu baris akun tiap penerimanya
// (urut id).
func kunciPenerimaKomisiBookingTx(ctx context.Context, tx *sql.Tx, bookingID int64) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT DISTINCT akun_penerima_id FROM transaksi_komisi
		WHERE booking_id = ? AND dibatalkan_at IS NULL ORDER BY akun_penerima_id FOR UPDATE`, bookingID)
	if err != nil {
		return fmt.Errorf("komisi: kunci komisi booking %d: %w", bookingID, err)
	}
	var penerima []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("komisi: kunci komisi booking %d: %w", bookingID, err)
		}
		penerima = append(penerima, id)
	}
	errRows := rows.Err()
	rows.Close()
	if errRows != nil {
		return fmt.Errorf("komisi: kunci komisi booking %d: %w", bookingID, errRows)
	}
	for _, id := range penerima {
		var terkunci int64
		if err := tx.QueryRowContext(ctx, `SELECT id FROM customer_accounts WHERE id = ? FOR UPDATE`, id).Scan(&terkunci); err != nil {
			return fmt.Errorf("komisi: kunci penerima %d: %w", id, err)
		}
	}
	return nil
}

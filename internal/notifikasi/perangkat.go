package notifikasi

import (
	"context"
	"fmt"
	"regexp"
)

// MaksTokenPerAkun: token push terbanyak per akun; yang paling lama diperbarui dihapus.
const MaksTokenPerAkun = 10

var polaToken = regexp.MustCompile(`^Expo(nent)?PushToken\[[A-Za-z0-9_-]+\]$`)

// TokenValid: format token push Expo.
func TokenValid(token string) bool { return len(token) <= 255 && polaToken.MatchString(token) }

// SimpanPerangkat: upsert berdasarkan token (token milik akun lain pindah ke akun ini, jadi satu HP hanya menerima
// push untuk akun yang terakhir login), lalu sisakan MaksTokenPerAkun terbaru.
func SimpanPerangkat(ctx context.Context, q Querier, akun int64, token, platform string) error {
	if _, err := q.ExecContext(ctx, `
		INSERT INTO perangkat_push (akun_id, token, platform) VALUES (?,?,?)
		ON DUPLICATE KEY UPDATE akun_id = VALUES(akun_id), platform = VALUES(platform), diperbarui_at = CURRENT_TIMESTAMP(3)`,
		akun, token, platform); err != nil {
		return fmt.Errorf("notifikasi: simpan perangkat: %w", err)
	}
	rows, err := q.QueryContext(ctx, `
		SELECT id FROM perangkat_push WHERE akun_id = ?
		ORDER BY diperbarui_at DESC, id DESC LIMIT 18446744073709551615 OFFSET ?`, akun, MaksTokenPerAkun)
	if err != nil {
		return fmt.Errorf("notifikasi: baca perangkat: %w", err)
	}
	var lebih []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return fmt.Errorf("notifikasi: baca perangkat: %w", err)
		}
		lebih = append(lebih, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range lebih {
		if _, err := q.ExecContext(ctx, `DELETE FROM perangkat_push WHERE id = ?`, id); err != nil {
			return fmt.Errorf("notifikasi: hapus perangkat lama: %w", err)
		}
	}
	return nil
}

// HapusPerangkat menghapus token milik akun sendiri; token orang lain atau tidak ada diabaikan.
func HapusPerangkat(ctx context.Context, q Execer, akun int64, token string) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM perangkat_push WHERE akun_id = ? AND token = ?`, akun, token); err != nil {
		return fmt.Errorf("notifikasi: hapus perangkat: %w", err)
	}
	return nil
}

// HapusPerangkatAkun menghapus semua token akun (dipanggil saat akun dianonimkan; baris akun tidak dihapus sehingga
// ON DELETE CASCADE tidak jalan).
func HapusPerangkatAkun(ctx context.Context, q Execer, akun int64) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM perangkat_push WHERE akun_id = ?`, akun); err != nil {
		return fmt.Errorf("notifikasi: hapus perangkat akun: %w", err)
	}
	return nil
}

// hapusTokenMati: token yang dilaporkan Expo tidak terdaftar lagi (app dihapus atau izin dicabut).
func hapusTokenMati(ctx context.Context, q Execer, token string) error {
	if _, err := q.ExecContext(ctx, `DELETE FROM perangkat_push WHERE token = ?`, token); err != nil {
		return fmt.Errorf("notifikasi: hapus token mati: %w", err)
	}
	return nil
}

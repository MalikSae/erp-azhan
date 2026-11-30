-- 169_push_notifikasi.sql
-- Push notifikasi app (keputusan 29 November 2026, docs/spek/SPEK-PUSH-NOTIF-APP-2026-11-28.md).
-- Tabel notifikasi sekaligus outbox push: push_at diisi setelah baris diproses worker (terkirim, akun tanpa
-- token, atau basi). Notifikasi yang sudah ada saat migrasi diisi NOW() supaya tidak dikirim ulang.
-- push_tiket: tiket dari Expo untuk dicek tanda terimanya; token yang dilaporkan tidak terdaftar dihapus.
-- Catatan: ADD COLUMN/ADD KEY tidak idempotent, jalankan sekali.

ALTER TABLE notifikasi
  ADD COLUMN push_at DATETIME NULL,
  ADD KEY idx_notifikasi_push (push_at, dibuat_at);

UPDATE notifikasi SET push_at = NOW() WHERE push_at IS NULL;

CREATE TABLE IF NOT EXISTS push_tiket (
  id             BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  notifikasi_id  BIGINT UNSIGNED NOT NULL,
  perangkat_id   BIGINT UNSIGNED NOT NULL,
  tiket          VARCHAR(64) NOT NULL,
  dibuat_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_push_tiket_dibuat (dibuat_at),
  CONSTRAINT fk_push_tiket_notifikasi FOREIGN KEY (notifikasi_id) REFERENCES notifikasi (id) ON DELETE CASCADE,
  CONSTRAINT fk_push_tiket_perangkat FOREIGN KEY (perangkat_id) REFERENCES perangkat_push (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

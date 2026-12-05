-- 178_ulasan_google_sembunyi.sql
-- Ulasan Google yang disembunyikan admin per brand (contoh: ulasan berisi pertanyaan, bukan ulasan). Tabel milik
-- modul internal/ulasangoogle. kunci = 16 karakter hex SHA-256 dari tautan ulasan (nama|tanggal bila tanpa tautan),
-- dihitung ulang dari salinan, jadi tetap cocok setelah salinan diambil ulang. Dikosongkan saat tempat diganti.
-- Catatan: CREATE TABLE tidak idempotent, jalankan sekali.
CREATE TABLE ulasan_google_sembunyi (
  brand_id     BIGINT UNSIGNED NOT NULL,
  kunci        CHAR(16) NOT NULL,
  nama         VARCHAR(120) NOT NULL DEFAULT '',
  dibuat_oleh  BIGINT UNSIGNED NULL,
  dibuat_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (brand_id, kunci),
  CONSTRAINT fk_ulasan_sembunyi_brand FOREIGN KEY (brand_id) REFERENCES brands (id) ON DELETE CASCADE,
  CONSTRAINT fk_ulasan_sembunyi_admin FOREIGN KEY (dibuat_oleh) REFERENCES admin_users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

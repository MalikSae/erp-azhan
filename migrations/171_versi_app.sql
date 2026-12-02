-- 171_versi_app.sql
-- Versi minimum app mobile per brand dan per platform (modul internal/versiapp). App yang versinya di bawah nilai ini
-- menampilkan layar "Perbarui App" dan tidak bisa dipakai. Kosong = tanpa batas.
-- Disimpan di tabel sendiri, bukan kolom brands, agar modul tidak menulis tabel milik modul brand.
-- Catatan: CREATE TABLE tidak idempotent, jalankan sekali.

CREATE TABLE versi_app_brand (
  brand_id       BIGINT UNSIGNED NOT NULL,
  platform       ENUM('android','ios') NOT NULL,
  versi_minimum  VARCHAR(20) NOT NULL DEFAULT '',
  diubah_oleh    BIGINT UNSIGNED NULL,
  diubah_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (brand_id, platform),
  CONSTRAINT fk_versi_app_brand FOREIGN KEY (brand_id) REFERENCES brands (id) ON DELETE CASCADE,
  CONSTRAINT fk_versi_app_admin FOREIGN KEY (diubah_oleh) REFERENCES admin_users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

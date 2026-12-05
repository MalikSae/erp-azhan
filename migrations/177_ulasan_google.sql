-- 177_ulasan_google.sql
-- Ulasan Google per brand lewat SerpApi (spek docs/spek/SPEK-ULASAN-GOOGLE-2026-12-05.md). Tabel milik modul
-- internal/ulasangoogle, bukan kolom brands, agar modul tidak menulis tabel milik modul brand (pola migrasi 168).
-- Catatan: CREATE TABLE tidak idempotent, jalankan sekali.

-- Satu baris per brand: pengaturan dari dashboard + salinan terakhir yang diambil worker harian.
-- kunci_enc: kunci SerpApi terenkripsi AES-256-GCM (kunci turunan JWT_SECRET); kunci_akhir = 4 karakter terakhir
-- untuk form. Kunci tidak pernah dikirim ke klien.
-- tempat_id: data_id Google Maps (0x..:0x..) atau place_id (ChIJ...).
-- ulasan: JSON array ulasan bintang 4+ yang tampil (maks 10, terbaru dulu). Salinan tetap dipakai bila
-- pengambilan berikutnya gagal; galat_terakhir/galat_at diisi saat gagal dan dikosongkan saat berhasil.
CREATE TABLE ulasan_google_brand (
  brand_id        BIGINT UNSIGNED NOT NULL,
  tempat_id       VARCHAR(200) NOT NULL DEFAULT '',
  kunci_enc       VARBINARY(1024) NULL,
  kunci_akhir     VARCHAR(4) NOT NULL DEFAULT '',
  aktif           TINYINT(1) NOT NULL DEFAULT 0,
  rating          DECIMAL(2,1) NULL,
  jumlah          INT UNSIGNED NOT NULL DEFAULT 0,
  tautan          VARCHAR(500) NOT NULL DEFAULT '',
  ulasan          JSON NULL,
  diambil_at      DATETIME NULL,
  galat_terakhir  VARCHAR(400) NULL,
  galat_at        DATETIME NULL,
  diubah_oleh     BIGINT UNSIGNED NULL,
  diubah_at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (brand_id),
  CONSTRAINT fk_ulasan_google_brand FOREIGN KEY (brand_id) REFERENCES brands (id) ON DELETE CASCADE,
  CONSTRAINT fk_ulasan_google_admin FOREIGN KEY (diubah_oleh) REFERENCES admin_users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

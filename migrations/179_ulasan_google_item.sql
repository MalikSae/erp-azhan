-- 179_ulasan_google_item.sql
-- Ulasan Google tersimpan per brand (spek docs/spek/SPEK-ULASAN-GOOGLE-2026-12-05.md, keputusan 2026-12-05).
-- Menggantikan salinan JSON ulasan_google_brand.ulasan (maks 10): semua ulasan bintang 4+ berteks yang pernah
-- diambil disimpan dan ditambah. Pengambilan pertama membaca semua halaman; berikutnya (admin klik perbarui,
-- ±sebulan sekali) berhenti di halaman yang memuat ulasan tersimpan.
-- kunci: sama dengan ulasan_google_sembunyi.kunci (16 hex SHA-256 dari tautan ulasan, atau nama|tanggal).
-- tanggal: ISO 8601 UTC dari Google (urut teks = urut waktu); kosong bila tidak ada.
-- Catatan: tidak idempotent, jalankan sekali. Belum rilis, jadi isi kolom ulasan lama tidak dipindahkan.
CREATE TABLE ulasan_google_item (
  brand_id    BIGINT UNSIGNED NOT NULL,
  kunci       CHAR(16) NOT NULL,
  nama        VARCHAR(120) NOT NULL,
  foto        VARCHAR(1000) NOT NULL DEFAULT '',
  rating      TINYINT UNSIGNED NOT NULL,
  teks        TEXT NOT NULL,
  tanggal     VARCHAR(40) NOT NULL DEFAULT '',
  tautan      VARCHAR(1000) NOT NULL DEFAULT '',
  diambil_at  DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (brand_id, kunci),
  KEY idx_ulasan_google_item_tanggal (brand_id, tanggal),
  CONSTRAINT fk_ulasan_google_item_brand FOREIGN KEY (brand_id) REFERENCES brands (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

ALTER TABLE ulasan_google_brand DROP COLUMN ulasan;

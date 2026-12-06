-- 185: pencatatan langkah funnel rekrutmen agen (spek docs/spek/SPEK-FUNNEL-AGEN-2026-12-06.md).
--
-- Situs publik memanggil POST /api/public/agen/funnel di empat langkah: buka halaman rekrutmen (/jadi-agen atau
-- landing page Rekrutmen Agen), buka form daftar, mulai mengisi, dan pengajuan terkirim. Satu pengunjung dihitung satu
-- kali per langkah per brand per hari (WIB); pengunjung disimpan sebagai hash, bukan data mentah.
-- Catatan: CREATE TABLE tidak idempotent, jalankan sekali.
CREATE TABLE agen_funnel_langkah (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  brand_id         BIGINT UNSIGNED NOT NULL,
  tanggal          DATE NOT NULL,
  langkah          ENUM('halaman','form','mulai','kirim') NOT NULL,
  pengunjung       CHAR(64) NOT NULL,
  sumber           ENUM('agen','landing','langsung') NOT NULL,
  landing_page_id  BIGINT UNSIGNED NULL,
  kode_agen        VARCHAR(20) NULL,
  utm_source       VARCHAR(100) NULL,
  utm_medium       VARCHAR(100) NULL,
  utm_campaign     VARCHAR(150) NULL,
  dibuat_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uq_agen_funnel (brand_id, tanggal, langkah, pengunjung),
  KEY idx_agen_funnel_brand_tanggal (brand_id, tanggal),
  CONSTRAINT fk_agen_funnel_brand FOREIGN KEY (brand_id) REFERENCES brands (id) ON DELETE CASCADE,
  CONSTRAINT fk_agen_funnel_lp FOREIGN KEY (landing_page_id) REFERENCES landing_pages (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

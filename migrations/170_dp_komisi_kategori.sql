-- 170_dp_komisi_kategori.sql
-- DP dan komisi diatur per kategori paket (spek docs/spek/SPEK-DP-KOMISI-KATEGORI-2026-12-02.md).
-- Menggantikan isian "DP dan komisi khusus" di form paket (audit menu Paket 10 November 2026, T-01).
--
-- Urutan nilai yang berlaku:
--   DP              = COALESCE(package_categories.minimal_dp, brands.minimal_dp, 0)
--   komisi langsung = COALESCE(package_categories.nominal_komisi_langsung, NULLIF(brands.ujroh_closing, 0))
--   bonus pembinaan = COALESCE(package_categories.nominal_bonus_pembinaan, NULLIF(brands.ujroh_pembinaan, 0))
-- Kategori kosong (NULL) ikut brand; 0 berarti sengaja tanpa komisi. Paket tanpa kategori ikut brand.
-- Booking yang sudah ada tidak terpengaruh: DP dan komisi sudah dibekukan di booking.
--
-- 1. Tiga kolom nilai di package_categories.
-- 2. Tabel package_category_ketentuan_log: riwayat perubahan DP dan komisi kategori.
-- 3. Kolom override di schedules dihapus tanpa memindahkan data (belum rilis, data dev dummy).
-- Catatan: ALTER TABLE tidak idempotent, jalankan sekali.

ALTER TABLE package_categories
  ADD COLUMN minimal_dp DOUBLE NULL AFTER seo_tier,
  ADD COLUMN nominal_komisi_langsung DECIMAL(12,0) NULL AFTER minimal_dp,
  ADD COLUMN nominal_bonus_pembinaan DECIMAL(12,0) NULL AFTER nominal_komisi_langsung;

CREATE TABLE package_category_ketentuan_log (
  id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY,
  category_id BIGINT UNSIGNED NOT NULL,
  minimal_dp_lama DOUBLE NULL,
  minimal_dp_baru DOUBLE NULL,
  komisi_langsung_lama DECIMAL(12,0) NULL,
  komisi_langsung_baru DECIMAL(12,0) NULL,
  bonus_pembinaan_lama DECIMAL(12,0) NULL,
  bonus_pembinaan_baru DECIMAL(12,0) NULL,
  diubah_oleh BIGINT NULL,
  created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_category_ketentuan_log (category_id, created_at)
);

ALTER TABLE schedules
  DROP COLUMN minimal_dp,
  DROP COLUMN nominal_komisi_langsung,
  DROP COLUMN nominal_bonus_pembinaan;

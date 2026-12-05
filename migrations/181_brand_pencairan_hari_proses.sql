-- 181: Lama proses pencairan komisi agen per brand, dalam hari kerja (spek komisi agen K7, 2026-12-05).
-- NULL = tidak ditampilkan ke agen.
ALTER TABLE brands ADD COLUMN pencairan_hari_proses TINYINT UNSIGNED NULL AFTER no_wa_admin_travel;

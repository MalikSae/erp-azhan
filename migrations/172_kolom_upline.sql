-- 172_kolom_upline.sql
-- Satu istilah "upline" untuk akun dan jamaah (keputusan 3 Desember 2026, ADR 0007).
--
-- customer_accounts punya dua kolom untuk satu arti: direkrut_oleh_akun_id (sejak akun dibuat) dan upline_akun_id
-- (disalin saat pengajuan agen disetujui). Keduanya disatukan menjadi upline_akun_id, terisi untuk semua akun.
-- jamaah.direkrut_oleh_akun_id (agen yang closing jamaah) diganti nama menjadi upline_akun_id. Kolom log ikut.
-- Murni ganti nama: perilaku komisi tidak berubah.
--
-- Nilai yang dipakai saat penyatuan: akun agen (aktif/nonaktif) mempertahankan upline_akun_id karena kolom itu yang
-- dibaca untuk bonus pembinaan (kosong: pakai direkrut_oleh_akun_id); akun lain memakai direkrut_oleh_akun_id.
-- Catatan: ALTER TABLE tidak idempotent, jalankan sekali.

UPDATE customer_accounts
SET upline_akun_id = IF(status_agen IN ('aktif','nonaktif'), COALESCE(upline_akun_id, direkrut_oleh_akun_id), direkrut_oleh_akun_id);

ALTER TABLE customer_accounts DROP FOREIGN KEY fk_customer_direkrut;
ALTER TABLE customer_accounts
  DROP INDEX idx_customer_direkrut,
  DROP COLUMN direkrut_oleh_akun_id;

ALTER TABLE jamaah DROP FOREIGN KEY fk_jamaah_direkrut_akun;
ALTER TABLE jamaah
  RENAME COLUMN direkrut_oleh_akun_id TO upline_akun_id,
  RENAME INDEX idx_jamaah_direkrut_akun TO idx_jamaah_upline_akun;
ALTER TABLE jamaah
  ADD CONSTRAINT fk_jamaah_upline_akun FOREIGN KEY (upline_akun_id) REFERENCES customer_accounts (id);

ALTER TABLE jamaah_kaitan_log
  RENAME COLUMN direkrut_oleh_akun_id_lama TO upline_akun_id_lama,
  RENAME COLUMN direkrut_oleh_akun_id_baru TO upline_akun_id_baru;

ALTER TABLE akun_kaitan_log
  RENAME COLUMN direkrut_oleh_akun_id_lama TO upline_akun_id_lama,
  RENAME COLUMN direkrut_oleh_akun_id_baru TO upline_akun_id_baru,
  DROP COLUMN upline_diubah;

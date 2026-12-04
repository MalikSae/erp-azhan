-- 176_nilai_awal_dp_brand.sql
-- Nilai awal tahap bayar brand (ADR 0008, docs/spek/SPEK-SKEMA-DP-KOMISI-2026-12-03.md):
-- DP Rp 1.500.000 dan batas pelunasan 30 hari, melengkapi Booking Seat Rp 5.000.000 dan batas 60 hari (migrasi 173).
-- Belum rilis production, jadi brand yang ada ikut disamakan. Kategori yang mengisi nilai sendiri tidak berubah.
-- Urutan tetap terjaga: Booking Seat brand di atas DP dan batas Booking Seat lebih awal dari batas pelunasan.

ALTER TABLE brands
  ALTER COLUMN minimal_dp SET DEFAULT 1500000,
  ALTER COLUMN batas_pelunasan_hari SET DEFAULT 30;

UPDATE brands SET minimal_dp = 1500000 WHERE minimal_booking_seat > 1500000;
UPDATE brands SET batas_pelunasan_hari = 30 WHERE batas_booking_seat_hari > 30;

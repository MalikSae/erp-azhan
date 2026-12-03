-- 173_ketentuan_booking_seat.sql
-- Pengaturan dan snapshot tahap Booking Seat dan komisi pelunasan (ADR 0008, docs/spek/SPEK-SKEMA-DP-KOMISI-2026-12-03.md).
-- Hanya kolom: status booking_seat, tenggat otomatis, dan pencatatan komisi pelunasan menyusul di migrasi berikutnya.
--
-- Urutan nilai yang berlaku (kategori kosong = ikut brand):
--   Booking Seat per pax   = COALESCE(package_categories.minimal_booking_seat, brands.minimal_booking_seat)
--   batas Booking Seat     = COALESCE(package_categories.batas_booking_seat_hari, brands.batas_booking_seat_hari)
--   batas pelunasan        = COALESCE(package_categories.batas_pelunasan_hari, brands.batas_pelunasan_hari)
--   komisi pelunasan       = COALESCE(package_categories.nominal_komisi_pelunasan, NULLIF(brands.ujroh_pelunasan, 0))
-- Nilai awal brand: Booking Seat Rp 5.000.000, batas 60 hari. DP brand yang ada tidak diubah.
-- Booking menyimpan salinannya saat dibuat (snapshot), termasuk tanggal tenggat.
-- Catatan: ALTER TABLE tidak idempotent, jalankan sekali.

ALTER TABLE brands
  ADD COLUMN minimal_booking_seat DOUBLE NOT NULL DEFAULT 5000000 AFTER minimal_dp,
  ADD COLUMN batas_booking_seat_hari INT UNSIGNED NOT NULL DEFAULT 60 AFTER batas_pelunasan_hari,
  ADD COLUMN ujroh_pelunasan DECIMAL(12,0) NOT NULL DEFAULT 0 AFTER ujroh_closing;

ALTER TABLE brand_komisi_log
  ADD COLUMN komisi_pelunasan_lama DECIMAL(12,0) NOT NULL DEFAULT 0 AFTER komisi_langsung_baru,
  ADD COLUMN komisi_pelunasan_baru DECIMAL(12,0) NOT NULL DEFAULT 0 AFTER komisi_pelunasan_lama;

ALTER TABLE package_categories
  ADD COLUMN minimal_booking_seat DOUBLE NULL AFTER minimal_dp,
  ADD COLUMN batas_booking_seat_hari INT UNSIGNED NULL AFTER minimal_booking_seat,
  ADD COLUMN batas_pelunasan_hari INT UNSIGNED NULL AFTER batas_booking_seat_hari,
  ADD COLUMN nominal_komisi_pelunasan DECIMAL(12,0) NULL AFTER nominal_komisi_langsung;

ALTER TABLE package_category_ketentuan_log
  ADD COLUMN minimal_booking_seat_lama DOUBLE NULL AFTER minimal_dp_baru,
  ADD COLUMN minimal_booking_seat_baru DOUBLE NULL AFTER minimal_booking_seat_lama,
  ADD COLUMN batas_booking_seat_hari_lama INT UNSIGNED NULL AFTER minimal_booking_seat_baru,
  ADD COLUMN batas_booking_seat_hari_baru INT UNSIGNED NULL AFTER batas_booking_seat_hari_lama,
  ADD COLUMN batas_pelunasan_hari_lama INT UNSIGNED NULL AFTER batas_booking_seat_hari_baru,
  ADD COLUMN batas_pelunasan_hari_baru INT UNSIGNED NULL AFTER batas_pelunasan_hari_lama,
  ADD COLUMN komisi_pelunasan_lama DECIMAL(12,0) NULL AFTER komisi_langsung_baru,
  ADD COLUMN komisi_pelunasan_baru DECIMAL(12,0) NULL AFTER komisi_pelunasan_lama;

ALTER TABLE bookings
  ADD COLUMN booking_seat_per_pax DECIMAL(12,0) NULL AFTER dp_per_pax,
  ADD COLUMN tenggat_booking_seat DATE NULL AFTER booking_seat_per_pax,
  ADD COLUMN tenggat_pelunasan DATE NULL AFTER tenggat_booking_seat,
  ADD COLUMN snapshot_komisi_pelunasan DECIMAL(12,0) NULL AFTER snapshot_komisi_langsung;

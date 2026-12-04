-- 174_status_booking_seat.sql
-- ADR 0008: status booking baru 'booking_seat' di antara 'dp' dan 'lunas'. Ditentukan otomatis dari pembayaran
-- terkonfirmasi (payment.statusBookingDari) saat terbayar mencapai Booking Seat per pax (booking_seat_per_pax,
-- migrasi 173). Booking lama tidak diubah: status dihitung ulang pada pembayaran berikutnya.

ALTER TABLE bookings
  MODIFY COLUMN status ENUM('draft','baru','dp','booking_seat','lunas','batal') NOT NULL DEFAULT 'baru';

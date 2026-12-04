-- 175_komisi_pelunasan.sql
-- ADR 0008: komisi langsung tercatat saat booking pertama kali mencapai DP; komisi pelunasan (jenis baru) dan bonus
-- pembinaan tercatat saat lunas. pertama_dp_at menandai DP pertama, dipakai seperti pertama_lunas_at untuk aturan
-- "pengaitan admin berlaku ke depan" pada komisi langsung.

ALTER TABLE transaksi_komisi
  MODIFY COLUMN jenis ENUM('langsung','pelunasan','pembinaan','repeat_order','cashback') NOT NULL;

ALTER TABLE bookings ADD COLUMN pertama_dp_at DATETIME NULL AFTER pertama_lunas_at;

UPDATE bookings SET pertama_dp_at = COALESCE(pertama_lunas_at, created_at)
WHERE status IN ('dp','booking_seat','lunas') AND pertama_dp_at IS NULL;

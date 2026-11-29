-- 168_meta_capi.sql
-- Meta Conversions API (spek docs/spek/SPEK-META-CAPI-2026-11-28.md, fase 1). Konfigurasi per brand, atribusi
-- persetujuan, dan antrean event (outbox) milik modul internal/metacapi. Konfigurasi disimpan di tabel sendiri,
-- bukan kolom brands, agar modul tidak menulis tabel milik modul brand.
-- Catatan: CREATE TABLE tidak idempotent, jalankan sekali.

-- Konfigurasi CAPI per brand. Token dienkripsi AES-256-GCM (kunci env META_CAPI_ENC_KEY); token_akhir = 4 karakter
-- terakhir untuk ditampilkan di form ("Tersimpan, berakhir ...1234"). Token tidak pernah dikirim ke klien.
CREATE TABLE meta_capi_brand (
  brand_id     BIGINT UNSIGNED NOT NULL,
  pixel_id     VARCHAR(20) NOT NULL DEFAULT '',
  token_enc    VARBINARY(2048) NULL,
  token_akhir  VARCHAR(4) NOT NULL DEFAULT '',
  aktif        TINYINT(1) NOT NULL DEFAULT 0,
  diubah_oleh  BIGINT UNSIGNED NULL,
  diubah_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (brand_id),
  CONSTRAINT fk_meta_capi_brand FOREIGN KEY (brand_id) REFERENCES brands (id) ON DELETE CASCADE,
  CONSTRAINT fk_meta_capi_brand_admin FOREIGN KEY (diubah_oleh) REFERENCES admin_users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Atribusi dan persetujuan pemasaran saat booking mandiri dibuat atau akun didaftarkan (tepat satu rujukan terisi).
-- client_ip, user_agent, fbp, fbc dikosongkan 30 hari setelah dibuat.
CREATE TABLE meta_atribusi (
  id                    BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  booking_id            BIGINT UNSIGNED NULL,
  akun_id               BIGINT UNSIGNED NULL,
  sumber                ENUM('web','app') NOT NULL,
  persetujuan_pemasaran TINYINT(1) NOT NULL DEFAULT 0,
  fbp                   VARCHAR(255) NULL,
  fbc                   VARCHAR(255) NULL,
  client_ip             VARCHAR(45) NULL,
  user_agent            VARCHAR(500) NULL,
  event_source_url      VARCHAR(500) NULL,
  dibuat_at             DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uq_meta_atribusi_booking (booking_id),
  UNIQUE KEY uq_meta_atribusi_akun (akun_id),
  KEY idx_meta_atribusi_dibuat (dibuat_at),
  CONSTRAINT fk_meta_atribusi_booking FOREIGN KEY (booking_id) REFERENCES bookings (id) ON DELETE CASCADE,
  CONSTRAINT fk_meta_atribusi_akun FOREIGN KEY (akun_id) REFERENCES customer_accounts (id) ON DELETE CASCADE,
  CONSTRAINT chk_meta_atribusi_rujukan CHECK ((booking_id IS NULL) <> (akun_id IS NULL))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Antrean event (outbox). Diisi dalam transaksi yang sama dengan perubahan booking (rollback = tanpa event);
-- dikirim worker. event_id UNIQUE mencegah event ganda.
CREATE TABLE meta_capi_event (
  id             BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  brand_id       BIGINT UNSIGNED NOT NULL,
  booking_id     BIGINT UNSIGNED NULL,
  akun_id        BIGINT UNSIGNED NULL,
  event_name     VARCHAR(40) NOT NULL,
  event_id       VARCHAR(80) NOT NULL,
  event_time     DATETIME NOT NULL,
  payload        JSON NOT NULL,
  status         ENUM('antre','terkirim','gagal','kedaluwarsa') NOT NULL DEFAULT 'antre',
  percobaan      TINYINT UNSIGNED NOT NULL DEFAULT 0,
  coba_lagi_at   DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  galat_terakhir VARCHAR(500) NULL,
  dikirim_at     DATETIME NULL,
  dibuat_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uq_meta_capi_event_id (event_id),
  KEY idx_meta_capi_event_antre (status, coba_lagi_at, brand_id),
  KEY idx_meta_capi_event_brand (brand_id, dibuat_at),
  CONSTRAINT fk_meta_capi_event_brand FOREIGN KEY (brand_id) REFERENCES brands (id) ON DELETE CASCADE,
  CONSTRAINT fk_meta_capi_event_booking FOREIGN KEY (booking_id) REFERENCES bookings (id) ON DELETE SET NULL,
  CONSTRAINT fk_meta_capi_event_akun FOREIGN KEY (akun_id) REFERENCES customer_accounts (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

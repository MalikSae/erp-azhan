-- 182: Landing Page (halaman gambar bersusun per brand, tampil di web publik /landing/{slug}).
-- Spek: docs/spek/SPEK-LANDING-PAGE-2026-12-06.md
-- Catatan: CREATE TABLE dan ALTER TABLE tidak idempotent, jalankan sekali.

CREATE TABLE landing_pages (
  id                  BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  brand_id            BIGINT UNSIGNED NOT NULL,
  nama                VARCHAR(150) NOT NULL,
  slug                VARCHAR(160) NOT NULL,
  kategori            ENUM('promo','rekrutmen_agen','info','umum') NOT NULL DEFAULT 'umum',
  status              ENUM('draf','tayang') NOT NULL DEFAULT 'draf',
  -- 1 = menggantikan /jadi-agen; selain itu NULL. Indeks unik di bawah menjamin satu default per brand.
  jadi_default        TINYINT(1) NULL,
  -- Agen pemilik halaman (hanya Rekrutmen Agen yang bukan default). Kodenya dibawa tombol sebagai ?ref.
  agen_akun_id        BIGINT UNSIGNED NULL,
  -- Tombol tampil bila tombol_teks terisi.
  tombol_teks         VARCHAR(40) NULL,
  tombol_url          VARCHAR(500) NULL,
  tombol_warna        CHAR(7) NOT NULL DEFAULT '#FF6A00',
  tombol_warna_teks   CHAR(7) NOT NULL DEFAULT '#FFFFFF',
  tombol_warna_latar  CHAR(7) NOT NULL DEFAULT '#FFFFFF',
  dibuat_oleh         BIGINT UNSIGNED NULL,
  created_at          TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at          TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uq_landing_pages_brand_slug (brand_id, slug),
  UNIQUE KEY uq_landing_pages_default (brand_id, jadi_default),
  KEY idx_landing_pages_agen (agen_akun_id),
  CONSTRAINT fk_landing_pages_brand FOREIGN KEY (brand_id) REFERENCES brands (id),
  CONSTRAINT fk_landing_pages_agen FOREIGN KEY (agen_akun_id) REFERENCES customer_accounts (id) ON DELETE SET NULL,
  CONSTRAINT chk_landing_pages_default CHECK (jadi_default IS NULL OR (jadi_default = 1 AND kategori = 'rekrutmen_agen'))
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE landing_page_section (
  id               BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  landing_page_id  BIGINT UNSIGNED NOT NULL,
  urutan           INT UNSIGNED NOT NULL,
  gambar_url       VARCHAR(500) NOT NULL,
  -- Ukuran piksel berkas, dibaca server saat simpan (web memesan ruang gambar sebelum termuat).
  lebar            INT UNSIGNED NOT NULL,
  tinggi           INT UNSIGNED NOT NULL,
  PRIMARY KEY (id),
  KEY idx_landing_page_section_urutan (landing_page_id, urutan),
  CONSTRAINT fk_landing_page_section FOREIGN KEY (landing_page_id) REFERENCES landing_pages (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Pixel dan token Conversions API per landing page (milik modul internal/metacapi, seperti meta_capi_brand).
-- Token dienkripsi AES-256-GCM; tidak pernah dikirim ke klien.
CREATE TABLE meta_capi_landing_page (
  landing_page_id  BIGINT UNSIGNED NOT NULL,
  brand_id         BIGINT UNSIGNED NOT NULL,
  pixel_id         VARCHAR(20) NOT NULL DEFAULT '',
  token_enc        VARBINARY(2048) NULL,
  token_akhir      VARCHAR(4) NOT NULL DEFAULT '',
  diubah_oleh      BIGINT UNSIGNED NULL,
  diubah_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (landing_page_id),
  CONSTRAINT fk_meta_capi_lp FOREIGN KEY (landing_page_id) REFERENCES landing_pages (id) ON DELETE CASCADE,
  CONSTRAINT fk_meta_capi_lp_brand FOREIGN KEY (brand_id) REFERENCES brands (id) ON DELETE CASCADE,
  CONSTRAINT fk_meta_capi_lp_admin FOREIGN KEY (diubah_oleh) REFERENCES admin_users (id) ON DELETE SET NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Event untuk dataset landing page: landing_page_id terisi. NULL = dataset brand (perilaku lama).
ALTER TABLE meta_capi_event
  ADD COLUMN landing_page_id BIGINT UNSIGNED NULL AFTER brand_id,
  ADD KEY idx_meta_capi_event_lp (landing_page_id, status, coba_lagi_at),
  ADD CONSTRAINT fk_meta_capi_event_lp FOREIGN KEY (landing_page_id) REFERENCES landing_pages (id) ON DELETE CASCADE;

-- Landing page yang dibuka sebelum booking mandiri atau daftar akun (dipakai Purchase nanti).
ALTER TABLE meta_atribusi
  ADD COLUMN landing_page_id BIGINT UNSIGNED NULL AFTER akun_id,
  ADD CONSTRAINT fk_meta_atribusi_lp FOREIGN KEY (landing_page_id) REFERENCES landing_pages (id) ON DELETE SET NULL;

INSERT IGNORE INTO permissions (code, description) VALUES ('landingpage.manage', 'Kelola landing page');

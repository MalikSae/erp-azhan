-- 180: Layanan (produk selain paket umroh) dan pesanan layanan.
-- Spek: docs/spek/SPEK-LAYANAN-2026-12-05.md

CREATE TABLE layanan (
  id                BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  brand_id          BIGINT UNSIGNED NOT NULL,
  nama              VARCHAR(150) NOT NULL,
  slug              VARCHAR(160) NOT NULL,
  gambar_url        VARCHAR(500) NOT NULL,
  deskripsi         TEXT NOT NULL,
  harga             DECIMAL(12,0) NOT NULL,
  -- NULL = tanpa batas.
  stok              INT UNSIGNED NULL,
  -- Label kolom catatan saat checkout; NULL = kolom catatan tidak tampil.
  instruksi_catatan VARCHAR(255) NULL,
  catatan_wajib     BOOLEAN NOT NULL DEFAULT FALSE,
  -- Komisi agen per unit; NULL = tanpa komisi.
  komisi_agen       DECIMAL(12,0) NULL,
  status            ENUM('draf','tayang') NOT NULL DEFAULT 'draf',
  tampil_katalog    BOOLEAN NOT NULL DEFAULT TRUE,
  dibuat_oleh       BIGINT UNSIGNED NULL,
  created_at        TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at        TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uq_layanan_brand_nama (brand_id, nama),
  UNIQUE KEY uq_layanan_brand_slug (brand_id, slug),
  KEY idx_layanan_katalog (brand_id, status, tampil_katalog, created_at),
  CONSTRAINT fk_layanan_brand FOREIGN KEY (brand_id) REFERENCES brands (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

-- Nomor urut ID pesanan per brand per bulan (periode YYMM).
CREATE TABLE pesanan_layanan_nomor (
  brand_id BIGINT UNSIGNED NOT NULL,
  periode  CHAR(4) NOT NULL,
  nomor    INT UNSIGNED NOT NULL,
  PRIMARY KEY (brand_id, periode),
  CONSTRAINT fk_pesanan_layanan_nomor_brand FOREIGN KEY (brand_id) REFERENCES brands (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE pesanan_layanan (
  id                    BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
  kode                  VARCHAR(30) NOT NULL,
  brand_id              BIGINT UNSIGNED NOT NULL,
  layanan_id            BIGINT UNSIGNED NOT NULL,
  akun_id               BIGINT UNSIGNED NOT NULL,
  -- Salinan saat pesanan dibuat.
  nama_layanan          VARCHAR(150) NOT NULL,
  harga                 DECIMAL(12,0) NOT NULL,
  jumlah                INT UNSIGNED NOT NULL,
  total                 DECIMAL(14,0) NOT NULL,
  komisi_per_unit       DECIMAL(12,0) NULL,
  catatan               TEXT NULL,
  status                ENUM('menunggu_pembayaran','diproses','selesai','batal') NOT NULL DEFAULT 'menunggu_pembayaran',
  -- Stok layanan dikurangi saat pesanan dibuat; dikembalikan saat batal hanya bila TRUE.
  stok_dikurangi        BOOLEAN NOT NULL DEFAULT FALSE,
  -- Checkout mandiri: batas bayar 24 jam. NULL = tanpa batas (pesanan buatan admin).
  batas_bayar           DATETIME NULL,
  bukti_url             VARCHAR(500) NULL,
  bukti_at              DATETIME NULL,
  bukti_ditolak_alasan  VARCHAR(255) NULL,
  diproses_at           DATETIME NULL,
  diverifikasi_oleh     BIGINT UNSIGNED NULL,
  selesai_at            DATETIME NULL,
  hasil_jenis           ENUM('file','tautan') NULL,
  hasil_url             VARCHAR(500) NULL,
  batal_at              DATETIME NULL,
  batal_alasan          VARCHAR(255) NULL,
  dibatalkan_oleh       BIGINT UNSIGNED NULL,
  -- Komisi agen: penerima diisi saat pesanan masuk diproses (upline aktif akun pembeli).
  -- Tercatat saat diproses, tersedia saat selesai, gugur saat batal.
  komisi_nominal        DECIMAL(12,0) NULL,
  komisi_akun_id        BIGINT UNSIGNED NULL,
  dicatat_oleh          BIGINT UNSIGNED NULL,
  created_at            TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at            TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uq_pesanan_layanan_kode (kode),
  KEY idx_pesanan_layanan_brand (brand_id, status, created_at),
  KEY idx_pesanan_layanan_akun (akun_id, created_at),
  KEY idx_pesanan_layanan_komisi (komisi_akun_id, status),
  KEY idx_pesanan_layanan_batas (status, batas_bayar),
  KEY idx_pesanan_layanan_bukti (bukti_url(191)),
  KEY idx_pesanan_layanan_hasil (hasil_url(191)),
  CONSTRAINT fk_pesanan_layanan_brand FOREIGN KEY (brand_id) REFERENCES brands (id),
  CONSTRAINT fk_pesanan_layanan_layanan FOREIGN KEY (layanan_id) REFERENCES layanan (id),
  CONSTRAINT fk_pesanan_layanan_akun FOREIGN KEY (akun_id) REFERENCES customer_accounts (id),
  CONSTRAINT fk_pesanan_layanan_komisi FOREIGN KEY (komisi_akun_id) REFERENCES customer_accounts (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

INSERT IGNORE INTO permissions (code, description) VALUES ('layanan.manage', 'Kelola layanan dan pesanan layanan');
UPDATE admin_users SET perm_version = perm_version + 1 WHERE is_super_admin = TRUE;

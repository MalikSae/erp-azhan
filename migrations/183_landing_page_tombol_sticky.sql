-- 183: Tombol landing page bisa menempel di bawah layar (sticky). Spek: docs/spek/SPEK-LANDING-PAGE-2026-12-06.md L7.
ALTER TABLE landing_pages ADD COLUMN tombol_sticky TINYINT(1) NOT NULL DEFAULT 0 AFTER tombol_warna_latar;

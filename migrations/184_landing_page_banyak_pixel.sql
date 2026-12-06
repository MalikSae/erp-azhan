-- 184: Landing page bisa punya lebih dari satu Meta Pixel (maks 5), masing-masing dengan token Conversions API opsional.
-- Spek: docs/spek/SPEK-LANDING-PAGE-2026-12-06.md L8. Tiap pixel punya antrean CAPI sendiri (meta_capi_event.landing_pixel_id).
-- Catatan: ALTER TABLE tidak idempotent, jalankan sekali.
ALTER TABLE meta_capi_landing_page
  DROP PRIMARY KEY,
  ADD COLUMN id BIGINT UNSIGNED NOT NULL AUTO_INCREMENT PRIMARY KEY FIRST,
  ADD UNIQUE KEY uq_meta_capi_lp_pixel (landing_page_id, pixel_id);

ALTER TABLE meta_capi_event
  ADD COLUMN landing_pixel_id BIGINT UNSIGNED NULL AFTER landing_page_id,
  ADD KEY idx_meta_capi_event_lp_pixel (landing_pixel_id, status, coba_lagi_at),
  ADD CONSTRAINT fk_meta_capi_event_lp_pixel FOREIGN KEY (landing_pixel_id) REFERENCES meta_capi_landing_page (id) ON DELETE CASCADE;

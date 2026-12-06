# Spek Funnel Agen dan Event Meta (2026-12-06)

Tujuan: mengukur rekrutmen agen dari kunjungan sampai aktif, dan mengirim event pendaftaran agen ke Meta untuk iklan landing page Rekrutmen Agen.

## Keputusan

- **Tanpa persetujuan pemasaran.** Mengakses situs berarti setuju; kebijakan privasi web memuat satu kalimat soal berbagi data ke Meta. `Atribusi.Persetujuan` tetap dicatat di `meta_atribusi.persetujuan_pemasaran`, bukan syarat. Di iOS, app tetap dijaga ATT.
- **Event agen hanya ke pixel landing page Rekrutmen Agen** (`landing_pages.kategori = 'rekrutmen_agen'`, brand sama). Tidak pernah ke dataset brand, agar Purchase brand tetap murni booking.
- **Atribusi landing page: last-touch 30 hari.** Web mencatat landing page Rekrutmen Agen di cookie `azhan_lp_agen` (30 hari), terpisah dari `azhan_lp` (7 hari, semua kategori), jadi landing page promo tidak menimpa atribusi rekrutmen. Pengajuan tanpa landing page tetap memakai landing page yang tersimpan untuk akun itu hanya bila tercatat dalam 30 hari terakhir (`meta_atribusi.dibuat_at`); lebih lama, landing page dikosongkan.
- **App mengirim `atribusi`** (`sumber` app) saat pengajuan, bila izin pengukuran ada. Form app dan web sama: domisili dan persetujuan; NIK, jenis kelamin, dan tanggal lahir diisi sesudahnya (Lengkapi data diri). Foto di app opsional.

## Event

| Event | Kapan | event_id | action_source |
|---|---|---|---|
| `InitiateCheckout` | Pengajuan agen tersimpan (`POST /api/portal/agen/pengajuan`, field opsional `atribusi`) | `akun-{id}-agen-ajukan-{unix}` | `website` / `app` dari atribusi |
| `Purchase` | Akun pertama kali jadi agen aktif (`disetujui_agen_at` sebelumnya NULL) | `akun-{id}-agen-aktif` (sekali per akun) | `system_generated` |

`custom_data`: `currency` IDR, `value` = `brands.biaya_pendaftaran_agen`, `content_category` "agen", `content_name` "Pendaftaran agen". `user_data`: em, ph, fn, ln, ct (SHA-256), external_id, fbp/fbc, IP, UA.

## Funnel tahap atas

Tabel `agen_funnel_langkah` (migrasi 185): satu baris per brand, tanggal (WIB), langkah, pengunjung (hash). Langkah:

1. `halaman`: buka /jadi-agen atau landing page Rekrutmen Agen
2. `form`: buka /jadi-agen/daftar
3. `mulai`: isian pertama disentuh
4. `kirim`: pengajuan berhasil

Sumber: `landing` (landing page Rekrutmen Agen milik brand, cookie `azhan_lp_agen`) > `agen` (kode agen aktif dari cookie `azhan_ref`) > `langsung`. UTM disimpan apa adanya (dipotong); web menyimpan UTM kunjungan terakhir di cookie `azhan_utm` (30 hari) supaya langkah sesudahnya ikut membawanya.

`POST /api/public/agen/funnel` `{brand_id, langkah, pengunjung, kode_agen, landing_page_id, utm_source, utm_medium, utm_campaign}` selalu 204. Batas 120 langkah baru per IP per jam.

## Tahap bawah dan laporan

`GET /api/admin/agen/funnel?brand_id=&dari=&sampai=` (izin `agen.view`, bawaan 30 hari terakhir, maks 366 hari):

- `langkah[]`: total per langkah dan per sumber
- `landing[]`: 20 landing page teratas (lihat, kirim, aktif)
- `utm[]`: 20 kombinasi UTM teratas di tahap web (lihat, kirim). UTM tidak tersimpan per pengajuan, jadi tahap bawah tidak dipilah per UTM.
- `pengajuan`: siklus `pembayaran_pendaftaran_agen` yang dibuat dalam rentang: `masuk`, `aktif_bayar` (terverifikasi), `aktif_dp` (dibebaskan otomatis karena booking minimal DP, baik sudah jamaah saat mengajukan maupun DP sesudahnya), `aktif_admin` (disetujui lain), `menunggu`, `ditolak`
- `pengajuan.masuk_sumber` dan `pengajuan.aktif_sumber`: `{agen, landing, langsung}`. Sumber dari `meta_atribusi` akun: landing page Rekrutmen Agen brand yang sama > punya upline > langsung.
- `median_jam_aktif`: median jam dari pengajuan sampai aktif

Dashboard: tab **Funnel** di menu Agen (`/agen/funnel`).

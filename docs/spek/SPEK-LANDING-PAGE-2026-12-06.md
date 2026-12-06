# Spek Landing Page (2026-12-06)

Admin menyusun landing page di dashboard ERP; hasilnya tampil di web publik `azhan-booking` pada `/landing/{slug}`.

## 1. Permintaan pemilik

- Halaman disusun dari section gambar yang menyatu memanjang; section bisa ditambah, diurutkan, dihapus.
- Satu section tombol di bawah: teks, URL, warna tombol, warna teks, warna latar.
- Kategori: Promo, Rekrutmen Agen, Info, Umum.
- Rekrutmen Agen: centang default, menggantikan `/jadi-agen`. Hanya satu default; centang kedua ditolak.
- Rekrutmen Agen bukan default: boleh dikaitkan ke satu agen. Pendaftar dengan akun baru menjadi downline agen itu; akun lama tidak berubah.
- Pixel dan Meta CAPI per landing page, dikirim bersama tracking pusat (brand).
- Web: lebar mobile, tanpa header dan footer, `/landing/{slug}`, gambar WebP.

## 2. Keputusan

| # | Keputusan |
|---|---|
| L1 | Landing page milik satu brand. Form memakai label "Judul" (kolom `nama`). Slug unik per brand, otomatis dari judul sampai diubah sendiri; saat mengubah landing page slug tidak ikut berubah. Admin brand hanya melihat brand-nya. |
| L2 | Status Draf atau Tayang (nilai `draf` dan `tayang`; label di dashboard "Draft" dan "Published", sama dengan menu Paket dan Layanan). Web hanya menampilkan yang Tayang. |
| L3 | Satu default per brand (tiap brand punya web sendiri). Ditegakkan indeks unik `(brand_id, jadi_default)` dengan `jadi_default` bernilai 1 atau NULL, dan dicek dalam transaksi. Centang kedua ditolak 409, juga bila dua simpan bersamaan berebut kunci (deadlock MySQL 1213); default lama harus dilepas dulu. Default berstatus Draf belum menggantikan `/jadi-agen`. |
| L4 | Default dan kaitan agen saling meniadakan: default adalah halaman pusat, tanpa agen. Keduanya hanya untuk kategori Rekrutmen Agen; pindah kategori mengosongkannya. |
| L5 | Agen yang dikaitkan harus agen aktif di brand yang sama. Endpoint publik hanya memberi kode agen selama agen masih aktif. |
| L6 | Kaitan agen terbawa lewat mekanisme referral yang ada (cookie `azhan_ref` 90 hari, klik terakhir). Membuka landing page milik agen sama dengan membuka tautan agen itu: saat `PageView`, server web membaca kode agen dari ERP menurut slug lalu menyimpannya di cookie, jadi berlaku juga bila tombolnya ke WhatsApp atau pengunjung mendaftar belakangan. Web juga menambahkan `?ref=KODE` ke URL tombol bila URL-nya halaman situs sendiri, baik ditulis sebagai path maupun URL penuh ke domain situs. ERP memakai kode itu hanya saat akun dibuat. Tidak ada jalur baru penetapan upline. |
| L7 | Tombol tampil bila teks tombol diisi; URL wajib bila teks diisi. URL: path situs (`/jadi-agen/daftar`) atau `https://`. Kategori Rekrutmen Agen selalu menuju `/jadi-agen/daftar` (ERP mengabaikan isian URL; form menyembunyikan kolomnya). Section tombol berada di akhir halaman; bila admin mencentang "Menempel di bawah layar" (sticky), section itu menempel di dasar layar selama halaman digulir lalu berhenti di posisi aslinya di akhir halaman (permintaan pemilik 2026-12-06). |
| L8 | Satu landing page boleh punya sampai 5 Meta Pixel, masing-masing dengan token Conversions API opsional, diisi admin di form landing page (izin `landingpage.manage`). Pixel ID kembar dalam satu landing page ditolak; pixel yang dihapus dari form ikut menghapus antreannya. Token tulis-saja, terenkripsi seperti token brand, tidak pernah keluar di API mana pun. Browser pixel cukup Pixel ID; CAPI butuh Pixel ID dan token. |
| L9 | Event: `PageView` saat halaman dibuka; klik tombol `Contact` bila URL WhatsApp, selain itu `Lead`. Keduanya dikirim browser pixel (pusat dan landing page) dan CAPI (dataset brand bila CAPI brand aktif, dan tiap pixel landing page yang punya token) dengan `event_id` sama. |
| L10 | Akun baru atau booking mandiri yang dibuat dalam 7 hari setelah membuka landing page (cookie `azhan_lp`) juga mengirim `CompleteRegistration`, `Lead`, dan `Purchase` ke dataset landing page. Event ke dataset brand tidak berubah. Landing page Rekrutmen Agen juga dicatat di cookie terpisah `azhan_lp_agen` (30 hari) yang tidak ditimpa landing page kategori lain; dipakai pengajuan agen dan funnel agen (`SPEK-FUNNEL-AGEN-2026-12-06.md`). |
| L11 | Gambar section diubah ke WebP di browser admin (lebar maks 1200 px, maks 1 MB) lalu disimpan di kategori unggah `landing-page`; server mencatat ukuran piksel dan menolak lebar di bawah 480 px atau di atas 2000 px. Maks 20 section. Web memakai berkas asli (WebP) tanpa varian `?w=`, karena varian ERP berformat JPEG; gambar pertama dimuat lebih dulu, sisanya `lazy`. |
| L12 | Halaman landing `noindex` dan tidak masuk sitemap. `/jadi-agen` tetap memakai metadata lamanya. |
| L13 | Izin baru `landingpage.manage`, boleh untuk pengguna terikat brand. |

## 3. Skema (migrasi 182, 183, 184)

- `landing_pages`: `brand_id`, `nama`, `slug`, `kategori`, `status`, `jadi_default` (1/NULL), `agen_akun_id`, `tombol_teks`, `tombol_url`, `tombol_warna`, `tombol_warna_teks`, `tombol_warna_latar`, `tombol_sticky` (migrasi 183).
- `landing_page_section`: `landing_page_id`, `urutan`, `gambar_url`, `lebar`, `tinggi`. Simpan memakai pola replace-all dalam transaksi.
- `meta_capi_landing_page` (milik modul `metacapi`): `id`, `landing_page_id`, `brand_id`, `pixel_id`, `token_enc`, `token_akhir`; unik `(landing_page_id, pixel_id)` (migrasi 184).
- `meta_capi_event.landing_page_id` (NULL = dataset brand), `meta_capi_event.landing_pixel_id` (pixel penerima, migrasi 184) dan `meta_atribusi.landing_page_id`.
- Izin `landingpage.manage`.

## 4. Endpoint

Admin, izin `landingpage.manage`:

| Method | Path | Isi |
|---|---|---|
| GET | `/api/admin/landing-page?brand_id=` | daftar |
| POST | `/api/admin/landing-page` | buat |
| GET | `/api/admin/landing-page/{id}` | detail |
| PUT | `/api/admin/landing-page/{id}` | ubah (section replace-all) |
| DELETE | `/api/admin/landing-page/{id}` | hapus |
| GET | `/api/admin/landing-page/agen?brand_id=&q=` | cari agen aktif |

Publik (baru, tidak mengubah kontrak yang ada):

| Method | Path | Isi |
|---|---|---|
| GET | `/api/public/v1/landing-page/{slug}?brand_id=` | landing page Tayang |
| GET | `/api/public/v1/landing-page-default?brand_id=` | default Rekrutmen Agen yang Tayang; 404 bila tidak ada |
| POST | `/api/public/landing-page/event` | antre event CAPI `PageView` atau klik tombol; dibatasi per IP; selalu 204 bila isian sah |

Bentuk publik: `{id, nama, slug, kategori, jadi_default, section:[{gambar_url, lebar, tinggi}], tombol:{teks, url, warna, warna_teks, warna_latar, sticky}|null, pixel_ids:[], kode_agen}`.

`atribusi` pada daftar akun dan booking mandiri menerima field opsional baru `landing_page_id`.

## 5. Web `azhan-booking`

- `/landing/[slug]`: kolom maks 448 px (`max-w-md`) di tengah, tanpa header, footer, dan tombol WhatsApp melayang. Gambar pertama dimuat lebih dulu, sisanya lazy.
- `/jadi-agen`: bila ada default Tayang, isi halaman diganti landing page itu (tanpa header dan footer); bila tidak, halaman lama.
- Pixel pusat dan pixel landing page diinisialisasi bersama; event CAPI lewat route `/api/landing/event` yang menyusun atribusi dari cookie di server. Permintaan dari bot dan pratinjau tautan tidak diteruskan.
- Pixel ID pusat di CMS web harus sama dengan Pixel ID di pengaturan Meta brand di ERP, supaya event browser dan CAPI brand dihitung satu kali.

## 6. Pembagian PR

1. ERP: migrasi 182, modul `internal/landingpage`, perluasan `internal/metacapi`, menu dashboard.
2. Web: route landing, pengganti `/jadi-agen`, tracking ganda.

## 7. Di luar cakupan

- Tombol "Kirim event uji" dan ringkasan kirim per landing page.
- Event khusus saat pengajuan agen dikirim oleh akun lama.
- Pembersihan berkas gambar section yang sudah tidak dipakai.
- Tampilan landing page di app.

## 8. Tambahan di luar permintaan

- Perubahan landing page dicatat di log audit.
- Daftar admin memberi field `tautan` (URL publik) untuk tombol salin.

# Spek Ulasan Google (SerpApi)

Tanggal: 2026-12-05. Status: **PR 1 (ERP + dashboard) dibangun 2026-12-05**; PR 2 (web azhan-booking, branch `ulasan-google`, migrasi CMS 015) dibangun 2026-12-05; PR 3 (app azhan-mobile, branch `ulasan-google`) dibangun 2026-12-05.

## 1. Keputusan pemilik

| # | Keputusan |
|---|---|
| U-1 | Ulasan Google Business Profile Hana dan Alsha tampil di web dan app. Satu profil per brand (kantor pusat); cabang tidak digabung. |
| U-2 | Sumber data **SerpApi** (engine `google_maps_reviews`), bukan Places API (keputusan 2026-11-23 diganti 2026-12-05). Pemilik sudah diberi tahu risikonya: SerpApi mengambil data dengan scraping, bertentangan dengan ketentuan Google, dan digugat Google (Des 2025). |
| U-3 | Hanya ulasan bintang 4 dan 5 yang tampil. Rating rata-rata dan jumlah ulasan apa adanya dari Google. |
| U-4 | Fitur Testimoni CMS azhan-booking **dihapus permanen**, termasuk tabel `testimonials` (PR 2). |
| U-5 | Kunci SerpApi diisi per brand di pengaturan brand dashboard ERP, bukan env. |
| U-6 | Tampilan mengikuti contoh pemilik: carousel kartu, foto bulat menonjol di atas kartu dengan lencana logo Google, nama, waktu relatif, 5 bintang + centang biru, teks terpotong, "Baca lebih lanjut" membuka modal berisi ulasan lengkap. |
| U-7 | Letak: web di beranda dan halaman paket; app di Beranda dan Detail Paket. Tanpa layar ulasan tersendiri. |
| U-8 | Tanpa schema Review/AggregateRating (larangan di azhan-booking tetap berlaku). |
| U-9 | Admin bisa menyembunyikan ulasan tertentu (contoh: berisi pertanyaan, bukan ulasan) dari web dan app, dan menampilkannya lagi (2026-12-05). Rating dan jumlah ulasan tetap dari Google. |

## 2. Arsitektur

```
SerpApi ──(worker, ≤1x per 24 jam per brand)──▶ ERP ulasan_google_brand (salinan) ──▶ GET /api/public/v1/ulasan-google ──▶ web + app
```

- Modul `internal/ulasangoogle` (model, repository, handler, serpapi, worker). Tabel milik modul `ulasan_google_brand` (migrasi 177), satu baris per brand, dan `ulasan_google_sembunyi` (migrasi 178), satu baris per ulasan yang disembunyikan.
- Pengambilan: halaman pertama ulasan, `sort_by=newestFirst`, `hl=id`. Disimpan maks 10 ulasan bintang 4+ yang punya nama dan teks. Teks memakai `extracted_snippet.original` (teks asli, bukan terjemahan Google) bila ada.
- Satu pengambilan = satu pencarian SerpApi. Dua brand × 30 hari ≈ 60 pencarian per bulan; paket Free SerpApi (250) cukup.
- Worker memeriksa tiap jam dan hanya mengambil brand yang salinannya lebih tua dari 24 jam, jadi API yang sering dinyalakan ulang tidak menambah pemakaian kuota. Setelah gagal, brand itu ditunggu 6 jam sebelum dicoba lagi.
- Gagal (kunci salah, kuota habis, SerpApi diblokir): galat dicatat di `galat_terakhir`, salinan lama tetap tampil. Belum pernah berhasil: bagian disembunyikan.
- Admin menempel **tautan Google Maps** (tombol Bagikan: `maps.app.goo.gl/…`, atau alamat profil dari peramban). ERP membaca `data_id` (`0x…:0x…`) dari alamat profil atau parameter `ftid`; tautan pendek dibuka dengan mengikuti pengalihan, hanya ke domain Google (maks 5). Kode `data_id`/`place_id` yang ditempel langsung juga diterima. Istilah "ID tempat" tidak tampil di antarmuka. Tautan "Lihat semua di Google": `data_id` → `https://www.google.com/maps?cid=<bagian kedua dalam desimal>`, `place_id` → `https://www.google.com/maps/place/?q=place_id:<id>`.
- Ulasan disembunyikan: kunci = 16 karakter hex SHA-256 dari `tautan` ulasan (memuat ID ulasan Google), atau `nama|tanggal` bila tanpa tautan. Kunci dihitung ulang dari salinan, jadi ulasan tetap tersembunyi setelah diambil ulang. Ulasan pengganti tidak diambil: yang tampil berkurang. Ganti tempat mengosongkan daftar ini.
- Kode tempat (hasil baca tautan): Alsha `0x2e69f23d5e21b489:0x12b4228a8a19f6df`, Hana `0x2e69ede1bd8715bf:0x45f88cbe8f76a3d7`.

## 3. Kunci SerpApi

- Disimpan terenkripsi AES-256-GCM, kunci turunan HKDF dari `JWT_SECRET` dengan label `erp-azhan serpapi key v1` (helper bersama `shared.EnkripsiRahasia`, juga dipakai token Meta CAPI).
- Tulis-saja: server hanya mengembalikan `kunci_tersimpan` dan 4 karakter terakhir. Kunci tidak masuk log atau pesan galat (diganti `***`).
- Mengganti `JWT_SECRET` membuat kunci tersimpan tidak bisa dibuka: admin mengisi ulang kunci.

## 4. API

Admin (izin `brand.edit`):

| Rute | Isi |
|---|---|
| `GET /api/admin/brands/{id}/ulasan-google` | `{tempat_id, aktif, kunci_tersimpan, kunci_akhir, kunci_server_tersedia, rating, jumlah, jumlah_tampil, tautan, diambil_at, galat_terakhir, galat_at, ulasan}`; `ulasan` = isi salinan + `kunci` + `tersembunyi`; `jumlah_tampil` tanpa yang disembunyikan |
| `PUT /api/admin/brands/{id}/ulasan-google` | `{tempat, aktif, kunci?, hapus_kunci?}`; `tempat` = tautan Google Maps atau kode. Gerbang berurutan: tautan tidak dikenali → kunci tidak valid → aktif tanpa tautan/kunci. Tautan yang sama dengan `tautan` di jawaban GET = tempat tidak berubah. Tempat diganti: salinan lama dibuang. Aktif dengan tempat/kunci baru atau belum pernah diambil: langsung diambil, galat tampil di kartu (bukan 4xx). |
| `PUT /api/admin/brands/{id}/ulasan-google/sembunyi` | `{kunci, sembunyi}`. Gerbang: kunci kosong → 400; sembunyikan ulasan yang tidak ada di salinan → 404 "Ulasan tidak ditemukan.". Menampilkan lagi selalu boleh. Jawaban = jawaban GET. |
| `POST /api/admin/brands/{id}/ulasan-google/perbarui` | Ambil ulang di luar jadwal. Ditolak 429 bila pengambilan terakhir (berhasil atau gagal) kurang dari 5 menit lalu. |

Publik (cache 60 detik, tambah endpoint, bukan ubah kontrak):

`GET /api/public/v1/ulasan-google?brand_id=` →

```json
{"rating": 4.8, "jumlah": 544, "tautan": "https://www.google.com/maps?cid=...",
 "ulasan": [{"nama": "...", "foto": "https://...", "rating": 5, "teks": "...", "tanggal": "2026-11-10T03:00:00Z", "tautan": "https://..."}]}
```

Nonaktif atau belum ada salinan: `{"rating":null,"jumlah":0,"tautan":"","ulasan":[]}`. `foto` dan `tautan` hanya URL https (selain itu kosong). Waktu relatif ("1 bulan lalu") dihitung klien dari `tanggal`. Ulasan yang disembunyikan admin tidak ikut.

## 5. Dashboard

Form brand → section "Ulasan Google": sakelar "Tampilkan di web dan app", "Tautan Google Maps" (terisi tautan tempat tersimpan) dan kunci SerpApi sejajar (kunci tulis-saja; placeholder "Tersimpan …1234"), kotak status (rating · jumlah ulasan · jumlah tampil, waktu diperbarui, "Gagal diperbarui: <kalimat pertama galat>") dengan ikon perbarui, tombol sekunder "Simpan". Hapus kunci tidak ditampilkan (API tetap menerima `hapus_kunci`); mematikan sakelar cukup untuk berhenti. Di bawahnya daftar ulasan salinan (foto, nama, bintang, teks 2 baris) dengan ikon mata per baris untuk menyembunyikan atau menampilkan lagi; baris tersembunyi pudar dengan lencana "Disembunyikan".

## 6. Rencana PR berikutnya

- **PR 2 — azhan-booking:** hapus fitur Testimoni seluruhnya (admin CMS, data, halaman `/testimoni` dialihkan permanen ke beranda, tautan nav/footer, sitemap/indexing/slot, seed, tes, dokumen) + migrasi CMS `DROP TABLE testimonials`. Komponen "Ulasan Google" di beranda (menggantikan Testimoni) dan halaman paket, sesuai U-6, responsif (desktop 4 kartu + panah, tablet 2, HP 1 kartu dengan intipan kartu berikutnya, modal jadi lembar bawah).
- **PR 3 — azhan-mobile (`apps/hana`):** fungsi endpoint di `packages/core`, data lewat `useMuat(..., {simpan: true})`, komponen di Beranda (sebelum "Tentang") dan Detail Paket (sebelum kartu konsultasi); "Baca lebih lanjut" membuka lembar bawah.

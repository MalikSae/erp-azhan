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
| U-10 | Semua ulasan bintang 4+ berteks disimpan ERP (bukan hanya 10). Pengambilan pertama membaca semua halaman (habiskan kuota sekali di awal); setelah itu admin mengambil ulasan baru lewat ikon perbarui ±sebulan sekali, tanpa pengambilan otomatis (2026-12-05). |
| U-11 | Carousel tetap 10 terbaru; tautan "Lihat semua ulasan" membuka modal (web) / lembar bawah (app) berisi semua ulasan tersimpan dengan "Muat lagi". Halaman Google Maps tidak bisa dipasang di iframe (`X-Frame-Options: SAMEORIGIN`). |

## 2. Arsitektur

```
SerpApi ──(admin klik perbarui, ±sebulan sekali)──▶ ERP ulasan_google_item (semua ulasan tersimpan) ──▶ GET /api/public/v1/ulasan-google(/semua) ──▶ web + app
```

- Modul `internal/ulasangoogle` (model, repository, handler, serpapi, pengambilan). Tabel milik modul: `ulasan_google_brand` (migrasi 177, pengaturan + rating/jumlah Google, satu baris per brand), `ulasan_google_sembunyi` (migrasi 178), `ulasan_google_item` (migrasi 179, satu baris per ulasan; kolom JSON `ulasan_google_brand.ulasan` dihapus).
- Satu halaman SerpApi = satu pencarian: `sort_by=newestFirst`, `hl=id`; halaman pertama ±8 ulasan + `place_info`, halaman berikutnya `next_page_token` + `num=20`. Disimpan hanya ulasan bintang 4+ yang punya nama dan teks; teks memakai `extracted_snippet.original` (teks asli, bukan terjemahan Google) bila ada.
- **Pengambilan pertama** (belum ada ulasan tersimpan): semua halaman dibaca sampai token habis, batas aman 60 halaman. Uji 2026-12-05: Hana 5 halaman → 50 ulasan; Alsha (544 ulasan) diperkirakan ±28 halaman.
- **Pengambilan berikutnya**: berhenti di halaman yang memuat ulasan tersimpan, biasanya 1 pencarian per bulan per brand. Ulasan yang sudah ada diperbarui (foto, teks); ulasan yang dihapus penulisnya di Google tetap tersimpan.
- Pengambilan berjalan di latar (goroutine, maks 10 menit) karena pertama kali bisa puluhan halaman; jawaban admin memuat `sedang_diambil`, dashboard memantau tiap 3 detik. Semua halaman dikumpulkan dulu lalu disimpan dalam satu transaksi: gagal di tengah = tidak ada yang disimpan, galat dicatat di `galat_terakhir`, ulasan lama tetap tampil. Belum pernah berhasil: bagian disembunyikan.
- Tidak ada pengambilan otomatis (worker harian dihapus 2026-12-05). Menyimpan pengaturan aktif dengan tempat/kunci baru (atau belum pernah diambil) juga memulai pengambilan.
- Admin menempel **tautan Google Maps** (tombol Bagikan: `maps.app.goo.gl/…`, atau alamat profil dari peramban). ERP membaca `data_id` (`0x…:0x…`) dari alamat profil atau parameter `ftid`; tautan pendek dibuka dengan mengikuti pengalihan, hanya ke domain Google (maks 5). Kode `data_id`/`place_id` yang ditempel langsung juga diterima. Istilah "ID tempat" tidak tampil di antarmuka. Tautan "Lihat semua di Google": `data_id` → `https://www.google.com/maps?cid=<bagian kedua dalam desimal>`, `place_id` → `https://www.google.com/maps/place/?q=place_id:<id>`.
- Kunci ulasan = 16 karakter hex SHA-256 dari `tautan` ulasan (memuat ID ulasan Google), atau `nama|tanggal` bila tanpa tautan. Dipakai untuk menyimpan tanpa duplikat, berhenti di ulasan tersimpan, dan daftar sembunyi. Ganti tempat membuang ulasan tersimpan dan daftar sembunyi.
- Kode tempat (hasil baca tautan): Alsha `0x2e69f23d5e21b489:0x12b4228a8a19f6df`, Hana `0x2e69ede1bd8715bf:0x45f88cbe8f76a3d7`.

## 3. Kunci SerpApi

- Disimpan terenkripsi AES-256-GCM, kunci turunan HKDF dari `JWT_SECRET` dengan label `erp-azhan serpapi key v1` (helper bersama `shared.EnkripsiRahasia`, juga dipakai token Meta CAPI).
- Tulis-saja: server hanya mengembalikan `kunci_tersimpan` dan 4 karakter terakhir. Kunci tidak masuk log atau pesan galat (diganti `***`).
- Mengganti `JWT_SECRET` membuat kunci tersimpan tidak bisa dibuka: admin mengisi ulang kunci.

## 4. API

Admin (izin `brand.edit`):

| Rute | Isi |
|---|---|
| `GET /api/admin/brands/{id}/ulasan-google` | `{tempat_id, aktif, kunci_tersimpan, kunci_akhir, kunci_server_tersedia, rating, jumlah, jumlah_tersimpan, jumlah_tampil, tautan, diambil_at, galat_terakhir, galat_at, sedang_diambil}`; `jumlah_tampil` = tersimpan tanpa yang disembunyikan |
| `PUT /api/admin/brands/{id}/ulasan-google` | `{tempat, aktif, kunci?, hapus_kunci?}`; `tempat` = tautan Google Maps atau kode. Gerbang berurutan: tautan tidak dikenali → kunci tidak valid → aktif tanpa tautan/kunci. Tautan yang sama dengan `tautan` di jawaban GET = tempat tidak berubah. Tempat diganti: ulasan tersimpan dan daftar sembunyi dibuang. Aktif dengan tempat/kunci baru atau belum pernah diambil: pengambilan dimulai di latar. |
| `POST /api/admin/brands/{id}/ulasan-google/perbarui` | Mulai pengambilan di latar; jawaban = jawaban GET dengan `sedang_diambil: true`. Ditolak 409 "Ulasan sedang diambil." bila masih berjalan, 429 bila pengambilan terakhir (berhasil atau gagal) kurang dari 5 menit lalu. |
| `GET /api/admin/brands/{id}/ulasan-google/ulasan?halaman=` | `{ulasan: [{nama, foto, rating, teks, tanggal, tautan, kunci, tersembunyi}], total, halaman, per_halaman: 20}`, terbaru dulu, termasuk yang disembunyikan |
| `PUT /api/admin/brands/{id}/ulasan-google/sembunyi` | `{kunci, sembunyi}`. Gerbang: kunci kosong → 400; sembunyikan ulasan yang tidak tersimpan → 404 "Ulasan tidak ditemukan.". Menampilkan lagi selalu boleh. Jawaban = jawaban GET. |

Publik (cache 60 detik, tambah endpoint/field, bukan ubah kontrak):

`GET /api/public/v1/ulasan-google?brand_id=` → ringkasan + 10 ulasan terbaru yang tampil:

```json
{"rating": 4.8, "jumlah": 544, "jumlah_tampil": 49, "tautan": "https://www.google.com/maps?cid=...",
 "ulasan": [{"nama": "...", "foto": "https://...", "rating": 5, "teks": "...", "tanggal": "2026-11-10T03:00:00Z", "tautan": "https://..."}]}
```

`jumlah` = jumlah ulasan di Google (semua bintang); `jumlah_tampil` = ulasan tersimpan yang tampil (untuk "Lihat semua ulasan"). Nonaktif atau belum pernah diambil: `{"rating":null,"jumlah":0,"jumlah_tampil":0,"tautan":"","ulasan":[]}`.

`GET /api/public/v1/ulasan-google/semua?brand_id=&halaman=` → `{"ulasan": [...], "total": 49, "halaman": 1, "per_halaman": 20}`, terbaru dulu. Halaman bukan bilangan 1–10000 → 400 "Halaman tidak valid.". Nonaktif: daftar kosong.

`foto` dan `tautan` hanya URL https (selain itu kosong). Waktu relatif ("1 bulan lalu") dihitung klien dari `tanggal`. Ulasan yang disembunyikan admin tidak ikut.

## 5. Dashboard

Form brand → section "Ulasan Google": sakelar "Tampilkan di web dan app", "Tautan Google Maps" (terisi tautan tempat tersimpan) dan kunci SerpApi sejajar (kunci tulis-saja; placeholder "Tersimpan …1234"), kotak status (rating · jumlah ulasan Google · jumlah tampil, waktu diperbarui, "Gagal diperbarui: <kalimat pertama galat>"; selama pengambilan "Mengambil ulasan…" dengan ikon berputar) dengan ikon perbarui, daftar ulasan tersimpan 20 per halaman dengan tautan "Muat lagi (n)" (foto, nama, bintang, teks 2 baris, ikon mata untuk menyembunyikan atau menampilkan lagi; baris tersembunyi pudar dengan lencana "Disembunyikan"), tombol sekunder "Simpan". Hapus kunci tidak ditampilkan (API tetap menerima `hapus_kunci`); mematikan sakelar cukup untuk berhenti.

## 6. Rencana PR berikutnya

PR 1–3 (ERP, web, app) di-merge 2026-12-05 (erp #146, web #120, app #62). Lanjutan "Lihat semua ulasan" (U-10, U-11):

- **ERP:** penyimpanan semua ulasan, pengambilan berhalaman di latar, sembunyikan per ulasan, endpoint `/semua` (migrasi 178, 179).
- **azhan-booking:** tautan "Lihat semua ulasan (n)" di bawah carousel bila `jumlah_tampil` > jumlah kartu; modal (HP: lembar bawah) berisi daftar dari `/semua` dengan "Muat lagi".
- **azhan-mobile (`apps/hana`):** tautan yang sama membuka lembar bawah berisi daftar dengan "Muat lagi".

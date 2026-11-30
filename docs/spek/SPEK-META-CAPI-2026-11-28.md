# Spek Meta Conversions API (CAPI) — Rancangan

Tanggal: 2026-11-28. Status: **fase 1 dibangun 2026-11-29**; K-1 sampai K-6 disetujui pemilik proyek. Kebijakan privasi (K-2) belum diperbarui.

## 1. Tujuan dan batasan

Mengirim konversi booking ke Meta (Pixel/dataset per brand) dari **server ERP**, agar iklan Meta bisa dioptimasi ke booking nyata.

Batasan yang sudah berlaku dan dipertahankan:
- **Keputusan K2** (tinjauan keamanan, `azhan-booking/docs/cms.md`): halaman checkout, akun, dan `/akun/booking` tanpa tracker pihak ketiga. CAPI tidak memasang skrip apa pun di halaman itu; data dikirim dari server.
- **UU PDP**: Pixel di web hanya dimuat setelah persetujuan kategori Pemasaran (`azhan_consent`). CAPI mengikuti persetujuan yang sama: tanpa persetujuan, tidak ada event.
- Data minimal: hanya kolom yang dipakai Meta untuk pencocokan, di-hash SHA-256 sebelum dikirim.

## 2. Kondisi sekarang

| Bagian | Kondisi |
|---|---|
| Web | Pixel dasar dari menu Tracking CMS (ID saja), setelah persetujuan Pemasaran, `autoConfig` mati. Hanya `PageView` saat halaman pertama dibuka; tidak ada event standar, tidak ada `PageView` saat pindah halaman. |
| Checkout/akun web | Tanpa tracker (K2). Konversi booking tidak terukur di Meta. |
| App Hana | Tanpa SDK Meta. |
| ERP | Tanpa CAPI. Sudah punya titik event yang tepat: booking dibuat (`selfbooking` handler, `notifikasi.ProspekBaru`), status booking berubah (`notifikasi.StatusBooking` di `payment/repository.go`), pembayaran dikonfirmasi (`notifikasi.Pembayaran`). |

## 3. Arsitektur

```
Web (Next server) / App ──POST /api/account/bookings + atribusi──▶ ERP
                                                                  │  dalam transaksi booking/pembayaran:
                                                                  │  INSERT meta_capi_event (outbox)
                                                                  ▼
                                              worker tiap 30 detik ──▶ graph.facebook.com/{versi}/{dataset_id}/events
```

- **Outbox dalam transaksi yang sama** dengan perubahan booking/pembayaran: bila transaksi rollback, event ikut batal; tidak ada event untuk booking yang tidak jadi.
- **Pengiriman asinkron** oleh worker: kegagalan Meta tidak pernah menggagalkan booking atau pembayaran.
- Modul baru `internal/metacapi` (model, repository, worker, klien HTTP). Modul lain hanya memanggil `metacapi.Antrekan(ctx, tx, ...)`; tidak ada query lintas modul selain baca data booking yang memang dibutuhkan.

## 4. Event

| Event | Kapan | `action_source` | `value` | `event_id` |
|---|---|---|---|---|
| `Lead` | Booking mandiri dibuat (web/app, status `baru`) | `website` / `app` | — | `booking-{id}-lead` |
| `Purchase` | Booking pertama kali masuk `dp` (pembayaran pertama dikonfirmasi admin) | `system_generated` | lihat keputusan K-4 | `booking-{id}-purchase` |
| `CompleteRegistration` (K-5: ya) | Akun pelanggan dibuat lewat web atau app (daftar biasa, daftar agen, daftar dari app, daftar dengan Google, aktivasi akun jamaah; sejak 2026-11-30) | `website` / `app` | — | `akun-{id}-daftar` |

- `event_time` = waktu kejadian di ERP (bukan waktu kirim). Meta menolak event lebih dari 7 hari: event yang tertahan lebih lama ditandai `kedaluwarsa`, tidak dikirim.
- `event_id` deterministik dan UNIQUE di outbox: perpindahan status bolak-balik atau percobaan ulang tidak menghasilkan event ganda. Karena halaman checkout tanpa Pixel, tidak ada event browser yang perlu dideduplikasi untuk `Lead`/`Purchase`.
- Booking turun dari `dp` ke `batal` tidak mengirim pembatalan (Meta tidak punya event pembatalan); dicatat di laporan ERP saja.
- `custom_data`: `currency: "IDR"`, `content_ids: [schedule_id]`, `content_type: "product"`, `num_items: seat_count`. Tanpa nama jamaah, tanpa kode booking.

## 5. Data pengguna (`user_data`)

| Kolom Meta | Sumber | Perlakuan |
|---|---|---|
| `em` | `customer_accounts.email` | trim, huruf kecil, SHA-256 |
| `ph` | nomor HP akun | hanya digit, awalan `0` → `62`, SHA-256 |
| `external_id` | id akun pelanggan | SHA-256 dari `"{brand_id}:{akun_id}"` |
| `country` | tetap `id` | SHA-256 |
| `fbp`, `fbc` | cookie `_fbp`, `_fbc` dari browser (web saja) | apa adanya (bukan PII), dari atribusi |
| `client_ip_address`, `client_user_agent` | permintaan booking (web meneruskan IP pengunjung, sudah ada `clientIpHeaders`) | apa adanya, hanya untuk `Lead`; `Purchase` memakai yang tersimpan saat booking |

Tidak dikirim: nama, NIK, alamat, tanggal lahir, data jamaah selain pemilik akun.

## 6. Atribusi dan persetujuan

Tabel `meta_atribusi` (satu baris per booking mandiri atau per akun yang baru daftar):

| Kolom | Isi |
|---|---|
| `id`, `booking_id` (nullable), `akun_id` (nullable) | rujukan; tepat satu terisi |
| `sumber` | `web` / `app` |
| `persetujuan_pemasaran` | `TRUE` hanya bila pengunjung menyetujui Pemasaran saat booking |
| `fbp`, `fbc` | cookie Meta (web) |
| `client_ip`, `user_agent`, `event_source_url` | dari permintaan booking |
| `dibuat_at` | waktu |

- **Web**: server Next membaca `azhan_consent` (kategori Pemasaran), `_fbp`, `_fbc`, URL halaman asal, lalu mengirimnya bersama `POST /api/account/bookings` dan permintaan daftar akun (field baru `atribusi`, opsional; kontrak lama tetap jalan).
- **App (K-3: ikut dikirim)**: app belum punya persetujuan pemasaran, jadi ditambah:
  - Pilihan persetujuan "Pengukuran iklan" di Pengaturan, bawaan mati, plus satu kali tawaran saat pertama dibuka (Izinkan / Tidak, bobot sama). Disimpan di perangkat dan ikut di setiap permintaan booking/daftar (`atribusi.sumber = app`).
  - **iOS**: Apple menganggap pengiriman data ke Meta untuk atribusi iklan sebagai *tracking*, jadi app wajib meminta izin App Tracking Transparency (ATT) dulu. Event dari iOS hanya dikirim bila ATT diizinkan **dan** persetujuan app aktif. Butuh dependensi `expo-tracking-transparency` dan teks `NSUserTrackingUsageDescription`; perlu build native baru (tidak bisa lewat OTA).
  - **Android**: tanpa ATT; cukup persetujuan app. Formulir Data safety Play Console diperbarui.
  - App tidak punya `fbp`/`fbc`; pencocokan memakai `em`, `ph`, `external_id`, IP, dan user agent.
  - App memakai ID perangkat iklan? **Tidak** (tidak mengumpulkan IDFA/GAID); cukup data akun ter-hash.
- **Booking admin dan booking oleh agen**: tidak ada baris atribusi → **tidak ada event**. Persetujuan agen tidak mewakili jamaah.
- Event hanya diantrekan bila `persetujuan_pemasaran = TRUE` dan brand punya dataset CAPI aktif.
- Retensi: `client_ip`, `user_agent`, `fbp`, `fbc` dikosongkan 30 hari setelah booking (worker harian yang sudah ada).

## 7. Konfigurasi per brand

K-6: Hana dulu; pemilik proyek mengisi Pixel ID dan token CAPI sendiri di dashboard ERP (form Brand).

| Nilai | Tempat | Catatan |
|---|---|---|
| Pixel/dataset ID | Tabel `meta_capi_brand` (milik modul `metacapi`, bukan kolom `brands`), diisi di form Brand | Satu dataset per brand. **Harus sama** dengan Pixel ID di menu Tracking CMS brand itu (dipakai Pixel di browser). ERP tidak bisa membaca database CMS, jadi kesamaan dijaga lewat petunjuk singkat di form |
| Access token CAPI | Tabel `meta_capi_brand`, kolom `token_enc`, diisi di form Brand (label "Token Conversions API", sama dengan istilah Events Manager) | **Disimpan terenkripsi** (AES-256-GCM, kunci 32 byte diturunkan HKDF-SHA256 dari `JWT_SECRET`, tanpa env tambahan; keputusan 2026-11-30). Mengganti `JWT_SECRET` membuat token harus diisi ulang di form Brand. Kolom tulis-saja: API tidak pernah mengembalikan token, form hanya menampilkan "Tersimpan, berakhir ...1234" dan tombol Ganti/Hapus. Tidak pernah ditulis ke log. Hanya pengguna dengan izin ubah brand |
| Sakelar aktif | Kolom `aktif` di `meta_capi_brand` | Bisa dimatikan tanpa deploy. Aktif tanpa Pixel ID atau token ditolak |
| Uji koneksi | Tombol "Kirim event uji" di form Brand | Mengirim satu event dengan `test_event_code` yang diisi saat itu (tidak disimpan); hasil sukses/galat Meta tampil di form |
| Kode uji untuk semua event | Env `META_CAPI_TEST_CODE` (hanya non-produksi) | Event dev/staging muncul di tab Test Events, tidak dihitung |
| Versi Graph API | Konstanta di kode, diperbarui manual | Hindari perubahan diam-diam |

## 8. Outbox dan worker

Tabel `meta_capi_event`:

| Kolom | Isi |
|---|---|
| `id`, `brand_id`, `booking_id` (nullable), `akun_id` | rujukan |
| `event_name`, `event_id` (UNIQUE), `event_time` | identitas event |
| `payload` JSON | `user_data` sudah di-hash dan `custom_data`, dibentuk saat diantrekan |
| `status` | `antre` / `terkirim` / `gagal` / `kedaluwarsa` / `dilewati` |
| `percobaan`, `galat_terakhir`, `dikirim_at`, `dibuat_at` | jejak |

- Worker tiap 30 detik: ambil hingga 500 event `antre` per brand, kirim satu permintaan per brand (Meta menerima hingga 1.000 event per permintaan).
- Gagal jaringan/5xx: coba lagi dengan jeda bertambah (1, 5, 30 menit, 2 jam), maksimal 5 kali, lalu `gagal`.
- 4xx (token salah, dataset salah): `gagal` langsung, catat galat tanpa token.
- Layar admin ringkas (menu Brand): jumlah event terkirim/gagal 7 hari terakhir dan galat terakhir.

## 9. Keputusan yang dibutuhkan

| # | Pertanyaan | Status |
|---|---|---|
| K-1 | Boleh mengirim konversi ke Meta dengan syarat persetujuan Pemasaran (tetap tanpa tracker di halaman checkout)? | **Disetujui: ya** |
| K-2 | Kebijakan privasi diperbarui: menyebut pengiriman data ter-hash ke Meta untuk pengukuran iklan bila pengguna menyetujui | **Disetujui: ya, sebelum rilis** (belum dikerjakan) |
| K-3 | Booking dan pendaftaran dari app ikut dikirim? | **Diputuskan: ya** (dengan persetujuan app; iOS juga ATT) |
| K-4 | Nilai `Purchase`: total harga booking, atau nominal DP yang dibayar? | **Disetujui: total harga booking** |
| K-5 | Kirim `CompleteRegistration` saat akun dibuat? | **Diputuskan: ya** (dengan persetujuan yang sama saat daftar) |
| K-6 | Brand pertama dan siapa yang mengisi konfigurasi? | **Diputuskan: Hana dulu; pemilik proyek mengisi Pixel ID dan token CAPI di dashboard ERP** |

## 10. Rencana kerja

| Fase | Isi | Repo |
|---|---|---|
| 1 | Migrasi 168 (tabel `meta_capi_brand`, `meta_atribusi`, `meta_capi_event`); modul `metacapi` (enkripsi token, antre, hash, worker, klien, kirim event uji); hook di booking mandiri, transisi pertama ke `dp`, dan pendaftaran akun (biasa, agen, app); field `atribusi` opsional di `POST /api/account/bookings` dan endpoint daftar; tes unit hash/normalisasi/enkripsi dan tes integrasi outbox (rollback = tanpa event, `event_id` tidak ganda, tanpa persetujuan = tanpa event) | erp-azhan |
| 1 | Form Brand di dashboard ERP: Pixel ID, token (tulis-saja), sakelar aktif, tombol kirim event uji, ringkasan event 7 hari | erp-azhan (frontend) |
| 1 | Server Next meneruskan `atribusi` (persetujuan, `_fbp`, `_fbc`, URL) saat checkout dan daftar akun | azhan-booking |
| 1 | Persetujuan "Pengukuran iklan" di app (tawaran sekali + Pengaturan), ATT di iOS, `atribusi` di booking dan daftar dari app | azhan-mobile (build native baru untuk iOS) |
| 1 | Uji dengan kode Test Events di Events Manager, cek Event Match Quality, lalu aktifkan untuk Hana | — |
| 2 | Event Pixel di web (`ViewContent` detail paket, `Contact` klik WhatsApp, `PageView` saat pindah halaman) dengan `event_id` untuk dedup bila kelak dikirim juga lewat CAPI | azhan-booking |

Tidak termasuk: SDK Meta di app, IDFA/GAID, event pembatalan/refund, laporan ROAS di ERP.

Dependensi baru yang perlu disetujui: `expo-tracking-transparency` (app, untuk ATT iOS). Backend dan web tanpa dependensi baru (enkripsi dan HTTP dari pustaka standar Go).

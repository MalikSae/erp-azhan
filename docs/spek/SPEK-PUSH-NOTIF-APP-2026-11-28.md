# Spek Push Notifikasi App Hana

Tanggal: 2026-11-28, diperbarui 2026-11-29. Status: **disepakati pemilik proyek 2026-11-29** (keputusan di bagian 8; K-4 dan K-12 diubah pada hari yang sama). Dibangun: ERP di branch `claude/push-notif-erp`, app di azhan-mobile branch `push-notif-app`.

## 1. Tujuan dan batasan

Kotak masuk notifikasi yang sudah ada juga dikirim sebagai push ke HP, supaya akun tahu tanpa harus membuka app. Lanjutan dari keputusan Notifikasi App 2026-11-16 ("kotak masuk dulu, push nanti, di atas data yang sama").

- **Satu sumber data.** Push hanya salinan baris `notifikasi`. Semua jenis di kotak masuk di-push, dan tidak ada push yang tidak punya baris di kotak masuk. Tidak ada notifikasi manual dari admin.
- **Push tidak boleh menggagalkan apa pun.** Booking, pembayaran, dan verifikasi tetap jalan walaupun Expo, FCM, atau APNs sedang bermasalah.
- **Copy sama dengan kotak masuk**: judul + satu baris (`docs/ux-copy.md`), termasuk nominal dan nama paket.
- **Hana dulu, Android dulu.** Kode bersama di `packages/core` supaya Alsha tinggal konfigurasi. iOS menyusul setelah akun Apple Developer aktif, tanpa perubahan kode.

## 2. Kondisi sekarang

| Bagian | Kondisi |
|---|---|
| ERP, kotak masuk | Tabel `notifikasi` (migrasi 146), modul `internal/notifikasi`. Baris dibuat oleh event (`event.go`), pengingat ticker tiap menit (`pengingat.go`), dan fan-out pengumuman (`pengumuman.go`). Sebagian memakai `INSERT ... SELECT` massal. |
| ERP, token | Tabel `perangkat_push` (migrasi 152), maks 10 token per akun, `PUT/DELETE /api/account/perangkat-push`. Kodenya ada di modul `tabungan`. Belum ada pengiriman. |
| App, kotak masuk | `(beranda)/notifikasi`, tujuan tap per `ref_tipe` di `src/data/notifikasi.ts` (`tujuanNotifikasi`). |
| App, push | Fungsi `daftarkanPerangkatPush`/`hapusPerangkatPush` di `packages/core/src/tabungan.ts`, belum dipanggil. `expo-notifications` dan `expo-updates` belum terpasang. Belum ada `projectId` EAS, Firebase, atau kunci APNs. |
| Tabungan | `pengingat_aktif/tanggal/jam` sudah disimpan, tetapi belum ada yang mengirim pengingatnya. |
| Akun developer | Google Play Console ada. Apple Developer Program belum ada. |

## 3. Arsitektur

```
event / ticker / pengumuman ──INSERT notifikasi── (tidak berubah)
                                     │
            worker push tiap 15 detik: ambil baris yang jadwal kirimnya sudah tiba
                                     │  gabung token perangkat_push milik akun
                                     ▼
                     exp.host/--/api/v2/push/send (maks 100 pesan per request)
                                     │  tiket disimpan
                                     ▼
          worker tanda terima tiap 15 menit: /push/getReceipts
                    DeviceNotRegistered → hapus token
```

- **Tabel `notifikasi` sekaligus jadi outbox.** Semua titik pembuat notifikasi tidak perlu diubah, termasuk yang `INSERT ... SELECT`. Baris yang rollback tidak pernah terlihat oleh worker.
- **Lewat Expo Push Service**, bukan FCM/APNs langsung: token sudah berformat Expo, satu API untuk Android dan iOS, tanpa SDK tambahan di Go.
- **Kepemilikan modul:** kode `perangkat_push` pindah dari `tabungan` ke `notifikasi`. Push bukan urusan tabungan, dan aturan modular monolith melarang modul notifikasi membaca tabel milik modul lain. Path endpoint tetap sama, jadi kontrak app tidak berubah.
- **Tanpa tampilan baru di ERP.** Kegagalan kirim hanya dicatat di log server.

## 4. Perubahan ERP

### Migrasi 169 (nomor 168 sudah dipakai Meta CAPI)

```sql
ALTER TABLE notifikasi
  ADD COLUMN push_at DATETIME NULL,              -- selesai diproses (terkirim, tanpa token, atau basi)
  ADD KEY idx_notifikasi_push (push_at, dibuat_at);

CREATE TABLE push_tiket (
  id             BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  notifikasi_id  BIGINT UNSIGNED NOT NULL,
  perangkat_id   BIGINT UNSIGNED NOT NULL,
  tiket          VARCHAR(64) NOT NULL,
  dibuat_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  KEY idx_push_tiket_dibuat (dibuat_at),
  CONSTRAINT fk_push_tiket_notifikasi FOREIGN KEY (notifikasi_id) REFERENCES notifikasi (id) ON DELETE CASCADE,
  CONSTRAINT fk_push_tiket_perangkat FOREIGN KEY (perangkat_id) REFERENCES perangkat_push (id) ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

UPDATE notifikasi SET push_at = NOW() WHERE push_at IS NULL;  -- notifikasi lama tidak dikirim
```

### Jadwal kirim dan jam tenang

Jadwal kirim dihitung di Go dari `dibuat_at` dan `jenis`, tanpa kolom tambahan:

- **Jam tenang 21.00–06.00 WIB.** Notifikasi yang dibuat dalam rentang itu dijadwalkan pukul 06.00 WIB berikutnya. Baris kotak masuk tetap langsung ada.
- **Pengecualian, dikirim saat itu juga:** hold seat akan berakhir (`hold_seat` untuk pemilik booking, `prospek_hold` untuk agen yang merekrut prospeknya) dan pengingat tabungan (`tabungan_pengingat`, jamnya dipilih akun).
- **Push basi:** bila jadwal kirim sudah lewat lebih dari 30 menit, push tidak dikirim (contoh: ERP mati beberapa jam). Barisnya langsung diisi `push_at`; notifikasinya tetap ada di kotak masuk.

### Worker kirim (`notifikasi.Pengirim`, tiap 15 detik, hanya bila `PUSH_AKTIF=true`)

1. Dalam transaksi pendek: ambil maks 500 baris `push_at IS NULL` yang dibuat dalam 10 jam terakhir dan jadwal kirimnya sudah tiba (saat jam tenang hanya pengecualian dan baris yang dibuat sebelum 21.00, supaya baris yang ditahan tidak memenuhi LIMIT), urut `id`, `FOR UPDATE OF n SKIP LOCKED`, lalu langsung isi `push_at` (klaim) dan commit. Request ke Expo berjalan di luar transaksi, jadi kunci baris tidak tertahan selama pengiriman. Aman bila API jalan lebih dari satu instance. Baris yang lebih lama dari 10 jam langsung diisi `push_at`.
2. Baris yang basi sudah terklaim dan tidak dikirim.
3. Gabung token per akun, susun pesan:
   - `title` = `judul`, `body` = `isi`, `sound` = `default`, `channelId` = `umum`
   - `data` = `{ notifikasi_id, jenis, ref_tipe, ref_id }`
   - `badge` = jumlah belum dibaca akun itu
4. Kirim per 100 pesan tanpa memecah pesan satu notifikasi. Pesan per brand dikirim terpisah, karena Expo menolak satu request yang berisi token dari dua project app (Hana dan Alsha).
5. Simpan tiket yang `ok` (`dibuat_at` dari jam worker). Akun tanpa token cukup terklaim. Galat jaringan, 429, atau 5xx: klaim potongan itu dikembalikan ke `NULL` dan dicoba lagi pada putaran berikutnya, sampai batas basi. Galat 4xx lain hanya dicatat di log.
6. Tiket `error` dengan `DeviceNotRegistered`: hapus tokennya saat itu juga.

### Worker tanda terima (tiap 15 menit)

Ambil tiket berumur 15 menit sampai 24 jam, cek ke `/push/getReceipts` (maks 1000 per request). `DeviceNotRegistered` → hapus token. Galat lain hanya dicatat di log. Tiket lebih dari 24 jam dihapus.

### Pengingat tabungan

Loop tiap menit di modul `tabungan` (`tabungan.JalankanPengingat`, terpisah dari ticker notifikasi supaya notifikasi tidak membaca tabel tabungan) menulis jenis `tabungan_pengingat` lewat `notifikasi.Kirim` untuk akun dengan `pengingat_aktif`, pada tanggal dan jam (WIB) yang dipilih akun. Jam yang sudah lewat di hari yang sama tetap dikirim; target yang sudah tercapai dan akun yang dihapus dilewati. Kunci unik `tabungan:{YYYY-MM}` per akun, jadi satu pengingat per bulan. `ref_tipe` = `tabungan`. Contoh copy: "Waktunya menabung" / "Sisa Rp20.000.000".

### Konfigurasi

- `EXPO_ACCESS_TOKEN` (env, tidak masuk repo). "Enhanced push security" di akun Expo dinyalakan.
- `PUSH_AKTIF=true|false` untuk mematikan pengiriman tanpa deploy ulang. Bawaan `false` di dev.

## 5. Perubahan app (Hana; kode bersama di `packages/core`)

- **Dependensi baru:** `expo-notifications` dan `expo-device` (untuk menolak emulator saat mengambil token), plus `expo-updates` untuk OTA di build yang sama. Konfigurasi OTA mengikuti rencana minimalisir rilis.
- **Konfigurasi:** `eas init` untuk `extra.eas.projectId`. Plugin `expo-notifications` di `app.config.ts` dengan ikon notifikasi monokrom dan warna brand. Android: `google-services.json` dari project Firebase, kunci FCM V1 diunggah lewat `eas credentials`. iOS: kunci APNs lewat `eas credentials` setelah akun Apple aktif. Kunci tidak disimpan di repo.
- **Izin:** diminta sekali per instalasi saat app pertama kali dibuka, sebelum maupun sesudah masuk akun. Android 13+ menampilkan dialog sistem (Android 12 ke bawah otomatis diizinkan). iPhone meminta izin senyap (provisional, `allowProvisional`) tanpa dialog: push masuk diam-diam ke Pusat Notifikasi. Dialog izin penuh iPhone muncul sekali setelah booking pertama berhasil. Bila ditolak, tidak ditanya ulang dan tidak ada pengingat di Beranda. Pembukaan pertama khusus untuk izin push; lembar persetujuan Meta CAPI sengaja tidak tampil di pembukaan pertama.
- **Token:** hanya didaftarkan ke ERP saat sudah masuk akun. Izin yang diberikan sebelum masuk akun dipakai begitu akun masuk. Izin senyap dihitung boleh kirim.
- **Pengaturan:** baris "Nyalakan Notifikasi" di layar Pengaturan, hanya muncul selama belum izin penuh (termasuk izin senyap iPhone). Bila dialog masih bisa tampil, baris ini memunculkannya; bila sudah ditolak, membuka pengaturan HP. Tidak ada on/off per jenis.
- **Token:** setelah izin diberikan, `getExpoPushTokenAsync({ projectId })`, lalu `daftarkanPerangkatPush` saat login dan setiap app dibuka (token bisa berganti). Fungsi token dipindah dari `tabungan.ts` ke `notifikasi.ts` di core.
- **Satu HP, dua akun:** token pindah ke akun yang terakhir login (upsert menurut token, sudah ada di ERP). Saat keluar akun: `hapusPerangkatPush` dulu, baru sesi dihapus.
- **Kanal Android** `umum` dengan nama "Notifikasi".
- **Tap notifikasi:** listener respons, dan `getLastNotificationResponseAsync` untuk app yang dibuka dari kondisi mati. Isinya `tandaiDibaca(notifikasi_id)` lalu `router.push(tujuanNotifikasi(...))`, fungsi yang sama dengan tap di kotak masuk. `tujuanNotifikasi` menambah `tabungan` → `/tabungan`.
- **Saat app terbuka:** banner tetap tampil, jumlah di lonceng Beranda langsung diperbarui.
- **Angka di ikon app:** diselaraskan dengan jumlah belum dibaca setiap kali kotak masuk dimuat, menjadi 0 setelah "Tandai semua dibaca". Di Android tampilannya tergantung merek HP.
- **Butuh build toko baru**, tidak bisa lewat OTA.

## 6. Pengujian

- ERP: unit test susun pesan, pembagian 100 per batch, pemisahan per brand, jadwal jam tenang dan pengecualiannya, batas basi 30 menit, penanganan `DeviceNotRegistered` (server Expo tiruan `httptest`), `SKIP LOCKED` tidak mengirim dua kali, pengingat tabungan tidak dobel dalam sebulan.
- App: dev build Android (`eas build --profile development --platform android`) di HP asli. Expo Go tidak mendukung push di Android.
- Skenario wajib: app terbuka, app di latar belakang, app mati lalu notifikasi ditap, izin ditolak lalu baris Pengaturan muncul, keluar akun lalu tidak ada push lagi, satu HP login dua akun bergantian, notifikasi pukul 22.00 baru muncul pukul 06.00.
- iOS diuji dengan skenario yang sama setelah akun Apple aktif. Simulator iOS tidak menerima push jarak jauh, jadi wajib iPhone asli.

## 7. Risiko

- **Pengumuman ke semua akun brand** menghasilkan ribuan pesan sekaligus. Batas Expo sekitar 600 pesan per detik per project; worker mengirim berurutan per 100, jadi aman. Satu putaran bisa butuh beberapa detik.
- **Tumpukan pukul 06.00:** push yang ditahan semalam keluar bersamaan. Jumlahnya kecil dibanding fan-out pengumuman, jadi aman.
- **Isi di layar kunci** terbaca tanpa membuka HP. Disadari dan diterima: tidak ada NIK atau data dokumen di notifikasi; pemilik HP bisa menyembunyikan isi lewat pengaturan HP.

## 8. Keputusan (disepakati 2026-11-29)

| ID | Keputusan |
|---|---|
| K-1 | Hana dulu. Kode di `packages/core`, Alsha menyusul dengan konfigurasi dan credentials sendiri. |
| K-2 | Kirim lewat Expo Push Service. |
| K-3 | Semua jenis kotak masuk di-push, termasuk pengumuman dan prospek. |
| K-4 | Izin diminta sekali saat app pertama dibuka, tanpa menunggu masuk akun; token didaftarkan begitu masuk akun. Android 13+: dialog sistem. iPhone: izin senyap tanpa dialog, dialog izin penuh sekali setelah booking pertama. Ditolak = tidak ditanya ulang. (Diubah 2026-11-29; sebelumnya: setelah login pertama di Beranda.) |
| K-5 | Pengingat tabungan ikut tahap ini. |
| K-6 | `expo-updates` (OTA) masuk build toko yang sama. |
| K-7 | Jam tenang 21.00–06.00 WIB, kecuali hold seat akan berakhir dan pengingat tabungan. |
| K-8 | Push yang terlambat lebih dari 30 menit dari jadwal kirim dibuang; tetap ada di kotak masuk. |
| K-9 | Belum ada on/off per jenis; cukup pengaturan HP. |
| K-10 | Saat app terbuka, banner tetap tampil dan angka lonceng langsung diperbarui. |
| K-11 | Ikon app menampilkan jumlah belum dibaca. |
| K-12 | Baris "Nyalakan Notifikasi" di Pengaturan, hanya selama belum izin penuh (termasuk izin senyap iPhone). |
| K-13 | Satu HP: push hanya untuk akun yang terakhir login; keluar akun menghapus token. |
| K-14 | Isi push sama dengan kotak masuk, termasuk nominal dan nama paket. |
| K-15 | Tanpa tampilan status push di ERP; cukup log server. |
| K-16 | Android dulu. iOS setelah akun Apple Developer dibuat, tanpa perubahan kode. |

Keputusan lanjutan (disepakati 2026-11-30, belum dibangun):

| ID | Keputusan |
|---|---|
| K-17 | Token push diikat ke sesi yang mendaftarkannya. Push hanya ke token yang sesinya masih aktif; token ikut terhapus saat sesi dicabut atau kedaluwarsa (contoh: ganti kata sandi). Butuh migrasi kecil, app tidak berubah. |
| K-18 | Ikon notifikasi Android dibuat dari logo resmi Hana yang dikirim pemilik proyek (siluet putih 96x96, transparan). Ikon app dan splash dibereskan terpisah. |
| K-19 | Uji di HP Android lewat tunnel HTTPS ke ERP lokal (atau staging bila sudah ada); konfigurasi app tidak dilonggarkan untuk HTTP. |
| K-20 | Push Alsha dipasang setelah Hana lolos uji di HP. |
| K-21 | `PUSH_AKTIF=true` di VPS bersamaan dengan rilis pertama build app yang berisi push. |

## 9. Rencana kerja

1. **ERP** (branch sendiri): pindahkan kode `perangkat_push` ke `notifikasi`, migrasi 169, jadwal kirim + jam tenang, worker kirim + tanda terima, pengingat tabungan, env, test.
2. **Persiapan akun (pemilik proyek):** project Firebase untuk `id.hanatours.app`, `eas init`, unggah kunci FCM V1, buat `EXPO_ACCESS_TOKEN`. Mulai daftar Apple Developer Program.
3. **App Hana:** dependensi (termasuk `expo-updates`), konfigurasi, izin + token, baris Pengaturan, tap, badge, keluar akun, rute `tabungan`.
4. **Uji di HP Android asli** dengan dev build terhadap ERP lokal (`PUSH_AKTIF=true`), sesuai skenario bagian 6.
5. **iOS** setelah akun Apple aktif: kunci APNs via `eas credentials`, build iOS, uji di iPhone asli.
6. **Saat rilis:** migrasi 169, env di VPS, build toko baru.

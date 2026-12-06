# Spek Komisi Agen Lengkap (2026-12-05)

Status: **rencana**, belum dibangun. Pemilik meminta semua kebutuhan agen soal komisi diterapkan (2026-12-05).

Acuan kebijakan: komisi Rp1.500.000/pax (langsung saat DP + pelunasan saat lunas), pembinaan Rp150.000/pax, reward Rp100.000/pax ke kolam tahunan 10 agen teratas (`founder/skema-reward.md`), skema DP dan H+3 (`SPEK-SKEMA-DP-KOMISI-2026-12-03.md`, ADR 0008). Dompet app: keputusan 2026-11-15. Notifikasi: `SPEK-PUSH-NOTIF-APP-2026-11-28.md`.

## 1. Kebutuhan agen dan kondisi saat ini

| # | Kebutuhan agen | Sekarang | Yang kurang |
|---|---|---|---|
| K1 | Saldo siap cair, tertahan, total | Ada (dashboard, pencairan) | Tanggal cair per komisi tertahan tidak tampil; kartu tertahan tidak bisa diklik |
| K2 | Perkiraan masuk bulan ini dan bulan depan | Tidak ada | Field dashboard + kartu |
| K3 | Asal tiap rupiah per jamaah | Sebagian (`GET /komisi`) | Nama paket, baris batal, filter status, label pelunasan di web |
| K4 | Mutasi masuk/keluar dengan alasan batal | Sebagian (`GET /mutasi`, app saja, maks 50) | Alasan batal, halaman berhalaman, web |
| K5 | Komisi yang belum jadi + pengingat tenggat jamaah | Sebagian (detail jamaah) | Daftar potensi, pengingat pelunasan untuk agen |
| K6 | Notifikasi komisi | Sebagian (tersedia, batal, pencairan diproses/ditolak) | Komisi pelunasan/pembinaan tercatat |
| K7 | Pencairan yang menenangkan | Ada (rekening, min Rp500.000, bukti) | Lama proses; label "Ditransfer" |
| K8 | Komisi per paket + simulasi | Sebagian (label komisi di detail paket) | Simulasi di detail paket |
| K9 | Bonus per binaan + aktivitas binaan | Sebagian (hitungan, rincian bonus) | Aktivitas terakhir per binaan |
| K10 | Peringkat + reward kolam | Sebagian (peringkat bulan/tahun) | Reward dikerjakan manual (tidak dibangun) |
| K11 | Rekap unduh per bulan/tahun | Tidak ada | Endpoint unduh + tombol |
| K12 | Kontak admin keuangan | Tidak ada | Nomor + ikon WhatsApp |
| K13 | Copy web sesuai skema terbaru | Bertentangan | Perbaikan teks |

## 2. Rancangan per kebutuhan

Semua endpoint di bawah prefix `/api/portal/agen` (auth akun agen). Hanya **menambah** field; tidak mengubah field lama (app versi lama tetap jalan).

### K1 Saldo dan tanggal cair
- ERP: `dashboard` dan `pencairan` menambah `saldo_total` (= tersedia + tertahan, saldo setelah pencairan) dan `total_peraihan` (seluruh komisi aktif yang pernah diraih tanpa cashback, termasuk yang sudah dicairkan, ditambah komisi pesanan layanan yang tidak batal).
- Kotak kiri dompet berlabel **"Saldo tersedia"** (bukan "Siap dicairkan"; keputusan pemilik 2026-12-06), kanan "Komisi tertahan".
- **"Total komisi" di dompet = `total_peraihan`**, bukan saldo (koreksi pemilik 2026-12-06). Siap dicairkan + Komisi tertahan tidak harus sama dengan Total komisi; selisihnya adalah yang sudah dicairkan.
- ERP: `GET /komisi` menerima `status=tertahan|tersedia|batal` (default: tertahan + tersedia).
- Web + app: kartu **Komisi tertahan** jadi tautan ke Komisi dengan filter Tertahan, berpanah seperti Siap dicairkan.
- Web + app: baris komisi tertahan menampilkan "Cair 25 Des" dari `tersedia_mulai`; tersedia tanpa tanggal; batal "Batal".

### K2 Perkiraan masuk
- ERP: `GET /dashboard` menambah `perkiraan_cair {bulan_ini, bulan_depan}` (tanpa endpoint terpisah, supaya kartu tidak butuh panggilan baru): jumlah komisi tertahan aktif (tanpa cashback) yang `tersedia_mulai` jatuh di bulan itu (tanggal database, WIB). Hanya komisi yang sudah tercatat (pasti), bukan potensi. Komisi pesanan layanan tidak ikut karena tanggal selesainya belum diketahui.
- ~~Web + app: satu baris di bawah kartu dompet "Cair bulan ini Rp… · Bulan depan Rp…".~~ **Dihapus** (keputusan pemilik 2026-12-06): baris ini tidak ditampilkan di web maupun app. Field `perkiraan_cair` tetap dikirim ERP.

### K3 Daftar komisi per jamaah
- ERP: baris `GET /komisi` menambah `paket_nama`; baris batal dikirim bila `status=batal` (dengan `sebab_batal`).
- Pembinaan tetap tanpa nama jamaah dan kode booking (privasi jamaah binaan); tampil nama agen binaan.
- Web: label dan filter **Komisi pelunasan** (sudah ada di app). Filter jenis + status: Semua / Tertahan / Tersedia / Batal.

### K4 Mutasi
- ERP: `GET /mutasi?limit=&offset=` berhalaman (bawaan 50, maks 100, offset maks 2000; di luar batas = 400). Baris komisi dan koreksi menambah `jenis_komisi` (langsung/pelunasan/pembinaan/repeat_order/layanan) dan `sumber`. Baris koreksi menambah `sebab` dengan label siap tampil (`komisi.LabelSebabBatal`): void_pembayaran = "Pembayaran dibatalkan", status_turun = "Booking turun status", diskon_dihapus = "Diskon dihapus", ganti_kamar = "Kamar diganti", layanan_ditambah = "Biaya tambahan masuk", ganti_kaitan = "Agen jamaah diganti", penyesuaian_aturan = "Penyesuaian aturan"; sebab lain = "Booking berubah"; koreksi pesanan layanan = "Pesanan dibatalkan". `judul` lama tetap untuk app lama.
- Pencairan ditolak tetap tidak tampil (keputusan 2026-11-15).
- Web: halaman baru `/akun/agen/mutasi` (app sudah punya MutasiList). Pintu masuk: "Lihat semua" di Komisi Terakhir.
- Format baris: "+Rp750.000 · Komisi langsung · Siti Aminah"; koreksi "−Rp500.000 · Batal · Pembayaran dibatalkan".

### K5 Komisi yang belum jadi
- ERP: `GET /potensi` → jamaah yang komisinya jatuh ke agen (upline jamaah = agen), bookingnya `baru`, `dp`, atau `booking_seat`, belum berangkat, dan boleh dilihat agen di menu Jamaah (minimal DP, atau booking buatan agen sendiri): `{booking_id, jamaah_id, nama, booking_code, paket_nama, status (belum_dp|dp|booking_seat), tenggat_lunas, sisa_bayar, komisi_potensi, whatsapp_url}`, urut tenggat terdekat. `komisi_potensi` = komisi langsung yang belum tercatat + komisi pelunasan yang belum tercatat, dari nominal yang disalin ke booking saat dibuat (bisa berubah; label "Perkiraan").
- ERP: pengingat baru untuk agen `pelunasan_jamaah` pada H-7 tenggat lunas jamaah terikat (agen aktif), 08.00 WIB, satu per agen per booking per tenggat. "Pelunasan jamaah H-7" / "Nama jamaah · Sisa Rp…", `ref_tipe` `agen`, `ref_id` booking. Agen yang juga pemesan booking sudah mendapat pengingat pelunasan biasa, jadi dilewati.
- Web + app: bagian **Belum Lunas** di halaman Jamaah agen (urut tenggat terdekat), baris "Bu Siti · Lunas 20 Des · Komisi Rp1.000.000". Ikon WhatsApp ke jamaah bila agen punya akses datanya (aturan akses jamaah 2026-11-11).

### K6 Notifikasi
- ERP: jenis baru `komisi_masuk` saat komisi pelunasan atau pembinaan tercatat ("Komisi masuk" / "Rp1.000.000 · Cair 25 Des", tanpa nama jamaah, `ref_tipe` `dompet`). Komisi langsung tetap memakai `komisi_tersedia` (langsung tersedia).
- ERP: `pelunasan_jamaah` (K5). Push mengikuti outbox yang ada, tunduk jam tenang.
- App: core mengenali dua jenis baru; ketuk membuka Komisi / detail jamaah.

### K7 Pencairan
- Status tetap `pending|disetujui|ditolak`. Label: disetujui dengan bukti = **Ditransfer**, tanpa bukti = Disetujui.
- ERP: pengaturan brand `pencairan_hari_proses` (1–30 hari kerja, boleh kosong; migrasi 181; isian "Lama proses pencairan (hari kerja)" di Aturan Agen form brand). Dikirim di `GET /pencairan` sebagai `hari_proses`.
- Web + app: di status pengajuan pending tampil "Diproses maks 3 hari kerja"; disembunyikan bila kosong.
- Notifikasi `pencairan_diproses` berjudul "Komisi ditransfer" bila bukti ada.

### K8 Komisi per paket dan simulasi
- Label komisi tetap (langsung + pelunasan).
- Web + app detail paket (agen saja): pemilih jumlah jamaah 1–10 di bawah label komisi, hasil "5 jamaah = Rp7.500.000". Dihitung di klien dari `komisi-paket`; tanpa endpoint baru.

### K9 Binaan
- ERP: `GET /binaan` menambah `aktivitas_terakhir` (tanggal DP/lunas terakhir jamaah binaan, YYYY-MM-DD) dan `bonus_bulan_ini` (bonus pembinaan aktif dari binaan itu yang tercatat bulan berjalan).
- Web + app: daftar binaan menampilkan "Aktif 3 hari lalu" dan bonus bulan ini.

### K10 Peringkat dan reward
- **Reward tidak dibangun di sistem** (keputusan pemilik 2026-12-05): kolam, pembagian, dan pembayaran reward dikerjakan manual oleh admin.
- Untuk reward manual, pax yang dihitung = seluruh pax jamaah di bawah agen, termasuk booking pribadi agen (keputusan pemilik 2026-12-05).
- Peringkat yang ada tetap; tidak ada perubahan di fase ini.

### K11 Rekap unduh (PDF)
- Format **PDF** (keputusan pemilik 2026-12-05).
- ERP: `GET /rekap?tahun=&bulan=` mengembalikan PDF A4 (`rekap-komisi-KODE-2026-12.pdf`; tanpa `bulan` = setahun; tahun 2024 sampai tahun depan, di luar itu 400). Isi: nama brand, nama dan kode agen, periode; ringkasan Komisi masuk, Batal, Dicairkan; tabel komisi yang tercatat di periode itu (tanggal, jenis, jamaah dengan nama binaan tersamar, paket, nominal, status, tanggal cair untuk yang tertahan; cashback tidak ikut; komisi pesanan layanan ikut); tabel pengajuan pencairan (tanggal, rekening dengan nomor tersamar, nominal, Diproses/Ditransfer/Disetujui/Ditolak).
- Memakai `github.com/go-pdf/fpdf` yang sudah dipakai modul Surat; tanpa dependensi baru.
- Web: ikon unduh di halaman Mutasi dengan pilihan bulan/tahun. App: unduh lalu buka lembar bagikan.

### K12 Kontak admin keuangan
- Memakai **WhatsApp brand yang ada** (keputusan pemilik 2026-12-05); tanpa isian baru.
- Web + app: ikon WhatsApp kecil di kepala halaman Pencairan dan Komisi; pesan awal berisi kode agen.

### K13 Copy web
- Komisi: hapus kalimat pembuka dan kosong-state yang menyebut "setelah booking lunas"; tanpa kalimat pengganti (aturan copy singkat).
- Pencairan: hapus "Saldo tersedia berasal dari komisi jamaah yang sudah berangkat."
- Komentar kode: `komisi/page.jsx`, `kinerja_handler.go` (PeringkatAgen).

## 3. Urutan PR

| PR | Repo | Isi | Migrasi |
|---|---|---|---|
| 1 | erp-azhan | K1, K3, K4, K2, K13 (komentar): field dan filter baru di `komisi`, `mutasi`, `dashboard` (termasuk `perkiraan_cair`) | — |
| 2 | erp-azhan | K5, K6, K7, K9: `potensi`, pengingat `pelunasan_jamaah`, notifikasi `komisi_masuk`, `pencairan_hari_proses` (+ isian di dashboard brand), aktivitas binaan | 1 berkas (`brands.pencairan_hari_proses`) |
| 3 | erp-azhan | K11: rekap PDF (`go-pdf/fpdf` yang sudah ada) | — |
| 4 | azhan-booking | Tampilan web K1–K9, K11–K13 | — |
| 5 | azhan-mobile | Tampilan app Hana K1–K9, K11–K12 (+ OTA/build) | — |

PR 1–3 hanya menambah field (aman untuk web/app lama). PR 4 dan 5 dibangun setelah PR ERP terkait di-merge. Verifikasi: `go build ./...`, `go test ./...` dengan `ERP_TEST_DB=1`, `npm run build` dashboard, `npm test` web, tsc + eslint app, screenshot 375 dan 1440 px.

## 4. Keputusan pemilik (2026-12-05)

1. Reward tidak dibangun di sistem; dikerjakan manual.
2. Pax untuk reward manual: seluruh pax jamaah di bawah agen, termasuk booking pribadi agen.
3. Kontak keuangan: WhatsApp brand yang ada.
4. Rekap unduh: PDF.

Dependensi PDF tidak perlu persetujuan: `go-pdf/fpdf` sudah ada di `go.mod` (modul Surat).

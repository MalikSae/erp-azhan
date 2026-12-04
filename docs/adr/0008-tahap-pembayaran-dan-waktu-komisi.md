# 0008. Tahap pembayaran DP, Booking Seat, Lunas dan waktu komisi

Tanggal: 3 Desember 2026
Status: diterima; ERP, web, dan app dibangun 4 Desember 2026 (erp #140 dan #141, web #111, app #59). Spek: `docs/spek/SPEK-SKEMA-DP-KOMISI-2026-12-03.md`.

## Konteks

Pembayaran booking punya dua tahap: DP (nominal per pax dari kategori paket atau brand) lalu lunas, dengan satu tenggat
pelunasan (`brands.batas_pelunasan_hari`, bawaan 30 hari). Komisi langsung dan bonus pembinaan tercatat saat booking
lunas dan bisa dicairkan mulai 3 hari setelah berangkat.

Pemilik proyek menetapkan skema baru:

- DP: minimal Rp 1.500.000 per pax, di bawah Rp 5.000.000.
- Booking Seat: Rp 5.000.000 per pax atau lebih, paling lambat H-60.
- Pelunasan: paling lambat H-30.
- Komisi langsung setelah DP terkonfirmasi; komisi pelunasan dan bonus pembinaan H+3 keberangkatan.

## Keputusan

1. Nominal DP dan Booking Seat per pax yang memakai seat (bayi tidak dihitung), sama seperti DP sekarang.
2. Status booking baru `booking_seat` di antara `dp` dan `lunas`, ditentukan otomatis dari pembayaran terkonfirmasi.
   Di semua tempat yang memperlakukan "dp atau lunas" sebagai sudah bayar (seat terkonfirmasi, Pax DP+, akses data,
   dokumen, perlengkapan), `booking_seat` ikut terhitung.
3. DP tetap memegang seat. Tenggat Booking Seat (H-60) dan tenggat pelunasan (H-30) yang terlewat: self-booking batal
   otomatis dan seat dilepas; booking admin tidak batal otomatis, admin mendapat pengingat. Uang masuk diurus manual.
4. Booking yang dibuat setelah H-60 wajib Booking Seat di pembayaran pertama; setelah H-30 wajib lunas. Pilihan yang
   tidak berlaku disembunyikan.
5. Nominal DP, nominal Booking Seat, batas Booking Seat, dan batas pelunasan diatur per brand; kategori paket boleh
   mengganti nilai brand. Nilai awal 1,5 jt, 5 jt, 60 hari, 30 hari. Semua dibekukan ke booking saat dibuat.
6. Komisi pelunasan adalah nominal baru, diatur seperti komisi langsung (kategori paket, lalu bawaan brand).
7. Komisi langsung tercatat saat pembayaran pertama yang membuat booking minimal DP terkonfirmasi, dengan penerima
   saat itu, dan langsung bisa dicairkan.
8. Komisi langsung tidak ditarik saat booking batal (DP tidak dikembalikan). Komisi langsung batal hanya bila booking
   turun di bawah DP karena pembayaran di-void (penolakan pembayaran tidak menurunkan status); turun karena total naik,
   misalnya ganti kamar, tidak membatalkannya (keputusan 4 Desember 2026). Saldo agen boleh negatif.

9. Komisi pelunasan dan bonus pembinaan tercatat saat lunas dengan penerima saat itu, bisa dicairkan H+3 berangkat,
   dan batal bila booking turun dari lunas (aturan lunas terakhir tetap untuk dua jenis ini).
10. Upline diganti di antara DP dan lunas: komisi langsung tetap milik penerima saat DP; komisi pelunasan ke upline
    jamaah saat lunas; bonus pembinaan ke upline dari penerima komisi pelunasan.
11. Bonus pembinaan tetap nominal tetap per pax, sekali per pax, tidak dipecah.
12. Istilah "Booking Seat" adalah nama tahap pembayaran, berbeda dari hold seat (penahanan seat).
13. ERP, web publik, dan app dirilis bersamaan karena status baru dan pilihan bayar baru mengubah kontrak
    `/api/account/*` dan portal agen. Status jamaah di menu agen bertambah `booking_seat`.

## Konsekuensi

- Satu booking bisa menghasilkan komisi di dua waktu: komisi langsung saat DP, komisi pelunasan dan bonus pembinaan saat lunas.
- Booking yang langsung dibayar lunas mencatat ketiganya bersamaan.
- Komisi langsung bisa dicairkan sebelum jamaah berangkat; risiko jamaah batal ditanggung DP yang tidak dikembalikan.
- `GLOSSARY.md` entri Lunas, Komisi batal, Seat terkonfirmasi, dan Pax DP+ diperbarui saat dibangun.

# Spek: tahap pembayaran DP, Booking Seat, Lunas dan waktu komisi

Tanggal: 3 Desember 2026. Keputusan: `docs/adr/0008-tahap-pembayaran-dan-waktu-komisi.md`. PR 1–3 (ERP, erp #140 dan #141), PR 4 (web #111), dan PR 5 (app #59) dibangun dan di-merge 4 Desember 2026. Nilai awal DP 1,5 jt dan batas pelunasan 30 hari menyusul di migrasi 176.

## 1. Tahap pembayaran

| Tahap | Syarat (per pax yang memakai seat) | Status booking | Tenggat |
|---|---|---|---|
| Belum bayar | terbayar < DP | `baru` | hold 24 jam (self-booking), seperti sekarang |
| DP | DP ≤ terbayar < Booking Seat | `dp` | Booking Seat paling lambat H-60 |
| Booking Seat | Booking Seat ≤ terbayar < total | `booking_seat` | lunas paling lambat H-30 |
| Lunas | terbayar ≥ total | `lunas` | – |

- Nilai awal: DP Rp 1.500.000, Booking Seat Rp 5.000.000, batas Booking Seat 60 hari, batas pelunasan 30 hari.
- Diatur per brand; kategori paket boleh mengisi nilainya sendiri (kosong = ikut brand), seperti DP minimal sekarang.
- Dibekukan ke booking saat booking dibuat (admin, finalisasi draft, self-booking): nominal DP dan Booking Seat per pax,
  tanggal tenggat Booking Seat dan tanggal tenggat pelunasan.
- Nominal wajib dibatasi total: bila total per pax di bawah Booking Seat, tahap Booking Seat dilewati.
- `full_payment` (wajib lunas) tetap berlaku seperti sekarang.
- Satu tempat aturan: `payment.statusBookingDari(total, terbayar, dpWajib, bookingSeatWajib)`.

### Booking dekat keberangkatan
- Dibuat setelah tenggat Booking Seat (H-60): pembayaran pertama minimal Booking Seat; pilihan DP disembunyikan.
- Dibuat setelah tenggat pelunasan (H-30): wajib lunas; hanya pilihan lunas.

### Tenggat terlewat
- Self-booking `dp` lewat tenggat Booking Seat, atau `dp`/`booking_seat` lewat tenggat pelunasan: batal otomatis,
  seat dilepas (`booking.BatalkanLewatTenggat`). Pembayaran menunggu verifikasi yang bila diterima
  memenuhi tahap: dilewati, seperti sekarang.
- Booking admin: tidak batal otomatis; masuk pengingat admin.
- Pengingat ke pemesan H-7 dan H-1 sebelum tiap tenggat, seperti pengingat pelunasan sekarang.

### `booking_seat` di tempat lain
Setiap aturan yang sekarang memakai `dp` atau `lunas` sebagai "sudah bayar" ikut menghitung `booking_seat`: seat
terkonfirmasi (`memegangKursi`), Pax DP+ dan KPI, akses data jamaah, unggah dokumen, retur perlengkapan, prospek
(keluar saat DP), akun jamaah untuk pendaftaran agen, `orders.go` (tab `sebagian`, boleh bayar), status jamaah di
menu agen (nilai baru `booking_seat`). Cari semua `'dp'` saat membangun; jangan andalkan daftar ini saja.

## 2. Komisi

| Jenis | Tercatat saat | Penerima | Bisa dicairkan | Batal bila |
|---|---|---|---|---|
| Komisi langsung | pembayaran yang membuat booking minimal DP terkonfirmasi | upline jamaah saat itu | langsung | booking turun di bawah DP karena pembayaran di-void; turun karena total naik tidak membatalkannya (keputusan 4 Desember 2026) |

| Komisi pelunasan (baru) | lunas | upline jamaah saat lunas | H+3 berangkat | booking turun dari lunas |
| Bonus pembinaan | lunas | upline dari penerima komisi pelunasan | H+3 berangkat | booking turun dari lunas |

- Nominal komisi pelunasan: kategori paket (`nominal_komisi_pelunasan`), lalu bawaan brand; dibekukan ke booking
  bersama nominal lain (`SnapshotNominal`).
- Booking batal setelah DP: komisi langsung tetap. Setelah lunas: semua tetap (seperti sekarang).
- Aturan penerima per pax (diri agen, tanpa agen, nonaktif hangus, satu per jamaah per keberangkatan) berlaku untuk
  ketiga jenis. Repeat order dan cashback tidak berubah (tetap mati).
- Saldo: ketersediaan dihitung per jenis (komisi langsung tersedia sejak tercatat; lainnya H+3 berangkat).
- Booking yang langsung lunas mencatat ketiganya sekaligus.

## 3. Rencana PR

Urutan wajib karena kontrak: ERP 1–3 dulu, web dan app menyusul, rilis bersamaan.

1. **ERP pengaturan dan snapshot**: migrasi kolom brand dan kategori (nominal Booking Seat, batas Booking Seat,
   batas pelunasan di kategori, komisi pelunasan), kolom snapshot di booking, form Brand dan Kategori.
2. **ERP status dan tenggat**: status `booking_seat`, `statusBookingDari`, tenggat dan batal otomatis, pengingat,
   `orders.go`, semua aturan "sudah bayar", menu dan filter dashboard.
3. **ERP komisi**: komisi langsung saat DP, jenis `pelunasan`, saldo per jenis, pembatalan, Detail Booking, portal agen.
4. **Web azhan-booking**: pilihan bayar DP / Booking Seat / Lunas sesuai tenggat, label status dan tenggat.
5. **App azhan-mobile**: pilihan bayar, `STATUS_BOLEH_UNGGAH` + `booking_seat`, status jamaah agen.

Setiap PR ERP memakai migrasi bernomor berikutnya (173 dst.) dan wajib dijalankan saat rilis.

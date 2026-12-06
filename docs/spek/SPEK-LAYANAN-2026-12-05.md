# Spek Layanan (produk non-umroh)

Disepakati 2026-12-05 lewat sesi tanya-jawab.

Layanan adalah produk Azhan selain paket umroh, misalnya visa, badal, kereta cepat, city tour, tiket event, videografer, atau dekorasi kamar hotel. Formatnya sengaja netral: satu harga, satu kolom catatan, stok opsional. Alurnya meniru checkout Etsy: listing → isi catatan → bayar → diproses → hasil dikirim.

## Istilah

- **Layanan**: fitur baru ini.
- **Biaya tambahan**: label UI baru untuk fitur lama "layanan tambahan booking" (migrasi 165, `docs/spek/SPEK-LAYANAN-TAMBAHAN-BOOKING-2026-11-27.md`). Yang diganti hanya label; nama tabel dan endpoint tetap.
- **Pesanan layanan**: satu transaksi pembelian satu layanan.

## Data layanan

| Field | Aturan |
|---|---|
| Brand | Wajib. Satu layanan milik satu brand. Untuk dijual di dua brand, layanan dibuat dua kali. |
| Nama layanan | Wajib, unik per brand (tidak peka huruf besar/kecil). Disimpan sesuai ketikan admin, tidak di-UPPERCASE; keunikan dijamin collation `utf8mb4_unicode_ci` pada `uq_layanan_brand_nama`. |
| Slug | Dibuat otomatis dari nama saat layanan dibuat, unik per brand. Tidak ikut berubah saat nama diganti; admin boleh mengubahnya manual. |
| Featured image | Wajib, satu gambar, rasio 4:3, dipotong saat diunggah. Mengikuti aturan unggahan yang berlaku (maks 2000 px, varian `?w=`). |
| Deskripsi | Teks berformat dari editor (tebal, miring, garis bawah, daftar, tautan). HTML disanitasi server (`shared.SanitasiHTML`), maks 8.000 karakter termasuk tag. |
| Harga | Wajib, di atas Rp0, per unit. |
| Stok | Opsional. Kosong berarti tanpa batas. |
| Instruksi catatan | Opsional. Jadi label kolom catatan saat checkout. Kalau kosong, kolom catatan tidak muncul. |
| Catatan wajib | Centang. Hanya berlaku kalau instruksi catatan diisi. |
| Komisi agen | Opsional, nominal per unit, harus di bawah harga. Kosong berarti tanpa komisi. |
| Status | Satu pilihan di form: **Draft** / **Published** / **Unlisted** (sama dengan menu Paket). Disimpan sebagai `status` (`draf`/`tayang`) + `tampil_katalog`: Published = tayang + katalog, Unlisted = tayang tanpa katalog. |

### Visibilitas

| Status | Tampil di katalog | Hasil |
|---|---|---|
| Draf | apa pun | Tidak bisa dibuka atau dibeli, termasuk lewat tautan dan pesanan buatan admin. |
| Tayang | Ya | Muncul di `/layanan`, Beranda app, dan bisa dibeli. |
| Tayang | Tidak | Tidak muncul di daftar mana pun; bisa dibeli lewat tautan langsung. Halaman diberi noindex dan tidak masuk sitemap. |

- Layanan dengan stok 0 disembunyikan dari katalog. Kalau dibuka lewat tautan langsung, halaman tetap terbuka dengan label **Habis** dan tanpa tombol beli.
- Katalog diurutkan dari yang terbaru. Tidak ada urutan manual.

### Hapus

Layanan yang pernah dipesan tidak bisa dihapus, hanya bisa dikembalikan ke Draf. Layanan yang belum pernah dipesan boleh dihapus.

## Pesanan layanan

- **ID pesanan**: `{KODE BRAND}-L{YYMM}{urut 4 digit}`, contoh `HNA-L26120001`. Nomor urut diulang setiap bulan per brand, mengikuti pola ID jamaah.
- Satu pesanan berisi satu layanan. Tidak ada keranjang.
- Jumlah minimal 1, maksimal sisa stok. Tanpa batas maksimal kalau layanan tidak memakai stok; yang ditolak hanya total di atas kapasitas kolom (`DECIMAL(14,0)`, pesan "Total terlalu besar.").
- Pembeli: akun mana pun yang sudah masuk. Pesanan tidak wajib dikaitkan ke booking umroh.
- **Disalin saat pesanan dibuat**: nama layanan, harga per unit, komisi per unit. Total = harga × jumlah; komisi = komisi per unit × jumlah. Perubahan layanan sesudahnya tidak memengaruhi pesanan lama.
- Setelah pesanan dibuat, jumlah dan harga tidak bisa diubah. Kalau salah, pesanan dibatalkan lalu dibuat baru. Admin hanya boleh mengubah catatan selama pesanan belum Selesai.

### Status

`menunggu_pembayaran` → `diproses` → `selesai`, ditambah `batal`.

| Kejadian | Akibat |
|---|---|
| Pesanan dibuat | Stok dikurangi (dengan row-level lock pada layanan). Checkout mandiri diberi batas bayar 24 jam; pesanan buatan admin tanpa batas. |
| 24 jam lewat, belum dibayar | Worker membatalkan pesanan; stok kembali. Pesanan yang buktinya sudah dikirim dan belum diperiksa tidak dibatalkan. |
| Admin menolak bukti | Bukti dikosongkan, alasan disimpan, dan batas bayar diperpanjang 24 jam dari saat penolakan agar pembeli sempat mengunggah ulang. |
| Admin memverifikasi pembayaran | Status jadi `diproses`; komisi tercatat. |
| Admin menandai Selesai | Lampiran hasil opsional (satu file atau satu tautan). Komisi bisa dicairkan. |
| Batal | Stok selalu kembali. Komisi yang sudah tercatat ikut batal. |

### Pembatalan

- Pembeli bisa membatalkan sendiri hanya saat `menunggu_pembayaran` dan bukti belum dikirim. Setelah bukti dikirim, ERP menolak ("Bukti sudah dikirim.") sampai admin memverifikasi atau menolaknya.
- Saat `diproses`, hanya admin yang bisa membatalkan, dan wajib mengisi alasan. Uang dikembalikan manual di luar sistem.
- Pesanan `selesai` tidak bisa dibatalkan.

### Pembayaran

- Bayar penuh sekali, sebesar total. Tidak ada DP dan tidak ada pembayaran sebagian, jadi pembayaran yang dicatat selalu lunas dan nominalnya selalu sama dengan total (tidak disimpan terpisah).
- Transfer manual ke rekening brand (sama dengan rekening booking), lalu pembeli mengunggah bukti.
- Admin memverifikasi di Detail Pesanan Layanan, bukan di menu Pembayaran booking. Kalau bukti tidak sesuai, admin menolaknya dan pembeli mengunggah ulang.
- Tidak ada payment gateway.

### Pesanan buatan admin

Admin memilih akun pembeli, layanan (Published atau Unlisted dengan stok tersedia), jumlah, dan catatan. Pembayaran bisa langsung dicatat di form yang sama: nominal ditampilkan sebesar total (tidak bisa diubah) dan bukti opsional; pesanan langsung masuk `diproses` dengan jejak `dicatat_oleh`. Tanpa pembayaran, pesanan tetap `menunggu_pembayaran`.

Pesanan yang masih `menunggu_pembayaran` (misalnya pembeli transfer lewat WA tanpa unggah bukti) bisa dicatat lunas dari Detail Pesanan lewat **Catat pembayaran** (`PUT /api/admin/pesanan-layanan/{id}/bayar`, bukti opsional). Akibatnya sama dengan verifikasi.

## Komisi agen

- Penerima: upline akun pembeli yang berstatus agen aktif, aturannya sama seperti booking. Agen tidak mendapat komisi dari pembeliannya sendiri; komisinya ke upline agen itu. Pembeli tanpa upline agen aktif: tanpa komisi.
- Tercatat saat pesanan masuk `diproses`, bisa dicairkan setelah `selesai`, batal kalau pesanan batal sebelum `selesai`.
- Masuk dompet agen yang sama dengan komisi booking, dengan keterangan nama layanan dan ID pesanan. Pencairan memakai alur Cairkan Komisi yang sudah ada.

## Notifikasi

Pembeli mendapat notifikasi di kotak masuk dan push app saat pesanan **Diproses**, **Selesai**, dan **Batal**. Tidak ada notifikasi untuk admin.

## ERP (dashboard)

- Grup sidebar baru **Layanan**, setelah grup Paket, berisi menu **Layanan** dan **Pesanan Layanan**.
- Izin baru `layanan` dicentang per pengguna; mencakup kelola layanan dan pesanan.
- Daftar Layanan: ikon salin di setiap baris yang berstatus Tayang. Ikon ini menyalin `https://{domain brand}/layanan/{slug}` tanpa `?ref`, lalu muncul toast "Tautan disalin".
- Detail Pesanan Layanan: data pembeli, layanan, jumlah, catatan, bukti bayar, tombol verifikasi atau tolak, tandai Selesai (dengan lampiran opsional), dan batal (dengan alasan).
- Label "Layanan tambahan" di Detail Booking diganti jadi **Biaya tambahan**.

## Web (azhan-booking)

- Menu header **Layanan**, disembunyikan kalau katalog kosong.
- `/layanan`: kartu layanan (gambar, nama, harga) untuk layanan Tayang + tampil di katalog + stok tersedia.
- `/layanan/[slug]`: detail sekaligus checkout. Alurnya: isi jumlah dan catatan → Ringkasan → Buat pesanan → halaman bayar (rekening + unggah bukti). Pembeli harus masuk dulu.
- Tombol bagikan dengan `?ref` untuk agen, hanya di layanan yang tampil di katalog. `?ref` hanya mengikat upline akun yang baru mendaftar, sesuai aturan referral yang berlaku.
- Menu akun **Pesanan Layanan**: daftar pesanan tanpa gambar (nama, ID, tanggal, total, status) dan tombol hasil bila selesai; bayar di detail pesanan.

## App (azhan-mobile)

- Beranda: bagian **Layanan** berupa daftar geser dengan tautan "Lihat semua". Bagian ini disembunyikan kalau tidak ada layanan yang tampil di katalog.
- Halaman daftar, detail, dan checkout sama dengan web.
- Menu akun **Pesanan Layanan**.
- Universal link `/layanan/*` membuka app.

## Kontrak API

Endpoint baru ditambahkan tanpa mengubah endpoint lama. Nama endpoint final ditentukan di PR ERP dan dicatat di `README.md`:

- Admin: `/api/admin/layanan`, `/api/admin/pesanan-layanan`.
- Publik: daftar dan detail layanan per brand.
- Akun: buat pesanan, daftar dan detail pesanan, unggah bukti, batal.

## Di luar versi pertama

Varian atau pilihan harga, keranjang, payment gateway, data per orang atau unggah dokumen dari pembeli, kategori layanan, laporan atau KPI layanan, diskon atau kode promo.

## Utang teknis

- Modul lain masih membaca tabel `pesanan_layanan` langsung, melanggar aturan modul tidak query tabel modul lain: `internal/agen/portal_app.go`, `internal/komisi/saldo.go`, `internal/media/handler.go`, dan `internal/media/ownership.go`. Belum bisa diganti panggilan ke paket `layanan` karena `layanan` mengimpor `komisi` dan `media` (siklus import). Perbaikan: pindahkan query itu ke fungsi di `layanan` yang dipanggil lewat interface, atau balik arah dependensinya. Dikerjakan terpisah.
- Sebaliknya `internal/layanan` membaca `brands`, `customer_accounts`, dan `admin_users` lewat JOIN untuk nama tampilan. Ditangani bersama poin di atas.

## Urutan pengerjaan

1. **PR ERP**: migrasi (nomor berikutnya saat dikerjakan), modul `internal/layanan`, API, dashboard, ganti label "Biaya tambahan", worker batal otomatis 24 jam.
2. **PR web**: katalog, checkout, Pesanan Layanan, noindex untuk layanan tersembunyi.
3. **PR app**: Beranda, katalog, checkout, Pesanan Layanan, universal link.

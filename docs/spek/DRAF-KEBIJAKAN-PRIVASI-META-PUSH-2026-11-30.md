# Draf tambahan Kebijakan Privasi: personalisasi (Meta) dan notifikasi

Status: **draf untuk ditinjau tim legal**, belum tayang. Teks resmi Kebijakan Privasi diisi lewat CMS web per brand
(halaman `/kebijakan-privasi`), bukan di kode. Bagian di bawah ditambahkan ke teks yang sudah ada, lalu disesuaikan
nama brand. Isi faktualnya mengikuti implementasi per 30 November 2026 (spek `SPEK-META-CAPI-2026-11-28.md` dan
`SPEK-PUSH-NOTIF-APP-2026-11-28.md`); bila implementasi berubah, bagian ini ikut diperbarui.

---

## Personalisasi dan pengukuran iklan

Dengan persetujuan Anda, kami membagikan sebagian data kepada Meta Platforms (Facebook dan Instagram) untuk mengukur
efektivitas iklan kami dan menampilkan informasi yang lebih sesuai untuk Anda.

**Kapan data dibagikan.** Hanya bila Anda memberi persetujuan:
- di website, dengan menyetujui cookie pemasaran pada banner cookie;
- di aplikasi, dengan memilih "Izinkan" pada pilihan Pengalaman yang Lebih Personal. Di iPhone, persetujuan juga
  memerlukan izin pelacakan dari Apple.

Tanpa persetujuan, tidak ada data yang dibagikan kepada Meta, dan seluruh layanan tetap dapat digunakan.

**Peristiwa yang dibagikan.** Pembuatan akun, pengajuan booking, dan pembayaran booking yang telah dikonfirmasi
(termasuk nilai total booking dan paket yang dipilih).

**Data yang dibagikan.**
- Alamat email dan nomor WhatsApp dalam bentuk tersandi satu arah (hash SHA-256), sehingga tidak dikirim dalam
  bentuk yang dapat dibaca langsung.
- Pengenal akun dalam bentuk tersandi.
- Alamat IP dan informasi perangkat atau peramban (user agent).
- Pengenal cookie Meta di website (`_fbp` dan `_fbc`), bila ada.
- Alamat halaman website tempat peristiwa terjadi.

Kami tidak membagikan NIK, data paspor, dokumen, maupun data jamaah lain kepada Meta.

**Penggunaan oleh Meta.** Meta memproses data tersebut sesuai kebijakan datanya sendiri, antara lain untuk
mencocokkan peristiwa dengan akun Meta dan menyusun laporan iklan.

**Menarik persetujuan.** Anda dapat menarik persetujuan kapan saja:
- website: buka pengaturan cookie dan nonaktifkan cookie pemasaran;
- aplikasi: buka Pengaturan, lalu Personalisasi, dan pilih Nanti saja;
- iPhone: matikan izin pelacakan untuk aplikasi di pengaturan iPhone.

Setelah persetujuan ditarik, peristiwa berikutnya tidak lagi dibagikan. Data yang telah diterima Meta sebelumnya
tunduk pada kebijakan Meta.

**Penyimpanan di sistem kami.** Catatan pengiriman ke Meta disimpan paling lama 30 hari untuk keperluan pengiriman
ulang dan pemeriksaan, lalu dihapus.

## Notifikasi aplikasi

Aplikasi dapat mengirim notifikasi tentang booking, pembayaran, dokumen, keberangkatan, pengingat tabungan, dan
pengumuman.

- Untuk mengirim notifikasi, kami menyimpan pengenal notifikasi perangkat Anda yang terkait dengan akun Anda.
  Pengiriman dilakukan melalui layanan notifikasi Expo, Google, dan Apple.
- Di Android, notifikasi aktif setelah Anda mengizinkannya. Di iPhone, notifikasi awalnya dikirim tanpa suara ke
  Pusat Notifikasi; Anda dapat memilih untuk tetap menerimanya atau mematikannya.
- Notifikasi tidak dikirim pada pukul 21.00 sampai 06.00, kecuali pengingat batas waktu hold seat dan pengingat
  tabungan pada jam yang Anda pilih sendiri.
- Anda dapat mematikan notifikasi kapan saja melalui pengaturan perangkat. Pengenal perangkat dihapus saat Anda
  keluar dari akun atau menghapus akun.

---

## Catatan untuk tim legal (tidak ikut ditayangkan)

1. Cocokkan istilah dengan teks Kebijakan Privasi yang sudah ada (pengendali data, dasar pemrosesan menurut UU PDP,
   kontak pengaduan).
2. Pengecualian jam tenang dan penghapusan pengenal perangkat sudah dicocokkan dengan kode per 30 November 2026
   (`internal/notifikasi/push.go`, `perangkat.go`).
3. Teks ini bukan nasihat hukum; tinjauan legal diperlukan sebelum tayang.

# Glosarium Azhan ERP

Istilah domain yang dipakai di kode, dokumen, dan percakapan proyek. Satu istilah satu arti. Rujukan lengkap alur keagenan: `docs/spek/SPEK-KEAGENAN-AKUN-2026-11-03.md`.

## Orang

**Akun**: orang yang punya akun (email + password) dan bisa booking atau memesan. Tabel `customer_accounts`. Disebut juga pemesan.
_Hindari_: user, pelanggan (terlalu umum), jamaah (itu orang lain).

**Jamaah**: orang yang berangkat umroh. Tabel `jamaah`. Bukan "penumpang". Data identitas milik jamaah, bukan milik akun. Banyak akun boleh memasukkan jamaah yang sama; jamaah yang sama dikenali dari NIK. Jamaah belum tentu punya akun.
_Hindari_: peserta, penumpang, pax untuk orang (pax adalah kursi dalam booking).

**Akun pembuat**: akun yang pertama memasukkan seorang jamaah lewat bookingnya. Kolom `jamaah.dibuat_oleh_akun_id`. Hanya akun pembuat yang punya **akses penuh** atas data jamaah itu di portal. Jamaah yang dibuat admin tidak punya akun pembuat. Klaim pembuat gugur bila jamaah dipakai booking pihak lain sebelum akun pembuat punya pembayaran terkonfirmasi.
_Hindari_: pemilik jamaah (data identitas tetap milik jamaah); menyamakan dengan upline jamaah (`jamaah.upline_akun_id`, itu urusan komisi).

**Akses terbatas**: yang didapat akun atas jamaah yang bukan buatannya: nama, NIK tersamar, jenis pax, dan angka kelengkapan. Tidak bisa melihat atau mengubah isian, tidak bisa mengunduh surat, dan hanya bisa mengunggah jenis dokumen yang belum ada berkasnya atau yang ditolak (keputusan 25 November 2026).

**Dokumen wajib**: dokumen jamaah yang harus disetujui admin agar jamaah dihitung lengkap (`shared.DokumenWajibJamaah`). Dewasa: paspor, KTP, pas foto. Bayi: paspor, kartu keluarga, pas foto (keputusan 26 November 2026). Jenis lain (buku nikah, vaksin meningitis, akta lahir) adalah tambahan; akta lahir hanya ada di admin. Status: Menunggu verifikasi, Disetujui, Ditolak; disetujui atau ditolak hanya dari menunggu verifikasi.

**Aktivasi Akun Jamaah**: jamaah yang didaftarkan orang lain membuat akunnya sendiri dengan kode booking dan NIK, lewat layar Daftar. Selalu akun baru: akun yang sudah ada tidak bisa ditautkan ke jamaah, dan akun terdaftar tanpa upline tetap tanpa upline sampai pusat mengubahnya (Ganti Upline). Satu galat generik untuk semua sebab gagal. Upline akun baru adalah upline jamaah. Rute `/api/public/auth/aktivasi`, dinyalakan flag `AKTIVASI_JAMAAH_AKTIF`. Keputusan: `docs/adr/0003-aktivasi-akun-jamaah.md`. Tanpa kode agen atau kode referral: akun dari jamaah tanpa agen lahir tanpa upline, akun dari jamaah terikat agen ber-upline upline jamaah (keputusan 24 November 2026).
_Hindari_: klaim akun, verifikasi jamaah, OTP (tidak dipakai).

**Tautan Jamaah**: ikatan satu akun ke satu jamaah, kolom `customer_accounts.jamaah_id` (unik). Dibuat oleh aktivasi; hanya admin yang melepas (**Lepas Tautan Jamaah**, ditolak untuk akun agen aktif atau nonaktif). Memberi akses terbatas (lihat): label paket, tanggal berangkat, data jamaah, dokumen. Tidak mengubah kunci jamaah atau upline.
_Hindari_: memakai "akun pembuat" untuk tautan; akun pembuat (`dibuat_oleh_akun_id`) dan tautan adalah dua hal berbeda.

**Peran Jamaah**: akun tertaut melihat booking orang lain yang memuat dirinya lewat endpoint booking biasa (`peran: "jamaah"`), utuh termasuk harga dan pembayaran, ditambah pembuat booking dan kontaknya. Boleh bayar; tidak boleh batal; aksi per jamaah hanya atas dirinya. Keputusan: `docs/adr/0005-pandangan-jamaah.md`.

**Agen**: akun yang punya kode referral dan berstatus aktif. Agen tidak harus pernah berangkat umroh. Program keagenan disebut **Syiar**.
_Hindari_: memakai "jamaah" untuk menyebut agen; "agen lama" (tidak ada agen lama, sistem belum deploy).

**Calon agen**: akun yang pengajuannya sedang diproses (status agen `pengajuan`).

**Upline**: agen di atas sebuah akun atau sebuah jamaah. Satu tingkat saja. Kolom `upline_akun_id` di `customer_accounts` dan di `jamaah` (migrasi 172, ADR 0007).
- **Upline akun**: agen yang mengajak akun itu, lewat tautan atau kode referralnya saat akun dibuat, atau agen yang dipasangkan admin. Berlaku untuk semua akun, termasuk akun biasa. Bila akun itu agen, upline-nya menerima **bonus pembinaan** darinya. Override admin memindahkan upline; bonus yang sudah tercatat tidak ditarik kembali. Downline dan Agen Binaan hanya menghitung akun berstatus agen.
- **Upline jamaah**: agen yang closing jamaah itu, menerima **komisi langsung** atas jamaah itu siapa pun yang memesan. Ikatannya diatur aturan **Kunci**.

Contoh: A mengajak B, B closing C. B upline jamaah C (komisi langsung), A upline akun B (bonus pembinaan). Setelah B dipindah ke bawah D, closing berikutnya memberi bonus pembinaan ke D; bonus A dari C tetap milik A.
_Hindari_: direkrut oleh, agen pengikat, perekrut, pengajak, pemilik kunci, agen pemilik jamaah.

**PIC**: pemesan yang ikut berangkat dalam satu booking, dicocokkan lewat NIK dan nama seperti jamaah lain.

## Pengguna dashboard

**Pengguna**: orang yang login ke dashboard ERP. Tabel `admin_users`. Bukan akun (itu pelanggan) dan bukan agen.
_Hindari_: admin (untuk semua pengguna), pegawai, user.

**Super Admin**: jenis akses pengguna yang memegang semua izin. Hanya untuk pengguna Holding. Sistem selalu punya minimal satu yang aktif.

**Tim**: jenis akses pengguna yang izinnya dicentang per pengguna di form Pengguna. Bukan role, bukan divisi.
_Hindari_: role, jabatan, divisi, struktur organisasi (semuanya dihapus 25 November 2026).

**Izin**: kode di tabel `permissions` yang menjaga route (`RequirePermission`). Tim memegangnya lewat `user_permissions`. Izin baru tidak otomatis diberikan ke Tim. Spek: `docs/spek/SPEK-AKSES-PENGGUNA-2026-11-25.md`.

**Templat akses**: pengisi cepat centang izin di form Pengguna (Admin Brand, Keuangan, Konten). Tidak tersimpan pada pengguna dan tidak mengikat.

## Pemesanan

**Booking**: pemesanan satu jadwal untuk satu atau beberapa pax. Ada dua jalur: didaftarkan agen di portal agen, atau mandiri di web publik lewat link ref.

**Pax**: satu kursi dalam booking (`booking_pax`). Jenis: reguler atau bayi (infant).
**Pax DP+**: pax aktif di booking berstatus dp, booking_seat, atau lunas. Satuan KPI marketing di Dashboard Utama (keputusan 12 November 2026): pax per channel dan grafik Pax DP+. Pax per channel membagi pax DP+ menjadi "dari agen" (jamaah terikat agen) dan "tanpa agen" (`tanpa_agen`, keadaan normal jamaah web tanpa referral). Seat terisi hanya menghitung pax DP+ reguler, karena infant tidak memakai seat.
**Tahapan umroh**: status pekerjaan travel per jamaah yang dilihat jamaah, agen, dan admin (Detail Booking), urut Perlengkapan, Paspor, SISKOPATUH, Visa, Tiket (internal/tahapan). Perlengkapan tidak berlaku untuk infant; paspor selesai saat dokumen disetujui. Vaksin, hotel, land arrangement, dan manasik bukan tahapan (keputusan 24 November 2026).
**Siap berangkat**: semua tahapan umroh setiap pax aktif selesai, termasuk tiket booking.
**Retur perlengkapan**: stok brand bertambah kembali karena penyerahan dibatalkan. Saat pax atau seluruh booking batal, perlengkapan yang sudah diserahkan kembali ke stok hanya bila booking masih baru atau draft; pada booking dp atau lunas perlengkapan dianggap dibawa jamaah (keputusan 25 November 2026). Item perlengkapan yang punya riwayat stok tidak bisa dihapus.

**Total tagihan**: `bookings.total_harga` = jumlah harga pax + biaya tambahan − diskon, minimal di atas Rp 0 dan tidak di bawah pembayaran terkonfirmasi.
**Biaya tambahan**: biaya yang diinput admin ke satu booking, misalnya kereta cepat (`booking_layanan`). Nama teks bebas dan nominal total untuk booking itu; menambah total tagihan, tidak menambah DP wajib maupun komisi. Kebalikan diskon. Nama UI sebelum 5 Desember 2026: layanan tambahan.
_Hindari_: add-on (nama fitur lama yang dihapus di migrasi 086), layanan tambahan (nama itu sekarang milik Layanan).

**Layanan**: produk Azhan selain paket umroh, misalnya visa, badal, city tour, atau videografer (`layanan`). Satu harga, stok opsional, satu kolom catatan; dijual per brand (spek `docs/spek/SPEK-LAYANAN-2026-12-05.md`).
**Pesanan layanan**: satu transaksi pembelian satu layanan (`pesanan_layanan`), ID `{KODE BRAND}-L{YYMM}{urut}`. Status menunggu pembayaran, diproses, selesai, batal. "Pesanan" hanya untuk layanan; transaksi paket umroh tetap booking.

**Kuota seat**: jumlah seat yang dijual untuk satu jadwal (`schedules.seat_total`). Padanan "block seat" atau allotment yang travel pesan dari maskapai.

**Sisa seat**: kuota seat dikurangi seat yang sedang di-hold (`schedules.seat_sisa`).

**Hold seat**: seat sebuah booking sudah mengurangi sisa seat jadwal, sehingga tidak bisa dijual ke booking lain (`bookings.is_seat_blocked`). Yang memakai seat hanya pax reguler; bayi tidak.
_Hindari_: block seat, blokir seat, kunci seat (block seat di industri berarti kuota dari maskapai; "kunci" dipakai untuk kunci baris database).

**Batas waktu hold**: saat hold seat berakhir bila booking belum dibayar (`bookings.seat_hold_expires_at`). Booking dari web dan agen: 24 jam. Kosong berarti hold tetap.

**Seat terkonfirmasi**: hold seat pada booking yang sudah dibayar (status dp, booking_seat, atau lunas). Tanpa batas waktu, dan tidak bisa dilepas lewat tombol; hanya lepas bila booking atau pax dibatalkan.

**Lepas seat**: seat dikembalikan ke sisa seat jadwal. Terjadi saat booking atau pax dibatalkan, saat batas waktu hold lewat, atau lewat tombol Lepas Seat pada booking yang belum dibayar.

**Lunas**: status booking yang memicu pencatatan komisi pelunasan dan bonus pembinaan. Keduanya mengikuti lunas terakhir: booking yang turun dari lunas membatalkannya, dan keduanya dihitung ulang saat booking lunas lagi. Komisi langsung mengikuti DP (ADR 0008).

**Komisi batal**: baris komisi yang ditandai batal: komisi pelunasan dan bonus pembinaan saat bookingnya turun dari lunas, komisi langsung saat terbayar turun di bawah DP (void atau tolak pembayaran). Tidak dihapus dan tidak dihitung di saldo, total, maupun peringkat.

**Jadwal**: keberangkatan paket pada tanggal tertentu (`schedules`). Sumber nominal komisi.

## Keagenan

**Kode referral**: kode unik agen, dibagikan sebagai `?ref=KODE`. Disimpan di cookie `azhan_ref` (90 hari, klik terakhir menimpa).

**Pengikatan akun**: pencatatan upline akun saat akun dibuat, dari cookie referral. Setelah akun ada, cookie diabaikan. Akun tanpa agen tetap tanpa agen kecuali admin memasangkannya.

**Kunci (kaitan)**: ikatan jamaah ke agen yang pertama membawanya. Seumur hidup. Hanya override admin yang memindahkan. Status `jamaah.kaitan_status`: `terikat_agen` atau `tanpa_agen` (`belum_ditentukan` digabung ke `tanpa_agen`, migrasi 158). Hanya jamaah baru yang terikat otomatis: `tanpa_agen`, kaitan belum pernah ditetapkan, dan belum ikut booking non-draft lain. Jamaah `tanpa_agen` lama hanya dikaitkan admin; pengaitan itu berlaku ke depan untuk komisi (booking yang sudah pernah lunas sebelumnya tetap tanpa komisi). (Keputusan 24 November 2026.) Upline jamaah menerima komisi atas jamaah itu siapa pun yang memesan. Pengecualian (keputusan 12 November 2026): saat admin mengganti upline sebuah akun, jamaah yang booking pertamanya dibuat akun itu dan masih terikat ke upline lama ikut pindah ke upline baru (atau jadi tanpa agen bila upline dilepas). Komisi yang sudah tercatat tetap milik agen lama; kaitan yang dipilih admin per jamaah (jalur3) tidak ikut.

**Klaim agen**: agen yang membawa booking berisi jamaah `tanpa_agen` lama, yang tidak terikat otomatis (`bookings.agen_klaim_akun_id`): akun agen yang memesan di portal agen atau upline akun pemesan web. Booking admin tidak mencatat klaim, begitu pula pax diri agen. Tampil sebagai "Referral" di Detail Booking dengan tautan "Kaitkan ke agen"; admin yang memutuskan.

**Override admin**: pemindahan kunci jamaah atau pemasangan upline akun oleh Admin Master (izin `agen.kaitan.edit`), lewat modal "Ganti agen" di detail Jamaah dan "Ganti upline" di detail Akun. Halaman terpisah `/komisi/ganti-kaitan` (layar C4) sudah dihapus.

**Saya sendiri**: pemesan agen aktif yang ikut berangkat (`pemesan_tidak_ikut` salah), di jalur booking mana pun. Jamaah pertama = diri agen, NIK dari profil agen, ditandai `saya_sendiri_akun_id`. Agen tidak mendapat komisi dari booking dirinya sendiri, komisinya mengalir ke upline agen. Mode agen mengikuti status akun pemesan, bukan endpoint (ADR 0002).

**Diri agen**: pax yang ditandai `saya_sendiri_akun_id` atau jamaahnya tertaut ke akun agen. NIK sama dengan `nik_agen` bukan penentu lagi (ADR 0004). Komisi langsungnya ke upline jamaah bila jamaah terikat ke agen lain, selain itu ke upline akun, termasuk bila jamaahnya `tanpa_agen`. Pax bukan diri yang `tanpa_agen` tanpa komisi. Pendaftaran Ahmad oleh Ibrahim tetap ke Ibrahim walau Ahmad menjadi agen.

**Akun jamaah**: akun yang bebas biaya agen dan aktif otomatis saat mengajukan: punya booking sendiri dp/lunas, atau tertaut ke jamaah `terikat_agen` yang upline akunnya sama dengan upline jamaah dan memuat booking dp/lunas. Jamaah `tanpa_agen` lewat persetujuan admin. `nik_agen` akun tertaut = NIK jamaah tertaut.

**Komisi langsung**: nominal flat per pax berangkat untuk upline jamaah, tercatat saat booking pertama kali mencapai DP dengan penerima saat itu dan langsung bisa dicairkan (ADR 0008). Tetap saat booking batal.

**Bonus pembinaan**: nominal flat per pax berangkat untuk upline dari penerima komisi pelunasan, tercatat saat lunas, bisa dicairkan H+3 berangkat.

**Komisi bawaan brand**: nominal komisi langsung dan bonus pembinaan yang diatur per brand. Berlaku untuk paket tanpa kategori atau yang kategorinya tidak mengisi nominal. Bawaan kosong berarti brand belum ikut program agen.

**Nominal efektif komisi**: nominal yang benar-benar dipakai sebuah paket: nilai kategori paket bila diisi (0 berarti sengaja tanpa komisi), selain itu komisi bawaan brand. Tidak ada nominal per paket (migrasi 170).

**Snapshot komisi**: salinan nominal efektif komisi ke booking saat booking dibuat. Perubahan kategori atau bawaan brand tidak memengaruhi booking lama.

**DP minimal paket**: DP per jamaah dewasa yang berlaku untuk sebuah paket: DP kategori paket bila diisi, selain itu DP brand. Dibekukan ke booking saat booking dibuat (`dp_per_pax`). Spek: `docs/spek/SPEK-DP-KOMISI-KATEGORI-2026-12-02.md`.

**Booking Seat**: tahap pembayaran antara DP dan lunas: terbayar minimal nominal Booking Seat per pax (awal Rp 5.000.000), paling lambat H-60; status booking `booking_seat`. Nama tahap pembayaran, bukan hold seat. Self-booking yang lewat tenggatnya dibatalkan otomatis; booking admin masuk antrean lonceng "lewat tenggat bayar". Booking yang dibuat sesudah H-60 wajib Booking Seat di pembayaran pertama, sesudah H-30 wajib lunas. Dibangun 4 Desember 2026 (ADR 0008, `docs/spek/SPEK-SKEMA-DP-KOMISI-2026-12-03.md`). Skema yang sama: DP minimal Rp 1.500.000 per pax, pelunasan paling lambat H-30.

**Komisi pelunasan**: nominal flat per pax untuk upline jamaah saat booking lunas (jenis `pelunasan`), bisa dicairkan H+3 berangkat, batal bila booking turun dari lunas. Dibangun 4 Desember 2026 (ADR 0008).

**Saldo tersedia / tertahan**: komisi aktif yang sudah / belum lewat 3 hari kalender dari tanggal berangkat jadwalnya. Saldo tersedia dikurangi pencairan dan boleh negatif.

**Ujroh**: istilah untuk komisi agen di sisi pengguna.

**Keputusan admin**: satu aksi di kartu pengajuan (B1): setujui, bebaskan biaya, minta unggah ulang, tolak, atau setujui dengan bayar menyusul.

**Menu Jamaah**: menu daftar orang di portal akun web dan app, satu nama untuk semua peran. Akun biasa: jamaah yang ia daftarkan, untuk melengkapi data. Agen aktif: segmen Jamaah (booking buatan agen termasuk yang belum DP, jamaah terikat mulai DP, agen sendiri berlencana "Anda") dan segmen Prospek; saringan Semua / Perlu tindakan / Lunas / Berangkat. Daftar transaksi bernama menu **Booking**. Spek: `docs/spek/SPEK-MENU-JAMAAH-ISTILAH-2026-11-25.md`.
_Hindari_: Data Jamaah, Jamaah Saya, Booking Saya, Perjalanan (untuk daftar booking).

**Prospek**: akun yang daftar lewat tautan agen (upline = agen itu) dan belum sampai DP, dalam tiga tahap: belum booking, belum DP (hold berjalan), expired (hold habis; label "Kuota penuh" / "Pendaftaran tutup" bila tidak bisa lanjut DP). Tampil di segmen Prospek pada menu Jamaah agen; agen hanya bisa chat WhatsApp akun pemesan. Booking buatan agen sendiri bukan prospek. Keluar dari daftar saat DP, batal, atau 30 hari tanpa kabar. Tidak masuk komisi, peringkat, atau KPI. Spek: `docs/spek/SPEK-PROSPEK-AGEN-2026-11-25.md`.
_Hindari_: lead, calon jamaah (untuk daftar ini).

## Tabungan Umroh

**Target Tabungan**: catatan pribadi calon jamaah tentang berapa yang ingin dikumpulkan untuk umroh, berikut bulan berangkat dan DP minimal. Satu per akun. Tabel `tabungan_target`. Hana tidak menyimpan uang; ini hanya catatan.
_Hindari_: saldo, rekening tabungan, tabungan di Hana, cicilan.

**Catatan Tabungan**: satu baris angka yang diisi akun saat menyisihkan uang, dengan tanggal. Tabel `tabungan_catatan`. Mengganti target tidak menghapusnya; menghapus target menghapus semuanya.
_Hindari_: setor, titip, deposit.

## Dinonaktifkan di tahap awal

**Cashback** dan **komisi repeat order** (pemisahan 50/50). Booking ulang dihitung seperti booking biasa. Kodenya tetap ada, dimatikan lewat flag.

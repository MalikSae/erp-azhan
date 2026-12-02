# Spek: DP dan komisi per kategori paket (2026-12-02)

Status: disepakati dan dibangun 2026-12-02 (branch `dp-komisi-kategori`). Menggantikan pola "bawaan brand + override paket" dari audit menu Paket 10 November 2026 (T-01) dan toggle "DP dan komisi khusus" di form paket (17 November 2026).

## Masalah

DP minimal dan komisi agen diatur satu per satu di tiap paket. Paket dalam satu kategori selalu memakai nilai yang sama, jadi admin mengulang isian yang sama dan bisa salah isi.

## Keputusan

- **Sumber nilai**: kategori paket, lalu bawaan brand. Tidak ada lagi isian DP atau komisi di paket.
  - DP = `COALESCE(package_categories.minimal_dp, brands.minimal_dp, 0)`
  - Komisi langsung = `COALESCE(package_categories.nominal_komisi_langsung, NULLIF(brands.ujroh_closing, 0))`
  - Bonus pembinaan = `COALESCE(package_categories.nominal_bonus_pembinaan, NULLIF(brands.ujroh_pembinaan, 0))`
- **Isian kategori**: Minimal DP, Komisi agen, Bonus pembinaan upline. Satu nilai per kategori untuk semua brand. Kosong = ikut bawaan brand, 0 = sengaja tanpa komisi. Paket yang butuh nilai lain dipindah ke kategori lain.
- **Paket tanpa kategori**: tetap boleh; nilainya bawaan brand.
- **Perubahan nilai kategori**: hanya berlaku untuk booking baru. Booking lama memakai snapshot (`bookings.dp_per_pax`, `booking_checkout.dp_per_pax`, `snapshot_komisi_*`).
- **Batas DP**: DP tidak boleh melebihi harga kamar termurah.
  - Simpan kategori ditolak (409) bila DP-nya melebihi kamar termurah salah satu paket kategori itu.
  - Simpan paket ditolak (400) bila harga kamarnya di bawah DP yang berlaku.
  - Ubah DP brand tetap dicek terhadap paket yang DP-nya ikut brand.
- **Log**: setiap perubahan DP atau komisi kategori tercatat di `package_category_ketentuan_log` (nilai lama dan baru, admin, waktu), sama seperti `brand_komisi_log`.
- **Kategori dihapus**: hanya bisa bila tidak dipakai paket (aturan lama). **Kategori nonaktif**: nilainya tetap berlaku untuk paket yang memakainya.
- **Hak ubah**: sama dengan hak ubah kategori (`masterdata.edit`). Admin brand hanya bisa mengubah kategori yang khusus milik brand-nya.

## Skema (migrasi 170)

- `package_categories`: tambah `minimal_dp DOUBLE NULL`, `nominal_komisi_langsung DECIMAL(12,0) NULL`, `nominal_bonus_pembinaan DECIMAL(12,0) NULL`.
- Tabel baru `package_category_ketentuan_log`.
- `schedules`: hapus `minimal_dp`, `nominal_komisi_langsung`, `nominal_bonus_pembinaan` tanpa memindahkan data (belum rilis, data dev dummy).

## Kontrak API

- Admin `GET/POST/PUT /api/admin/categories[/{id}]`: membawa `minimal_dp`, `nominal_komisi_langsung`, `nominal_bonus_pembinaan` (tidak dikirim bila kosong). PUT mengganti ketiganya; kosong = `null`.
- Admin `GET /api/admin/schedules/{id}`: `minimal_dp`, `nominal_komisi_langsung`, `nominal_bonus_pembinaan` kini berisi nilai kategori (baca saja). Tambah `effective_komisi_langsung` dan `effective_bonus_pembinaan`. Body simpan paket tidak lagi membaca ketiga field itu.
- Publik (`/api/schedules`, `/api/public/v1/packages`): nama dan bentuk field tetap. `minimal_dp` berisi DP kategori sebelum ikut brand; `effective_minimal_dp` tidak berubah. `GET /api/public/categories` tidak membawa DP maupun komisi.
- Portal agen (`/api/portal/agen/komisi-paket`, `/api/public/v1/agen/ujroh`): bentuk tetap, nilai dari rumus baru.

## Tampilan

- Form Kategori: bagian "DP dan komisi" dengan tiga isian, placeholder "Ikut brand".
- Form Paket dan Detail Paket: satu baris baca saja di bawah harga, misalnya `DP Rp 5.000.000 · Komisi agen Rp 750.000 · Bonus upline tidak ada · dari kategori Reguler`. Sumber: `dari kategori X`, `bawaan brand`, atau `kategori X dan bawaan brand`.
- CMS azhan-booking: label "DP minimal diatur di kategori".
- App tidak berubah.

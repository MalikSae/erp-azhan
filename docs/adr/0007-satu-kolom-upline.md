# 0007. Satu kolom upline untuk akun dan jamaah

Tanggal: 3 Desember 2026
Status: diterima. Migrasi 172. Murni ganti nama: perilaku komisi tidak berubah.

## Konteks

`customer_accounts` menyimpan upline di dua kolom: `direkrut_oleh_akun_id` (diisi sejak akun dibuat, dari referral atau aktivasi) dan `upline_akun_id` (disalin dari kolom pertama saat pengajuan agen disetujui). Bonus pembinaan dan daftar binaan membaca `upline_akun_id`; self-booking akun biasa, prospek, dan notifikasi membaca `direkrut_oleh_akun_id`. Admin mengubah keduanya bersamaan untuk akun agen, jadi nilainya selalu sama, tetapi kode baru yang mengubah satu kolom saja bisa membelokkan bonus pembinaan.

`jamaah.direkrut_oleh_akun_id` menyimpan agen yang closing jamaah (penerima komisi langsung). Pemilik proyek menyebut agen itu **upline jamaah**: upline berlaku untuk akun maupun jamaah.

## Keputusan

1. `customer_accounts` hanya punya `upline_akun_id`, terisi untuk semua akun. `direkrut_oleh_akun_id` dihapus. Saat penyatuan, akun agen mempertahankan `upline_akun_id` (kosong: pakai nilai lama), akun lain memakai `direkrut_oleh_akun_id`.
2. `jamaah.direkrut_oleh_akun_id` diganti nama menjadi `jamaah.upline_akun_id`.
3. Kolom log `direkrut_oleh_akun_id_lama/baru` di `jamaah_kaitan_log` dan `akun_kaitan_log` menjadi `upline_akun_id_lama/baru`. `akun_kaitan_log.upline_diubah` dihapus karena tinggal satu kolom.
4. Field JSON `direkrut_oleh_akun_id` dan `direkrut_oleh_nama` menjadi `upline_akun_id` dan `upline_nama`. Respons kaitan akun hanya mengirim `upline_*` (tanpa `agen_id`/`agen_nama`). Web publik dan app tidak memakai field ini.
5. Karena akun biasa kini punya `upline_akun_id`, query downline dan Agen Binaan wajib menyaring `status_agen IN ('aktif','nonaktif')`.

## Konsekuensi

- Penerima komisi tetap: komisi langsung ke upline jamaah, bonus pembinaan ke upline akun dari upline jamaah, ditentukan saat lunas. Tes `TestUplinePindahPembinaanIkutUplineBaru` menjaga skenario A mengajak B, B pindah ke D.
- Tidak disentuh: nilai `kaitan_sumber` (`jalur1`–`jalur3`, `ikut_pic`), `kaitan_status`, teks UI ("Ganti agen", kolom "Agen"), spek dan arsip lama.
- Migrasi 172 wajib dijalankan saat rilis, setelah 171.

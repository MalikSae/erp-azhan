# Deploy production

Cara merilis ERP dan web Hana ke server production. Catatan konfigurasi fitur (aktivasi akun jamaah dan lain-lain) ada di `docs/deploy.md`. Panduan deploy web publik per brand ada di repo `azhan-booking`, `docs/deploy.md`.

Repo ini publik: alamat server, password, dan isi `.env` tidak ditulis di sini.

## Gambaran server

Satu VPS aaPanel (Ubuntu 22, Nginx) yang juga melayani situs lain: crm.azhan.id, athia.azhan.id, azhan.id, mysba.id. Jangan ubah konfigurasi global Nginx, MariaDB, atau Node milik situs itu.

| Bagian | Domain | Jalan sebagai | Lokasi |
|---|---|---|---|
| API ERP | api.azhan.id | systemd `erp-api`, user `www`, 127.0.0.1:9090 | `/www/wwwroot/api.azhan.id` (`bin/erp-api`, `.env`, `uploads` → `/www/erp-data/uploads`) |
| Dashboard ERP | office.azhan.id | situs statis aaPanel | `/www/wwwroot/office.azhan.id` |
| Web Hana | hanatours.co.id, www (dialihkan), cms.hanatours.co.id | aaPanel Node.js Project `hanatours`, user `www`, port 3100, Node 22 | `/www/wwwroot/hanatours.co.id` (`.env.local`), media CMS `/www/hana-data/cms-media` |
| Database | - | Docker `erp-mysql` (MySQL 8.4), 127.0.0.1:3307 | volume `/www/erp-data/mysql`, database `erp_azhan` dan `azhan_cms_hana` |

MariaDB bawaan aaPanel tetap dipakai situs lain. ERP dan CMS memakai MySQL 8.4 di Docker.

Semua domain lewat Cloudflare (proxied). api.azhan.id dan hanatours.co.id memakai sertifikat Let's Encrypt dari aaPanel. office.azhan.id memakai Cloudflare Origin Certificate.

Rahasia di server, semuanya mode 600 atau 640 dan tidak pernah disalin ke laptop:

- `~deploy/.erp-secrets/mysql.env`: password root MySQL, user `erp_app`, dan user `cms_hana`.
- `/www/wwwroot/api.azhan.id/.env`: konfigurasi API, termasuk `JWT_SECRET`.
- `/www/wwwroot/hanatours.co.id/.env.local`: konfigurasi web Hana, termasuk `CMS_SYNC_KEY`.

## Akses

- SSH sebagai `deploy` dengan kunci. Login password ditolak.
- `deploy` boleh menjalankan `sudo systemctl restart|status|is-active erp-api` tanpa password. Perintah sudo lain butuh password `deploy`, yang hanya dipegang pemilik server.
- `deploy` termasuk grup `docker` dan `www`.
- **Fail2Ban memblokir IP yang membuka banyak koneksi SSH beruntun.** Blokir ini juga menutup panel aaPanel dan situs DNS-only bagi IP itu. Gabungkan perintah dalam satu sesi SSH. `scripts/deploy-production.ps1` sudah dibuat begitu.
- Port yang terbuka ke internet hanya 22, 80, 443, dan 8888 (panel). Port aplikasi dan database hanya bisa dijangkau dari dalam server.

## Rilis rutin

Rilis selalu dari `origin/main`. Gabungkan PR `dev-malik` ke `main` lebih dulu.

```powershell
$env:ERP_PROD_SSH = "deploy@<ip-server>"
.\scripts\deploy-production.ps1 -Bagian api,office
.\scripts\deploy-production.ps1 -Bagian hana
```

Skrip membangun di laptop, mengirim satu berkas, lalu menjalankan `scripts/production/*.sh` di server.

| Bagian | Di laptop | Di server |
|---|---|---|
| `api` | `go build` (linux/amd64) `erp-api` dan `migrate` dari worktree `origin/main` | `rilis-api.sh`: migrasi baru, ganti binary, restart, cek `/api/health`. Bila health gagal, binary lama dipasang lagi |
| `office` | `npm ci` dan `npm run build:master` dengan `VITE_API_BASE_URL=https://api.azhan.id` | `rilis-office.sh`: salin aset, `index.html` terakhir. Aset lama dihapus setelah 7 hari |
| `hana` | `git archive origin/main` repo `azhan-booking` (default `..\azhan-booking`) | `rilis-hana.sh`: `npm ci`, migrasi CMS, `next build` di folder terpisah, lalu disalin ke folder aplikasi dengan `rsync` |

Web Hana dibangun di server karena build membaca ERP dan database CMS, dan `sharp` butuh binari Linux.

Setelah rilis `hana`, restart project di **aaPanel > Website > Node.js Project > hanatours > Modify > Service status > Restart**. User `deploy` tidak bisa me-restart proses milik `www`. Jangan klik tulisan "Running" di daftar project: itu menghentikan project.

Project `hanatours` memakai Run opt **Custom command** `npm run start -- -p 3100` dan Boot dicentang. Jangan kembali ke pilihan `start [next start]`: saat restart, aaPanel menulis ulang skrip start tanpa port, sehingga Next mencoba port 3000 yang sudah dipakai project lain dan gagal menyala (2026-12-01, situs 502 sekitar 5 menit). Jangan tambahkan `-H 127.0.0.1`: rewrite internal host `cms.` jadi dianggap alamat luar dan CMS menjawab 500. Port 3100 tetap tertutup dari luar oleh firewall.

Urutan bila ada migrasi ERP yang dibutuhkan web Hana: `api` dulu, baru `hana`.

### Migrasi ERP

`migrations/run.go` menjalankan satu file dan tidak mencatat apa pun. Karena itu `rilis-api.sh` mencatat file yang sudah jalan di `~deploy/.erp-migrasi-terpasang.txt`, satu nama per baris, dan hanya menjalankan file yang belum tercatat, urut nama.

- Migrasi yang gagal menghentikan rilis sebelum binary diganti. Migrasi yang sudah jalan tidak dibatalkan.
- Menambah file migrasi lama dengan nomor yang sudah lewat tetap dijalankan, karena pencocokan memakai nama file, bukan nomor.
- Jangan ubah isi file migrasi yang sudah tercatat. Buat file baru.

### Cek setelah rilis

```powershell
curl.exe -s https://api.azhan.id/api/health
curl.exe -sI https://office.azhan.id/ | Select-String "^HTTP"
curl.exe -sI https://hanatours.co.id/ | Select-String "^HTTP|X-Robots"
curl.exe -sI https://cms.hanatours.co.id/ | Select-String "^HTTP|location"
```

Harapan: health `{"status":"ok","database":"connected"}`, office 200, Hana 200 dengan `X-Robots-Tag: noindex, nofollow`, CMS 307 ke `/masuk`. Pastikan juga crm.azhan.id, athia.azhan.id, azhan.id, dan mysba.id tetap 200.

## Tugas terjadwal

| Tugas | Jadwal | Tempat |
|---|---|---|
| Backup `erp_azhan`, `azhan_cms_hana` (mysqldump), `/www/erp-data/uploads`, `/www/hana-data/cms-media` | tiap hari 02.00, simpan 14 hari di `/www/backup/erp-production` | aaPanel Cron "Backup ERP production" (root) |
| Sinkronisasi paket ERP ke CMS Hana | tiap 5 menit | crontab `deploy`, `~/cms-sync-hana.sh` (salinan di `scripts/production/`), log `~/cms-sync-hana.log` |

Pulihkan backup database:

```bash
gunzip -c /www/backup/erp-production/<berkas>.sql.gz | docker exec -i -e MYSQL_PWD="<password root>" erp-mysql mysql -uroot erp_azhan
```

## Konfigurasi Nginx web Hana

Disunting di aaPanel > Node.js Project > hanatours > Config. **aaPanel menulis ulang berkas ini setiap kali Project config, domain, atau SSL disimpan**, dan semua suntingan di bawah hilang. Ini terjadi 2026-12-01. Setelah menyimpan pengaturan semacam itu, cek `curl.exe -sI https://www.hanatours.co.id/` (harus 301) dan header `X-Robots-Tag` di `https://hanatours.co.id/`, lalu pasang ulang bila hilang.

- `set_real_ip_from` rentang IP Cloudflare dan `real_ip_header CF-Connecting-IP`, sehingga `$remote_addr` berisi IP pengunjung.
- `proxy_set_header X-Forwarded-For $remote_addr`, `X-Real-IP $remote_addr`, `X-Forwarded-Host $host`, `X-Forwarded-Proto $scheme` (menimpa nilai dari klien).
- `www.hanatours.co.id` dialihkan 301 ke `https://hanatours.co.id`.
- `add_header X-Robots-Tag "noindex, nofollow" always;` di `location /`. **Hapus baris ini saat situs siap diindeks** (lihat bagian 8 panduan deploy `azhan-booking`).
- `location /.well-known/acme-challenge/` saja yang dilayani dari disk. Path `/.well-known/` lain (universal link app) dijawab aplikasi.
- `client_max_body_size 4m` untuk semua host di situs ini (unggahan media CMS).

Blok yang disisipkan tepat sebelum `#SSL-START`:

```nginx
    # IP asli pengunjung dari Cloudflare (daftar terbaru: https://www.cloudflare.com/ips/)
    set_real_ip_from 173.245.48.0/20;
    set_real_ip_from 103.21.244.0/22;
    set_real_ip_from 103.22.200.0/22;
    set_real_ip_from 103.31.4.0/22;
    set_real_ip_from 141.101.64.0/18;
    set_real_ip_from 108.162.192.0/18;
    set_real_ip_from 190.93.240.0/20;
    set_real_ip_from 188.114.96.0/20;
    set_real_ip_from 197.234.240.0/22;
    set_real_ip_from 198.41.128.0/17;
    set_real_ip_from 162.158.0.0/15;
    set_real_ip_from 104.16.0.0/13;
    set_real_ip_from 104.24.0.0/14;
    set_real_ip_from 172.64.0.0/13;
    set_real_ip_from 131.0.72.0/22;
    set_real_ip_from 2400:cb00::/32;
    set_real_ip_from 2606:4700::/32;
    set_real_ip_from 2803:f800::/32;
    set_real_ip_from 2405:b500::/32;
    set_real_ip_from 2405:8100::/32;
    set_real_ip_from 2a06:98c0::/29;
    set_real_ip_from 2c0f:f248::/32;
    real_ip_header CF-Connecting-IP;

    client_max_body_size 4m;

    if ($host = www.hanatours.co.id) {
        return 301 https://hanatours.co.id$request_uri;
    }
```

Di dalam `location / { ... }`: ganti `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;` dengan tiga baris `X-Forwarded-For $remote_addr`, `X-Forwarded-Host $host`, `X-Forwarded-Proto $scheme`. Setelah `add_header X-Cache ...;` tambahkan `add_header X-Robots-Tag "noindex, nofollow" always;` dan `add_header Strict-Transport-Security "max-age=31536000" always;`. Terakhir, ganti `location /.well-known/ {` menjadi `location /.well-known/acme-challenge/ {`.

## Pemasangan pertama (sudah dilakukan 2026-11-30 dan 2026-12-01)

Ringkasan untuk server baru. Langkah dengan `sudo` dijalankan pemilik server.

1. **MySQL Docker.** Buat `~deploy/.erp-secrets/mysql.env` (password acak dengan `openssl rand -hex 24`), lalu:

   ```bash
   docker run -d --name erp-mysql --restart unless-stopped -p 127.0.0.1:3307:3306 \
     -v /www/erp-data/mysql:/var/lib/mysql --env-file ~/.erp-secrets/mysql.env --memory=768m \
     mysql:8.4 --character-set-server=utf8mb4 --collation-server=utf8mb4_unicode_ci \
     --innodb-buffer-pool-size=256M --performance-schema=OFF --max-connections=100 --skip-name-resolve
   ```

   Buat database `erp_azhan` (user `erp_app`, semua hak) dan `azhan_cms_hana` (user `cms_hana`: SELECT, INSERT, UPDATE, DELETE, CREATE, ALTER, INDEX, DROP, **REFERENCES**). Tanpa REFERENCES, migrasi CMS gagal di MySQL 8 karena tabelnya memakai foreign key.

2. **API.** Buat folder `/www/wwwroot/api.azhan.id` (deploy:www, 2750) dan `/www/erp-data/uploads` (www:www, 2770), tulis `.env` (deploy:www, 640), unit systemd `erp-api` (User=www, `EnvironmentFile=.env`), dan sudoers terbatas di atas. Jalankan semua migrasi berurutan, lalu tulis daftar namanya ke `~deploy/.erp-migrasi-terpasang.txt`. Buat Super Admin dengan `seed-admin`; pemilik server mengetik password sendiri. Isi `.env` mengikuti `.env.example`, dengan `APP_BIND_HOST=127.0.0.1`, `DB_PORT=3307`, dan `CORS_ALLOWED_ORIGINS` berisi office, hanatours, www, dan cms.
3. **Reverse proxy api.azhan.id.** aaPanel Proxy Project ke `http://127.0.0.1:9090` dengan SSL Let's Encrypt.
4. **office.azhan.id.** Situs statis aaPanel, URL rewrite `location / { try_files $uri $uri/ /index.html; }`. Folder dimiliki deploy:www, 2775.
5. **Web Hana.** Folder `/www/wwwroot/hanatours.co.id` (deploy:www, 2775) dan `/www/hana-data/cms-media` (www:www, 2770). Tulis `.env.local` (group www, 640):
   - `NEXT_PUBLIC_API_BASE_URL=https://api.azhan.id`
   - `API_BASE_URL_INTERNAL=http://127.0.0.1:9090`
   - `SITE_URL=https://hanatours.co.id`
   - `NEXT_PUBLIC_ERP_DASHBOARD_URL=https://office.azhan.id`
   - `CMS_DB_*` ke 127.0.0.1:3307 dengan user `cms_hana`
   - `CMS_BRAND_ID=1`
   - `CMS_SYNC_KEY` acak
   - `CMS_MEDIA_DIR=/www/hana-data/cms-media`

   Rilis `hana` sekali. Buat Node.js Project `hanatours` (run opt `start`, port 3100, user www, Node v22) dengan tiga domain, pasang SSL Let's Encrypt, sunting Nginx seperti bagian di atas, lalu pasang cron sinkronisasi.
6. **Pengamanan.** Login SSH password dimatikan, Fail2Ban aktif, firewall hanya membuka 22, 80, 443, 8888. Port FTP 21 dan phpMyAdmin 887/888 ditutup 2026-12-01.

## Belum selesai

- SMTP di `.env` API masih kosong.
- `seo_tier` kategori paket diisi setelah kategori dibuat (bagian 7b panduan deploy `azhan-booking`).
- Cloudflare SSL/TLS ke Full (strict) diatur pemilik akun Cloudflare.
- Pemantau uptime.

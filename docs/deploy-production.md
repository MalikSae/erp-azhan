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
| Web Alsha | alsha.travel, www (dialihkan), cms.alsha.travel | aaPanel Node.js Project `alsha`, user `www`, port 3101, Node 22 | `/www/wwwroot/alsha.travel` (`.env.local`), media CMS `/www/alsha-data/cms-media` |
| Database | - | Docker `erp-mysql` (MySQL 8.4), 127.0.0.1:3307 | volume `/www/erp-data/mysql`, database `erp_azhan`, `azhan_cms_hana`, dan `azhan_cms_alsha` |

MariaDB bawaan aaPanel tetap dipakai situs lain. ERP dan CMS memakai MySQL 8.4 di Docker.

Semua domain lewat Cloudflare (proxied). api.azhan.id dan hanatours.co.id memakai sertifikat Let's Encrypt dari aaPanel. office.azhan.id memakai Cloudflare Origin Certificate. Mode SSL Cloudflare: `hanatours.co.id` **Full (strict)**, `azhan.id` **Full** (lihat bagian SSL Cloudflare). Zona `azhan.id` dan `hanatours.co.id` berada di akun Cloudflare yang berbeda.

Rahasia di server, semuanya mode 600 atau 640 dan tidak pernah disalin ke laptop:

- `~deploy/.erp-secrets/mysql.env`: password root MySQL, user `erp_app`, dan user `cms_hana`.
- `/www/wwwroot/api.azhan.id/.env`: konfigurasi API, termasuk `JWT_SECRET`.
- `/www/wwwroot/hanatours.co.id/.env.local`: konfigurasi web Hana, termasuk `CMS_SYNC_KEY`.
- `/root/.config/rclone/rclone.conf` dan `/root/erp-offsite/healthcheck.url`: kunci Backblaze B2, kata sandi enkripsi backup (tersamar rclone), dan URL ping healthchecks. Hanya root.

Kata sandi enkripsi backup **juga disimpan pemilik di password manager**. Tanpa kata sandi itu backup di luar server tidak bisa dipulihkan.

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
.\scripts\deploy-production.ps1 -Bagian hana,alsha
```

Skrip membangun di laptop, mengirim satu berkas, lalu menjalankan `scripts/production/*.sh` di server. Unggahan yang ditolak sesaat (scp exit 255) dicoba ulang otomatis sampai tiga kali dengan jeda 20 dan 40 detik; langkah ssh yang menjalankan rilis tidak diulang.

| Bagian | Di laptop | Di server |
|---|---|---|
| `api` | `go build` (linux/amd64) `erp-api` dan `migrate` dari worktree `origin/main` | `rilis-api.sh`: migrasi baru, ganti binary, restart, cek `/api/health`. Bila health gagal, binary lama dipasang lagi |
| `office` | `npm ci` dan `npm run build:master` dengan `VITE_API_BASE_URL=https://api.azhan.id` | `rilis-office.sh`: salin aset, `index.html` terakhir. Aset lama dihapus setelah 7 hari |
| `hana`, `alsha` | `git archive origin/main` repo `azhan-booking` (default `..\azhan-booking`), satu paket per brand | `rilis-web.sh <brand>`: `npm ci`, migrasi CMS, `next build` di folder terpisah, lalu disalin ke folder aplikasi dengan `rsync`. Bila dua brand dirilis bersama, build berjalan berurutan |

Web publik dibangun di server karena build membaca ERP dan database CMS, dan `sharp` butuh binari Linux.

Setelah rilis web, restart project brand itu di **aaPanel > Website > Node.js Project > `hanatours` atau `alsha` > Modify > Service status > Restart**. User `deploy` tidak bisa me-restart proses milik `www`. Jangan klik tulisan "Running" di daftar project: itu menghentikan project.

Project `hanatours` memakai Run opt **Custom command** `npm run start -- -p 3100`, project `alsha` `npm run start -- -p 3101`; keduanya Boot dicentang. Jangan kembali ke pilihan `start [next start]`: saat restart, aaPanel menulis ulang skrip start tanpa port, sehingga Next mencoba port 3000 yang sudah dipakai project lain dan gagal menyala (2026-12-01, situs 502 sekitar 5 menit). Jangan tambahkan `-H 127.0.0.1`: rewrite internal host `cms.` jadi dianggap alamat luar dan CMS menjawab 500. Port 3100 dan 3101 tetap tertutup dari luar oleh firewall.

Urutan bila ada migrasi ERP yang dibutuhkan web publik: `api` dulu, baru `hana`/`alsha`.

### Migrasi ERP

`migrations/run.go` menjalankan satu file dan tidak mencatat apa pun. Karena itu `rilis-api.sh` mencatat file yang sudah jalan di `~deploy/.erp-migrasi-terpasang.txt`, satu nama per baris, dan hanya menjalankan file yang belum tercatat, urut nama.

- Migrasi yang gagal menghentikan rilis sebelum binary diganti. Migrasi yang sudah jalan tidak dibatalkan.
- Menambah file migrasi lama dengan nomor yang sudah lewat tetap dijalankan, karena pencocokan memakai nama file, bukan nomor.
- Jangan ubah isi file migrasi yang sudah tercatat. Buat file baru.

Skrip memantau build web dengan satu koneksi SSH per menit. Bila pemantauan berhenti dengan `Connection reset`, build tetap berjalan di server: tunggu beberapa menit, lalu baca `~/rilis/<brand>.log` sekali (baris `EXIT 0` berarti selesai). Jangan jalankan ulang rilis.

### Cek setelah rilis


```powershell
curl.exe -s https://api.azhan.id/api/health
curl.exe -sI https://office.azhan.id/ | Select-String "^HTTP"
curl.exe -sI https://hanatours.co.id/ | Select-String "^HTTP|X-Robots"
curl.exe -sI https://cms.hanatours.co.id/ | Select-String "^HTTP|location"
curl.exe -sI https://alsha.travel/ | Select-String "^HTTP|X-Robots"
curl.exe -sI https://cms.alsha.travel/ | Select-String "^HTTP|location"
```

Harapan: health `{"status":"ok","database":"connected"}`, office 200, Hana dan Alsha 200 dengan `X-Robots-Tag: noindex, nofollow`, CMS 307 ke `/masuk`. Pastikan juga crm.azhan.id, athia.azhan.id, azhan.id, dan mysba.id tetap 200.

## Tugas terjadwal

| Tugas | Jadwal | Tempat |
|---|---|---|
| Backup `erp_azhan`, `azhan_cms_hana`, `azhan_cms_alsha` (mysqldump), `/www/erp-data/uploads`, `/www/hana-data/cms-media`, `/www/alsha-data/cms-media` (arsip `alsha-cms-media_*.tgz`) | tiap hari 02.00, simpan 14 hari di `/www/backup/erp-production` | aaPanel Cron "Backup ERP production" (root) |
| Kirim backup ke Backblaze B2 (terenkripsi) | tiap hari 02.30 | crontab root, `/root/erp-offsite/kirim-luar.sh` (salinan di `scripts/production/`), log `/root/erp-offsite/kirim-luar.log` |
| Sinkronisasi paket ERP ke CMS Hana dan Alsha | tiap 5 menit | crontab `deploy`, `~/cms-sync-web.sh hana` dan `~/cms-sync-web.sh alsha` (salinan di `scripts/production/`), log `~/cms-sync-<brand>.log` |

Pulihkan backup database dari backup lokal:

```bash
gunzip -c /www/backup/erp-production/<berkas>.sql.gz | docker exec -i -e MYSQL_PWD="<password root>" erp-mysql mysql -uroot erp_azhan
```

## Backup di luar server (Backblaze B2)

Backup lokal hanya ada di VPS yang sama. Salinannya dikirim ke bucket privat Backblaze B2 (paket gratis 10 GB, tanpa kartu kredit). Cloudflare R2 tidak dipakai karena mewajibkan kartu kredit.

- **Enkripsi:** `rclone crypt` di server sebelum diunggah (remote `luarcrypt` di atas remote `luar`). Isi berkas terenkripsi, nama berkas tetap terbaca.
- **Masa simpan:** folder `harian/<tanggal>` 30 hari; salinan tanggal 1 tiap bulan di `bulanan/<bulan>` 12 bulan. `hard_delete` aktif, jadi berkas yang lewat masa simpan benar-benar terhapus.
- **Peringatan:** `kirim-luar.sh` mengirim ping `/start`, sukses, atau `/fail` ke healthchecks.io. Bila satu malam tidak ada ping sukses, healthchecks mengirim email. Skrip juga gagal bila backup lokal hari itu kurang dari 3 berkas.
- **Application key B2:** hanya untuk satu bucket, akses Read and Write.
- **Belum ikut:** database CRM (beda akun Cloudflare, ditunda).

Pemasangan (sekali, sebagai pemilik server):

```bash
sudo apt install -y rclone
sudo bash ~/pasang-backup-luar.sh
```

Skrip menanyakan nama bucket, keyID, applicationKey, kata sandi enkripsi (minimal 16 karakter), dan URL ping healthchecks lewat input tersembunyi, menulis konfigurasi root (600), lalu memasang cron 02.30.

Uji kirim dan uji pulih (dijalankan 2026-12-01, lolos):

```bash
sudo /root/erp-offsite/kirim-luar.sh
sudo rclone ls luarcrypt:harian/$(date +%F)
```

Memulihkan dari B2:

```bash
# 1. Lihat tanggal yang tersedia
sudo rclone lsd luarcrypt:harian
sudo rclone lsd luarcrypt:bulanan
# 2. Unduh dan dekripsi ke folder sementara
sudo rclone copy luarcrypt:harian/<YYYY-MM-DD> /root/pulih-<YYYY-MM-DD>
# 3. Periksa berkas, lalu pulihkan database seperti backup lokal di atas
gunzip -t /root/pulih-<YYYY-MM-DD>/erp_azhan_*.sql.gz
```

Bila server hilang total: pasang `rclone` di server baru, tulis ulang `rclone.conf` dengan application key B2 (buat key baru di Backblaze bila perlu) dan **kata sandi enkripsi yang sama**, lalu jalankan langkah 2 dan 3. Arsip `uploads_*.tgz` diekstrak ke `/www/erp-data/uploads`, `cms-media_*.tgz` ke `/www/hana-data/cms-media`.

## Email

| Kebutuhan | Cara |
|---|---|
| Email otomatis ERP (lupa password, booking, data jamaah) | SMTP Brevo `smtp-relay.brevo.com:587` STARTTLS, pengirim `Hana Tours <noreply@hanatours.co.id>`. Isi `SMTP_*` di `.env` API, lalu restart `erp-api` |
| Kotak masuk `cs@` dan `hiring@hanatours.co.id` | Cloudflare Email Routing (zona `hanatours.co.id`) meneruskan ke Gmail kantor. Catch-all mati (Drop) |
| Membalas sebagai `cs@`/`hiring@` | Gmail "Kirim email sebagai" memakai SMTP Brevo (kunci SMTP terpisah dari ERP), pilihan "Balas dari alamat yang sama dengan tujuan pesan" |

DNS `hanatours.co.id` untuk email:

- Brevo: TXT `@` `brevo-code:…`, CNAME `brevo1._domainkey` dan `brevo2._domainkey` ke `b1`/`b2.hanatours-co-id.dkim.brevo.com` (**DNS only**), TXT `_dmarc` `v=DMARC1; p=none; rua=mailto:rua@dmarc.brevo.com`.
- Cloudflare Email Routing: MX `route1/2/3.mx.cloudflare.net` dan SPF `v=spf1 include:_spf.mx.cloudflare.net ~all` (dikunci Cloudflare). Brevo tidak membutuhkan SPF: email Brevo lolos DMARC lewat DKIM `hanatours.co.id`.
- Sender terverifikasi di Brevo: `noreply@`, `cs@`, `hiring@hanatours.co.id`. Kuota gratis Brevo dipakai bersama ERP dan balasan Gmail.

Uji login SMTP tanpa mengirim email (di server, nilai dibaca dari `.env`):

```bash
F=/www/wwwroot/api.azhan.id/.env; H=$(grep '^SMTP_HOST=' $F|cut -d= -f2-); U=$(grep '^SMTP_USER=' $F|cut -d= -f2-); P=$(grep '^SMTP_PASSWORD=' $F|cut -d= -f2-)
curl -s --ssl-reqd --url "smtp://$H:587" --user "$U:$P" --request NOOP -o /dev/null -w '%{response_code}\n'   # 250 = login diterima
```

Mengganti kunci SMTP: buat kunci baru di Brevo, ganti `SMTP_PASSWORD` di `.env`, restart `erp-api`, uji login, **baru** hapus kunci lama. Jangan tempel kunci ke chat atau ketik sebagai perintah terminal (tersimpan di riwayat bash).

## Pemantauan

UptimeRobot (paket gratis, cek tiap 5 menit, peringatan email ke Gmail kantor) memantau: `api.azhan.id/api/health`, `office.azhan.id`, `hanatours.co.id`, `crm.azhan.id`, `athia.azhan.id`, `azhan.id`, `mysba.id`. Kegagalan backup dipantau terpisah oleh healthchecks.io (bagian Backup di luar server).

## SSL Cloudflare

- `hanatours.co.id`: **Full (strict)** sejak 2026-12-01. Ketiga host memakai Let's Encrypt dari aaPanel yang diperpanjang otomatis.
- `alsha.travel`: **Full (strict)** sejak 2026-12-02, Let's Encrypt untuk ketiga host. Zona ada di akun Cloudflare yang sama dengan `hanatours.co.id`; nameserver di Rumahweb.
- `azhan.id`: masih **Full**. Semua subdomain yang di-proxy siap strict kecuali `www.azhan.id`: situs `azhan.id` memakai sertifikat yang hanya mencakup `azhan.id`, dan di aaPanel menambah `www` ke sertifikat aktif berarti mematikan SSL sementara. Pilihan saat menyelesaikannya: aturan redirect `www.azhan.id` ke `azhan.id` di Cloudflare (permintaan tidak sampai ke server), atau terbitkan ulang sertifikat di jam sepi.
- Cek sertifikat yang dilayani server untuk satu host (di server): `echo | openssl s_client -connect 127.0.0.1:443 -servername <host> -verify_hostname <host> 2>/dev/null | grep "Verify return code"`. `0 (ok)` atau Cloudflare Origin Certificate berarti aman untuk strict.

## Reboot dan layanan saat boot

Yang menyala sendiri setelah boot (dicek 2026-12-01): nginx, php-fpm-83, MariaDB (`mysqld`), Docker (`erp-mysql` dan kontainer lain dengan `unless-stopped`), `erp-api`, `csumroh-api`, `csumroh-wa`, redis, supervisord, `pm2-root`/`pm2-www` (project `creative-azhan`), fail2ban, ufw, panel aaPanel, dan Node project `hanatours` dan `alsha`. Boot keduanya ternyata belum tercentang dan baru dicentang 2026-12-04; cek kotak Boot di Project config setelah mengubah project.

**Tidak menyala sendiri:** Node project `ziaro_staging` (web athia.azhan.id, port 3105). Setelah reboot, nyalakan lewat aaPanel > Node.js Project > ziaro_staging > Modify > Service status > Start. Jangan menyimpan Project config-nya untuk mencentang Boot tanpa cek dulu, karena aaPanel menulis ulang konfigurasi Nginx project saat Project config disimpan.

Reboot di jam sepi setelah backup 02.00 dan kiriman B2 02.30, lalu jalankan bagian Cek setelah rilis dan pastikan perangkat WhatsApp CRM tersambung.

## Konfigurasi Nginx web Hana dan Alsha

Isi suntingan sama untuk kedua project; untuk Alsha ganti `hanatours.co.id` dengan `alsha.travel` (pengalihan `www.alsha.travel`).

Disunting di aaPanel > Node.js Project > `hanatours` atau `alsha` > Config. **aaPanel menulis ulang berkas ini setiap kali Project config, domain, atau SSL disimpan**, dan semua suntingan di bawah hilang. Ini terjadi 2026-12-01. Setelah menyimpan pengaturan semacam itu, cek `curl.exe -sI https://www.hanatours.co.id/` (harus 301) dan header `X-Robots-Tag` di `https://hanatours.co.id/`, lalu pasang ulang bila hilang.

Cara aman mengubah Project config (mis. mencentang Boot):

1. Buka tab **Config** dan salin seluruh isinya. Editor sering tampil kosong saat pertama dibuka: pindah ke tab lain lalu kembali sampai isinya muncul.
2. Buka tab **Project config**. Pastikan form terisi (path, Custom command, port) sebelum menekan Save. Bila kosong, tutup jendela dan buka ulang project; menyimpan form kosong merusak project.
3. Simpan Project config.
4. Kembali ke tab Config, ganti seluruh isinya dengan salinan dari langkah 1, lalu Save. Isi yang hilang hanya suntingan di bawah; bila ada perbedaan lain, bandingkan dulu sebelum menimpa.
5. Cek www (301), `X-Robots-Tag`, dan CMS (307 ke `/masuk`).

- `set_real_ip_from` rentang IP Cloudflare dan `real_ip_header CF-Connecting-IP`, sehingga `$remote_addr` berisi IP pengunjung.
- `proxy_set_header X-Forwarded-For $remote_addr`, `X-Real-IP $remote_addr`, `X-Forwarded-Host $host`, `X-Forwarded-Proto $scheme` (menimpa nilai dari klien).
- `www.hanatours.co.id` dialihkan 301 ke `https://hanatours.co.id`, kecuali `/.well-known/acme-challenge/`.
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

    # www dialihkan, kecuali validasi Let's Encrypt (sertifikat www diperpanjang lewat file)
    set $alihkan_www 0;
    if ($host = www.hanatours.co.id) {
        set $alihkan_www 1;
    }
    if ($uri ~ ^/\.well-known/acme-challenge/) {
        set $alihkan_www 0;
    }
    if ($alihkan_www = 1) {
        return 301 https://hanatours.co.id$request_uri;
    }
```

Pengecualian `acme-challenge` wajib ada: tanpanya Let's Encrypt ikut dialihkan ke host tanpa `www` dan penerbitan atau perpanjangan sertifikat `www` gagal (terjadi saat memasang SSL Alsha, 2026-12-02; blok Hana diperbaiki hari yang sama).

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

   Rilis `hana` sekali. Buat Node.js Project `hanatours` (run opt **Custom command** `npm run start -- -p 3100`, user www, Node v22, Boot dicentang) dengan tiga domain, pasang SSL Let's Encrypt, sunting Nginx seperti bagian di atas, lalu pasang cron sinkronisasi.
   **Web Alsha (2026-12-02)** mengikuti langkah yang sama dengan nilai berikut:
   - brand ERP id 2 dengan domain `alsha.travel`;
   - database `azhan_cms_alsha`, user `cms_alsha` dengan hak yang sama seperti `cms_hana`, password di `mysql.env` sebagai `CMS_ALSHA_DB_PASSWORD`;
   - folder `/www/wwwroot/alsha.travel` (www:www, 775) dan `/www/alsha-data/cms-media` (www:www, 770), dibuat lewat File manager aaPanel;
   - `.env.local` dengan `SITE_URL=https://alsha.travel`, `CMS_BRAND_ID=2`, dan `CMS_MEDIA_DIR=/www/alsha-data/cms-media`;
   - Node project `alsha` di port 3101;
   - tiga domain Alsha ditambahkan ke `CORS_ALLOWED_ORIGINS` API.
6. **Pengamanan.** Login SSH password dimatikan, Fail2Ban aktif, firewall hanya membuka 22, 80, 443, 8888. Port FTP 21 dan phpMyAdmin 887/888 ditutup 2026-12-01.
7. **Email, backup luar server, pemantauan, SSL strict.** Lihat bagian masing-masing di atas (dipasang 2026-12-01).

## Belum selesai

- Tambahkan `alsha.travel` ke UptimeRobot.
- Profil brand Alsha di ERP belum lengkap: WhatsApp, email, alamat, logo, ketentuan pembatalan, jam kantor, DP minimal, aturan agen.

- Kunci SMTP ERP masih kunci yang sempat terbuka saat pemasangan; ganti mengikuti bagian Email.
- SSL Full (strict) untuk `azhan.id` (masalah `www.azhan.id`, bagian SSL Cloudflare).
- Backup database CRM ke luar server.
- `seo_tier` kategori paket diisi setelah kategori dibuat (bagian 7b panduan deploy `azhan-booking`), lalu go-live SEO web Hana (hapus `X-Robots-Tag`, daftarkan sitemap).
- Reboot server untuk pembaruan kernel (dijadwalkan dini hari 2 Desember 2026).

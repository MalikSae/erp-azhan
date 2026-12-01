#!/bin/bash
# Kirim backup ERP harian ke Backblaze B2 (terenkripsi rclone crypt). Dijalankan cron root 02.30 WIB.
# Harian disimpan 30 hari; salinan tanggal 1 tiap bulan disimpan 12 bulan.
set -uo pipefail
SRC=/www/backup/erp-production
D=/root/erp-offsite
HC=$(cat "$D/healthcheck.url" 2>/dev/null || true)
TGL=$(date +%F)
BLN=$(date +%Y-%m)
ping_hc() { [ -n "$HC" ] && curl -fsS -m 10 --retry 3 -o /dev/null "$HC$1" || true; }

echo "== $(date '+%F %T') mulai"
ping_hc /start
gagal=0

baru=$(find "$SRC" -type f -mmin -1200 | wc -l)
if [ "$baru" -lt 3 ]; then
  echo "Backup lokal hari ini kurang dari 3 berkas ($baru); cek cron Backup ERP production"
  gagal=1
fi

if [ "$gagal" = 0 ]; then
  rclone copy "$SRC" "luarcrypt:harian/$TGL" --max-age 20h --transfers 2 --retries 3 || gagal=1
fi

if [ "$gagal" = 0 ] && [ "$(date +%d)" = "01" ]; then
  rclone copy "luarcrypt:harian/$TGL" "luarcrypt:bulanan/$BLN" --retries 3 || gagal=1
fi

# Pembersihan: harian > 30 hari, bulanan > 365 hari.
rclone delete luarcrypt:harian --min-age 30d || true
rclone rmdirs luarcrypt:harian --leave-root || true
rclone delete luarcrypt:bulanan --min-age 365d || true
rclone rmdirs luarcrypt:bulanan --leave-root || true

if [ "$gagal" = 0 ]; then
  echo "== $(date '+%F %T') OK: $(rclone size "luarcrypt:harian/$TGL" 2>/dev/null | tr '\n' ' ')"
  ping_hc ""
else
  echo "== $(date '+%F %T') GAGAL"
  ping_hc /fail
  exit 1
fi

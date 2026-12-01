#!/bin/bash
# Pasang backup ERP ke Backblaze B2 (terenkripsi rclone crypt). Jalankan sekali: sudo bash ~/pasang-backup-luar.sh
# Rahasia diminta lewat input tersembunyi dan disimpan hanya untuk root (izin 600).
set -euo pipefail
[ "$(id -u)" = 0 ] || { echo "Jalankan dengan sudo"; exit 1; }
command -v rclone >/dev/null || { echo "rclone belum terpasang. Jalankan dulu: sudo apt install -y rclone"; exit 1; }

D=/root/erp-offsite
install -d -m 700 "$D" /root/.config/rclone

read -rp  "Nama bucket B2 (contoh: azhan-erp-backup-2026): " BUCKET
read -rp  "B2 keyID: " KID
read -rsp "B2 applicationKey: " KEY; echo
read -rsp "Kata sandi enkripsi backup (min 16 karakter, simpan juga di password manager): " P1; echo
read -rsp "Ulangi kata sandi enkripsi: " P2; echo
[ "$P1" = "$P2" ] || { echo "Kata sandi tidak sama"; exit 1; }
[ ${#P1} -ge 16 ] || { echo "Kata sandi minimal 16 karakter"; exit 1; }
read -rp  "URL ping healthchecks.io (https://hc-ping.com/...): " HC

OBS=$(rclone obscure "$P1")
umask 077
cat > /root/.config/rclone/rclone.conf <<EOF
[luar]
type = b2
account = $KID
key = $KEY
hard_delete = true

[luarcrypt]
type = crypt
remote = luar:$BUCKET
filename_encryption = off
directory_name_encryption = false
password = $OBS
EOF
chmod 600 /root/.config/rclone/rclone.conf
printf '%s\n' "$HC" > "$D/healthcheck.url"
chmod 600 "$D/healthcheck.url"
unset KID KEY P1 P2 OBS

install -m 700 "$(dirname "$0")/kirim-luar.sh" "$D/kirim-luar.sh"

# Cron root: tiap hari 02.30 WIB (setelah backup lokal 02.00).
( crontab -l 2>/dev/null | grep -v "erp-offsite/kirim-" || true; echo "30 2 * * * $D/kirim-luar.sh >> $D/kirim-luar.log 2>&1" ) | crontab -

echo "== Uji akses bucket"
rclone lsd "luar:$BUCKET" >/dev/null && echo "Akses B2 OK"
echo "SELESAI. Uji kirim pertama: sudo $D/kirim-luar.sh"

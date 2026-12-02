#!/bin/bash
# Rilis web publik satu brand (repo azhan-booking) di server production: bash rilis-web.sh hana|alsha.
# Dijalankan oleh scripts/deploy-production.ps1 sebagai user deploy, lewat nohup karena build makan beberapa menit.
# Masukan: ~/rilis/<brand>.tgz (git archive azhan-booking main).
# Build di folder terpisah lalu disalin ke folder aplikasi dengan rsync, supaya situs yang berjalan tidak
# membaca .next setengah jadi. Setelah SELESAI, restart Node project brand itu di aaPanel.
set -euo pipefail
umask 002
# Baris terakhir log selalu "EXIT <kode>", dibaca deploy-production.ps1.
trap 'echo "EXIT $?"' EXIT

case "${1:-}" in
  hana) H=/www/wwwroot/hanatours.co.id; PROJECT=hanatours ;;
  alsha) H=/www/wwwroot/alsha.travel; PROJECT=alsha ;;
  *) echo "Pakai: rilis-web.sh hana|alsha"; exit 1 ;;
esac
B=$HOME/rilis/$1-build
PAKET=$HOME/rilis/$1.tgz
export PATH=/www/server/nodejs/v22.23.2/bin:$PATH
# aaPanel mengarahkan cache npm ke folder sistem yang tidak bisa ditulis deploy.
export npm_config_cache=$HOME/.npm npm_config_update_notifier=false

[ -f "$PAKET" ] || { echo "Paket $PAKET tidak ada"; exit 1; }
[ -f "$H/.env.local" ] || { echo "$H/.env.local belum ada. Lihat docs/deploy-production.md bagian Pemasangan pertama."; exit 1; }
command -v rsync >/dev/null || { echo "rsync tidak ada"; exit 1; }
echo "== Node $(node -v)"

echo "== Ekstrak ke folder build"
rm -rf "$B"; mkdir -p "$B"
tar xzf "$PAKET" -C "$B"
cp -p "$H/.env.local" "$B/.env.local"

cd "$B"
echo "== npm ci"
npm ci --no-audit --no-fund 2>&1 | tail -3

echo "== Migrasi CMS"
set -a; . ./.env.local; set +a
npm run db:migrate 2>&1 | grep -v -E "MODULE_TYPELESS|Reparsing|type.: .module|trace-warnings" | tail -20

echo "== Build"
npm run build 2>&1 | tail -15

echo "== Salin ke folder aplikasi"
# .env.local, .well-known (validasi SSL), dan .user.ini milik aaPanel tidak disentuh.
# aaPanel menjadikan folder project milik www:www. deploy (grup www) boleh menulis berkas, tetapi tidak
# boleh mengubah pemilik, grup, izin, atau waktu folder/symlink milik www, jadi rsync tidak menyalin atribut
# itu (-O folder, -J symlink). Berkas yang berubah diganti lewat rename sehingga menjadi milik deploy.
# Cache runtime Next (.next/cache, .next/server/route-cache) ditulis proses www dengan izin 755 dan tidak
# bisa dihapus deploy; dibiarkan, kuncinya memuat build ID sehingga tidak tercampur dengan build baru.
rsync -rlt -O -J --delete \
  --exclude /.env.local --exclude /.well-known --exclude /.user.ini \
  --exclude /.next/cache --exclude /.next/server/route-cache \
  "$B/" "$H/"
# Hanya berkas milik deploy yang bisa diubah; milik www dibiarkan.
find "$H" -user deploy ! -group www -exec chgrp www {} +
find "$H/.next" -user deploy -type d -exec chmod 2775 {} +
rm -rf "$B" "$PAKET"
echo "SELESAI. Restart Node project $PROJECT di aaPanel."

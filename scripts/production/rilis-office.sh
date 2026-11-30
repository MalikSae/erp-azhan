#!/bin/bash
# Rilis dashboard ERP (office) di server production. Dijalankan oleh scripts/deploy-production.ps1 sebagai user deploy.
# Masukan: ~/rilis/office.tgz berisi isi folder dist hasil `npm run build`.
# Aset baru disalin dulu, index.html terakhir, jadi pengguna yang sedang membuka tidak mendapat halaman rusak.
set -euo pipefail

O=/www/wwwroot/office.azhan.id
KERJA=$HOME/rilis/office
PAKET=$HOME/rilis/office.tgz

[ -f "$PAKET" ] || { echo "Paket $PAKET tidak ada"; exit 1; }
rm -rf "$KERJA"; mkdir -p "$KERJA"
tar xzf "$PAKET" -C "$KERJA"
[ -f "$KERJA/index.html" ] || { echo "index.html tidak ada di paket"; exit 1; }

echo "== Salin aset"
umask 002
( cd "$KERJA" && find . -type f ! -name index.html -print0 | while IFS= read -r -d '' f; do
    install -D -m 664 "$f" "$O/${f#./}"
  done )
install -m 664 "$KERJA/index.html" "$O/index.html.baru"
mv -f "$O/index.html.baru" "$O/index.html"

echo "== Hapus aset lama (tidak ada di rilis ini dan lebih dari 7 hari)"
# Tab yang masih membuka versi lama tetap bisa memuat chunk-nya selama 7 hari.
if [ -d "$O/assets" ]; then
  find "$O/assets" -type f -mtime +7 | while read -r a; do
    [ -e "$KERJA/assets/$(basename "$a")" ] || rm -f "$a"
  done
fi

rm -f "$PAKET"
curl -s -o /dev/null -w "office: HTTP %{http_code}\n" -m 15 https://office.azhan.id/
echo "SELESAI"

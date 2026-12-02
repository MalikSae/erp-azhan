#!/bin/bash
# Rilis API ERP di server production. Dijalankan oleh scripts/deploy-production.ps1 sebagai user deploy.
# Masukan: ~/rilis/api.tgz berisi bin/erp-api, bin/migrate, migrations/*.sql.
# Langkah: migrasi baru saja (dicatat di $DAFTAR), ganti binary, restart erp-api, cek health.
# Bila health gagal, binary lama dipasang lagi. Migrasi yang sudah jalan TIDAK dibatalkan.
set -euo pipefail

R=/www/wwwroot/api.azhan.id
DAFTAR=$HOME/.erp-migrasi-terpasang.txt
KERJA=$HOME/rilis/api
PAKET=$HOME/rilis/api.tgz

[ -f "$PAKET" ] || { echo "Paket $PAKET tidak ada"; exit 1; }
[ -f "$DAFTAR" ] || { echo "Daftar migrasi $DAFTAR belum ada. Lihat docs/deploy-production.md bagian Migrasi."; exit 1; }

rm -rf "$KERJA"; mkdir -p "$KERJA"
tar xzf "$PAKET" -C "$KERJA"
cd "$KERJA"
# Paket dibuat dengan tar di Windows: hak eksekusi tidak ikut (migrate gagal "Permission denied" saat migrasi 170, 2026-12-02).
chmod 755 bin/erp-api bin/migrate

echo "== Migrasi baru"
# shellcheck disable=SC1091
. "$HOME/.erp-secrets/mysql.env"
export DB_HOST=127.0.0.1 DB_PORT=3307 DB_USER=erp_app DB_PASSWORD="$ERP_DB_PASSWORD" DB_NAME=erp_azhan
n=0
for f in $(ls migrations/*.sql | sort); do
  b=$(basename "$f")
  grep -qxF "$b" "$DAFTAR" && continue
  echo "   $b"
  if ! out=$(./bin/migrate "$f" 2>&1); then
    echo "GAGAL di $b"; echo "$out" | tail -5
    echo "Binary belum diganti. Perbaiki migrasinya lalu rilis ulang."
    exit 1
  fi
  echo "$b" >> "$DAFTAR"
  n=$((n+1))
done
echo "   $n migrasi baru"

echo "== Ganti binary"
cp -p "$R/bin/erp-api" "$R/bin/erp-api.lama"
install -m 750 bin/erp-api "$R/bin/erp-api.baru"
mv -f "$R/bin/erp-api.baru" "$R/bin/erp-api"

echo "== Restart erp-api"
sudo systemctl restart erp-api
ok=0
for _ in $(seq 1 15); do
  sleep 2
  if curl -fsS -m 5 http://127.0.0.1:9090/api/health | grep -q '"ok"'; then ok=1; break; fi
done
if [ "$ok" != 1 ]; then
  echo "Health GAGAL. Memasang binary lama."
  mv -f "$R/bin/erp-api.lama" "$R/bin/erp-api"
  sudo systemctl restart erp-api
  exit 1
fi
curl -sS http://127.0.0.1:9090/api/health; echo
rm -f "$PAKET"
echo "SELESAI"

#!/bin/bash
# Sinkronisasi paket ERP ke CMS Hana. Dipasang di crontab user deploy tiap 5 menit:
#   */5 * * * * /home/deploy/cms-sync-hana.sh
# Kunci dibaca dari .env.local dan tidak ditulis ke log.
K=$(grep '^CMS_SYNC_KEY=' /www/wwwroot/hanatours.co.id/.env.local | cut -d= -f2-)
R=$(curl -sS -m 60 -X POST -H "x-cms-sync-key: $K" -w ' HTTP %{http_code}' https://cms.hanatours.co.id/api/cms/sync 2>&1)
echo "$(date '+%F %T') $R" >> "$HOME/cms-sync-hana.log"
tail -n 500 "$HOME/cms-sync-hana.log" > "$HOME/cms-sync-hana.log.tmp" && mv "$HOME/cms-sync-hana.log.tmp" "$HOME/cms-sync-hana.log"

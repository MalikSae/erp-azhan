#!/bin/bash
# Sinkronisasi paket ERP ke CMS satu brand. Dipasang di crontab user deploy tiap 5 menit, satu baris per brand:
#   */5 * * * * /home/deploy/cms-sync-web.sh hana
#   */5 * * * * /home/deploy/cms-sync-web.sh alsha
# Kunci dibaca dari .env.local brand itu dan tidak ditulis ke log.
case "${1:-}" in
  hana) H=/www/wwwroot/hanatours.co.id; HOST=cms.hanatours.co.id ;;
  alsha) H=/www/wwwroot/alsha.travel; HOST=cms.alsha.travel ;;
  *) echo "Pakai: cms-sync-web.sh hana|alsha"; exit 1 ;;
esac
LOG=$HOME/cms-sync-$1.log
K=$(grep '^CMS_SYNC_KEY=' "$H/.env.local" | cut -d= -f2-)
R=$(curl -sS -m 60 -X POST -H "x-cms-sync-key: $K" -w ' HTTP %{http_code}' "https://$HOST/api/cms/sync" 2>&1)
echo "$(date '+%F %T') $R" >> "$LOG"
tail -n 500 "$LOG" > "$LOG.tmp" && mv "$LOG.tmp" "$LOG"

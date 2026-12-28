#!/bin/sh
set -eu
umask 077
while true; do
  stamp=$(date -u +%Y%m%dT%H%M%SZ)
  file="/backups/pushpad-$stamp.dump"
  pg_dump -h postgres -U pushpad -d pushpad -Fc -f "$file.partial"
  pg_restore -l "$file.partial" >/dev/null
  mv "$file.partial" "$file"
  sleep 86400
done

#!/bin/sh
set -eu
umask 077
mkdir -p backups
file="backups/station-$(date -u +%Y%m%dT%H%M%SZ).dump"
docker compose exec -T postgres sh -c 'PGPASSWORD="$POSTGRES_PASSWORD" pg_dump -Fc -U "$POSTGRES_USER" "$POSTGRES_DB"' > "$file.tmp"
mv "$file.tmp" "$file"
printf '%s\n' "$file"

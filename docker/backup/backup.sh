#!/bin/sh
# Backs up the database and the object storage of the docker compose stack
# into a directory: db.dump (pg_dump, custom format) and objects/ (a copy of
# the bucket). Usage: backup.sh [directory], default backups/<UTC timestamp>.
#
# The database is dumped first: an object uploaded meanwhile is only an
# orphan in the backup, while the reverse order could leave rows without
# their file.
set -eu

COMPOSE="${COMPOSE:-docker compose}"
dir="${1:-backups/$(date -u +%Y%m%dT%H%M%SZ)}"

mkdir -p "$dir/objects"
dir=$(cd "$dir" && pwd)

echo "backup: database -> $dir/db.dump"
$COMPOSE exec -T db sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom' >"$dir/db.dump"

echo "backup: bucket -> $dir/objects/"
$COMPOSE run --rm -T -v "$dir/objects:/backup" storage-tools \
  'aws s3 sync "s3://$S3_BUCKET" /backup --only-show-errors'

echo "backup: done, $(find "$dir/objects" -type f | wc -l | tr -d ' ') object(s), database $(du -h "$dir/db.dump" | cut -f1)"

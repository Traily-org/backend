#!/bin/sh
# Restores a backup made by backup.sh into the docker compose stack. The
# database and the bucket are replaced by the backup: data written since the
# backup is lost. Usage: restore.sh <directory>.
#
# The API is stopped during the restore, so that no request and no retention
# run sees the database and the bucket half restored, then restarted if it
# was running. The database goes first; the photo retention never deletes an
# object written less than 24 hours ago, so the restored files are safe even
# if the API restarts in between.
set -eu

COMPOSE="${COMPOSE:-docker compose}"
dir="${1:?usage: restore.sh <backup directory>}"

if [ ! -f "$dir/db.dump" ] || [ ! -d "$dir/objects" ]; then
  echo "restore: $dir is not a backup (db.dump or objects/ missing)" >&2
  exit 1
fi
dir=$(cd "$dir" && pwd)

api_was_running=false
if $COMPOSE ps --status running --services | grep -qx api; then
  api_was_running=true
  echo "restore: stopping the api"
  $COMPOSE stop api
fi

echo "restore: database <- $dir/db.dump"
$COMPOSE exec -T db sh -c 'pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists --no-owner --single-transaction' <"$dir/db.dump"

echo "restore: bucket <- $dir/objects/"
$COMPOSE run --rm -T -v "$dir/objects:/backup:ro" storage-tools \
  'aws s3 sync /backup "s3://$S3_BUCKET" --delete --only-show-errors'

if [ "$api_was_running" = true ]; then
  echo "restore: starting the api"
  $COMPOSE start api
fi

echo "restore: done"

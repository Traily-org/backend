#!/bin/sh
# Tests backup.sh and restore.sh on the docker compose stack: it writes a
# marker row and a marker object, backs up, deletes both, restores, and
# checks that both are back unchanged. The marker lives in its own table and
# under its own prefix, so the check does not depend on the schema.
#
# The restore replaces the database and the bucket with the backup taken a
# few seconds earlier: run it on a development stack only.
set -eu

COMPOSE="${COMPOSE:-docker compose}"
here=$(cd "$(dirname "$0")" && pwd)
marker="backup-check-$(date -u +%s)"
object="backup-check/$marker.txt"
dir=$(mktemp -d)

psql() {
  $COMPOSE exec -T db sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 -qAt' "$@"
}

s3() {
  $COMPOSE run --rm -T storage-tools "$1"
}

cleanup() {
  psql <<'SQL' >/dev/null 2>&1 || true
DROP TABLE IF EXISTS backup_check;
SQL
  s3 "aws s3 rm \"s3://\$S3_BUCKET/$object\" --only-show-errors" >/dev/null 2>&1 || true
  rm -rf "$dir"
}
trap cleanup EXIT

fail() {
  echo "backup test: FAIL: $*" >&2
  exit 1
}

echo "backup test: starting the database and the storage"
$COMPOSE up -d --wait db garage >/dev/null
$COMPOSE run --rm garage-init >/dev/null

echo "backup test: writing the marker $marker"
psql <<SQL
CREATE TABLE IF NOT EXISTS backup_check (marker TEXT NOT NULL);
INSERT INTO backup_check VALUES ('$marker');
SQL
s3 "echo '$marker' | aws s3 cp - \"s3://\$S3_BUCKET/$object\" --only-show-errors"

COMPOSE="$COMPOSE" sh "$here/backup.sh" "$dir"

echo "backup test: deleting the marker"
psql <<'SQL'
DROP TABLE backup_check;
SQL
s3 "aws s3 rm \"s3://\$S3_BUCKET/$object\" --only-show-errors"

COMPOSE="$COMPOSE" sh "$here/restore.sh" "$dir"

echo "backup test: checking the marker"
row=$(echo "SELECT marker FROM backup_check;" | psql) || fail "the marker table was not restored"
[ "$row" = "$marker" ] || fail "restored row is '$row', want '$marker'"
content=$(s3 "aws s3 cp \"s3://\$S3_BUCKET/$object\" - 2>/dev/null") || fail "the marker object was not restored"
[ "$content" = "$marker" ] || fail "restored object holds '$content', want '$marker'"

echo "backup test: OK, the database and the bucket were restored"

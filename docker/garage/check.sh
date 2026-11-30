#!/bin/sh
# Checks the access rules set by init.sh: the application key can work on the
# objects of its bucket and nothing else, and anonymous requests or a wrong
# secret are refused. Exits non-zero if any rule does not hold.
set -u

: "${S3_BUCKET:?}" "${S3_ACCESS_KEY:?}" "${S3_SECRET_KEY:?}"

S3_URL="${S3_URL:-http://garage:3900}"
OBJECT="access-check-$$.txt"
failures=0

export AWS_DEFAULT_REGION="${S3_REGION:-garage}"

app() {
  AWS_ACCESS_KEY_ID="$S3_ACCESS_KEY" AWS_SECRET_ACCESS_KEY="$S3_SECRET_KEY" \
    aws --endpoint-url "$S3_URL" "$@"
}

anon() {
  aws --endpoint-url "$S3_URL" --no-sign-request "$@"
}

wrong() {
  AWS_ACCESS_KEY_ID="$S3_ACCESS_KEY" AWS_SECRET_ACCESS_KEY="not-the-secret-key" \
    aws --endpoint-url "$S3_URL" "$@"
}

allowed() {
  if "$@" >/dev/null 2>&1; then
    echo "ok      allowed: $*"
  else
    echo "FAIL    should be allowed: $*"
    failures=$((failures + 1))
  fi
}

denied() {
  if "$@" >/dev/null 2>&1; then
    echo "FAIL    should be denied: $*"
    failures=$((failures + 1))
  else
    echo "ok      denied: $*"
  fi
}

body=$(mktemp)
echo "access check" >"$body"

allowed app s3api put-object --bucket "$S3_BUCKET" --key "$OBJECT" --body "$body"
allowed app s3api head-object --bucket "$S3_BUCKET" --key "$OBJECT"
allowed app s3api get-object --bucket "$S3_BUCKET" --key "$OBJECT" /dev/null
allowed app s3api list-objects-v2 --bucket "$S3_BUCKET"

denied anon s3api list-objects-v2 --bucket "$S3_BUCKET"
denied anon s3api get-object --bucket "$S3_BUCKET" --key "$OBJECT" /dev/null
denied anon s3api put-object --bucket "$S3_BUCKET" --key anonymous.txt --body "$body"
denied wrong s3api get-object --bucket "$S3_BUCKET" --key "$OBJECT" /dev/null
denied app s3api create-bucket --bucket "traily-check-$$"
denied app s3api put-bucket-website --bucket "$S3_BUCKET" \
  --website-configuration '{"IndexDocument": {"Suffix": "index.html"}}'
denied app s3api delete-bucket --bucket "$S3_BUCKET"
denied app s3api put-bucket-cors --bucket "$S3_BUCKET" \
  --cors-configuration '{"CORSRules": [{"AllowedOrigins": ["*"], "AllowedMethods": ["GET"]}]}'

allowed app s3api delete-object --bucket "$S3_BUCKET" --key "$OBJECT"
rm -f "$body"

if [ "$failures" -ne 0 ]; then
  echo "garage: $failures access rule(s) do not hold"
  exit 1
fi
echo "garage: every access rule holds"

#!/bin/sh
# Sets up Garage for the API through its admin API: assigns the single node a
# layout, creates the bucket and an application key that can only read and
# write that bucket. Idempotent: safe to run on every start.
#
# Garage buckets are private: they are never readable without a key unless
# website hosting is enabled, which this script does not do.
set -eu

: "${GARAGE_ADMIN_TOKEN:?}" "${S3_BUCKET:?}" "${S3_ACCESS_KEY:?}" "${S3_SECRET_KEY:?}"

ADMIN_URL="${GARAGE_ADMIN_URL:-http://garage:3903}"
# Capacity given to the single node. Garage only uses it to balance data
# between nodes; it is not a quota.
NODE_CAPACITY=1000000000

# admin METHOD ENDPOINT [JSON_BODY] calls the admin API and prints the
# response body. It fails on any non-2xx status.
admin() {
  if [ $# -ge 3 ]; then
    curl -fsS -X "$1" -H "Authorization: Bearer $GARAGE_ADMIN_TOKEN" \
      -H "Content-Type: application/json" -d "$3" "$ADMIN_URL/v2/$2"
  else
    curl -fsS -X "$1" -H "Authorization: Bearer $GARAGE_ADMIN_TOKEN" "$ADMIN_URL/v2/$2"
  fi
}

# Layout: a fresh node has no role and refuses every bucket operation.
node_id=$(admin GET GetClusterStatus | jq -r '.nodes[0].id')
if [ "$(admin GET GetClusterLayout | jq --arg id "$node_id" '[.roles[] | select(.id == $id)] | length')" = "0" ]; then
  admin POST UpdateClusterLayout \
    "{\"roles\": [{\"id\": \"$node_id\", \"zone\": \"dc1\", \"capacity\": $NODE_CAPACITY, \"tags\": []}]}" >/dev/null
  version=$(admin GET GetClusterLayout | jq '.version + 1')
  admin POST ApplyClusterLayout "{\"version\": $version}" >/dev/null
  echo "garage: layout applied (version $version)"
fi

# Bucket.
if ! bucket=$(admin GET "GetBucketInfo?globalAlias=$S3_BUCKET" 2>/dev/null); then
  bucket=$(admin POST CreateBucket "{\"globalAlias\": \"$S3_BUCKET\"}")
  echo "garage: bucket $S3_BUCKET created"
fi
bucket_id=$(echo "$bucket" | jq -r '.id')

# Application key. It cannot create buckets (Garage's default for a key).
if ! admin GET "GetKeyInfo?id=$S3_ACCESS_KEY" >/dev/null 2>&1; then
  admin POST ImportKey \
    "{\"accessKeyId\": \"$S3_ACCESS_KEY\", \"secretAccessKey\": \"$S3_SECRET_KEY\", \"name\": \"traily-api\"}" >/dev/null
  echo "garage: key $S3_ACCESS_KEY imported"
fi
admin POST AllowBucketKey \
  "{\"bucketId\": \"$bucket_id\", \"accessKeyId\": \"$S3_ACCESS_KEY\", \"permissions\": {\"read\": true, \"write\": true, \"owner\": false}}" >/dev/null

echo "garage: bucket $S3_BUCKET is private, key $S3_ACCESS_KEY can read and write it"

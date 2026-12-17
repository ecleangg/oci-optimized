#!/usr/bin/env bash
# Garage smoke test (IMAGE_REF): a single node as uid 999 with a minimal config, then checks:
#   1. the CLI reaches the node over RPC, and a one-node layout applies
#   2. the admin API's /health answers 200, /metrics answers without a token, the API refuses one without
#   3. a bucket and key made with the CLI, and the S3 API refusing an unsigned request (403)
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"
name="smoke-garage-$$"
work="$(mktemp -d)"
trap 'docker rm -f "$name" &> /dev/null || :; rm -rf "$work"' EXIT

cat > "$work/garage.toml" << 'EOF2'
metadata_dir = "/tmp/meta"
data_dir = "/tmp/data"
db_engine = "lmdb"
replication_factor = 1
rpc_bind_addr = "[::]:3901"
rpc_public_addr = "127.0.0.1:3901"

[s3_api]
api_bind_addr = "[::]:3900"
s3_region = "garage"

[admin]
api_bind_addr = "[::]:3903"
EOF2
chmod 755 "$work"
chmod 644 "$work/garage.toml"

docker run -d --name "$name" --user 999:999 --read-only --tmpfs /tmp:uid=999,gid=999 \
  -p 127.0.0.1::3900 -p 127.0.0.1::3903 -v "$work/garage.toml:/etc/garage.toml:ro" \
  -e GARAGE_RPC_SECRET="$(openssl rand -hex 32)" -e GARAGE_ADMIN_TOKEN=smoke-token "$ref" > /dev/null
port() { local p; p="$(docker port "$name" "$1/tcp")"; p="${p%%$'\n'*}"; echo "${p##*:}"; }
s3="http://127.0.0.1:$(port 3900)" admin="http://127.0.0.1:$(port 3903)"
g() { docker exec "$name" /garage "$@"; }
fail() { docker logs "$name" >&2; echo "$1" >&2; exit 1; }

for _ in $(seq 1 120); do
  g status &> /dev/null && break
  sleep 0.5
done
id="$(g status 2> /dev/null | awk '/^[0-9a-f]{16}/ {print $1; exit}')"
[[ -n $id ]] || fail "the CLI did not reach the node"
g layout assign -z smoke -c 1G "$id" > /dev/null
g layout apply --version 1 > /dev/null || fail "layout apply failed"

code() { curl -sS --max-time 10 -o /dev/null -w '%{http_code}' "$@"; }
for _ in $(seq 1 60); do
  [[ "$(code "$admin/health")" == 200 ]] && break
  sleep 0.5
done
[[ "$(code "$admin/health")" == 200 ]] || fail "/health is not 200 after the layout"
[[ "$(code "$admin/metrics")" == 200 ]] || fail "/metrics is not 200 without a token"
[[ "$(code "$admin/v2/GetClusterStatus")" =~ ^40[13]$ ]] || fail "the admin API answered without a token"
[[ "$(code -H 'Authorization: Bearer smoke-token' "$admin/v2/GetClusterStatus")" == 200 ]] \
  || fail "the admin API refused its token"

g bucket create smoke > /dev/null || fail "bucket create failed"
g key create smoke > /dev/null || fail "key create failed"
g bucket allow --read --write smoke --key smoke > /dev/null || fail "bucket allow failed"
[[ "$(code "$s3/smoke/")" == 403 ]] || fail "the S3 API did not refuse an unsigned request"
echo "garage smoke test passed"

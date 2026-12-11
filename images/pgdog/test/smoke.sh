#!/usr/bin/env bash
# pgdog smoke test (IMAGE_REF): starts a throwaway Postgres and pgdog with hardened runtime flags
# (uid 65534, read-only rootfs, no capabilities, config and users mounted read-only), then:
#   1. :8432 answers 200 (only when a pool is healthy), probed from the Postgres container
#   2. a query through :6432 returns the right answer
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"
id="pgdog-smoke-$$"
net="$id" pg="$id-pg" dog="$id-dog"
pgimg="postgres:18-alpine@sha256:4239b4eefbca93fc6c8acc998198c6fdccfdf74d1c05f4aebf882998bdc01411"
timeout=120

dir="$(mktemp -d)"
cleanup() {
  docker rm -f "$dog" "$pg" &> /dev/null || :
  docker network rm "$net" &> /dev/null || :
  rm -rf "$dir"
}
trap cleanup EXIT

# Sleep without a fork.
nap() { read -rt "$1" <> <(:) || :; }

# wait_for <what> <command...>: retries until it succeeds or $timeout seconds pass.
wait_for() {
  local what="$1" t0="$EPOCHSECONDS"; shift
  until "$@" &> /dev/null; do
    if (( EPOCHSECONDS - t0 > timeout )); then
      echo "timed out waiting for $what" >&2
      docker logs "$dog" >&2 || :
      return 1
    fi
    nap 0.5
  done
}

cat > "$dir/pgdog.toml" << EOF
[general]
host = "0.0.0.0"
port = 6432
healthcheck_port = 8432

[admin]
name = "admin"
user = "admin"

[[databases]]
name = "postgres"
host = "$pg"
port = 5432
EOF
cat > "$dir/users.toml" << 'EOF'
[[users]]
name = "postgres"
database = "postgres"
password = "smoke"
EOF
chmod 755 "$dir"
chmod 644 "$dir"/*.toml

docker network create "$net" > /dev/null
docker run -d --name "$pg" --network "$net" -e POSTGRES_PASSWORD=smoke "$pgimg" > /dev/null
wait_for postgres docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres

docker run -d --name "$dog" --network "$net" \
  --user 65534:65534 --read-only --cap-drop ALL --security-opt no-new-privileges \
  --tmpfs /tmp:rw,noexec,nosuid,nodev,size=16m -v "$dir:/etc/pgdog:ro" \
  -e PGDOG_ADMIN_PASSWORD=smoke "$ref" \
  /usr/local/bin/pgdog --config /etc/pgdog/pgdog.toml --users /etc/pgdog/users.toml > /dev/null

# busybox wget fails on anything but 2xx/3xx.
wait_for "http://$dog:8432/ to return 200" docker exec "$pg" wget -q -O /dev/null "http://$dog:8432/"

got="$(docker exec -e PGPASSWORD=smoke "$pg" psql -h "$dog" -p 6432 -U postgres -d postgres -tAc 'SELECT 6432')"
[[ $got == 6432 ]] || { echo "query through pgdog returned '$got'" >&2; exit 1; }

# The admin database answers with the PGDOG_ADMIN_PASSWORD from the environment.
docker exec -e PGPASSWORD=smoke "$pg" psql -h "$dog" -p 6432 -U admin -d admin -tAc 'SHOW POOLS' > /dev/null

echo "pgdog smoke test passed"

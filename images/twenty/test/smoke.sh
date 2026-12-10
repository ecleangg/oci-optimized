#!/usr/bin/env bash
# Smoke test and gate for twenty: Postgres and Valkey helpers, the one-shot migration, the server
# until /healthz answers, the worker for a few seconds. Then the upstream image on the same
# (already migrated) database for size, startup and idle memory. Gets IMAGE_REF.
set -euo pipefail
cd "${0%/*}/../../.."

ref="${IMAGE_REF:?}" n="smoke-twenty"
eval "$(yq -o=shell '{"img": .}' images/twenty/image.yml)"
upstream="${img_compare//\{version\}/$img_version}"
summary="${GITHUB_STEP_SUMMARY:-/dev/stdout}"

cleanup() { docker rm -f "$n-warm" "$n-pg" "$n-kv" "$n-srv" "$n-wrk" "$n-up" > /dev/null 2>&1 || :; docker network rm "$n" > /dev/null 2>&1 || :; }
trap cleanup EXIT
cleanup
docker network create "$n" > /dev/null

# Twenty needs uuid-ossp, unaccent and citext (contrib); Valkey must not evict keys.
docker run -d --name "$n-pg" --network "$n" -e POSTGRES_PASSWORD=twenty -e POSTGRES_DB=twenty \
  postgres:19-alpine > /dev/null
docker run -d --name "$n-kv" --network "$n" valkey/valkey:9-alpine --maxmemory-policy noeviction > /dev/null
until docker exec "$n-pg" pg_isready -q -U postgres -d twenty; do sleep 0.5; done
sleep 2   # the image's init restarts Postgres once

env=(-e PG_DATABASE_URL="postgres://postgres:twenty@$n-pg:5432/twenty" -e REDIS_URL="redis://$n-kv:6379"
  -e SERVER_URL=http://localhost:3000 -e APP_SECRET=smoke-secret -e ENCRYPTION_KEY=smoke-secret
  -e STORAGE_TYPE=local -e TELEMETRY_ENABLED=false -e IS_CONFIG_VARIABLES_IN_DB_ENABLED=false
  -e NO_COLOR=1)

echo "migrating"
docker run --rm --network "$n" "${env[@]}" "$ref" /app/migrate.mjs > /tmp/twenty-migrate.log 2>&1 \
  || { tail -40 /tmp/twenty-migrate.log >&2; echo "migration failed" >&2; exit 1; }

now() { local t="${EPOCHREALTIME/[.,]/}"; echo "$t"; }

# up <container> <image> [args...]: starts the server, waits for /healthz, sets $ready (µs), $mem (MiB).
up() {
  local c="$1" img="$2" t0 hp u
  shift 2
  t0="$(now)"
  docker run -d --name "$c" --network "$n" -p 127.0.0.1::3000 "${env[@]}" "$@" "$img" > /dev/null
  hp="$(docker port "$c" 3000/tcp)"; hp="${hp%%$'\n'*}"; hp="${hp##*:}"
  until curl -fsS -o /dev/null --max-time 2 "http://127.0.0.1:$hp/healthz" 2> /dev/null; do
    [[ "$(docker inspect -f '{{.State.Running}}' "$c")" == true ]] || { docker logs "$c" >&2; echo "$c stopped" >&2; return 1; }
    (( $(now) - t0 < 120000000 )) || { docker logs "$c" >&2; echo "$c not ready after 120s" >&2; return 1; }
    sleep 0.1
  done
  ready=$(( $(now) - t0 ))
  sleep 5
  u="$(docker stats --no-stream --format '{{.MemUsage}}' "$c")"; u="${u%% *}"
  case "$u" in
    *GiB) u="${u%GiB}"; mem=$(( ${u%.*} * 1024 + ${u#*.} * 1024 / 100 )) ;;   # two decimals
    *MiB) u="${u%MiB}"; mem="${u%%.*}" ;;
    *) mem=0 ;;
  esac
  http="$hp"
}

# Warm-up boot: the first start after a migration rebuilds the metadata caches in Valkey (migrate.mjs
# flushes them), which the upstream run below would otherwise get for free. Measure both warm.
up "$n-warm" "$ref"; docker rm -f "$n-warm" > /dev/null
up "$n-srv" "$ref"; our_ready=$ready; our_mem=$mem
# The frontend is served by the same process.
curl -fsS "http://127.0.0.1:$http/" | grep -q '<div id="root"' || { echo "frontend not served" >&2; exit 1; }

docker run -d --name "$n-wrk" --network "$n" "${env[@]}" "$ref" dist/queue-worker/queue-worker > /dev/null
sleep 10
[[ "$(docker inspect -f '{{.State.Running}}' "$n-wrk")" == true ]] || { docker logs "$n-wrk" >&2; echo "worker stopped" >&2; exit 1; }
docker stats --no-stream --format 'worker {{.MemUsage}}' "$n-wrk"
docker rm -f "$n-wrk" "$n-srv" > /dev/null

docker pull -q "$upstream" > /dev/null 2>&1 || docker image inspect "$upstream" > /dev/null   # cached copy if rate-limited
up "$n-up" "$upstream" -e DISABLE_DB_MIGRATIONS=true -e DISABLE_CRON_JOBS_REGISTRATION=true
up_ready=$ready up_mem=$mem

our_size=$(( $(docker image inspect "$ref" --format '{{.Size}}') / 1048576 ))
up_size=$(( $(docker image inspect "$upstream" --format '{{.Size}}') / 1048576 ))
{
  echo "### twenty"
  echo
  echo "| | Image | Size (MiB) | Ready (s) | Idle server memory (MiB) |"
  echo "| --- | --- | ---: | ---: | ---: |"
  printf '| ours | `%s` | %d | %d.%02d | %d |\n' "$ref" "$our_size" $((our_ready / 1000000)) $((our_ready % 1000000 / 10000)) "$our_mem"
  printf '| upstream | `%s` | %d | %d.%02d | %d |\n' "$upstream" "$up_size" $((up_ready / 1000000)) $((up_ready % 1000000 / 10000)) "$up_mem"
} | tee -a "$summary"   # also to the log: the step summary is not readable from outside

(( our_size < up_size || our_ready < up_ready || our_mem < up_mem )) || { echo "twenty is not smaller, faster or lighter than $upstream" >&2; exit 1; }

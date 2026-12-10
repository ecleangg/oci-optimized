#!/usr/bin/env bash
# Starts Postgres and Valkey, runs the image in http mode with migrations, waits for the health
# route, checks the migrations ran, then checks the worker and scheduler modes stay up. Gets IMAGE_REF.
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"
net="smoke-solidtime-$$"
names=("$net-pg" "$net-valkey" "$net-http" "$net-worker" "$net-sched")
cleanup() { docker rm -f "${names[@]}" &> /dev/null || :; docker network rm "$net" &> /dev/null || :; }
trap cleanup EXIT

docker network create "$net" > /dev/null
docker run -d --name "$net-pg" --network "$net" -e POSTGRES_PASSWORD=pw -e POSTGRES_USER=solidtime \
  -e POSTGRES_DB=solidtime postgres:18-alpine > /dev/null
docker run -d --name "$net-valkey" --network "$net" valkey/valkey:8-alpine > /dev/null
until docker exec "$net-pg" pg_isready -U solidtime -q 2> /dev/null; do sleep 0.5; done

env=(-e APP_KEY=base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA= -e APP_URL=http://localhost:8000
  -e DB_CONNECTION=pgsql -e DB_HOST="$net-pg" -e DB_PORT=5432 -e DB_DATABASE=solidtime
  -e DB_USERNAME=solidtime -e DB_PASSWORD=pw -e REDIS_HOST="$net-valkey" -e LOG_CHANNEL=stderr)

docker run -d --name "$net-http" --network "$net" "${env[@]}" -e AUTO_DB_MIGRATE=true "$ref" > /dev/null
ready=false
for _ in $(seq 1 180); do
  if docker exec "$net-http" healthcheck 2> /dev/null; then ready=true; break; fi
  [[ "$(docker inspect -f '{{.State.Running}}' "$net-http")" == true ]] || break
  sleep 1
done
$ready || { docker logs "$net-http" >&2; echo "http mode never became healthy" >&2; exit 1; }

# Migrations ran against Postgres.
tables="$(docker exec "$net-pg" psql -U solidtime -tAc "select count(*) from information_schema.tables where table_name = 'users'")"
[[ $tables == 1 ]] || { echo "migrations did not create the users table" >&2; exit 1; }

docker run -d --name "$net-worker" --network "$net" "${env[@]}" -e CONTAINER_MODE=worker \
  -e 'WORKER_COMMAND=php /var/www/html/artisan queue:work --tries=3 --max-time=3600' "$ref" > /dev/null
docker run -d --name "$net-sched" --network "$net" "${env[@]}" -e CONTAINER_MODE=scheduler "$ref" > /dev/null
sleep 15
for c in worker sched; do
  [[ "$(docker inspect -f '{{.State.Running}}' "$net-$c")" == true ]] || {
    docker logs "$net-$c" >&2; echo "$c mode stopped" >&2; exit 1; }
done
docker exec "$net-sched" healthcheck || { echo "scheduler healthcheck failed" >&2; exit 1; }
echo "solidtime smoke passed"

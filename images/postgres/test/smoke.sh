#!/usr/bin/env bash
# Starts the image with the production preload libraries, waits for pg_isready, creates every
# extension, checks that JIT, perl and the package manager are gone, and runs pgbackrest.
# Gets IMAGE_REF.
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}" c="smoke-postgres-test"
trap 'docker rm -f "$c" &> /dev/null || :' EXIT

docker run -d --name "$c" -e POSTGRES_PASSWORD=smoke -e POSTGRES_DB=app "$ref" postgres \
  -c shared_preload_libraries=pg_stat_statements,powa,pg_stat_kcache,pg_qualstats,pg_wait_sampling \
  -c jit=off > /dev/null

ready() {
  local t0=$SECONDS
  until docker exec "$c" pg_isready -q -h /var/run/postgresql -d app; do
    if [[ "$(docker inspect -f '{{.State.Running}}' "$c")" != true ]] || ((SECONDS - t0 > 90)); then
      docker logs "$c" >&2; echo "postgres not ready" >&2; exit 1
    fi
    sleep 0.2
  done
}
ready

q() { docker exec "$c" psql -qAt -v ON_ERROR_STOP=1 -U postgres -d app -c "$1"; }
# expect <value> <sql>: an assignment first, so a failing query stops the script.
expect() { local got; got="$(q "$2")"; [[ $got == "$1" ]] || { echo "'$2' gave '$got', want '$1'" >&2; exit 1; }; }

q "CREATE EXTENSION pg_stat_statements; CREATE EXTENSION powa CASCADE; CREATE EXTENSION pg_qualstats;
   CREATE EXTENSION pg_stat_kcache; CREATE EXTENSION pg_wait_sampling; CREATE EXTENSION pg_track_settings;
   CREATE EXTENSION hypopg; CREATE EXTENSION vector;" > /dev/null
expect 8 "SELECT count(*) FROM pg_extension WHERE extname IN ('pg_stat_statements','powa','pg_qualstats','pg_stat_kcache','pg_wait_sampling','pg_track_settings','hypopg','vector')"
expect 1 "SELECT '[1,2,3]'::vector <-> '[1,2,4]'::vector"
expect bC.UTF-8 "SELECT datlocprovider::text || datlocale FROM pg_database WHERE datname = 'app'"
expect 18 "SELECT current_setting('server_version_num')::int / 10000"
# Login over TCP with the password (scram), not only the trusted socket.
docker exec -e PGPASSWORD=smoke "$c" psql -qAt -h 127.0.0.1 -U postgres -d app -c 'SELECT 1' > /dev/null

docker exec "$c" pgbackrest version
docker exec "$c" sh -c '! test -e /usr/lib/postgresql/18/lib/llvmjit.so && ! command -v perl && ! command -v apt-get && test "$(id -u)" = 999'

# Restarts on its existing data directory without initdb.
docker restart "$c" > /dev/null
ready
echo "postgres smoke ok"

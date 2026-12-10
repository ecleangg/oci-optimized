#!/usr/bin/env bash
# Minimal, official-image-compatible entrypoint. Runs as uid 999 (no gosu): the data volume must
# already be owned by it. When PGDATA has no cluster it runs initdb (builtin C.UTF-8 collation,
# as the production cluster) and sets the superuser password, then creates POSTGRES_DB through
# single-user mode. Env: POSTGRES_PASSWORD or POSTGRES_PASSWORD_FILE (required for a new
# cluster), POSTGRES_USER (postgres), POSTGRES_DB (= user), POSTGRES_INITDB_ARGS.
# No /docker-entrypoint-initdb.d. Other commands (pgbackrest, psql, ...) run as given, so a
# restore job can use the same image and volume.
set -Eeuo pipefail

[[ ${1:-postgres} == -* ]] && set -- postgres "$@"

if [[ $1 == postgres && ! -s $PGDATA/PG_VERSION ]]; then
  pw="${POSTGRES_PASSWORD:-}"
  [[ -n ${POSTGRES_PASSWORD_FILE:-} ]] && pw="$(< "$POSTGRES_PASSWORD_FILE")"
  [[ -n $pw ]] || { echo "empty data directory: set POSTGRES_PASSWORD or POSTGRES_PASSWORD_FILE" >&2; exit 1; }
  user="${POSTGRES_USER:-postgres}" db="${POSTGRES_DB:-${POSTGRES_USER:-postgres}}"
  read -ra extra <<< "${POSTGRES_INITDB_ARGS:-}"
  initdb -D "$PGDATA" -U "$user" --pwfile=<(printf %s "$pw") \
    --auth-local=trust --auth-host=scram-sha-256 \
    --encoding=UTF8 --locale-provider=builtin --builtin-locale=C.UTF-8 "${extra[@]}"
  echo 'host all all all scram-sha-256' >> "$PGDATA/pg_hba.conf"
  if [[ $db != postgres ]]; then
    postgres --single -D "$PGDATA" postgres <<< "CREATE DATABASE \"${db//\"/\"\"}\";" > /dev/null
  fi
fi

exec "$@"

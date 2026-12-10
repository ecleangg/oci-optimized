#!/usr/bin/env bash
# Builds a PostgreSQL 18 cluster with every extension, upgrades it to 19 with pg_upgrade --link
# inside the image, starts 19 on the result and reads the data back. Gets IMAGE_REF.
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"

# Runs in the container as uid 999, on its own filesystem (hard links need one).
inner() {
  old=/usr/lib/postgresql/18/bin new=/usr/lib/postgresql/19/bin
  libs=pg_stat_statements,powa,pg_stat_kcache,pg_qualstats,pg_wait_sampling
  exts="'pg_stat_statements','powa','pg_qualstats','pg_stat_kcache','pg_wait_sampling','pg_track_settings','hypopg','vector'"
  cd /tmp
  conf="shared_preload_libraries = '$libs'
unix_socket_directories = '/tmp'
listen_addresses = ''
port = 5433"
  flags=(-U postgres --auth=trust --encoding=UTF8 --locale-provider=builtin --builtin-locale=C.UTF-8)

  $old/initdb -D /var/lib/postgresql/old "${flags[@]}" > /dev/null
  echo "$conf" >> /var/lib/postgresql/old/postgresql.conf
  $old/pg_ctl -D /var/lib/postgresql/old -w -l /tmp/old.log start > /dev/null || { cat /tmp/old.log; exit 1; }
  psql() { "$new/psql" -qAt -h /tmp -p 5433 -U postgres -v ON_ERROR_STOP=1 -c "$2"; }
  psql $old "CREATE EXTENSION pg_stat_statements; CREATE EXTENSION powa CASCADE; CREATE EXTENSION pg_qualstats;
    CREATE EXTENSION pg_stat_kcache; CREATE EXTENSION pg_wait_sampling; CREATE EXTENSION pg_track_settings;
    CREATE EXTENSION hypopg; CREATE EXTENSION vector;
    CREATE TABLE t (id int PRIMARY KEY, v vector(3)); INSERT INTO t VALUES (1, '[1,2,3]');" > /dev/null
  [[ "$(psql $old 'SHOW server_version_num')" == 18???? ]]
  $old/pg_ctl -D /var/lib/postgresql/old -w stop > /dev/null

  $new/initdb -D /var/lib/postgresql/new "${flags[@]}" > /dev/null
  echo "$conf" >> /var/lib/postgresql/new/postgresql.conf
  $new/pg_upgrade -b $old -B $new -d /var/lib/postgresql/old -D /var/lib/postgresql/new --link \
    > /tmp/upgrade.log || { tail -40 /tmp/upgrade.log; exit 1; }

  $new/pg_ctl -D /var/lib/postgresql/new -w -l /tmp/new.log start > /dev/null || { cat /tmp/new.log; exit 1; }
  [[ "$(psql $new 'SHOW server_version_num')" == 19???? ]]
  [[ "$(psql $new 'SELECT v::text FROM t')" == "[1,2,3]" ]]
  [[ "$(psql $new "SELECT count(*) FROM pg_extension WHERE extname IN ($exts)")" == 8 ]]
  $new/pg_ctl -D /var/lib/postgresql/new -w stop > /dev/null
  echo "pg_upgrade 18 -> 19 ok"
}

docker run --rm --entrypoint bash "$ref" -euo pipefail -c "$(declare -f inner); inner"

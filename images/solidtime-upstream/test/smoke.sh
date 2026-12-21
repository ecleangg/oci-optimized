#!/usr/bin/env bash
# solidtime-upstream smoke test (IMAGE_REF): upstream's start-container behind env-exec, env-exec loads
# /run/secrets/app.env, and supervisord's services file holds the queue-worker program, off by default.
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
chmod 755 "$work"
printf 'SMOKE_SECRET=from-the-file\nPASSPORT=-----BEGIN KEY-----\\nabc\\n-----END KEY-----\n' > "$work/app.env"
chmod 644 "$work/app.env"

[[ "$(docker image inspect "$ref" --format '{{json .Config.Entrypoint}} {{json .Config.Cmd}} {{.Config.User}}')" \
  == '["/env-exec","start-container"] null laravel' ]] \
  || { docker image inspect "$ref" --format '{{json .Config}}' >&2; echo "entrypoint, command or user changed" >&2; exit 1; }

run() { docker run --rm -v "$work/app.env:/run/secrets/app.env:ro" --entrypoint /env-exec "$ref" "$@"; }
[[ "$(run sh -c 'printf %s "$SMOKE_SECRET"')" == from-the-file ]] || { echo "env-exec didn't load the file" >&2; exit 1; }
[[ "$(run sh -c 'printf %s "$PASSPORT"')" == '-----BEGIN KEY-----\nabc\n-----END KEY-----' ]] \
  || { echo "env-exec changed a value with a literal \\n" >&2; exit 1; }

# The worker program is in the file upstream's supervisord includes, behind a variable that defaults to false,
# and the upstream programs are still there.
conf=/etc/supervisor/conf.d/supervisord.services.conf
[[ "$(run sh -c "grep -c '^\[program:' $conf; printf %s \"\$WITH_QUEUE_WORKER\"")" == $'6\nfalse' ]] \
  || { run sh -c "grep '^\[program:' $conf" >&2; echo "supervisord.services.conf: expected 6 programs and WITH_QUEUE_WORKER=false" >&2; exit 1; }
run grep -q 'queue:work --tries=3 --max-time=3600' "$conf" || { echo "queue-worker command missing" >&2; exit 1; }
run supercronic -test /etc/supercronic/laravel > /dev/null || { echo "supercronic doesn't run or doesn't parse the schedule" >&2; exit 1; }
run php -r 'function env($k, $d = null) { return $d; } function database_path($p = "") { return $p; } function storage_path($p = "") { return $p; } require "/var/www/html/vendor/autoload.php"; $c = require "/var/www/html/config/database.php"; exit(($c["connections"]["pgsql"]["options"][PDO::ATTR_EMULATE_PREPARES] ?? false) === true && !isset($c["connections"]["pgsql_test"]["options"]) ? 0 : 1);' \
  || { echo "the pgsql connection doesn't emulate prepares" >&2; exit 1; }
echo "solidtime-upstream: ok"

#!/usr/bin/env bash
# OpenPanel v3 stack smoke test (the D20 spike): ClickHouse, Redpanda, Postgres and Valkey helpers
# with memory caps, the api started through start.ts with MIGRATE_ON_START=true (migrations, then the
# server), a secret that reaches it only through an env-exec file, the worker, one tracked event end to end (POST
# /track, through Redpanda and the worker, into ClickHouse), and the dashboard when DASHBOARD_REF
# names its image. Prints docker stats for the whole stack. Gets IMAGE_REF.
set -euo pipefail
cd "${0%/*}/../../.."

ref="${IMAGE_REF:?}" dash="${DASHBOARD_REF:-}" n="smoke-openpanel"
eval "$(yq -o=shell '{"img": .}' images/openpanel-api/image.yml)"
summary="${GITHUB_STEP_SUMMARY:-/dev/stdout}"

cleanup() {
  docker rm -f "$n-pg" "$n-kv" "$n-ch" "$n-rp" "$n-api" "$n-wrk" "$n-dash" "$n-up-api" "$n-sec" > /dev/null 2>&1 || :
  docker network rm "$n" > /dev/null 2>&1 || :
}
trap cleanup EXIT
cleanup

# cheerio's selectors (the site checker) need the domutils exports the Dockerfile adds back.
docker run --rm "$ref" -e '
  const cheerio = require("module").createRequire("/app/packages/core/index.js")("cheerio");
  const $ = cheerio.load("<div><p class=x>a <b>b</b></p><p>c</p></div>");
  if ($("div p.x").text() !== "a b" || $("div").find("p").length !== 2) process.exit(1);
' || { echo "cheerio selectors do not work" >&2; exit 1; }
docker network create "$n" > /dev/null

# Helpers, capped so the whole stack stays near the 6 GiB budget of plan §3.11.
docker run -d --name "$n-pg" --network "$n" --memory 512m -e POSTGRES_PASSWORD=postgres postgres:19-alpine > /dev/null
docker run -d --name "$n-kv" --network "$n" --memory 256m valkey/valkey:9-alpine --maxmemory-policy noeviction > /dev/null

# ClickHouse: the openpanel database and quiet logging, as upstream's self-hosting files, copied in
# (no bind mounts: the runner may be a container itself).
docker create --name "$n-ch" --network "$n" --memory 1500m --ulimit nofile=262144:262144 \
  -e CLICKHOUSE_DB=openpanel -e CLICKHOUSE_SKIP_USER_SETUP=1 clickhouse/clickhouse-server:26.10-alpine > /dev/null
ch_cfg="$(mktemp -d)"
cat > "$ch_cfg/op.xml" << 'EOF'
<clickhouse>
  <logger><level>warning</level><console>true</console></logger>
  <query_thread_log remove="remove"/><query_log remove="remove"/><text_log remove="remove"/>
  <trace_log remove="remove"/><metric_log remove="remove"/><asynchronous_metric_log remove="remove"/>
  <session_log remove="remove"/><part_log remove="remove"/>
  <max_server_memory_usage_to_ram_ratio>0.8</max_server_memory_usage_to_ram_ratio>
  <listen_host>0.0.0.0</listen_host>
</clickhouse>
EOF
docker cp "$ch_cfg/op.xml" "$n-ch:/etc/clickhouse-server/config.d/op.xml"
rm -r "$ch_cfg"
docker start "$n-ch" > /dev/null

# Redpanda, one core, small memory; topics auto-created with a few partitions.
docker create --name "$n-rp" --network "$n" --memory 1g redpandadata/redpanda:v26.2.2 redpanda start \
  --kafka-addr=internal://0.0.0.0:9092 --advertise-kafka-addr=internal://$n-rp:9092 \
  --rpc-addr=0.0.0.0:33145 --advertise-rpc-addr=$n-rp:33145 --smp=1 --memory=512M --overprovisioned \
  --default-log-level=warn > /dev/null
rp_cfg="$(mktemp)"
printf 'default_topic_partitions: 4\ndefault_topic_replications: 1\nauto_create_topics_enabled: true\n' > "$rp_cfg"
docker cp "$rp_cfg" "$n-rp:/etc/redpanda/.bootstrap.yaml"
rm "$rp_cfg"
docker start "$n-rp" > /dev/null

env=(-e NODE_ENV=production -e SELF_HOSTED=true -e AUTOMATIC_MIGRATIONS=false -e BATCH_SIZE=500 -e BATCH_INTERVAL=1000
  -e ALLOW_REGISTRATION=true -e REDIS_URL="redis://$n-kv:6379" -e CLICKHOUSE_URL="http://$n-ch:8123/openpanel"
  -e DATABASE_URL="postgresql://postgres:postgres@$n-pg:5432/postgres?schema=public"
  -e DATABASE_URL_DIRECT="postgresql://postgres:postgres@$n-pg:5432/postgres?schema=public"
  -e DASHBOARD_URL=http://localhost:3000 -e API_URL=http://localhost:3333 -e API_URL_SSR="http://$n-api:3000"
  -e ENCRYPTION_KEY="$(printf '%064d' 1)"
  -e EMAIL_SENDER=smoke@example.com -e RESEND_API_KEY=re_smoke -e KAFKA_BROKERS="$n-rp:9092"
  -e KAFKA_EVENTS_TOPIC_PARTITIONS=4)

# COOKIE_SECRET reaches the api only through an env-exec file (copied in: no bind mounts).
secret_file="$(mktemp)"
printf '# smoke\nexport COOKIE_SECRET="smoke-cookie-secret-not-a-secret"\n' > "$secret_file"
chmod 644 "$secret_file"
secret_env=(-e ENV_EXEC_FILE=/tmp/app.env -e ENV_EXEC_REQUIRED=1)

now() { local t="${EPOCHREALTIME/[.,]/}"; echo "$t"; }
wait_for() {   # wait_for <what> <timeout s> <command...>
  local what="$1" limit="$2" t0; shift 2; t0="$(now)"
  until "$@" > /dev/null 2>&1; do
    (( $(now) - t0 < limit * 1000000 )) || { echo "timeout waiting for $what" >&2; docker logs --tail 30 "$n-api" >&2 || :; return 1; }
    sleep 1
  done
}

wait_for postgres 60 docker exec "$n-pg" pg_isready -U postgres
sleep 2
wait_for clickhouse 90 docker exec "$n-ch" clickhouse-client -q "SELECT 1"
wait_for redpanda 90 docker exec "$n-rp" rpk cluster health --exit-when-healthy

# The api migrates on start (Prisma, then the ClickHouse code migrations), then serves.
t0="$(now)"
docker create --name "$n-api" --network "$n" --memory 1g -p 127.0.0.1::3000 "${env[@]}" "${secret_env[@]}" \
  -e MIGRATE_ON_START=true "$ref" /app/start.ts > /dev/null
docker cp "$secret_file" "$n-api:/tmp/app.env"
docker start "$n-api" > /dev/null
port() { local p; p="$(docker port "$1" 3000/tcp)"; p="${p%%$'\n'*}"; echo "${p##*:}"; }
api="$(port "$n-api")"
wait_for "api /healthcheck (after migrating on start)" 180 curl -fsS --max-time 2 "http://127.0.0.1:$api/healthcheck"
ready=$(( $(now) - t0 ))
echo "api migrated on start and is ready"

docker run -d --name "$n-wrk" --network "$n" --memory 1g "${env[@]}" -e ROLE=worker -e COOKIE_SECRET=smoke-cookie-secret-not-a-secret "$ref" > /dev/null

# migrate.ts still works standalone (nothing pending now) and the secret file is what env-exec loads.
docker run --rm --network "$n" "${env[@]}" "$ref" /app/migrate.ts > "${TMPDIR:-/tmp}/$n-migrate.log" 2>&1 \
  || { tail -40 "${TMPDIR:-/tmp}/$n-migrate.log" >&2; echo "standalone migrate.ts failed" >&2; exit 1; }
docker create --name "$n-sec" "${secret_env[@]}" "$ref" -e 'console.log(process.env.COOKIE_SECRET + " " + (process.env.ENV_EXEC_FILE ?? "unset"))' > /dev/null
docker cp "$secret_file" "$n-sec:/tmp/app.env"
[[ "$(docker start -a "$n-sec")" == "smoke-cookie-secret-not-a-secret unset" ]] || { echo "env-exec did not load the secret file" >&2; exit 1; }
echo "env-exec loaded the secret file"
rm "$secret_file"

# A project and a write client that needs no secret (what the SDKs use from a browser).
cid="$(docker exec "$n-pg" psql -U postgres -qtA -c "
  INSERT INTO organizations (id, name, \"updatedAt\") VALUES ('smoke-org', 'smoke', now()) ON CONFLICT DO NOTHING;
  INSERT INTO projects (id, name, \"organizationId\", \"updatedAt\") VALUES ('smoke-project', 'smoke', 'smoke-org', now()) ON CONFLICT DO NOTHING;
  INSERT INTO clients (name, \"projectId\", \"organizationId\", \"ignoreCorsAndSecret\") VALUES ('smoke', 'smoke-project', 'smoke-org', true) RETURNING id;" | head -1)"

echo "tracking"
# The first request can answer 500 while the producer creates the events topic: retry for 30 s.
track() {
  curl -fsS --max-time 10 -o /dev/null -X POST "http://127.0.0.1:$api/track" \
    -H "openpanel-client-id: $cid" -H 'content-type: application/json' -H 'user-agent: Mozilla/5.0 (X11; Linux x86_64) Chrome/130.0 Safari/537.36' \
    -H 'x-forwarded-for: 203.0.113.7' \
    -d '{"type":"track","payload":{"name":"smoke_event","properties":{"__path":"http://localhost/smoke"}}}'
}
wait_for "POST /track" 30 track || { docker logs --tail 30 "$n-api" >&2; exit 1; }
wait_for "the event in ClickHouse" 90 bash -c "[[ \$(docker exec $n-ch clickhouse-client -q \"SELECT count() FROM openpanel.events WHERE name = 'smoke_event'\") -ge 1 ]]" \
  || { docker logs --tail 30 "$n-wrk" >&2; exit 1; }
echo "event reached ClickHouse"

if [[ -n $dash ]]; then
  docker run -d --name "$n-dash" --network "$n" --memory 512m -p 127.0.0.1::3000 "${env[@]}" -e COOKIE_SECRET=smoke-cookie-secret-not-a-secret "$dash" > /dev/null
  dp="$(port "$n-dash")"
  wait_for "dashboard /login" 60 curl -fsS --max-time 5 "http://127.0.0.1:$dp/login"
  echo "dashboard serves /login"
fi

sleep 5
echo "stack memory:"
docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' "$n-pg" "$n-kv" "$n-ch" "$n-rp" "$n-api" "$n-wrk" ${dash:+"$n-dash"} | tee "${TMPDIR:-/tmp}/$n-stats.txt"
total="$(awk '{ v = $2; u = v; sub(/[0-9.]+/, "", u); sub(/[A-Za-z]+/, "", v); t += (u == "GiB" ? v * 1024 : u == "MiB" ? v : v / 1024) } END { printf "%d", t }' "${TMPDIR:-/tmp}/$n-stats.txt")"
{
  echo "### openpanel stack (v3 spike)"
  echo
  echo "Ingest to ClickHouse worked; api ready in $((ready / 1000000)).$((ready % 1000000 / 100000)) s; whole stack idle memory $total MiB (budget 6144)."
} >> "$summary"
(( total < 6144 )) || { echo "stack uses $total MiB, over the 6 GiB budget" >&2; exit 1; }

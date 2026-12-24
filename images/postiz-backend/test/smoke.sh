#!/usr/bin/env bash
# Smoke test: Postgres, Valkey and a Temporal dev server, the migration job (fresh database), then the API answers
# a request that reads the database. IMAGE_REF is set by scripts/smoke.sh. PG_IMAGE, REDIS_IMAGE,
# TEMPORAL_IMAGE: overrides for the helper images (registry mirrors).
set -euo pipefail

docker run --rm "$IMAGE_REF" -e '
  const assert = require("assert");
  const { JSDOM } = require("jsdom");
  assert.equal(new JSDOM("<table><tr><td>c</td></tr></table>").window.document.querySelector("tbody td").textContent, "c");
  const clean = require("isomorphic-dompurify").sanitize("<b>ok</b><script>x</script>");
  assert.equal(clean, "<b>ok</b>");
' || { echo "jsdom or dompurify does not work" >&2; exit 1; }

n="postiz-smoke-$$"
trap 'docker rm -f "$n-pg" "$n-redis" "$n-temporal" "$n-app" &> /dev/null; docker network rm "$n" &> /dev/null || :' EXIT
docker network create "$n" > /dev/null
docker run -d --name "$n-pg" --network "$n" -e POSTGRES_PASSWORD=pw -e POSTGRES_DB=postiz \
  "${PG_IMAGE:-postgres:17-alpine}" > /dev/null
docker run -d --name "$n-redis" --network "$n" "${REDIS_IMAGE:-valkey/valkey:8-alpine}" > /dev/null
docker run -d --name "$n-temporal" --network "$n" "${TEMPORAL_IMAGE:-temporalio/temporal:latest}" \
  server start-dev --ip 0.0.0.0 --headless > /dev/null
until docker exec "$n-pg" pg_isready -q -h 127.0.0.1; do sleep 0.5; done

env=(-e "DATABASE_URL=postgresql://postgres:pw@$n-pg:5432/postiz" -e "REDIS_URL=redis://$n-redis:6379"
  -e "TEMPORAL_ADDRESS=$n-temporal:7233" -e JWT_SECRET=smoke -e FRONTEND_URL=http://localhost:5000 -e NEXT_PUBLIC_BACKEND_URL=http://localhost:5000/api)
docker run --rm --network "$n" "${env[@]}" "$IMAGE_REF" \
  node_modules/prisma/build/index.js db push --skip-generate --schema schema/schema.prisma
docker run -d --name "$n-app" --network "$n" -p 127.0.0.1::3000 "${env[@]}" "$IMAGE_REF" > /dev/null

hp="$(docker port "$n-app" 3000/tcp)"; hp="${hp%%$'\n'*}"
for _ in {1..120}; do
  body="$(curl -fsS --max-time 2 "http://$hp/auth/can-register" 2> /dev/null)" && break
  [[ "$(docker inspect -f '{{.State.Running}}' "$n-app")" == true ]] || { docker logs "$n-app" >&2; echo "app exited" >&2; exit 1; }
  sleep 0.5
done
[[ ${body:-} == *'"register":true'* ]] || { docker logs "$n-app" >&2; echo "unexpected answer: ${body:-none}" >&2; exit 1; }
echo "backend answered: $body"

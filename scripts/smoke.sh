#!/usr/bin/env bash
# Smoke test and measurement gate for a built image.
#   smoke.sh <name> <image-ref>
# 1. Runs images/<name>/test/smoke.sh with IMAGE_REF set when it exists; otherwise starts the image
#    with image.yml's `smoke` settings and waits for an HTTP 2xx/3xx on `smoke.path` (or, without
#    `smoke.port`, for the container to keep running for `smoke.settle` seconds, or exit 0 with
#    `smoke.oneshot: true`).
# 2. Measures image size, seconds to ready and idle memory, for the image and for image.yml's
#    `compare` image (the upstream it replaces) started the same way, and writes a table to the job
#    summary. The gate fails when the image is better on none of the three, unless `gate: report`.
set -euo pipefail
cd "$(dirname "$0")/.."

name="${1:?image name}"
ref="${2:?image reference}"
file="images/$name/image.yml"
y() { yq -r "$1 // \"\"" "$file"; }

summary="${GITHUB_STEP_SUMMARY:-/dev/stdout}"
version="$(y .version)"
compare="$(y .compare)"; compare="${compare//\{version\}/$version}"
gate="$(y .gate)"; gate="${gate:-enforce}"
port="$(y .smoke.port)"
path="$(y .smoke.path)"; path="${path:-/}"
timeout="$(y .smoke.timeout)"; timeout="${timeout:-90}"
settle="$(y .smoke.settle)"; settle="${settle:-10}"
oneshot="$(y .smoke.oneshot)"

env_args=()
while IFS= read -r kv; do [ -n "$kv" ] && env_args+=(-e "$kv"); done \
  < <(yq -r '(.smoke.env // {}) | to_entries[] | "\(.key)=\(.value)"' "$file")
run_args=()
while IFS= read -r a; do [ -n "$a" ] && run_args+=("$a"); done < <(yq -r '(.smoke.args // [])[]' "$file")

cleanup() { docker rm -f "smoke-$name" "smoke-$name-compare" >/dev/null 2>&1 || true; }
trap cleanup EXIT

size_mb() { docker image inspect "$1" --format '{{.Size}}' | awk '{printf "%.1f", $1/1048576}'; }
mem_mb() {
  docker stats --no-stream --format '{{.MemUsage}}' "$1" | awk '{
    v=$1; u=v; gsub(/[0-9.]/,"",u); gsub(/[A-Za-z]/,"",v);
    if (u=="GiB") v*=1024; else if (u=="KiB") v/=1024; else if (u=="B") v/=1048576;
    printf "%.1f", v }'
}

# Starts $2 as container $1 and waits until it is ready; prints the seconds it took.
start() {
  local cname="$1" image="$2" cport="${3:-$port}" t0 t1 hostport code
  local cargs=(-d --name "$cname" "${env_args[@]}")
  [ -n "$cport" ] && cargs+=(-p "127.0.0.1::$cport")
  t0="$(date +%s.%N)"
  docker run "${cargs[@]}" "$image" "${run_args[@]}" > /dev/null
  if [ "$oneshot" = true ]; then
    code="$(docker wait "$cname")"
    [ "$code" = 0 ] || { docker logs "$cname" >&2; echo "$image exited $code" >&2; return 1; }
  elif [ -n "$cport" ]; then
    hostport="$(docker port "$cname" "$cport/tcp" | head -n1 | awk -F: '{print $NF}')"
    until curl -fsS -o /dev/null --max-time 2 "http://127.0.0.1:$hostport$path"; do
      if [ "$(docker inspect -f '{{.State.Running}}' "$cname")" != true ]; then
        docker logs "$cname" >&2; echo "$image stopped before it was ready" >&2; return 1
      fi
      if awk -v a="$(date +%s.%N)" -v b="$t0" -v t="$timeout" 'BEGIN{exit !(a-b>t)}'; then
        docker logs "$cname" >&2; echo "$image not ready on :$cport$path after ${timeout}s" >&2; return 1
      fi
      sleep 0.2
    done
  else
    sleep "$settle"
    [ "$(docker inspect -f '{{.State.Running}}' "$cname")" = true ] || {
      docker logs "$cname" >&2; echo "$image stopped within ${settle}s" >&2; return 1; }
  fi
  t1="$(date +%s.%N)"
  awk -v a="$t1" -v b="$t0" 'BEGIN{printf "%.2f", a-b}'
}

if [ -x "images/$name/test/smoke.sh" ]; then
  IMAGE_REF="$ref" "images/$name/test/smoke.sh"
  echo "### $name: custom smoke test passed" >> "$summary"
  exit 0
fi

ours_ready="$(start "smoke-$name" "$ref")"
ours_mem="n/a"; [ "$oneshot" = true ] || { sleep 5; ours_mem="$(mem_mb "smoke-$name")"; }
ours_size="$(size_mb "$ref")"

{
  echo "### $name"
  echo
  echo "| | Image | Size (MB) | Ready (s) | Idle memory (MB) |"
  echo "| --- | --- | ---: | ---: | ---: |"
  echo "| ours | \`$ref\` | $ours_size | $ours_ready | $ours_mem |"
} >> "$summary"

if [ -z "$compare" ]; then
  echo >> "$summary"; echo "No upstream image to compare with." >> "$summary"
  exit 0
fi

docker pull -q "$compare" > /dev/null
cport="$(y .compare-port)"
up_ready="$(start "smoke-$name-compare" "$compare" "${cport:-$port}")" || up_ready="n/a"
up_mem="n/a"; [ "$oneshot" = true ] || [ "$up_ready" = n/a ] || { sleep 5; up_mem="$(mem_mb "smoke-$name-compare")"; }
up_size="$(size_mb "$compare")"
echo "| upstream | \`$compare\` | $up_size | $up_ready | $up_mem |" >> "$summary"

better=0
lt() { [ "$1" != n/a ] && [ "$2" != n/a ] && awk -v a="$1" -v b="$2" 'BEGIN{exit !(a<b)}'; }
lt "$ours_size" "$up_size" && better=$((better+1))
lt "$ours_ready" "$up_ready" && better=$((better+1))
lt "$ours_mem" "$up_mem" && better=$((better+1))
echo >> "$summary"
if [ "$better" -gt 0 ]; then
  echo "Gate: better on $better of 3." >> "$summary"
elif [ "$gate" = report ]; then
  echo "Gate: better on none of 3 (report only)." >> "$summary"
else
  echo "Gate: better on none of 3: size, startup or idle memory must improve." >> "$summary"
  echo "$name is not smaller, faster to start or lighter than $compare" >&2
  exit 1
fi

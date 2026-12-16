#!/usr/bin/env bash
# imgproxy smoke test (IMAGE_REF): starts the image with a local-filesystem source holding a 1x1 PNG
# (no signing key, so /insecure/ URLs work), then checks:
#   1. /health answers 200
#   2. the PNG, resized and converted to JPEG, comes back as 200 image/jpeg with JPEG magic bytes
#   3. the same source converted to WebP comes back as image/webp
#   4. with IMGPROXY_KEY and IMGPROXY_SALT in /run/secrets/app.env (read by env-exec), an unsigned
#      URL is rejected with 403 and a correctly signed one answers 200 image/webp
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"
name="smoke-imgproxy-$$"
work="$(mktemp -d)"
trap 'docker rm -f "$name" "$name-sig" &> /dev/null || :; rm -rf "$work"' EXIT

# A 1x1 PNG. The directory and file are world-readable: the image runs as UID 65532.
base64 -d > "$work/pixel.png" << 'EOF2'
iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==
EOF2
chmod 755 "$work"
chmod 644 "$work/pixel.png"

docker run -d --name "$name" -p 127.0.0.1::8080 -v "$work:/img:ro" \
  -e IMGPROXY_LOCAL_FILESYSTEM_ROOT=/img "$ref" > /dev/null
port="$(docker port "$name" 8080/tcp)"; port="${port%%$'\n'*}"; port="${port##*:}"
base="http://127.0.0.1:$port"
for _ in $(seq 1 120); do
  curl -fsS -o /dev/null --max-time 2 "$base/health" 2> /dev/null && break
  sleep 0.5
done
curl -fsS "$base/health" > /dev/null || { docker logs "$name" >&2; echo "not healthy" >&2; exit 1; }

check() { # check <label> <content type> <path>
  local label="$1" want="$2" path="$3" code type
  code="$(curl -sS --max-time 30 -o "$work/$label.out" -w '%{http_code} %{content_type}' "$base$path")" \
    || { docker logs "$name" >&2; echo "$label request failed" >&2; exit 1; }
  type="${code#* }"; code="${code%% *}"
  [[ $code == 200 && $type == "$want" ]] \
    || { docker logs "$name" >&2; echo "$label returned $code $type, want 200 $want" >&2; exit 1; }
}
check jpeg image/jpeg /insecure/rs:fill:8:8:1/plain/local:///pixel.png@jpg
[[ "$(head -c 3 "$work/jpeg.out" | od -An -tx1 | tr -d ' ')" == ffd8ff ]] \
  || { echo "jpeg did not return JPEG data" >&2; exit 1; }
check webp image/webp /insecure/rs:fill:8:8:1/plain/local:///pixel.png@webp

# Secrets from the env-exec file: KEY=VALUE lines, here a hex signing key and salt.
key="$(printf 'smoke-key' | od -An -tx1 | tr -d ' \n')"
salt="$(printf 'smoke-salt' | od -An -tx1 | tr -d ' \n')"
mkdir "$work/secrets"
printf 'IMGPROXY_KEY=%s\nIMGPROXY_SALT=%s\n' "$key" "$salt" > "$work/secrets/app.env"
chmod 755 "$work/secrets"
chmod 644 "$work/secrets/app.env"
docker run -d --name "$name-sig" -p 127.0.0.1::8080 -v "$work:/img:ro" -v "$work/secrets:/run/secrets:ro" \
  -e IMGPROXY_LOCAL_FILESYSTEM_ROOT=/img "$ref" > /dev/null
port="$(docker port "$name-sig" 8080/tcp)"; port="${port%%$'\n'*}"; port="${port##*:}"
base="http://127.0.0.1:$port"
for _ in $(seq 1 120); do
  curl -fsS -o /dev/null --max-time 2 "$base/health" 2> /dev/null && break
  sleep 0.5
done
curl -fsS "$base/health" > /dev/null || { docker logs "$name-sig" >&2; echo "signed instance not healthy" >&2; exit 1; }
path=/rs:fill:8:8:1/plain/local:///pixel.png@webp
sig="$(printf 'smoke-salt%s' "$path" | openssl dgst -sha256 -mac HMAC -macopt "hexkey:$key" -binary \
  | base64 | tr '+/' '-_' | tr -d '=\n')"
code="$(curl -sS --max-time 30 -o /dev/null -w '%{http_code}' "$base/insecure$path")"
[[ $code == 403 ]] || { docker logs "$name-sig" >&2; echo "unsigned URL returned $code, want 403" >&2; exit 1; }
code="$(curl -sS --max-time 30 -o /dev/null -w '%{http_code} %{content_type}' "$base/$sig$path")"
[[ $code == "200 image/webp" ]] \
  || { docker logs "$name-sig" >&2; echo "signed URL returned $code, want 200 image/webp" >&2; exit 1; }
echo "imgproxy smoke passed"

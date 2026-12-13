#!/usr/bin/env bash
# imgproxy smoke test (IMAGE_REF): starts the image with a local-filesystem source holding a 1x1 PNG
# (no signing key, so /insecure/ URLs work), then checks:
#   1. /health answers 200
#   2. the PNG, resized and converted to JPEG, comes back as 200 image/jpeg with JPEG magic bytes
#   3. the same source converted to WebP comes back as image/webp
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"
name="smoke-imgproxy-$$"
work="$(mktemp -d)"
trap 'docker rm -f "$name" &> /dev/null || :; rm -rf "$work"' EXIT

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
echo "imgproxy smoke passed"

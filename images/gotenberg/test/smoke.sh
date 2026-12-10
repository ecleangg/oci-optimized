#!/usr/bin/env bash
# Starts the image, converts a tiny HTML page through Chromium and a tiny .fodt (flat ODF text)
# document through LibreOffice, and checks both answers are PDFs. Gets IMAGE_REF.
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"
name="smoke-gotenberg-$$"
work="$(mktemp -d)"
trap 'docker rm -f "$name" &> /dev/null || :; rm -rf "$work"' EXIT

docker run -d --name "$name" -p 127.0.0.1::3000 "$ref" > /dev/null
port="$(docker port "$name" 3000/tcp)"; port="${port%%$'\n'*}"; port="${port##*:}"
base="http://127.0.0.1:$port"
for _ in $(seq 1 120); do
  curl -fsS -o /dev/null --max-time 2 "$base/health" 2> /dev/null && break
  sleep 0.5
done
curl -fsS "$base/health" > /dev/null || { docker logs "$name" >&2; echo "not healthy" >&2; exit 1; }

printf '<!doctype html><html><body><h1>Smoke \xc3\xa5\xc3\xa4\xc3\xb6</h1></body></html>' > "$work/index.html"
cat > "$work/doc.fodt" << 'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<office:document xmlns:office="urn:oasis:names:tc:opendocument:xmlns:office:1.0"
 xmlns:text="urn:oasis:names:tc:opendocument:xmlns:text:1.0" office:version="1.3"
 office:mimetype="application/vnd.oasis.opendocument.text">
 <office:body><office:text><text:p>Smoke test</text:p></office:text></office:body>
</office:document>
EOF

check() { # check <label> <curl args...>
  local label="$1"; shift
  curl -fsS --max-time 120 -o "$work/$label.pdf" "$@" || { docker logs "$name" >&2; echo "$label request failed" >&2; exit 1; }
  [[ "$(head -c 4 "$work/$label.pdf")" == %PDF ]] || { echo "$label did not return a PDF" >&2; exit 1; }
}
check chromium -F "files=@$work/index.html;filename=index.html" "$base/forms/chromium/convert/html"
check libreoffice -F "files=@$work/doc.fodt" "$base/forms/libreoffice/convert"
echo "gotenberg smoke passed"

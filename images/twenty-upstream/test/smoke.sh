#!/usr/bin/env bash
# twenty-upstream smoke test (IMAGE_REF): the entrypoint and command are upstream's behind env-exec, and env-exec
# loads /run/secrets/app.env for both the server's and the worker's command lines.
set -euo pipefail

ref="${IMAGE_REF:?IMAGE_REF}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
chmod 755 "$work"
printf 'SMOKE_SECRET=from-the-file\nSMOKE_URL=postgres://u:p@h:6432/d?sslmode=disable\n' > "$work/app.env"
chmod 644 "$work/app.env"

[[ "$(docker image inspect "$ref" --format '{{json .Config.Entrypoint}} {{json .Config.Cmd}} {{.Config.User}}')" \
  == '["/env-exec","/app/entrypoint.sh"] ["node","dist/main"] 1000:1000' ]] \
  || { docker image inspect "$ref" --format '{{json .Config}}' >&2; echo "entrypoint, command or user changed" >&2; exit 1; }

run() { docker run --rm -v "$work/app.env:/run/secrets/app.env:ro" --entrypoint /env-exec "$ref" "$@"; }
[[ "$(run sh -c 'printf %s "$SMOKE_SECRET"')" == from-the-file ]] || { echo "env-exec didn't load the file" >&2; exit 1; }
[[ "$(run sh -c 'printf %s "$SMOKE_URL"')" == 'postgres://u:p@h:6432/d?sslmode=disable' ]] || { echo "env-exec mangled a URL" >&2; exit 1; }
# The worker's command: node starts under env-exec, from the image's working directory, and finds the entry file.
run sh -c 'test -f dist/queue-worker/queue-worker.js && node --version' > /dev/null \
  || { echo "dist/queue-worker/queue-worker.js not found in the working directory" >&2; exit 1; }
# The packages replaced from deps/ still load and work through their users.
run node -e '
  const assert = require("assert");
  assert.equal(require("html-to-text").convert("<div><p>a</p> <p>b</p></div>"), "a\n\nb");
  const hp = require("htmlparser2");
  assert.equal(hp.DomUtils.textContent(hp.parseDocument("<p>a<b>b</b></p>")), "ab");
  assert.equal(require("sanitize-html")("<p>x</p><script>y</script>"), "<p>x</p>");
  const { JSDOM } = require("jsdom");
  assert.equal(new JSDOM("<p>x</p>").window.document.querySelector("p").textContent, "x");
  require("@nestjs/config"); require("@nestjs/graphql");
' || { echo "a replaced package does not work" >&2; exit 1; }
echo "twenty-upstream: ok"

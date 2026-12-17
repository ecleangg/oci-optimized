#!/usr/bin/env bash
# The image has no GitHub or Proxmox in CI, so it cannot run: check what it does without them. The sample
# config must validate, and a pool carrying the deploy label must be refused (D29: that label belongs to the
# deploy runner, never to CI).
set -euo pipefail
cd "${0%/*}/.."
ref="${IMAGE_REF:?IMAGE_REF}"

dir="$(mktemp -d)"
trap 'rm -rf "$dir"' EXIT
chmod 755 "$dir"

cp src/testdata/config.json "$dir/config.json"
sed 's/"small"\], "max_runners": 6/"deploy"], "max_runners": 6/' src/testdata/config.json > "$dir/bad.json"
chmod 644 "$dir"/*.json
if cmp -s "$dir/bad.json" "$dir/config.json"; then echo "the test edit did not apply" >&2; exit 1; fi

docker run --rm -v "$dir:/etc/ci-runner-manager:ro" "$ref" -check

if out="$(docker run --rm -v "$dir:/etc/ci-runner-manager:ro" "$ref" -check -config /etc/ci-runner-manager/bad.json 2>&1)"; then
  echo "a config with the deploy label was accepted" >&2; exit 1
fi
grep -q 'deploy label' <<< "$out" || { echo "refused for another reason: $out" >&2; exit 1; }

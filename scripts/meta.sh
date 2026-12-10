#!/usr/bin/env bash
# Reads images/<name>/image.yml and writes the build settings as step outputs (or prints them).
#   meta.sh <name> [field]   with a field, prints only that value
# Outputs: version, revision, tag (<version>-r<revision>), tags (newline list for the registry image),
# build-args (VERSION plus image.yml build-args), compare (upstream image for the measure gate),
# visibility, platforms.
set -euo pipefail
cd "$(dirname "$0")/.."

name="${1:?image name}"
field="${2:-}"
file="images/$name/image.yml"
[ -f "$file" ] || { echo "missing $file" >&2; exit 1; }

y() { yq -r "$1 // \"\"" "$file"; }

version="$(y .version)"
revision="$(y .revision)"
[ -n "$version" ] || { echo "$file: version is required" >&2; exit 1; }
[[ "$revision" =~ ^[1-9][0-9]*$ ]] || { echo "$file: revision must be a positive integer" >&2; exit 1; }

registry="${REGISTRY:-ghcr.io/ecleangg}"
image="$registry/$name"
tag="$version-r$revision"
compare="$(y .compare)"
compare="${compare//\{version\}/$version}"
visibility="$(y .visibility)"
platforms="$(y '.platforms | join(",")')"

build_args="VERSION=$version"
while IFS= read -r line; do
  [ -n "$line" ] && build_args+=$'\n'"$line"
done < <(yq -r '(.["build-args"] // {}) | to_entries[] | "\(.key)=\(.value)"' "$file")

tags="$image:$tag"$'\n'"$image:$version"$'\n'"$image:latest"

out() {
  if [ -n "$field" ]; then
    if [ "$1" = "$field" ]; then echo "$2"; fi
  elif [ -n "${GITHUB_OUTPUT:-}" ]; then
    { echo "$1<<ECLEAN_EOF"; echo "$2"; echo "ECLEAN_EOF"; } >> "$GITHUB_OUTPUT"
  else
    printf '%s=%s\n' "$1" "$2"
  fi
}
out image "$image"
out version "$version"
out revision "$revision"
out tag "$tag"
out tags "$tags"
out build-args "$build_args"
out compare "$compare"
out visibility "${visibility:-public}"
out platforms "${platforms:-linux/amd64}"

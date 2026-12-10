#!/usr/bin/env bash
# Reads images/<name>/image.yml and writes the build settings as step outputs, or prints them.
#   meta.sh <name> [field]   with a field, prints only that value
# Outputs: image, version, revision, tag (<version>-r<revision>), tags (newline list), build-args
# (VERSION plus image.yml build-args), compare (upstream image for the gate), visibility, platforms.
set -euo pipefail
cd "${0%/*}/.."

name="${1:?image name}" field="${2:-}"
file="images/$name/image.yml"
[[ -f $file ]] || { echo "missing $file" >&2; exit 1; }

# One yq call: every key becomes img_<path> (nested keys joined with _, list items _0, _1, ...).
eval "$(yq -o=shell '{"img": .}' "$file")"

version="${img_version:-}" revision="${img_revision:-}"
[[ -n $version ]] || { echo "$file: version is required" >&2; exit 1; }
[[ $revision =~ ^[1-9][0-9]*$ ]] || { echo "$file: revision must be a positive integer" >&2; exit 1; }

image="${REGISTRY:-ghcr.io/ecleangg}/$name"
tag="$version-r$revision"
compare="${img_compare:-}"
compare="${compare//\{version\}/$version}"

build_args="VERSION=$version"
for v in ${!img_build_args_*}; do build_args+=$'\n'"${v#img_build_args_}=${!v}"; done

platforms=""
for v in ${!img_platforms_*}; do platforms+="${platforms:+,}${!v}"; done

declare -A out=(
  [image]="$image"
  [version]="$version"
  [revision]="$revision"
  [tag]="$tag"
  [tags]="$image:$tag"$'\n'"$image:$version"$'\n'"$image:latest"
  [build-args]="$build_args"
  [compare]="$compare"
  [visibility]="${img_visibility:-public}"
  [platforms]="${platforms:-linux/amd64}"
)

if [[ -n $field ]]; then
  [[ -v out[$field] ]] || { echo "unknown field $field" >&2; exit 1; }
  printf '%s\n' "${out[$field]}"
elif [[ -n ${GITHUB_OUTPUT:-} ]]; then
  for k in "${!out[@]}"; do printf '%s<<ECLEAN_EOF\n%s\nECLEAN_EOF\n' "$k" "${out[$k]}"; done >> "$GITHUB_OUTPUT"
else
  for k in "${!out[@]}"; do printf '%s=%s\n' "$k" "${out[$k]}"; done
fi

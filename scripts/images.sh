#!/usr/bin/env bash
# Prints the images to build as a JSON array of names, for a job matrix.
#   images.sh changed <base-sha>   images whose directory changed since <base-sha>; every image when
#                                  shared build inputs changed (scripts/, shared/, the workflows)
#   images.sh all                  every image
#   images.sh <name>[,<name>...]   the named images
# An image is a directory images/<name>/ holding a Dockerfile and an image.yml.
set -euo pipefail
cd "$(dirname "$0")/.."

all() { for d in images/*/; do [ -f "$d/Dockerfile" ] && [ -f "$d/image.yml" ] && basename "$d"; done; }

mode="${1:-all}"
case "$mode" in
  all) names="$(all)" ;;
  changed)
    base="${2:?base sha}"
    if ! git cat-file -e "$base^{commit}" 2>/dev/null; then
      names="$(all)"
    else
      files="$(git diff --name-only "$base" HEAD)"
      if grep -qE '^(scripts/|shared/|\.github/workflows/(ci|publish|image-publish)\.yml$)' <<< "$files"; then
        names="$(all)"
      else
        names="$(grep -oE '^images/[^/]+/' <<< "$files" | cut -d/ -f2 | sort -u | while read -r n; do
          [ -f "images/$n/Dockerfile" ] && [ -f "images/$n/image.yml" ] && echo "$n"; done || true)"
      fi
    fi
    ;;
  *)
    names="$(tr ',' '\n' <<< "$mode" | while read -r n; do
      [ -f "images/$n/image.yml" ] || { echo "no image $n" >&2; exit 1; }; echo "$n"; done)"
    ;;
esac

jq -cn --arg names "$names" '$names | split("\n") | map(select(length > 0))'

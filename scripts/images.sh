#!/usr/bin/env bash
# Prints the images to build as a JSON array of names, for a job matrix.
#   images.sh changed <base-sha>   images whose directory changed since <base-sha>; every image when
#                                  shared build inputs changed (scripts/, the image workflows)
#   images.sh unreleased           images whose <name>/v<version>-r<revision> tag does not exist yet
#   images.sh all                  every image
#   images.sh <name>[,<name>...]   the named images
# An image is a directory images/<name>/ holding a Dockerfile and an image.yml.
set -euo pipefail
cd "${0%/*}/.."

is_image() { [[ -f images/$1/Dockerfile && -f images/$1/image.yml ]]; }
declare -A seen=()
add_all() { local d; for d in images/*/; do d="${d%/}"; d="${d#images/}"; is_image "$d" && seen[$d]=1; done; }

case "${1:-all}" in
  all) add_all ;;
  unreleased)
    add_all
    for n in "${!seen[@]}"; do
      git rev-parse -q --verify "refs/tags/$n/v$(scripts/meta.sh "$n" tag)" > /dev/null && unset "seen[$n]"
    done
    ;;
  changed)
    base="${2:?base sha}"
    if ! git cat-file -e "$base^{commit}" 2> /dev/null; then
      add_all
    else
      while IFS= read -r f; do
        case "$f" in
          scripts/* | .github/workflows/ci.yml | .github/workflows/publish.yml | .github/workflows/image-publish.yml)
            add_all; break ;;
          images/*/*) n="${f#images/}"; n="${n%%/*}"; is_image "$n" && seen[$n]=1 ;;
        esac
      done < <(git diff --name-only "$base" HEAD)
    fi
    ;;
  *)
    IFS=, read -ra wanted <<< "$1"
    for n in "${wanted[@]}"; do is_image "$n" || { echo "no image $n" >&2; exit 1; }; seen[$n]=1; done
    ;;
esac

# Sorted JSON array without a jq process.
mapfile -t names < <(printf '%s\n' "${!seen[@]}" | sort)
json="["
for n in "${names[@]}"; do [[ -n $n ]] && json+="\"$n\","; done
json="${json%,}]"
echo "$json"

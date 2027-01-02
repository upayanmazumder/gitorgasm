#!/usr/bin/env bash
# Decides which main revision may become the published `latest` image. Used by CI only.
#
#   image-promotion.sh promoted IMAGE        print the revision of IMAGE:latest (empty if no tag)
#   image-promotion.sh order PROMOTED HEAD   print new, same or newer; fail if HEAD may not replace PROMOTED
#   image-promotion.sh unpublished PROMOTED HEAD
#                                            print core= and scoring= lines for GITHUB_OUTPUT
set -euo pipefail

# Keep in step with the core and scoring filters in .github/workflows/ci.yml.
core_paths=(
  .github/workflows/ci.yml .github/workflows/core.yml .github/workflows/image.yml
  .github/workflows/image-publish.yml scripts/image-promotion.sh core contracts scoring
)
scoring_paths=(.github/workflows/ci.yml .github/workflows/scoring.yml scoring)

promoted() {
  local image=$1 out err
  err=$(mktemp)
  if ! out=$(skopeo inspect --retry-times 3 "docker://${image}:latest" 2>"$err"); then
    if grep -qi 'manifest unknown' "$err"; then
      rm -f "$err"
      return 0
    fi
    cat "$err" >&2
    rm -f "$err"
    return 1
  fi
  rm -f "$err"
  jq -r '.Labels["org.opencontainers.image.revision"] // ""' <<<"$out"
}

order() {
  local promoted=$1 head
  head=$(git rev-parse --verify "${2}^{commit}")
  if [[ -z $promoted ]]; then
    echo new
    return 0
  fi
  if ! promoted=$(git rev-parse --verify --quiet "${promoted}^{commit}"); then
    echo "The published revision $1 is not in this repository's history." >&2
    return 1
  fi
  if [[ $promoted == "$head" ]]; then
    echo same
  elif git merge-base --is-ancestor "$promoted" "$head"; then
    echo newer
  elif git merge-base --is-ancestor "$head" "$promoted"; then
    echo "Revision $head is older than the published revision $promoted." >&2
    return 1
  else
    echo "Revision $head does not descend from the published revision $promoted." >&2
    return 1
  fi
}

changed() {
  local from=$1 to=$2
  shift 2
  if [[ -n $(git diff --name-only "$from" "$to" -- "$@") ]]; then echo true; else echo false; fi
}

unpublished() {
  local promoted=$1 head=$2 state
  # An unknown or unrelated revision selects everything, so the publish job reports it.
  if ! state=$(order "$promoted" "$head" 2>/dev/null); then
    if [[ -n $promoted ]] && git rev-parse --verify --quiet "${promoted}^{commit}" >/dev/null &&
      git merge-base --is-ancestor "$head" "$promoted"; then
      state=older
    else
      state=new
    fi
  fi
  case $state in
    new)
      echo core=true
      echo scoring=true
      ;;
    same | older)
      echo core=false
      echo scoring=false
      ;;
    newer)
      echo "core=$(changed "$promoted" "$head" "${core_paths[@]}")"
      echo "scoring=$(changed "$promoted" "$head" "${scoring_paths[@]}")"
      ;;
  esac
}

case ${1-} in
  promoted) promoted "$2" ;;
  order) order "$2" "$3" ;;
  unpublished) unpublished "$2" "$3" ;;
  *)
    echo "usage: $0 promoted IMAGE | order PROMOTED HEAD | unpublished PROMOTED HEAD" >&2
    exit 2
    ;;
esac

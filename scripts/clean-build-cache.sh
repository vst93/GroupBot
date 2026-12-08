#!/usr/bin/env bash
# Reclaim build artifacts that grow without bound during iteration.
#
# The Go build cache is the main offender: every test/binary variant of every
# package is kept until it ages out, and this repo's suites link the whole
# storage + api graph repeatedly. 28 GB accumulated here before this script
# existed, which also slows `go build` (larger index to scan).
#
# Usage:
#   scripts/clean-build-cache.sh            # report only
#   scripts/clean-build-cache.sh --apply    # reclaim
#   scripts/clean-build-cache.sh --apply --docker
set -euo pipefail

apply=false
docker=false
for arg in "$@"; do
  case "$arg" in
    --apply) apply=true ;;
    --docker) docker=true ;;
    -h|--help)
      sed -n '2,12p' "$0" | sed 's/^# \{0,1\}//'
      exit 0
      ;;
    *) echo "unknown flag: $arg" >&2; exit 2 ;;
  esac
done

human() { du -sh "$1" 2>/dev/null | cut -f1; }

gocache="$(go env GOCACHE)"
gomod="$(go env GOMODCACHE)"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

echo "Go build cache   $gocache  $(human "$gocache")"
echo "Go module cache  $gomod  $(human "$gomod")"
echo "Repo .tmp        $repo_root/.tmp  $(human "$repo_root/.tmp")"
echo "Web dist         $repo_root/internal/webui/dist  $(human "$repo_root/internal/webui/dist")"

if [[ "$apply" == true ]]; then
  echo "--- reclaiming"
  # -cache drops compiled objects; -testcache only clears test results, which
  # costs nothing but a re-run. Modules are kept: re-downloading them needs the
  # network, and they are content-addressed so they do not grow per edit.
  go clean -cache -testcache
  rm -rf "$repo_root/.tmp"
  echo "Go build cache   $(human "$gocache")"
  echo "Repo .tmp        $(human "$repo_root/.tmp")"
fi

if [[ "$docker" == true ]]; then
  if ! command -v docker >/dev/null 2>&1; then
    echo "docker not available; skipping" >&2
  elif [[ "$apply" == true ]]; then
    # Dangling layers and stopped build stages only. Volumes and named images
    # are left alone: they may be someone else's data.
    docker builder prune --force >/dev/null
    docker image prune --force >/dev/null
    echo "--- docker"
    docker system df
  else
    echo "--- docker (report only)"
    docker system df
  fi
fi

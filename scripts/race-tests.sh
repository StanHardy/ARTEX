#!/usr/bin/env bash
# Race tests: run the packages that pass under -race today. This is the single
# owner of that package list: the go test -race step in
# .github/workflows/ci.yml runs this script, and scripts/verify.sh calls it for
# --full, so the two cannot drift apart.
#
# Packages run serially (-p 1) because their suites share one PostgreSQL
# service and delete each other's rows when run in parallel.
#
# ./server joined once its suite was checked with -race against postgres and
# its test teardown fixed (#227, #228).
set -euo pipefail
cd "$(dirname "$0")/.."

RACE_PKGS=(
  ./agent ./archivestore ./cmd/artex ./config ./db ./evidence ./guard
  ./intercept ./llmpool ./llmrec ./mcphttp ./notify ./server
  ./sidequestion ./traffic ./traffic/rewrite
)

usage() {
  cat <<'EOF'
Usage:
  scripts/race-tests.sh          run go test -race on the package list
  scripts/race-tests.sh --list   print the package list, one per line
  scripts/race-tests.sh -h       show this help
EOF
}

list=0
while [ $# -gt 0 ]; do
  case "$1" in
    --list) list=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
done

if [ "$list" -eq 1 ]; then
  printf '%s\n' "${RACE_PKGS[@]}"
  exit 0
fi

if ! command -v go >/dev/null 2>&1; then
  printf 'go is not in PATH\n' >&2
  exit 127
fi

go test -race -p 1 "${RACE_PKGS[@]}"

#!/usr/bin/env bash
# Race tests: run the packages that pass under -race today. This is the single
# owner of the package list and of the database the run uses: the go test -race
# step in .github/workflows/ci.yml and scripts/verify.sh --full both run this
# script, so the two cannot drift apart.
#
# The run gets a database of its own: the database name in ARTEX_PG_DSN is
# suffixed with _race (artextest -> artextest_race) because the plain test run
# leaves rows behind and the db tests are not idempotent across runs (duplicate
# llm_profiles names). Package TestMains add their own package suffix below it.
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

# Rebase the DSN's database name, keeping any query string or fragment.
race_dsn() {
  local dsn="$1" base tail
  dsn=${dsn#"${dsn%%[![:space:]]*}"}
  dsn=${dsn%"${dsn##*[![:space:]]}"}
  case "$dsn" in
    *://*) ;;
    *) return 1 ;;
  esac
  base=${dsn%%[?#]*}
  tail=${dsn#"$base"}
  case "$base" in
    */) return 1 ;;
  esac
  case "${base#*://}" in
    */*) ;;
    *) return 1 ;;
  esac
  printf '%s_race%s\n' "$base" "$tail"
}

if [ -n "${ARTEX_PG_DSN:-}" ]; then
  if race=$(race_dsn "$ARTEX_PG_DSN"); then
    export ARTEX_PG_DSN="$race"
  else
    printf 'note: could not derive a separate database from ARTEX_PG_DSN; the race run uses it as is\n' >&2
  fi
fi

go test -race -p 1 "${RACE_PKGS[@]}"

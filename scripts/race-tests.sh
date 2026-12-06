#!/usr/bin/env bash
# Race tests: run the packages that pass under -race today. This is the single
# owner of the package list and of the database the run uses: the go test -race
# step in .github/workflows/ci.yml and scripts/verify.sh --full both run this
# script, so the two cannot drift apart.
#
# The run gets a database of its own: the database name the application
# resolves (ARTEX_PG_DSN, then ARTEX_PG_*, then the config file) is suffixed
# with _race (artextest -> artextest_race) because the plain test run leaves
# rows behind and the db tests are not idempotent across runs (duplicate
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

# Resolve the DSN the application would use. ARTEX_PG_DSN is taken as is;
# otherwise scripts/pgdsn asks the config package for the ARTEX_PG_* or
# config-file DSN. That lookup runs from the repository root, so a root
# config.json counts for this run; package tests only see a config file through
# ARTEX_CONFIG. The _race rebase below stays the only rewriting rule.
base=${ARTEX_PG_DSN:-}
if [ -z "${base//[[:space:]]/}" ]; then
  if ! base=$(go run ./scripts/pgdsn); then
    printf 'error: could not resolve the configured database; refusing to run the race tests unisolated\n' >&2
    exit 1
  fi
fi
if [ -n "$base" ]; then
  if race=$(race_dsn "$base"); then
    export ARTEX_PG_DSN="$race"
  else
    printf 'note: could not derive a separate database from the configured DSN; the race run uses it as is\n' >&2
  fi
fi

go test -race -p 1 "${RACE_PKGS[@]}"

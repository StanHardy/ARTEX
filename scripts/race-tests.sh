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

go test -race -p 1 "${RACE_PKGS[@]}"

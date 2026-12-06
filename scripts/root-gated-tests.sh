#!/usr/bin/env bash
# Root-gated tests: select the tests that only run under a root process and run
# them. This is the single owner of that selection: the go-root job in
# .github/workflows/ci.yml runs this script, and scripts/verify.sh calls it, so
# the same list can be reproduced locally.
#
# Tests are selected by the runtime guard they carry and by the ...AsRoot name,
# not by file name: several files named *_root_linux_test.go test os.Root
# confinement and need no root, while a guard can sit in a fixture defined in
# another file. A guard worded differently still has to be added to
# GUARD_PATTERN; the floors below only catch a selection that shrinks.
set -euo pipefail
cd "$(dirname "$0")/.."

GUARD_PATTERN='Geteuid\(\) *!= *0|Getuid\(\) *!= *0|needs root|needs a root process|newExecRootFixture\('
NAME_PATTERN='^func Test[A-Za-z0-9_]+AsRoot'
# A drop below these floors is a selector regression, not a code change.
MIN_TESTS=55
# Three skips by design: the nnp child helper, the "cannot switch identity"
# test on a root process, and a tmpfs fixture without CAP_SYS_ADMIN. The fourth
# slot is slack.
SKIP_SLACK=4

usage() {
  cat <<'EOF'
Usage:
  scripts/root-gated-tests.sh          run the selected tests (requires uid 0)
  scripts/root-gated-tests.sh --list   print the selected tests, one per line
  scripts/root-gated-tests.sh -h       show this help
EOF
}

files=()
names=()
pkgs=()

select_tests() {
  mapfile -t files < <(
    {
      git grep -lE "$GUARD_PATTERN" -- '*_test.go' || true
      git grep -lE "$NAME_PATTERN" -- '*_test.go' || true
    } | sort -u
  )
  if [ "${#files[@]}" -eq 0 ]; then
    printf 'no root-gated test files found\n' >&2
    exit 1
  fi

  mapfile -t names < <(
    printf '%s\n' "${files[@]}" |
      xargs grep -hoE '^func (Test[A-Za-z0-9_]+)' |
      awk '{print $2}' | sort -u
  )
  mapfile -t pkgs < <(
    printf '%s\n' "${files[@]}" | xargs -n 1 dirname | sort -u | sed 's|^|./|'
  )

  if [ "${#names[@]}" -lt "$MIN_TESTS" ]; then
    printf 'only %d root-gated tests found (at least %d expected)\n' \
      "${#names[@]}" "$MIN_TESTS" >&2
    exit 1
  fi
}

run_tests() {
  local status passed skipped
  if ! command -v go >/dev/null 2>&1; then
    printf 'go is not in PATH\n' >&2
    exit 127
  fi

  printf 'running %d tests from %d files: %s\n' \
    "${#names[@]}" "${#files[@]}" "${pkgs[*]}"

  status=0
  go test -count=1 -timeout 8m -v \
    -run "^($(printf '%s\n' "${names[@]}" | paste -sd'|'))$" "${pkgs[@]}" |
    tee "$log" || status=$?

  passed=$(grep -c '^--- PASS' "$log" || true)
  skipped=$(grep -c '^--- SKIP' "$log" || true)
  printf 'passed=%s skipped=%s\n' "$passed" "$skipped"
  grep -- '^--- SKIP' "$log" || true

  if [ "$status" -ne 0 ]; then
    printf 'the root-gated selection failed\n' >&2
    exit "$status"
  fi
  if [ "$passed" -lt $(( ${#names[@]} - SKIP_SLACK )) ]; then
    printf 'only %d of %d root-gated tests ran\n' "$passed" "${#names[@]}" >&2
    exit 1
  fi
}

list=0
while [ $# -gt 0 ]; do
  case "$1" in
    --list) list=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) usage >&2; exit 2 ;;
  esac
done

select_tests

if [ "$list" -eq 1 ]; then
  printf '%s\n' "${names[@]}"
  printf '%d root-gated tests in %d files: %s\n' \
    "${#names[@]}" "${#files[@]}" "${pkgs[*]}" >&2
  exit 0
fi

if [ "$(id -u)" -ne 0 ]; then
  printf 'root-gated tests need uid 0: run as root, or use --list for the selection\n' >&2
  exit 1
fi

log=$(mktemp)
trap 'rm -f "$log"' EXIT
run_tests

#!/usr/bin/env bash
# Verify ARTEX locally, reproducing the checks from .github/workflows/ci.yml.
#
# Usage:
#   scripts/verify.sh [--full] [--security] [--go-only] [--web-only] [--keep-going]
#
#   --full       also run `go test -race` (the CI package list) and the web static build
#   --security   run `govulncheck ./...` (requires govulncheck in PATH)
#   --go-only    run only the Go checks
#   --web-only   run only the web checks
#   --keep-going continue after a failed step and report every failure at the end
#   -h, --help   show this help
#
# The default is the fast set: gofmt, build, vet, tests, web type-check and web
# unit tests, shellcheck and the shell/python checks. It does not need Docker.
set -euo pipefail
cd "$(dirname "$0")/.."

usage() { sed -n '2,14p' "$0" | sed 's/^# \?//'; }

FULL=0
SECURITY=0
GO_ONLY=0
WEB_ONLY=0
KEEP_GOING=0
while [ $# -gt 0 ]; do
  case "$1" in
    --full) FULL=1; shift ;;
    --security) SECURITY=1; shift ;;
    --go-only) GO_ONLY=1; shift ;;
    --web-only) WEB_ONLY=1; shift ;;
    --keep-going) KEEP_GOING=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown option: $1" >&2; usage >&2; exit 2 ;;
  esac
done
if [ "$GO_ONLY" -eq 1 ] && [ "$WEB_ONLY" -eq 1 ]; then
  echo "--go-only and --web-only are mutually exclusive" >&2
  exit 2
fi
if [ "$SECURITY" -eq 1 ] && [ "$WEB_ONLY" -eq 1 ]; then
  echo "--security requires the Go checks and cannot be combined with --web-only" >&2
  exit 2
fi

FAILED=0
run_step() {
  local label="$1"
  shift
  printf '\n==> %s\n' "$label"
  if "$@"; then
    return 0
  fi
  printf 'FAILED: %s\n' "$label" >&2
  FAILED=1
  if [ "$KEEP_GOING" -eq 0 ]; then
    exit 1
  fi
  return 0
}

require_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    printf 'missing prerequisite: %s\n' "$1" >&2
    exit 127
  fi
}

# --go-only and --web-only narrow the run; otherwise both halves are checked.
want_go() { [ "$WEB_ONLY" -eq 0 ]; }
want_web() { [ "$GO_ONLY" -eq 0 ]; }

if want_go; then
  require_cmd go
  require_cmd git

  want=$(awk '/^go /{print $2; exit}' go.mod)
  got=$(go env GOVERSION | sed 's/^go//')
  # Numeric compare, portable to macOS (no GNU `sort -V`). A newer toolchain
  # is fine: CI deliberately runs a `go-stable` job alongside the pinned floor.
  version_ge() {
    awk -v a="$1" -v b="$2" 'BEGIN {
      split(a, A, "."); split(b, B, ".")
      for (i = 1; i <= 3; i++) {
        if (A[i] + 0 > B[i] + 0) exit 0
        if (A[i] + 0 < B[i] + 0) exit 1
      }
      exit 0
    }'
  }
  if [ -z "$want" ] || [ -z "$got" ] || ! version_ge "$got" "$want"; then
    printf 'Go %s does not meet the go.mod floor %s\n' "$got" "$want" >&2
    exit 1
  fi

  if [ -z "${ARTEX_PG_DSN:-}" ]; then
    printf 'note: ARTEX_PG_DSN is unset; PostgreSQL-dependent tests will skip themselves\n'
  fi

  check_gofmt() {
    local -a files=()
    local out
    mapfile -t files < <(git ls-files '*.go')
    if [ "${#files[@]}" -eq 0 ]; then
      return 0
    fi
    out=$(gofmt -l "${files[@]}")
    if [ -n "$out" ]; then
      printf 'gofmt required:\n%s\n' "$out"
      return 1
    fi
  }

  run_step "gofmt" check_gofmt
  run_step "go build" go build ./...
  run_step "go vet" go vet ./...
  run_step "go test -p 1" go test -p 1 ./...

  # The go-root job runs the root-gated tests as uid 0. Its selection lives in
  # scripts/root-gated-tests.sh so it cannot drift from this check.
  run_step "root-gated selection" bash -c 'scripts/root-gated-tests.sh --list >/dev/null'
  printf 'note: root-gated tests need uid 0; run scripts/root-gated-tests.sh as root to execute them\n'

  if [ "$SECURITY" -eq 1 ]; then
    require_cmd govulncheck
    run_step "govulncheck" govulncheck ./...
  fi

  # The CI race step runs against a database of its own (artextest_race): the
  # plain run above leaves rows behind and the db tests are not idempotent
  # across runs (duplicate llm_profiles names). Derive the same here by
  # suffixing the DSN's database name; package TestMains add their own suffix
  # below it.
  race_dsn() {
    local dsn="$1" base
    dsn=${dsn#"${dsn%%[![:space:]]*}"}
    dsn=${dsn%"${dsn##*[![:space:]]}"}
    case "$dsn" in
      *://*) ;;
      *) return 1 ;;
    esac
    base=${dsn%%\?*}
    case "$base" in
      */) return 1 ;;
    esac
    case "${base#*://}" in
      */*) ;;
      *) return 1 ;;
    esac
    if [ "$base" = "$dsn" ]; then
      printf '%s_race\n' "$base"
    else
      printf '%s_race?%s\n' "$base" "${dsn#*\?}"
    fi
  }

  if [ "$FULL" -eq 1 ]; then
    race_step=(scripts/race-tests.sh)
    if race=$(race_dsn "${ARTEX_PG_DSN:-}"); then
      race_step=(env ARTEX_PG_DSN="$race" scripts/race-tests.sh)
    elif [ -n "${ARTEX_PG_DSN:-}" ]; then
      printf 'note: could not derive a separate database from ARTEX_PG_DSN; the race step uses it as is\n'
    fi
    run_step "go test -race -p 1" "${race_step[@]}"
  fi
fi

if want_web; then
  require_cmd npm
  require_cmd npx

  if [ ! -d web/node_modules ] || [ web/package-lock.json -nt web/node_modules ]; then
    run_step "npm ci" npm --prefix web ci
  fi
  run_step "tsc --noEmit" bash -c 'cd web && npx tsc --noEmit'
  run_step "web navigation tests" bash -c 'cd web && npm run test:navigation'
  run_step "web reducer tests" bash -c 'cd web && npm run test:reducers'
  run_step "web polling tests" bash -c 'cd web && npm run test:polling'
  run_step "web replay tests" bash -c 'cd web && npm run test:replay'
  run_step "web upload tests" bash -c 'cd web && npm run test:upload'
  run_step "web traffic stream tests" bash -c 'cd web && npm run test:traffic-stream'
  if [ "$FULL" -eq 1 ]; then
    run_step "web static build" bash -c 'cd web && npm run build:static'
  fi
fi

# The shell/python checks are part of neither --go-only nor --web-only: they
# are cheap and guard the install/update path used by every deployment.
if [ "$GO_ONLY" -eq 0 ] && [ "$WEB_ONLY" -eq 0 ]; then
  require_cmd python3
  if command -v shellcheck >/dev/null 2>&1; then
    run_step "shellcheck" shellcheck -S warning \
      install.sh update.sh start.sh scripts/backup.sh scripts/verify.sh \
      reset-password.sh scripts/extract-changelog-section.sh \
      scripts/test-extract-changelog-section.sh .github/scripts/bot.sh \
      scripts/test-bot-context.sh scripts/test-docker-sock.sh \
      scripts/root-gated-tests.sh scripts/race-tests.sh
  else
    printf 'note: shellcheck is not installed; skipping the shellcheck step\n'
  fi
  run_step "posture check" python3 scripts/posture_check_test.py
  run_step "benchmark tests" python3 -m unittest discover -s scripts/benchmark -p 'test_*.py' -v
  run_step "changelog section tests" bash scripts/test-extract-changelog-section.sh
  run_step "bot context tests" bash scripts/test-bot-context.sh
  run_step "docker socket tests" bash scripts/test-docker-sock.sh
fi

printf '\n'
if [ "$FAILED" -ne 0 ]; then
  printf 'verification FAILED (one or more steps above)\n' >&2
  exit 1
fi
printf 'verification passed\n'

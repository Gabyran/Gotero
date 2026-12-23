#!/usr/bin/env bash
set -euo pipefail

MODE="all"
SHARDS="${GOTERO_TEST_SHARDS:-}"
EXTRA_FLAGS=()

while [ $# -gt 0 ]; do
  case "$1" in
    --all) MODE="all"; shift ;;
    --core) MODE="core"; shift ;;
    --app) MODE="app"; shift ;;
    --shards) SHARDS="${2:?}"; shift 2 ;;
    *) EXTRA_FLAGS+=("$1"); shift ;;
  esac
done

detect_cpus() {
  if command -v nproc >/dev/null 2>&1; then
    nproc
  elif command -v sysctl >/dev/null 2>&1; then
    sysctl -n hw.ncpu
  else
    echo 4
  fi
}

CPUS="$(detect_cpus)"
if [ -z "$SHARDS" ]; then
  if [ "$CPUS" -ge 8 ]; then
    SHARDS=8
  elif [ "$CPUS" -ge 4 ]; then
    SHARDS=4
  else
    SHARDS="$CPUS"
  fi
fi

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/gotero-fast-test.XXXXXX")"
trap 'rm -rf "$TMP_DIR"' EXIT

APP_EXT=""
case "$(uname -s 2>/dev/null || true)" in
  MINGW*|MSYS*|CYGWIN*) APP_EXT=".exe" ;;
esac
APP_BIN="$TMP_DIR/app.test${APP_EXT}"
go test -c -o "$APP_BIN" ./internal/app

ALL_APP_TESTS=()
while IFS= read -r line; do
  [ -n "$line" ] && ALL_APP_TESTS+=("$line")
done < <("$APP_BIN" -test.list '^Test' | grep '^Test')

TOTAL_APP="${#ALL_APP_TESTS[@]}"
if [ "$TOTAL_APP" -eq 0 ]; then
  echo "no tests discovered in ./internal/app" >&2
  exit 1
fi
if [ "$SHARDS" -gt "$TOTAL_APP" ]; then
  SHARDS="$TOTAL_APP"
fi

PIDS=()
NAMES=()
LOGS=()

launch() {
  local name="$1"
  shift
  local log="$TMP_DIR/${name}.log"
  "$@" >"$log" 2>&1 &
  PIDS+=("$!")
  NAMES+=("$name")
  LOGS+=("$log")
}

for ((s = 0; s < SHARDS; s++)); do
  regex="^("
  first=1
  for ((i = s; i < TOTAL_APP; i += SHARDS)); do
    if [ "$first" -eq 0 ]; then
      regex+="|"
    fi
    regex+="${ALL_APP_TESTS[$i]}"
    first=0
  done
  regex+=")$"
  if [ "${#EXTRA_FLAGS[@]}" -gt 0 ]; then
    launch "app-shard-$((s + 1))" bash -c 'cd internal/app && exec env GOMAXPROCS=2 "$@"' _ "$APP_BIN" -test.count=1 -test.timeout=10m -test.run="$regex" "${EXTRA_FLAGS[@]}"
  else
    launch "app-shard-$((s + 1))" bash -c 'cd internal/app && exec env GOMAXPROCS=2 "$@"' _ "$APP_BIN" -test.count=1 -test.timeout=10m -test.run="$regex"
  fi
done

case "$MODE" in
  all)
    OTHER_PKGS=()
    while IFS= read -r pkg; do
      [ -n "$pkg" ] && OTHER_PKGS+=("$pkg")
    done < <(go list ./... | grep -v third_party | grep -v '^gotero/internal/app$')
    if [ "${#OTHER_PKGS[@]}" -gt 0 ]; then
      if [ "${#EXTRA_FLAGS[@]}" -gt 0 ]; then
        launch "other-pkgs" go test -count=1 -timeout=15m "${EXTRA_FLAGS[@]}" "${OTHER_PKGS[@]}"
      else
        launch "other-pkgs" go test -count=1 -timeout=15m "${OTHER_PKGS[@]}"
      fi
    fi
    ;;
  core)
    if [ "${#EXTRA_FLAGS[@]}" -gt 0 ]; then
      launch "core-pkgs" go test -count=1 -timeout=10m "${EXTRA_FLAGS[@]}" . ./internal/xpi ./internal/store
    else
      launch "core-pkgs" go test -count=1 -timeout=10m . ./internal/xpi ./internal/store
    fi
    ;;
  app)
    ;;
esac

FAILED=0
for idx in "${!PIDS[@]}"; do
  if ! wait "${PIDS[$idx]}"; then
    echo "=== FAIL: ${NAMES[$idx]} ===" >&2
    cat "${LOGS[$idx]}" >&2
    FAILED=1
  fi
done

if [ "$FAILED" -ne 0 ]; then
  exit 1
fi

echo "PASS: mode=$MODE app_tests=$TOTAL_APP shards=$SHARDS"

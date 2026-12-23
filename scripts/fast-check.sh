#!/usr/bin/env bash
set -euo pipefail

TMP_DIR="$(mktemp -d "${TMPDIR:-/tmp}/gotero-fast-check.XXXXXX")"
trap 'rm -rf "$TMP_DIR"' EXIT

MYGO_BIN="$TMP_DIR/mygo"
go build -o "$MYGO_BIN" github.com/egoist/mygo/cmd/mygo

declare -a PIDS=()
declare -a NAMES=()
declare -a LOGS=()

launch() {
  local name="$1"
  shift
  local log="$TMP_DIR/${name}.log"
  "$@" >"$log" 2>&1 &
  PIDS+=("$!")
  NAMES+=("$name")
  LOGS+=("$log")
}

launch "redline" go test -count=1 .
launch "govet" bash -c 'go list ./... | grep -v third_party | xargs go vet'
launch "mygo-vet-aiicons" "$MYGO_BIN" vet ./internal/aiicons
launch "mygo-vet-note" "$MYGO_BIN" vet ./internal/note
launch "mygo-vet-app" "$MYGO_BIN" vet ./internal/app
launch "extension" bash -c 'cd extension && npm test'
launch "ui-preview-unit" node --test .github/ui-preview/ui-preview.test.mjs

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

bash scripts/fast-test.sh --core

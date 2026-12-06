#!/usr/bin/env bash
# Generate release notes for a Gotero tag.
#
# Usage: scripts/release-notes.sh <tag> <end_ref> <out_file>
#
# Resolution order:
#   1. Hand-written section in CHANGELOG.md matching <version> (`## [0.1.2] ...`).
#   2. Optional DeepSeek summary of git commits since the previous v* tag (when
#      DEEPSEEK_API_KEY is set). Any API failure/timeout falls through cleanly.
#   3. Structured Markdown grouped by conventional commit type (feat/fix/perf/...).
#
# Always exits 0 so notes generation never blocks a release.
set -u

TAG="${1:-}"
END_REF="${2:-HEAD}"
OUT_FILE="${3:-}"

if [ -z "$TAG" ] || [ -z "$OUT_FILE" ]; then
  echo "Usage: $0 <tag> <end_ref> <out_file>" >&2
  exit 0
fi

VERSION="${TAG#v}"
mkdir -p "$(dirname "$OUT_FILE")"
: > "$OUT_FILE"

# 1. Prefer hand-written CHANGELOG.md entry when present.
if [ -f CHANGELOG.md ]; then
  awk -v ver="$VERSION" '
    /^##[[:space:]]+/ {
      if (in_sec) exit
      h = $2
      gsub(/^\[|\].*$/, "", h)
      sub(/^v/, "", h)
      if (h == ver) { in_sec=1; next }
    }
    in_sec { print }
  ' CHANGELOG.md > "$OUT_FILE"
  if [ -s "$OUT_FILE" ]; then
    echo "Using hand-written CHANGELOG.md section for $VERSION"
    exit 0
  fi
fi

# 2. Collect commits since the previous v* tag.
PREV_TAG="$(git tag --list 'v*' --sort=-v:refname | awk -v cur="$TAG" '$0 != cur { print; exit }')"
if [ -n "$PREV_TAG" ]; then
  RANGE="${PREV_TAG}..${END_REF}"
else
  RANGE="$END_REF"
fi

COMMITS="$(git log "$RANGE" --pretty=format:'%s' --no-merges 2>/dev/null || true)"
echo "Generating release notes from git range: $RANGE"

# 3. Optional DeepSeek summary (best-effort; never fails the release).
if [ -n "${DEEPSEEK_API_KEY:-}" ] && [ -n "$COMMITS" ] && command -v jq >/dev/null 2>&1; then
  PROMPT="请根据以下 Gotero 提交记录，生成简洁、面向终端用户的中文 Release Notes（Markdown 格式）。按功能/修复/性能优化等合理分组，忽略纯内部杂项或重复描述，直接输出正文，不要加顶层版本号标题或寒暄。

提交记录：
${COMMITS}"
  API_URL="${DEEPSEEK_URL:-https://api.deepseek.com/chat/completions}"
  MODEL="${DEEPSEEK_MODEL:-deepseek-chat}"
  RESP="$(curl -sS --max-time 60 "$API_URL" \
    -H "Content-Type: application/json" \
    -H "Authorization: Bearer ${DEEPSEEK_API_KEY}" \
    -d "$(jq -n --arg model "$MODEL" --arg prompt "$PROMPT" \
      '{model: $model, messages: [{role: "user", content: $prompt}]}')" 2>/dev/null || true)"
  SUMMARY="$(printf '%s' "$RESP" | jq -r '.choices[0].message.content // empty' 2>/dev/null || true)"
  if [ -n "$SUMMARY" ]; then
    printf '%s\n' "$SUMMARY" > "$OUT_FILE"
    echo "Generated release notes via DeepSeek ($MODEL)"
    exit 0
  fi
  echo "::warning::DeepSeek release notes unavailable; falling back to structured commit list."
fi

# 4. Deterministic fallback grouped by conventional commit prefix.
if [ -z "$COMMITS" ]; then
  printf 'Gotero %s release.\n' "$TAG" > "$OUT_FILE"
  exit 0
fi

FEATS=""
FIXES=""
PERFS=""
OTHERS=""

while IFS= read -r line; do
  [ -z "$line" ] && continue
  case "$line" in
    feat*|Feat*)
      FEATS="${FEATS}- ${line}\n"
      ;;
    fix*|Fix*)
      FIXES="${FIXES}- ${line}\n"
      ;;
    perf*|Perf*)
      PERFS="${PERFS}- ${line}\n"
      ;;
    *)
      OTHERS="${OTHERS}- ${line}\n"
      ;;
  esac
done <<< "$COMMITS"

{
  if [ -n "$FEATS" ]; then
    printf '### 新功能\n\n%b\n' "$FEATS"
  fi
  if [ -n "$FIXES" ]; then
    printf '### 修复\n\n%b\n' "$FIXES"
  fi
  if [ -n "$PERFS" ]; then
    printf '### 性能优化\n\n%b\n' "$PERFS"
  fi
  if [ -n "$OTHERS" ]; then
    printf '### 其他改进\n\n%b\n' "$OTHERS"
  fi
  if [ -n "$PREV_TAG" ]; then
    printf '**完整变更**: `%s...%s`\n' "$PREV_TAG" "$TAG"
  fi
} > "$OUT_FILE"

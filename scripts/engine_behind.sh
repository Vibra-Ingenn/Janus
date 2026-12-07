#!/usr/bin/env bash
# Prints how many llama.cpp release builds Janus is behind upstream (info only; exit 0 always).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
PIN_FILE="$ROOT/lib/linux/ENGINE_PIN.txt"

if [[ ! -f "$PIN_FILE" ]]
then
    echo "Janus engine: (no $PIN_FILE)"
    exit 0
fi

PIN_LINE=$(grep -E 'tag: b[0-9]+' "$PIN_FILE" | head -1 || true)
PIN=$(echo "$PIN_LINE" | grep -oE 'b[0-9]+' | head -1 || true)
if [[ -z "$PIN" ]]
then
    echo "Janus engine: (could not read pin from $PIN_FILE)"
    exit 0
fi
PIN_NUM="${PIN#b}"

NEWEST=""
if command -v gh >/dev/null 2>&1
then
    NEWEST=$(gh api 'repos/ggml-org/llama.cpp/releases?per_page=1' --jq '.[0].tag_name' 2>/dev/null || true)
fi
if [[ -z "$NEWEST" ]] && command -v curl >/dev/null 2>&1
then
    NEWEST=$(curl -fsSL 'https://api.github.com/repos/ggml-org/llama.cpp/releases?per_page=1' 2>/dev/null \
        | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/' || true)
fi

if [[ -z "$NEWEST" ]]
then
    echo "Janus engine: $PIN (newest: unavailable — no network or GitHub API error)"
    exit 0
fi

NEW_NUM="${NEWEST#b}"
BEHIND=$((10#$NEW_NUM - 10#$PIN_NUM))
if (( BEHIND < 0 ))
then
    BEHIND=0
fi

echo "Janus engine: $PIN, newest: $NEWEST, $BEHIND builds behind"
if (( BEHIND >= 40 ))
then
    echo "UPDATE NOW (limit 50)"
fi
exit 0
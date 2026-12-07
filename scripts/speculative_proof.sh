#!/usr/bin/env bash
# Row 29: 8B alone vs 8B+draft identical answer at temp 0, plus tok/s.
set -euo pipefail
ROOT="$HOME/Dev"
JANUS_REPO="$ROOT/janus"
MAIN="$JANUS_REPO/models/custom/Llama3.1-Vibra_Chef-q8-import.gguf"
DRAFT="$JANUS_REPO/models/base/Llama-3.2-1B-Instruct-Q4_K_M.gguf"
JANUS_BIN="/tmp/janus_job_bench"
MEASURE="$JANUS_REPO/scripts/measure_stream.py"
PROMPT='In one sentence, why is the sky blue?'
(cd "$JANUS_REPO" && GOWORK=off go build -o "$JANUS_BIN" ./cmd/janus)

kill_pid() { local p="$1"; [[ -n "$p" ]] && kill "$p" 2>/dev/null && wait "$p" 2>/dev/null || true; }

run_mode() {
  local label="$1"
  shift
  cd "$JANUS_REPO/lib/linux"
  export LD_LIBRARY_PATH="$PWD"
  env "$@" JANUS_LISTEN_ADDR=127.0.0.1:8995 JANUS_NO_BROWSER=1 JANUS_MODEL_PATH="$MAIN" \
    "$JANUS_BIN" >"$ROOT/_test/job_bench/out/spec_${label}.log" 2>&1 &
  local pid=$!
  for _ in $(seq 1 180); do curl -sf http://127.0.0.1:8995/engine/status >/dev/null && break; sleep 1; done
  sleep 3
  local chat
  chat=$(python3 - <<PY
import json,urllib.request
body=json.dumps({"model":"local","temperature":0,"max_tokens":48,"messages":[{"role":"user","content":"""$PROMPT"""}]}).encode()
d=json.load(urllib.request.urlopen(urllib.request.Request("http://127.0.0.1:8995/v1/chat/completions",data=body,headers={"Content-Type":"application/json"},method="POST"),timeout=300))
print(d["choices"][0]["message"]["content"].strip())
PY
)
  local bench
  bench=$(python3 "$MEASURE" 127.0.0.1:8995 20 "$PROMPT" 2>/dev/null | head -1)
  kill_pid "$pid"
  echo "$label|$chat|$bench"
}

echo "# speculative proof $(date -u +%Y-%m-%d)"
r1=$(run_mode solo)
r2=$(run_mode draft JANUS_DRAFT_MODEL="$DRAFT" JANUS_SPECULATIVE=1)
python3 - "$r1" "$r2" "$DRAFT" <<'PY'
import sys
a,b,draft=sys.argv[1:4]
la,ans_a,perf_a=a.split("|",2)
lb,ans_b,perf_b=b.split("|",2)
print(f"draft model: {draft}")
print(f"solo answer:   {ans_a}")
print(f"draft answer:  {ans_b}")
print(f"identical: {ans_a.strip()==ans_b.strip()}")
print(f"solo:   {perf_a}")
print(f"draft:  {perf_b}")
PY

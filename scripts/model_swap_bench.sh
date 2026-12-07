#!/usr/bin/env bash
# Measure model swap time on Janus (card row 30 helper).
set -euo pipefail
JANUS_BIN="${JANUS_BENCH_BIN:-/tmp/janus_job_bench}"
ROOT="$HOME/Dev/janus"
MODEL_3B="$ROOT/models/custom/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf"
MODEL_8B="$ROOT/models/custom/Llama3.1-Vibra_Chef-q8-import.gguf"
cd "$ROOT/lib/linux"
export LD_LIBRARY_PATH="$PWD"
export JANUS_LISTEN_ADDR=127.0.0.1:8995
export JANUS_NO_BROWSER=1

kill_pid() {
  local pid="$1"
  [[ -n "$pid" ]] && kill "$pid" 2>/dev/null && wait "$pid" 2>/dev/null || true
}

swap_once() {
  local warm="$1"
  local from="$2"
  local to="$3"
  export JANUS_WARM_MODELS="$warm"
  JANUS_MODEL_PATH="$from" "$JANUS_BIN" >/tmp/janus_swap.log 2>&1 &
  local pid=$!
  for _ in $(seq 1 60); do
    curl -sf http://127.0.0.1:8995/engine/status >/dev/null && break
    sleep 1
  done
  local start end
  start=$(date +%s.%N)
  curl -sf -X POST http://127.0.0.1:8995/models/load \
    -H 'Content-Type: application/json' \
    -d "{\"model_path\":\"$to\"}" >/dev/null
  for _ in $(seq 1 120); do
  st=$(curl -sf http://127.0.0.1:8995/engine/status)
  echo "$st" | grep -q "$(basename "$to")" && break
    sleep 0.5
  done
  end=$(date +%s.%N)
  kill_pid "$pid"
  python3 - "$start" "$end" <<'PY'
import sys
a,b=sys.argv[1:3]
print(f"{float(b)-float(a):.3f}")
PY
}

echo "3B -> 8B warm=1: $(swap_once 1 "$MODEL_3B" "$MODEL_8B")s"
echo "8B -> 3B warm=1: $(swap_once 1 "$MODEL_8B" "$MODEL_3B")s"
echo "3B -> 8B warm=0: $(swap_once 0 "$MODEL_3B" "$MODEL_8B")s"

#!/usr/bin/env bash
# Row 28 reopen: prove measure_stream.py matches speed_test.ps1 logic (median of 3).
set -euo pipefail
ROOT="$HOME/Dev"
JANUS_REPO="$ROOT/janus"
MODEL="${1:-$JANUS_REPO/models/custom/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf}"
MODEL_BASE="$(basename "$MODEL")"
JANUS_SCRATCH="${JANUS_BENCH_SCRATCH:-$ROOT/_test/job_bench/janus_scratch_empty}"
JANUS_BIN="${JANUS_BENCH_BIN:-/tmp/janus_job_bench}"
MEASURE="$JANUS_REPO/scripts/measure_stream.py"
LOG="$ROOT/_test/job_bench/out/speed_proof.log"

mkdir -p "$ROOT/_test/job_bench/out" "$JANUS_SCRATCH/data"
(cd "$JANUS_REPO" && GOWORK=off go build -o "$JANUS_BIN" ./cmd/janus)

rm -f "$JANUS_SCRATCH/data/model-settings.json"
for f in "$JANUS_REPO/lib/linux"/*.so*; do
  [[ -e "$f" ]] || continue
  ln -sfn "$f" "$JANUS_SCRATCH/$(basename "$f")"
done

cd "$JANUS_SCRATCH"
export LD_LIBRARY_PATH="$JANUS_REPO/lib/linux"
JANUS_LISTEN_ADDR=127.0.0.1:8995 JANUS_NO_BROWSER=1 JANUS_MODEL_PATH="$MODEL" \
  "$JANUS_BIN" >"$LOG" 2>&1 &
PID=$!

cleanup() { kill "$PID" 2>/dev/null; wait "$PID" 2>/dev/null || true; }
trap cleanup EXIT

for _ in $(seq 1 120); do
  if grep -q "engine: loading model.*${MODEL_BASE}" "$LOG" 2>/dev/null; then
    break
  fi
  if grep -q "Vibra_Chef\|Chef-q8" "$LOG" 2>/dev/null; then
    echo "FAIL: wrong model in log" >&2
    tail -5 "$LOG" >&2
    exit 1
  fi
  sleep 1
done

for _ in $(seq 1 90); do
  curl -sf http://127.0.0.1:8995/engine/status >/dev/null && break
  sleep 1
done

echo "# speed proof $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "model_log: $(grep 'engine: loading model' "$LOG" | tail -1)"
python3 "$MEASURE" 127.0.0.1:8995 speed_test
python3 - "$MEASURE" <<'PY'
import importlib.util, statistics, sys
from pathlib import Path
spec = importlib.util.spec_from_file_location("measure_stream", sys.argv[1])
mod = importlib.util.module_from_spec(spec)
spec.loader.exec_module(mod)
host = "127.0.0.1:8995"
prompt = "Write a 300-word story about a lighthouse."
rates = []
for i in range(1, 4):
    ttft, tps, tokens, _ = mod.measure_once(host, prompt, max_tokens=128)
    print(f"Run {i}: {tps:.2f} tok/s ({tokens - 1} gen tokens, ttft={ttft:.3f}s)")
    rates.append(tps)
rates.sort()
print(f"Median answer speed: {rates[1]:.2f} tok/s (same formula as scripts/speed_test.ps1)")
PY

#!/usr/bin/env bash
# Row 28: try flash/KV/ubatch combos (~20s stream each), save fastest matching answer.
set -euo pipefail
ROOT="$HOME/Dev"
JANUS_REPO="$ROOT/janus"
export JANUS_REPO
MODEL="${1:-$JANUS_REPO/models/custom/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf}"
MODEL_BASE="$(basename "$MODEL")"
JANUS_SCRATCH="${JANUS_BENCH_SCRATCH:-$ROOT/_test/job_bench/janus_scratch_empty}"
JANUS_BIN="${JANUS_BENCH_BIN:-/tmp/janus_job_bench}"
MEASURE="$JANUS_REPO/scripts/measure_stream.py"
PROMPT='In exactly five words: why is the sky blue?'
OUT_DIR="$ROOT/_test/job_bench/out"
mkdir -p "$OUT_DIR" "$JANUS_SCRATCH/data"

(cd "$JANUS_REPO" && GOWORK=off go build -o "$JANUS_BIN" ./cmd/janus)

kill_pid() { local p="$1"; [[ -n "$p" ]] && kill "$p" 2>/dev/null && wait "$p" 2>/dev/null || true; }

scratch_janus() {
  rm -f "$JANUS_SCRATCH/data/model-settings.json"
  for f in "$JANUS_REPO/lib/linux"/*.so*; do
    [[ -e "$f" ]] || continue
    ln -sfn "$f" "$JANUS_SCRATCH/$(basename "$f")"
  done
}

wait_model_loaded() {
  local log="$1"
  local pid="$2"
  for _ in $(seq 1 120); do
    if grep -q "engine: loading model.*${MODEL_BASE}" "$log" 2>/dev/null; then
      return 0
    fi
    if grep -q "engine: loading model.*Vibra_Chef\|engine: loading model.*8B\|Chef-q8" "$log" 2>/dev/null; then
      echo "autotune: wrong model in log (expected ${MODEL_BASE})" >&2
      tail -8 "$log" >&2
      kill_pid "$pid"
      exit 1
    fi
    if ! kill -0 "$pid" 2>/dev/null; then
      tail -20 "$log" >&2
      exit 1
    fi
    sleep 1
  done
  echo "autotune: model load timeout" >&2
  kill_pid "$pid"
  exit 1
}

run_combo() {
  local label="$1"
  shift
  scratch_janus
  local log="$OUT_DIR/autotune_${label}.log"
  cd "$JANUS_SCRATCH"
  export LD_LIBRARY_PATH="$JANUS_REPO/lib/linux"
  env "$@" JANUS_LISTEN_ADDR=127.0.0.1:8995 JANUS_NO_BROWSER=1 JANUS_MODEL_PATH="$MODEL" \
    "$JANUS_BIN" >"$log" 2>&1 &
  local pid=$!
  wait_model_loaded "$log" "$pid"
  for _ in $(seq 1 60); do
    curl -sf http://127.0.0.1:8995/engine/status >/dev/null && break
    sleep 1
  done
  sleep 1
  local out
  out=$(python3 "$MEASURE" 127.0.0.1:8995 20 "$PROMPT" 2>/dev/null || echo "ttft=0 tps=0")
  local tps ans
  tps=$(echo "$out" | head -1 | sed -n 's/.*tps=\([0-9.]*\).*/\1/p')
  ans=$(echo "$out" | tail -1)
  kill_pid "$pid"
  echo "${label}|${tps:-0}|${ans}"
}

rows=()
rows+=("$(run_combo default)")
rows+=("$(run_combo flash_on JANUS_FLASH_ATTN=1)")
rows+=("$(run_combo flash_off JANUS_FLASH_ATTN=0)")
rows+=("$(run_combo kv_q8 JANUS_KV_TYPE_K=8 JANUS_KV_TYPE_V=8)")
rows+=("$(run_combo ub512 JANUS_N_UBATCH=512)")
rows+=("$(run_combo ub1024 JANUS_N_UBATCH=1024)")

export JANUS_SETTINGS_PATH="$JANUS_SCRATCH/data/model-settings.json"
python3 - "$MODEL" "${rows[@]}" <<'PY'
import json, os, sys
from pathlib import Path
model = sys.argv[1]
rows = sys.argv[2:]
parsed = [r.split("|", 2) for r in rows]
base_ans = parsed[0][2].strip().lower()
best = parsed[0]
for r in parsed:
    if r[2].strip().lower() == base_ans and float(r[1]) > float(best[1]):
        best = r
settings = Path(os.environ.get("JANUS_SETTINGS_PATH", "data/model-settings.json"))
doc = json.loads(settings.read_text()) if settings.is_file() else {}
prof = doc.setdefault("profiles", {}).setdefault(model, {})
prof["autotune_note"] = f"2026-11-09 winner {best[0]} {best[1]} tok/s (20s stream)"
if best[0] == "flash_on":
    prof["flash_attn"] = 1
elif best[0] == "flash_off":
    prof["flash_attn"] = 0
elif best[0] == "kv_q8":
    prof["kv_type_k"], prof["kv_type_v"] = 8, 8
elif best[0] == "ub512":
    prof["n_ubatch"] = 512
elif best[0] == "ub1024":
    prof["n_ubatch"] = 1024
settings.parent.mkdir(parents=True, exist_ok=True)
settings.write_text(json.dumps(doc, indent=2) + "\n")
print("# autotune sweep", os.environ.get("JANUS_SETTINGS_PATH", ""))
print(f"baseline answer: {parsed[0][2]!r}")
for r in parsed:
    mark = "OK" if r[2].strip().lower() == base_ans else "DIFF"
    print(f"  {r[0]:12s} {float(r[1]):6.2f} tok/s  [{mark}] {r[2][:50]}")
print(f"WINNER: {best[0]} ({best[1]} tok/s)")
PY

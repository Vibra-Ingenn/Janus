#!/usr/bin/env bash
# Row 28: largest n_ctx that fits for 8B with f16 vs q8_0 KV.
set -euo pipefail
ROOT="$HOME/Dev"
JANUS_REPO="$ROOT/janus"
MODEL="$JANUS_REPO/models/custom/Llama3.1-Vibra_Chef-q8-import.gguf"
MODEL_BASE="$(basename "$MODEL")"
JANUS_SCRATCH="${JANUS_BENCH_SCRATCH:-$ROOT/_test/job_bench/janus_scratch_8b}"
JANUS_BIN="${JANUS_BENCH_BIN:-/tmp/janus_job_bench}"
OUT_DIR="$ROOT/_test/job_bench/out"
mkdir -p "$OUT_DIR" "$JANUS_SCRATCH/data"

(cd "$JANUS_REPO" && GOWORK=off go build -o "$JANUS_BIN" ./cmd/janus)

scratch_janus() {
  rm -f "$JANUS_SCRATCH/data/model-settings.json"
  for f in "$JANUS_REPO/lib/linux"/*.so*; do
    [[ -e "$f" ]] || continue
    ln -sfn "$f" "$JANUS_SCRATCH/$(basename "$f")"
  done
}

try_ctx() {
  local label="$1"
  local want_ctx="$2"
  shift 2
  scratch_janus
  local log="$OUT_DIR/context_fit_${label}_${want_ctx}.log"
  cd "$JANUS_SCRATCH"
  export LD_LIBRARY_PATH="$JANUS_REPO/lib/linux"
  env "$@" JANUS_CTX_SIZE="$want_ctx" JANUS_LISTEN_ADDR=127.0.0.1:8995 JANUS_NO_BROWSER=1 JANUS_MODEL_PATH="$MODEL" \
    "$JANUS_BIN" >"$log" 2>&1 &
  local pid=$!
  for _ in $(seq 1 180); do
    if grep -q "engine: loading model.*${MODEL_BASE}" "$log" 2>/dev/null \
      && curl -sf http://127.0.0.1:8995/engine/status >/dev/null 2>&1; then
      local ctx
      ctx=$(curl -sf http://127.0.0.1:8995/engine/status | python3 -c "import sys,json; print(json.load(sys.stdin).get('ctx_size',0))")
      echo "$label n_ctx=$want_ctx model_log: $(grep 'engine: loading model' "$log" | tail -1)"
      kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null || true
      echo "$label n_ctx=$want_ctx largest_ctx=$ctx"
      return 0
    fi
    if grep -q "engine: loading model.*Vibra-Llama-3B" "$log" 2>/dev/null; then
      echo "$label wrong_model_3B" >&2
      kill "$pid" 2>/dev/null || true
      return 1
    fi
    if ! kill -0 "$pid" 2>/dev/null; then
      if grep -qE 'GPU out of memory|no room for|CUDA error' "$log"; then
        echo "$label n_ctx=$want_ctx failed_OOM"
        return 0
      fi
      echo "$label n_ctx=$want_ctx failed_see_log"
      tail -10 "$log" >&2
      return 1
    fi
    sleep 1
  done
  kill "$pid" 2>/dev/null || true
  echo "$label n_ctx=$want_ctx timeout"
}

largest_fit_report() {
  local mode="$1"
  shift
  local last_ok=0
  local ctx result
  for ctx in 16384 32768 65536 131072; do
    result=$(try_ctx "$mode" "$ctx" "$@" 2>&1 | tee /dev/stderr | tail -1)
    if [[ "$result" == *failed_OOM* ]] || [[ "$result" == *failed_see_log* ]] || [[ "$result" == *timeout* ]]; then
      echo "$mode largest_ctx_that_fits=$last_ok"
      return 0
    fi
    if [[ "$result" == *largest_ctx=$ctx* ]]; then
      last_ok=$ctx
    fi
  done
  echo "$mode largest_ctx_that_fits=$last_ok"
}

echo "# context fit 8B $(date -u +%Y-%m-%d)"
largest_fit_report f16_default
largest_fit_report kv_q8 JANUS_KV_TYPE_K=8 JANUS_KV_TYPE_V=8

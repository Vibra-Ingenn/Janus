#!/usr/bin/env bash
# Job benchmark: Vibe recipes vs llama-server (defaults) vs Janus.
set -euo pipefail

ROOT="${JANUS_BENCH_ROOT:-$HOME/Dev}"
JANUS_REPO="${JANUS_BENCH_REPO:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"
VIBRA="/tmp/vibra_bench_test"
(cd "$ROOT/Vibra-Ingenn" && GOWORK=off go build -o "$VIBRA" ./cmd/vibra)

MODEL="${JANUS_BENCH_MODEL:-$JANUS_REPO/models/custom/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf}"
MODEL_BASE="$(basename "$MODEL")"
JANUS_SCRATCH="${JANUS_BENCH_SCRATCH:-$ROOT/_test/job_bench/janus_scratch_empty}"
LLAMA_DIR="$ROOT/_test/llamacpp_b12098_linux/llama-b12098"
LLAMA_SERVER="$LLAMA_DIR/llama-server"
JANUS_BIN="${JANUS_BENCH_BIN:-/tmp/janus_job_bench}"
MANIFEST="$ROOT/_test/job_bench/manifest.tsv"
HISTORY="${JANUS_BENCH_HISTORY:-/tmp/janus_job_bench_history.csv}"
RUNS="${JANUS_BENCH_RUNS:-3}"
DATE="$(date -u +%Y-%m-%d)"
BENCH_NOTE="${JANUS_BENCH_NOTE:-janus job bench}"

mkdir -p "$(dirname "$HISTORY")"
if [[ ! -f "$HISTORY" ]]; then
  echo "date,version,recipe,server,total_s,first_word_s,calls,correct,note" >>"$HISTORY"
fi

(cd "$JANUS_REPO" && GOWORK=off go build -o "$JANUS_BIN" ./cmd/janus)

kill_pid() {
  local pid="$1"
  if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
}

start_llama() {
  local log="$ROOT/_test/job_bench/out/llama_server.log"
  export LD_LIBRARY_PATH="$LLAMA_DIR"
  "$LLAMA_SERVER" -m "$MODEL" --port 8996 -ngl 99 >"$log" 2>&1 &
  echo $!
}

scratch_janus() {
  mkdir -p "$JANUS_SCRATCH/data"
  rm -f "$JANUS_SCRATCH/data/model-settings.json"
  # Empty cwd so data/model-settings.json does not stick; still need engine .so like lib/linux.
  for f in "$JANUS_REPO/lib/linux"/*.so*; do
    [[ -e "$f" ]] || continue
    ln -sfn "$f" "$JANUS_SCRATCH/$(basename "$f")"
  done
}

start_janus() {
  local log="$ROOT/_test/job_bench/out/janus_bench.log"
  scratch_janus
  cd "$JANUS_SCRATCH"
  export LD_LIBRARY_PATH="$JANUS_REPO/lib/linux"
  JANUS_LISTEN_ADDR=127.0.0.1:8995 JANUS_NO_BROWSER=1 JANUS_MODEL_PATH="$MODEL" \
    "$JANUS_BIN" >"$log" 2>&1 &
  echo $!
}

# Fail unless the log shows the bench model actually loading (not a saved 8B profile).
wait_model_loaded() {
  local log="$1"
  local pid="$2"
  for _ in $(seq 1 120); do
    if grep -q "engine: loading model.*${MODEL_BASE}" "$log" 2>/dev/null; then
      return 0
    fi
    if grep -q "engine: loading model.*Vibra_Chef\|engine: loading model.*8B\|Chef-q8" "$log" 2>/dev/null; then
      echo "janus bench: wrong model in log (expected ${MODEL_BASE})" >&2
      tail -5 "$log" >&2
      kill_pid "$pid"
      exit 1
    fi
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "janus exited before model load" >&2
      tail -20 "$log" >&2
      exit 1
    fi
    sleep 1
  done
  echo "timeout waiting for engine: loading model ${MODEL_BASE}" >&2
  tail -20 "$log" >&2
  kill_pid "$pid"
  exit 1
}

wait_http() {
  local url="$1"
  local pid="$2"
  for _ in $(seq 1 90); do
    if curl -sf "$url" >/dev/null 2>&1; then
      return 0
    fi
    if ! kill -0 "$pid" 2>/dev/null; then
      echo "server exited early (pid $pid)" >&2
      return 1
    fi
    sleep 1
  done
  echo "timeout waiting for $url" >&2
  return 1
}

median_of() {
  python3 - "$@" <<'PY'
import statistics, sys
print(f"{statistics.median([float(x) for x in sys.argv[1:]]):.3f}")
PY
}

run_recipe_once() {
  local host_port="$1"
  local recipe="$2"
  local inputs="$3"
  local logfile="$4"
  export VIBRA_AI_HOST="$host_port"
  export VIBRA_LOCAL_TARGET=janus
  local tmp
  tmp="$(mktemp)"
  python3 - "$recipe" "$inputs" "$tmp" <<'PY'
import json, pathlib, sys
recipe_path, inputs_json, out = sys.argv[1:4]
data = pathlib.Path(recipe_path).read_text()
doc = json.loads(inputs_json)
for k, v in doc.items():
    data = data.replace("{{"+k+"}}", str(v))
pathlib.Path(out).write_text(data)
PY
  local start end
  start="$(date +%s.%N)"
  if "$VIBRA" run "$tmp" >"$logfile" 2>&1; then
    end="$(date +%s.%N)"
    local total first
    total="$(python3 - "$start" "$end" <<'PY'
import sys
a,b=sys.argv[1:3]
print(float(b)-float(a))
PY
)"
    first="$(python3 "$JANUS_REPO/scripts/job_bench_parse.py" first_ai "$logfile")"
    rm -f "$tmp"
    echo "${total}|${first}"
  else
    rm -f "$tmp"
    echo "FAIL"
    return 1
  fi
}

scratch_janus
echo "# Job bench — $DATE"
echo "Model: $MODEL"
echo "Janus cwd (empty data): $JANUS_SCRATCH"
echo "Note: $BENCH_NOTE"
echo ""
printf "%-16s %-10s %-10s %-10s %-10s %-8s %-8s\n" "recipe" "llama_s" "janus_s" "llama_1w" "janus_1w" "calls" "ok"

while IFS=$'\t' read -r name recipe_path inputs_json correct_if; do
  [[ "$name" == "name" ]] && continue
  [[ -z "$name" ]] && continue
  if [[ "$name" == "repeat_prompt" ]]; then
    recipe_path="$ROOT/_test/job_bench/recipes/repeat_system_calls.json"
  fi

  lp="$ROOT/_test/job_bench/out/llama_${name}.pid"
  jp="$ROOT/_test/job_bench/out/janus_${name}.pid"

  llama_times=()
  janus_times=()
  llama_first=()
  janus_first=()
  mkdir -p "$ROOT/_test/job_bench/out"
  if [[ "$name" == "two_models" ]]; then
    echo "(two_models is Janus-only — llama-server cannot hot-swap models mid-recipe)" >&2
  else
  lpid="$(start_llama)"
  echo "$lpid" >"$lp"
  wait_http "http://127.0.0.1:8996/health" "$lpid" || wait_http "http://127.0.0.1:8996/v1/models" "$lpid"
  ri=0
  for _ in $(seq 1 "$RUNS"); do
    ri=$((ri + 1))
    t="$(run_recipe_once "127.0.0.1:8996" "$recipe_path" "$inputs_json" "$ROOT/_test/job_bench/out/${name}_llama_${ri}.log" || echo FAIL)"
    if [[ "$t" != "FAIL" ]]; then
      llama_times+=("${t%%|*}") 
      llama_first+=("${t##*|}")
    fi
  done
  kill_pid "$lpid"
  fi

  jpid="$(start_janus)"
  echo "$jpid" >"$jp"
  janus_log="$ROOT/_test/job_bench/out/janus_bench.log"
  wait_http "http://127.0.0.1:8995/engine/status" "$jpid"
  wait_model_loaded "$janus_log" "$jpid"
  ri=0
  for _ in $(seq 1 "$RUNS"); do
    ri=$((ri + 1))
    t="$(run_recipe_once "127.0.0.1:8995" "$recipe_path" "$inputs_json" "$ROOT/_test/job_bench/out/${name}_janus_${ri}.log" || echo FAIL)"
    if [[ "$t" != "FAIL" ]]; then
      janus_times+=("${t%%|*}") 
      janus_first+=("${t##*|}")
    fi
  done
  kill_pid "$jpid"

  if ((${#janus_times[@]} < 1)); then
    echo "$name: FAILED"
    continue
  fi
  if ((${#llama_times[@]} < 1)); then
    lm="n/a"
    lf="n/a"
  else
    lm="$(median_of "${llama_times[@]}")"
  fi
  jm="$(median_of "${janus_times[@]}")"
  llama_f_ok=()
  janus_f_ok=()
  for x in "${llama_first[@]}"; do [[ "$x" != "FAIL" && -n "$x" ]] && llama_f_ok+=("$x"); done
  for x in "${janus_first[@]}"; do [[ "$x" != "FAIL" && -n "$x" ]] && janus_f_ok+=("$x"); done
  if ((${#llama_f_ok[@]} < 1)); then
    lf="n/a"
  else
    lf="$(median_of "${llama_f_ok[@]}")"
  fi
  jf="$(median_of "${janus_f_ok[@]}")"
  correct="$(python3 "$JANUS_REPO/scripts/job_bench_parse.py" correct "$name" "$correct_if" "$ROOT")"
  calls="?"
  if [[ "$name" == "repeat_prompt" ]]; then calls=3; fi
  if [[ "$name" == "bills_loop" ]]; then calls=2; fi
  if [[ "$name" == "two_models" ]]; then calls=2; fi
  if [[ "$name" == "summarise" || "$name" == "code_review" || "$name" == "letter" ]]; then calls=1; fi
  printf "%-16s %-10s %-10s %-10s %-10s %-8s %-8s\n" "$name" "$lm" "$jm" "$lf" "$jf" "$calls" "$correct"
  echo "$DATE,bench,$name,llama.cpp,$lm,$lf,${calls},${correct},$BENCH_NOTE" >>"$HISTORY"
  echo "$DATE,bench,$name,janus,$jm,$jf,${calls},${correct},$BENCH_NOTE" >>"$HISTORY"
done <"$MANIFEST"

echo ""
echo "Appended to $HISTORY"

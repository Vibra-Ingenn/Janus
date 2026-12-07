#!/usr/bin/env bash
# GPU engine check: load models and run short prompts (set CUDA/GGML device indices for your test machine).
# Loads each custom model, runs three short prompts, prints tok/s beside docs/speed_history.csv.
# Usage:
#   scripts/gpu_check_engine.sh
#   scripts/gpu_check_engine.sh /path/to/a.gguf /path/to/b.gguf
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MODELS_ROOT="${JANUS_MODELS:-$ROOT/models}"
DEFAULTS=(
	"$MODELS_ROOT/custom/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf"
	"$MODELS_ROOT/custom/Vibra-Llama-PRO-8B-Q8_0.gguf"
	"$MODELS_ROOT/custom/Lexi-8B-Recipe-v7-Q8_0.gguf"
)

if [[ $# -gt 0 ]]; then
	MODELS=("$@")
else
	MODELS=("${DEFAULTS[@]}")
fi

# Default device indices match a dual-GPU test box; override when yours differs.
export CUDA_VISIBLE_DEVICES="${CUDA_VISIBLE_DEVICES:-0}"
export GGML_VK_VISIBLE_DEVICES="${GGML_VK_VISIBLE_DEVICES:-0}"
export LD_LIBRARY_PATH="$ROOT/lib/linux${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"

BIN="$ROOT/dist/janus-gpu-check"
PIDFILE="$ROOT/.gpu_check_janus.pid"
PORT="${JANUS_CHECK_PORT:-8996}"
LISTEN="127.0.0.1:$PORT"

cleanup() {
	if [[ -f "$PIDFILE" ]]; then
		pid="$(cat "$PIDFILE")"
		if kill -0 "$pid" 2>/dev/null; then
			kill "$pid" 2>/dev/null || true
			for _ in 1 2 3 4 5; do
				kill -0 "$pid" 2>/dev/null || break
				sleep 0.5
			done
		fi
		rm -f "$PIDFILE"
	fi
}
trap cleanup EXIT

GOWORK=off go build -ldflags "-s -w" -o "$BIN" ./cmd/janus

echo "=== speed_history.csv (before) ==="
if [[ -f "$ROOT/docs/speed_history.csv" ]]; then
	head -5 "$ROOT/docs/speed_history.csv"
fi

cd "$ROOT"
mkdir -p logs data
: >logs/gpu_check.log
JANUS_LISTEN_ADDR="$LISTEN" JANUS_NO_BROWSER=1 JANUS_DEFER_MODEL_LOAD=1 "$BIN" >>logs/gpu_check.log 2>&1 &
echo $! >"$PIDFILE"
sleep 1

wait_context_ready() {
	local start_line="$1"
	local _ i
	for _ in $(seq 1 180); do
		if tail -n +"$start_line" logs/gpu_check.log 2>/dev/null | grep -q 'context created OK'; then
			return 0
		fi
		if tail -n +"$start_line" logs/gpu_check.log 2>/dev/null | grep -qE 'model load failed|context create failed'; then
			return 1
		fi
		sleep 1
	done
	return 1
}

for _ in $(seq 1 60); do
	if curl -sf "http://$LISTEN/health" >/dev/null 2>&1; then break; fi
	sleep 1
done

PROMPTS=(
	"What is 2+2? One word."
	"Name one color. One word."
	"Say hello in one word."
)

for model in "${MODELS[@]}"; do
	if [[ ! -f "$model" ]]; then
		echo "SKIP missing: $model"
		continue
	fi
	echo ""
	echo "=== model: $model ==="
	log_line=$(( $(wc -l < logs/gpu_check.log) + 1 ))
	curl -sf -X POST "http://$LISTEN/models/load" \
		-H 'Content-Type: application/json' \
		-d "{\"model_path\":\"$model\",\"gpu_layers\":-1}" || {
		echo "LOAD FAIL: $model"
		continue
	}
	if ! wait_context_ready "$log_line"; then
		echo "LOAD FAIL (no context created OK):"
		tail -20 logs/gpu_check.log
		continue
	fi
	tps_sum=0
	tps_n=0
	for p in "${PROMPTS[@]}"; do
		body=$(PROMPT="$p" python3 -c 'import json,os; print(json.dumps({"model":"local","messages":[{"role":"user","content":os.environ["PROMPT"]}],"max_tokens":32}))')
		t0=$(date +%s%N)
		out=$(curl -sf -X POST "http://$LISTEN/v1/chat/completions" \
			-H 'Content-Type: application/json' \
			-d "$body")
		t1=$(date +%s%N)
		ms=$(( (t1 - t0) / 1000000 ))
		comp=$(echo "$out" | python3 -c "import sys,json; d=json.load(sys.stdin); print(d.get('usage',{}).get('completion_tokens',0))")
		ans=$(echo "$out" | python3 -c "import sys,json; d=json.load(sys.stdin); print(d['choices'][0]['message']['content'][:80])")
		if [[ "$comp" -gt 0 ]]; then
			tps=$(python3 -c "print(round($comp/($ms/1000.0),2))")
			tps_sum=$(python3 -c "print($tps_sum+$tps)")
			tps_n=$((tps_n + 1))
			echo "  prompt: $p"
			echo "  answer: $ans"
			echo "  completion_tokens=$comp time_ms=$ms approx_tps=$tps"
		else
			echo "  FAIL prompt: $p"
			echo "$out"
		fi
	done
	if [[ "$tps_n" -gt 0 ]]; then
		avg=$(python3 -c "print(round($tps_sum/$tps_n,2))")
		echo "  AVG approx_tps=$avg (add row to docs/speed_history.csv after judge confirms)"
	fi
	curl -sf -X POST "http://$LISTEN/models/unload" -H 'Content-Type: application/json' -d '{}' >/dev/null || true
done

echo ""
echo "=== stopped PID $(cat "$PIDFILE" 2>/dev/null || echo none) ==="
cleanup
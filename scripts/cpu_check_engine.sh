#!/usr/bin/env bash
# CPU-only smoke test (gpu_layers=0). For builder or judge when a model file exists.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
MODELS_ROOT="${JANUS_MODELS:-$HOME/Dev/janus/models}"
DEFAULT_CUSTOM="$MODELS_ROOT/custom/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf"
DEFAULT_LOOSE="$MODELS_ROOT/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf"
MODEL="${1:-}"
if [[ -z "$MODEL" ]]; then
	if [[ -f "$DEFAULT_CUSTOM" ]]; then
		MODEL="$DEFAULT_CUSTOM"
	elif [[ -f "$DEFAULT_LOOSE" ]]; then
		MODEL="$DEFAULT_LOOSE"
	else
		echo "MISSING_MODEL: tried $DEFAULT_CUSTOM and $DEFAULT_LOOSE"
		exit 2
	fi
fi
PORT="${JANUS_CHECK_PORT:-8998}"
LISTEN="127.0.0.1:$PORT"
BIN="$ROOT/dist/janus-cpu-check"
PIDFILE="$ROOT/.cpu_check_janus.pid"

export LD_LIBRARY_PATH="$ROOT/lib/linux${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"

cleanup() {
	if [[ -f "$PIDFILE" ]]; then
		pid="$(cat "$PIDFILE")"
		kill "$pid" 2>/dev/null || true
		rm -f "$PIDFILE"
	fi
}
trap cleanup EXIT

if [[ ! -f "$MODEL" ]]; then
	echo "MISSING_MODEL: $MODEL"
	exit 2
fi

GOWORK=off go build -ldflags "-s -w" -o "$BIN" ./cmd/janus
cd "$ROOT"
mkdir -p logs data
: >logs/cpu_check.log
JANUS_LISTEN_ADDR="$LISTEN" JANUS_NO_BROWSER=1 JANUS_GPU_LAYERS=0 "$BIN" >>logs/cpu_check.log 2>&1 &
echo $! >"$PIDFILE"

for _ in $(seq 1 60); do
	if curl -sf "http://$LISTEN/health" >/dev/null 2>&1; then break; fi
	sleep 1
done

curl -sf -X POST "http://$LISTEN/models/load" \
	-H 'Content-Type: application/json' \
	-d "{\"model_path\":\"$MODEL\",\"gpu_layers\":0}"

for _ in $(seq 1 180); do
	if grep -q 'context created OK' logs/cpu_check.log 2>/dev/null; then break; fi
	if grep -q 'model load failed\|context create failed' logs/cpu_check.log 2>/dev/null; then
		tail -30 logs/cpu_check.log
		exit 1
	fi
	sleep 1
done
if ! grep -q 'context created OK' logs/cpu_check.log 2>/dev/null; then
	echo "TIMEOUT waiting for context created OK"
	tail -30 logs/cpu_check.log
	exit 1
fi

out=$(curl -sf -X POST "http://$LISTEN/v1/chat/completions" \
	-H 'Content-Type: application/json' \
	-d '{"model":"local","messages":[{"role":"user","content":"What is 2+2? Answer in one word."}],"max_tokens":16}')

echo "$out"
cleanup
#!/usr/bin/env bash
# Reorganize ~/Dev/janus/models (dry-run by default). Never deletes .gguf files.
# Usage: scripts/tidy_models.sh          # print planned moves
#        scripts/tidy_models.sh --go     # perform moves (Claude at merge time)
set -euo pipefail

MODELS="${JANUS_MODELS_DIR:-$HOME/Dev/janus/models}"
REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DOCS_TESTS="$REPO_ROOT/docs/model-tests"
README_SRC="$REPO_ROOT/models/README.md"
GO=false
if [[ "${1:-}" == "--go" ]]; then
	GO=true
fi

run_mv() {
	src="$1"
	dst="$2"
	if [[ ! -e "$src" ]]; then
		return 0
	fi
	echo "mv $src -> $dst"
	if $GO; then
		mkdir -p "$(dirname "$dst")"
		mv "$src" "$dst"
	fi
}

mkdir -p "$DOCS_TESTS" 2>/dev/null || true

for sub in custom base testing; do
	echo "mkdir -p $MODELS/$sub"
	$GO && mkdir -p "$MODELS/$sub"
done

for gguf in \
	"$MODELS/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf" \
	"$MODELS/fine-tunes/Vibra-Llama-PRO-8B-Q8_0.gguf" \
	"$MODELS/recipe-writer/Lexi-8B-Recipe-v7-Q8_0.gguf"
do
	if [[ -f "$gguf" ]]; then
		base="$(basename "$gguf")"
		run_mv "$gguf" "$MODELS/custom/$base"
	fi
done

if [[ -f "$MODELS/fine-tunes/INDEX.txt" ]]; then
	run_mv "$MODELS/fine-tunes/INDEX.txt" "$DOCS_TESTS/fine-tunes-INDEX.txt"
fi
if [[ -d "$MODELS/fine-tunes/export_notes" ]]; then
	run_mv "$MODELS/fine-tunes/export_notes" "$DOCS_TESTS/fine-tunes-export_notes"
fi

for f in \
	debug.log \
	demo_burp_sql_injection_recipe.json \
	MODEL_SMARTS_RESULTS.txt \
	MODEL_SMARTS_RUN.log \
	MODEL_SMARTS_2025-09-01.log \
	MODEL_SMARTS_2025-09-01.txt \
	MODEL_SMARTS_2025-09-06.log \
	MODEL_SMARTS_2025-09-06.txt \
	MODEL_TEST_RESULTS_2026-09-24.md \
	OPENROUTER_REFUSAL_RESULTS.txt
do
	run_mv "$MODELS/$f" "$DOCS_TESTS/$f"
done

# Any other MODEL_SMARTS_* at the top level
shopt -s nullglob
for extra in "$MODELS"/MODEL_SMARTS_*; do
	[[ -f "$extra" ]] || continue
	base="$(basename "$extra")"
	case "$base" in
		MODEL_SMARTS_RESULTS.txt|MODEL_SMARTS_RUN.log|MODEL_SMARTS_2025-09-01.log|MODEL_SMARTS_2025-09-01.txt|MODEL_SMARTS_2025-09-06.log|MODEL_SMARTS_2025-09-06.txt)
			continue
			;;
	esac
	run_mv "$extra" "$DOCS_TESTS/$base"
done
shopt -u nullglob

if [[ -d "$MODELS/archive/retired" ]]; then
	run_mv "$MODELS/archive/retired/README.txt" "$DOCS_TESTS/archive-retired-README.txt"
fi

if [[ -f "$README_SRC" ]]; then
	echo "cp $README_SRC -> $MODELS/README.md"
	$GO && cp "$README_SRC" "$MODELS/README.md"
fi

# Target layout has no Meta-Llama-3-8B (only an empty HF cache tree today).
if [[ -d "$MODELS/Meta-Llama-3-8B" ]]; then
	if find "$MODELS/Meta-Llama-3-8B" -type f \( -name '*.gguf' -o -name '*.GGUF' \) | grep -q .; then
		echo "KEEP Meta-Llama-3-8B (contains .gguf)"
	else
		echo "rm -rf $MODELS/Meta-Llama-3-8B (no .gguf, cache only)"
		$GO && rm -rf "$MODELS/Meta-Llama-3-8B"
	fi
fi

# Remove empty layout folders after moves (not .gguf).
for d in \
	"$MODELS/archive/retired" \
	"$MODELS/archive" \
	"$MODELS/fine-tunes" \
	"$MODELS/recipe-writer"
do
	if [[ -d "$d" ]]; then
		if find "$d" -type f \( -name '*.gguf' -o -name '*.GGUF' \) | grep -q .; then
			echo "KEEP non-empty gguf tree: $d"
		elif [[ -z "$(find "$d" -type f 2>/dev/null)" ]]; then
			echo "rmdir $d (empty)"
			$GO && rmdir -p "$d" 2>/dev/null || true
		fi
	fi
done

echo "done (go=$GO)"
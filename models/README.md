# Janus models folder layout

Paul keeps weights under `~/Dev/janus/models/` (not in git). After `scripts/tidy_models.sh --go`:

| File | What it is | Who made it | Size (approx) | Status |
|------|------------|-------------|---------------|--------|
| `custom/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf` | Small instruct model for daily checks | Vibra / Paul | ~2 GB | keep |
| `custom/Vibra-Llama-PRO-8B-Q8_0.gguf` | 8B PRO instruct | Vibra / Paul | ~8 GB | keep |
| `custom/Lexi-8B-Recipe-v7-Q8_0.gguf` | Recipe writer (Lexi) | Vibra / Paul | ~8 GB | keep |
| `base/` | Downloaded models we trust (Gemma 4 later) | — | — | empty |
| `testing/` | Models being tried | — | — | empty |

Logs, smarts runs, and demo JSON live in `docs/model-tests/` in the repo.

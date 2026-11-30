# Janus speed vs llama.cpp (engine b12098)

Measured **2026-11-04** on **NVIDIA GeForce RTX 5070 Ti Laptop GPU** (12 GB budget), model **`Llama-3.1-8B-Lexi-Uncensored_V2_Q8.gguf`**, all layers on the card (`-ngl 99` / `nGPULayers=-1`).

| Tool | Prompt (pp512) tok/s | Answer (tg128) tok/s |
|------|----------------------:|---------------------:|
| llama-bench (b12098), 5 runs | 2334 ± 462 | 59.68 ± 3.15 |
| Janus 0.3.0 (:8995, streaming median of 3) | — | **62.16** |

Janus answer speed uses `scripts/speed_test.ps1` (128 tokens, temperature 0, lighthouse prompt). **Same speed as llama.cpp**: the 4% gap is inside run-to-run noise, and Janus runs the same engine, so it can't really be faster.

Note: a first llama-bench run (42.87 ± 31.78) was unreliable; that large ± means one of its runs was very slow. The 5-run numbers above replace it. Janus has no prompt-speed number yet because the script measures answer speed only.

## Commands

```powershell
# llama.cpp (unzipped under C:\Dev\_test\llamacpp_b12098, not in repo)
& C:\Dev\_test\llamacpp_b12098\llama-bench.exe `
  -m C:\Dev\janus\models\Llama-3.1-8B-Lexi-Uncensored_V2_Q8.gguf -ngl 99 -p 512 -n 128 -r 5

# Janus test instance (a second copy on another port, so it doesn't disturb a Janus you're using)
$env:JANUS_LISTEN_ADDR = '127.0.0.1:8995'
# … start hidden janus.exe from a test copy, load the same model …
& C:\Dev\janus\scripts\speed_test.ps1 -Port 8995 -Model local
& C:\Dev\janus\scripts\speed_test.ps1 -Port 8995 -Model local -Save -Note "Janus 0.3.0 part 1 baseline"
```

Engine pin: see `lib/windows/ENGINE_PIN.txt` (**b12098**).

## Speed history (newest first)

See `docs/speed_history.csv` — appended by `-Save`, never overwritten.

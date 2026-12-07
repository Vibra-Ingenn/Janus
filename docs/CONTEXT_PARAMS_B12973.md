# llama_context_params — b12973 / b13024 (Linux Vulkan)

Measured **2026-12-03** with `GOWORK=off LD_LIBRARY_PATH=lib/linux go run ./scripts/dump_context_params` against the bundled b12973 `libllama.so`.

**2026-12-05:** `include/llama.h` diff b12973→b13024 is empty (byte-identical on GitHub). offsetof/sizeof re-run for b13024: same 176 B context, offsets 52 / 104 / 108 unchanged.

`n_threads` is at offset **28** (not 16). Offset 16 is `n_rs_seq`.

| Offset | Field (b12973) | Default from DLL |
|--------|----------------|------------------|
| 0 | n_ctx | 8192 when requested |
| 4 | n_batch | 2048 |
| 8 | n_ubatch | 512 |
| 12 | n_seq_max | 1 |
| 16 | n_rs_seq | 0 |
| 20 | n_outputs_max | 0 |
| 24 | n_outputs_max_per_seq | 1 (from DLL dump on this pin) |
| 28 | n_threads | 4 |
| 32 | n_threads_batch | 4 |
| 52 | flash_attn_type | (from DLL) |
| 104 | type_k | 1 (F16) |
| 108 | type_v | 1 (F16) |

Janus calls `llama_context_default_params()` from the bundled library, then patches `n_ubatch` and KV types when `model-settings.json` or env vars say so (`pkg/engine/context_tune.go`).

Linux: `llama_context_params` is **176 bytes** on b12973 (measured with `objdump` on `llama_context_default_params`). Purego passes it **by value** through `linuxContextParamsSize` in `pkg/bridge/llama_dl_linux.go`. Model params (80 B) and `llama_batch` (56 B) use the same by-value fixups.
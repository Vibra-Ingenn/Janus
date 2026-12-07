# llama_context_params — b12098 (Linux Vulkan)

Bytes dumped on this PC 2026-11-09 with `go run ./scripts/dump_context_params`; field offsets checked with `offsetof()` against the b12098 `llama.h` (an earlier version of this table guessed type_k/type_v at 108/112 from default values, which was wrong).

Important: offset 16 is `n_rs_seq`, not `n_threads`. `n_threads` is at offset 28.

| Offset | Field (b12098) | Default from DLL |
|--------|----------------|------------------|
| 0 | n_ctx | 8192 when requested |
| 4 | n_batch | 2048 |
| 8 | n_ubatch | 512 |
| 12 | n_seq_max | 1 |
| 16 | n_rs_seq | 0 (the 8 seen here was Janus's n_threads written into the wrong slot; known bug) |
| 20 | n_outputs_max | 0 (same bug) |
| 28 | n_threads | 4 |
| 32 | n_threads_batch | 4 |
| 52 | flash_attn_type | (from DLL) |
| 104 | type_k | 1 (F16) |
| 108 | type_v | 1 (F16) |

Janus does not hand-build this layout for production loads: it calls `llama_context_default_params()` from the bundled DLL, then patches `n_ubatch` and KV types when `model-settings.json` or env vars say so.

Linux passes the full **168-byte** struct by value (`pkg/bridge/llama_dl_linux.go`). Windows keeps the pointer ABI unchanged.

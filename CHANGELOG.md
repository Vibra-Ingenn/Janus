# Changelog

## 0.4.0 — 2026-12-05

### New

- Full **Settings** screen: GPU layers, VRAM budget, context length, sampling, speculative decoding, draft model, KV cache types, model folders, Hugging Face token, update checks, and auth — saved to `janus_settings.json` with live env-override badges.
- **Speculative decoding** with optional draft GGUF and a **Measure before / after** benchmark on the loaded model.
- **POST /instance/quit** and a **Stop Janus** dialog that drains requests and unloads cleanly.
- **Trusted chat templates** per model (byte-for-byte from GGUF or a saved choice), with status on **My Models**.
- **Model safety check** scans bytes after GGUF data; startup model is always checked when possible.
- **SHA-256 verification** for Hugging Face downloads; resume with HTTP Range.
- **Auth roles** (admin / readonly) when sign-in is enabled; saved API keys hidden from the page.
- **Gemma 4** and other models: fallback when Jinja template apply fails.

### Faster

- **Hot-swap by model name** in `/v1/chat/completions` when the named GGUF is already on disk (waits for in-flight generation before unload).
- **GGUF metadata cache** (path + size + mtime) so `/models/list` stays fast with many models.
- Narrower Hugging Face user-cache scan on model list.
- **llama.cpp b12973** engine pin (Vulkan builds); bridge aligned to renamed C API.
- Warm model file cache after load; prompt cache reuse where enabled.

### Fixed

- **b12973 ABI:** progress callback offset on `llama_model_params`; flash-attention enum (`AUTO=-1`, `OFF=0`, `ON=1`; legacy setting `2` → off).
- **Linux context params** size and field offsets (`type_k` / `type_v` / `flash_attn_type`).
- **Speculative decoding** KV verification and logits indexing; force reload path.
- Concurrent settings patch race; env override precedence over saved JSON.
- Multi-GPU VRAM display, Discover embed, HF download resume, request-log model names, mobile layout, and many 0.3.x console polish items (see git history since v0.3.0).
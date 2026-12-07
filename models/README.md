# Janus models folder layout

Download GGUF weights into a `models/` tree next to Janus (not committed to git). After `scripts/tidy_models.sh --go`:

| Folder | Purpose |
|--------|---------|
| `custom/` | Your everyday instruct and specialty GGUF files |
| `base/` | Trusted downloads (e.g. Gemma) |
| `testing/` | Models you are trying out |

Only `.gguf` files belong under those folders. Logs, smarts runs, and other non-weight files can be moved to `archive/misc/` by `tidy_models.sh`.

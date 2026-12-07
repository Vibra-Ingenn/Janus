# Job benchmark (Vibe recipes vs llama-server vs Janus)

Contributor script comparing recipe runtimes on a local bench setup.

## Run

```bash
chmod +x ./scripts/job_bench.sh
./scripts/job_bench.sh
```

Defaults (override with env vars in the script):

- Model: a GGUF under `./models/` (example: `models/custom/Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf`)
- llama-server: local `llama-server` build (Vulkan), port **8996**, `-ngl 99`
- Janus: build to a spare binary, port **8995**, from `lib/linux` with `LD_LIBRARY_PATH`
- Optional Vibe Engine recipe runner on `127.0.0.1:<port>` (paid product; not shipped with Janus)

Each recipe in your local `manifest.tsv` runs **3** times per server; the script prints the median total seconds.

Set `HISTORY` in `scripts/job_bench.sh` if you want a local CSV log (not shipped with Janus).

## Recipes

| Name | Source | Shape |
|------|--------|--------|
| summarise | offline file summarise recipe | one long answer |
| bills_loop | multi-file loop recipe | `for_each` + AI per file |
| code_review | code review recipe | single review |
| letter | short letter recipe | short |
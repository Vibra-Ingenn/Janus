<p align="center">
  <img src="assets/janus-logo.webp" alt="Janus logo" width="280">
</p>

# Janus: run local AI models on your PC, managed from one console

Your models are scattered: some in LM Studio, some in Ollama, a few in Downloads. Every app wants its own setup.
**Janus finds them all, runs the one that fits your graphics card, and gives every app one address to use.**

One program, no Python, no Docker. Double-click it and the console opens in your browser.

<p align="center">
  <img src="docs/screenshots/console-models.png" alt="Janus console: My Models, with the loaded model, graphics memory and the models found on this PC" width="900">
</p>

Free and open source (MIT).

**Privacy:** Janus can keep a request log (time, app, model, where it ran — never your words). By default it checks GitHub once a day for a newer release (`Vibra-Ingenn/Janus`). Turn that off in Settings with **Check for updates**, or use **Use only this PC** (that also disables update checks).

---

## What's new in 0.4.0

- **Settings on screen.** GPU layers, context, speculative decoding, draft model, KV types, Hugging Face token, and the rest —
  all from **Settings**, with badges when an environment variable overrides the page.
- **Faster model list.** Metadata is cached; **My Models** refreshes without re-reading every GGUF file each time.
- **Speculative decoding** (optional draft model) with an honest before/after speed measurement on the loaded model.
- **Clean stop.** **Stop Janus** unloads models and drains in-flight work; `POST /instance/quit` for scripted shutdown.
- **Hot-swap by model name.** Apps can name a local GGUF in chat (`model` in `/v1/chat/completions`); Janus loads it without a restart when that file is already on your PC.
- **llama.cpp b13024** (pinned in `build.sh` / `build.ps1`) with corrected Linux context ABI, progress callbacks, and flash-attention enum mapping.
- **Trusted chat templates** stay applied across unload/reload; template status is visible on **My Models**.

## What was new in 0.3.0

- **Graphics memory shown per card.** With two or more graphics cards, the top bar shows "2 GPUs · used / total", and **My Models**
  shows each card's own use (hover for the full names). Both cards are counted when Janus checks what fits.
- **Discover works again:** the recommended-models list ships inside Janus, so its buttons no longer fail.
- **"Best for this PC" picks a sensible file** instead of a very small Q2 one.
- **The update bar fits the window,** and Janus no longer offers an older version as an "update".
- **The top-left corner of the console is fixed.**

## What Janus does

- **The console.** A control panel, not a chatbot. Five screens:
  - **My Models:** every model file on your PC (cached for fast reloads), its size, and whether it fits your graphics card. Load and unload with one click.
  - **Discover:** search Hugging Face, see which file fits your PC, download it with a progress bar.
  - **Server:** the address to copy, ready-made examples for your apps, and a live log of every request.
  - **Test:** send one prompt and see the reply, the speed and the memory used.
  - **Settings:** every setting Janus has, saved from the page, with environment-override badges and a speculative decoding benchmark. No `.env` editing.
- **Finds the models you already have:** Janus's own `models\` folder, LM Studio, Ollama, the Hugging Face cache, and the rest of your drives (it scans once on first start). Add any other folder from the page.
- **Picks for you.** On first start it loads the biggest model that fits your graphics card (or your RAM, without one).
- **Fits big models on your card (split GPU + CPU).** If a model and its working memory don't fit wholly on your graphics card, Janus splits layers between your GPU and system RAM/CPU instead of falling back to CPU-only, steps down working memory cleanly, and remembers your per-model profile.
- **Multi-GPU VRAM detection.** Sums available memory across multiple graphics cards when checking what fits.
- **Real measured speed.** Measures each model's real tokens/sec on load and displays it on **My Models** — matching `llama.cpp` `b12098` in our baseline benchmark (62.16 tok/s vs 59.68 ± 3.15 tok/s on `llama-bench`; see [`docs/SPEED.md`](docs/SPEED.md)).
- **"What do you want to do?" task picker in Discover.** Pick a job (chat, coding, reasoning, and more) to see recommended models checked live against your hardware.
- **One-click error fixes.** Common startup and loading errors include a direct fix action in the console.
- **Thinking models just work.** The thinking of Qwen 3.x, DeepSeek-R1, Gemma 4 and gpt-oss goes in a separate `reasoning_content` field, so your app gets a clean answer.
- **Local and cloud behind one address.** Model names like `openrouter/…`, `gemini/…` or `claude-…` go to those services with your own key; a fallback list takes over when one fails. "Use only this PC" switches all cloud models off.
- **Double-click start.** The browser opens by itself. Double-click again while it's running and it just opens the page.
- **Works alongside other tools.** Janus publishes a small "tool card" at `/tool.json`, so other tools on your PC can find it and use it.

---

## Quick start (Windows)

1. Download the latest `Janus-windows.zip` from [Releases](https://github.com/Vibra-Ingenn/Janus/releases).
2. Unzip it anywhere.
3. Double-click **`janus.exe`**. Your browser opens the console at **http://127.0.0.1:8990**.
4. Pick a model in **My Models**, or get one in **Discover**.

To stop Janus, close its window. Closing the browser tab keeps it running for your apps.

---

<p align="center">
  <img src="docs/screenshots/console-test.png" alt="Janus console: Test screen with a reply from the loaded model" width="900">
</p>

<p align="center">
  <img src="docs/screenshots/console-server.png" alt="Janus console: Server screen with API address, client snippets, and network settings" width="900">
</p>

## Connect your app

| Setting | Value |
|---|---|
| Base URL | `http://127.0.0.1:8990/v1` |
| API key | leave blank (or any text, if the app insists) |
| Model | `local` |

Works with anything that speaks the OpenAI API: Cursor, Cline, VS Code extensions, Open WebUI, scripts.

**curl**
```bash
curl http://127.0.0.1:8990/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"local","messages":[{"role":"user","content":"Hello!"}]}'
```

**Python** (`openai` package)
```python
from openai import OpenAI

client = OpenAI(base_url="http://127.0.0.1:8990/v1", api_key="none")
reply = client.chat.completions.create(
    model="local",
    messages=[{"role": "user", "content": "Hello!"}],
)
print(reply.choices[0].message.content)
```

Streaming works too: add `"stream": true` (or `stream=True` in Python).

---

## API

| Method | Path | What it does |
|---|---|---|
| POST | `/v1/chat/completions` | Chat (streaming supported) |
| GET | `/v1/models` | Model list |
| GET | `/models/list` | Every model file Janus found |
| POST | `/models/load` | Switch model without restarting |
| POST | `/models/unload` | Free the graphics memory |
| GET | `/engine/status` | Loaded model, backend, memory used |
| GET | `/health` | `{ok, id, version}` |
| GET | `/version` | Version, build time and commit |
| GET | `/tool.json` | Janus's tool card |
| POST | `/instance/quit` | Unload model and stop Janus cleanly |

---

## Settings without the console

<p align="center">
  <img src="docs/screenshots/console-settings.png" alt="Janus console: Settings screen for GPU layers, memory budget, context length, and chat template" width="900">
</p>

Everything in **Settings** can also be set as an environment variable or in a `.env` file next to `janus.exe`.
The most used:

| Variable | Default | Meaning |
|---|---|---|
| `JANUS_MODEL_PATH` | picked for you | A specific `.gguf` file to load |
| `JANUS_MODEL_SEARCH_PATHS` | | Extra folders to search, separated by `;` |
| `INFERENCE_BACKEND` | `vulkan` | `vulkan` or `cpu` |
| `JANUS_GPU_LAYERS` | `-1` | `-1` = all layers on the graphics card, `0` = CPU only |
| `JANUS_CTX_SIZE` | `16384` | Working memory (context) size; Janus steps down to 8192, then 4096, if it doesn't fit |
| `JANUS_MAX_TOKENS` | until the context is full | Longest reply |
| `JANUS_LISTEN_ADDR` | `127.0.0.1:8990` | Address and port |
| `JANUS_NO_BROWSER` | | Set to `1` to stop the browser opening at start |

---

## Build from source

**Windows** (Go 1.25+):
```powershell
git clone https://github.com/Vibra-Ingenn/Janus.git
cd Janus
.\build.ps1
.\dist\janus.exe
```
`build.ps1` downloads the llama.cpp Vulkan files and builds `dist\janus.exe`. After that, **`Rebuild Janus.bat`**
closes the running copy, rebuilds and starts the new one.

**Linux** (Go 1.25+, Vulkan or CPU):
```bash
git clone https://github.com/Vibra-Ingenn/Janus.git
cd Janus
./build.sh
./dist/janus
```
- `build.sh` pins **b13024** by default (`./build.sh --latest` fetches the newest llama.cpp release, `./build.sh --version bNNNN` pins another, `--skip-download` reuses `lib/linux/`).
  The Windows build (`build.ps1`) also pins **b13024** (the [`docs/SPEED.md`](docs/SPEED.md) baseline benchmark was measured on `b12098`).
- The `.so` files sit next to the binary and find each other through `RUNPATH=$ORIGIN`; no `LD_LIBRARY_PATH` needed.
- Supported: linux/amd64. macOS and arm64 are untested.

---

## Things that trip people up

| Problem | What's going on | Fix |
|---|---|---|
| **A rebuild "didn't take"** | Windows can't replace a running `.exe`. | Use `Rebuild Janus.bat`, or close Janus's window first. |
| **A Janus you can't close** | It was started from an admin window; normal windows can't close admin programs. | Run Janus from a normal window. To clear one, close it from an admin window. |
| **"Port is in use"** | Another program holds port 8990. Janus names it in its window. | Close that program, or change the port in Settings. |
| **First reply is slow** | The model is loading into memory. | Normal: 10-60 seconds. Smaller files (Q4) load faster. |
| **"Engine failed to start"** | Graphics driver problem. | Update the driver, or set the backend to CPU in Settings. |

---

## Works better together

Janus runs fine on its own. It's also one of a set of free tools that find each other through their tool cards:

- **[Terminus](https://github.com/Vibra-Ingenn/Terminus):** turns messy PDFs and receipts into clean data.
- **[Vox Vena](https://github.com/Vibra-Ingenn/VoxVena):** rewrites AI-sounding text so it reads like a person wrote it.
- **[VoxStilus](https://github.com/Vibra-Ingenn/VoxStilus):** local hold-to-talk voice keyboard for Linux Wayland (no focus steal, preserves your clipboard).
- **[Vibe Engine](https://adeptuscamini.com/vibra-ingenn.html?ref=ghjanus):** local automation engine — tell our local Chef model what you want (or record a website task once) and your PC replays it automatically. **[Try it live free in your browser — no sign-up](https://adeptuscamini.com/playground?ref=ghjanus)**.

---

## Thanks

To [thalisantunes](https://github.com/thalisantunes) for the Linux support ([#2](https://github.com/Vibra-Ingenn/Janus/pull/2)).
Contributions are welcome; see [`CONTRIBUTING.md`](CONTRIBUTING.md).

## Like it? Support a one-person workshop

Janus is free (MIT) and stays free — most modern software forces tedious, broken habits, and I build tools to strip all that out so you don't have to deal with it. If Janus saves you time:
- A **star on GitHub** helps other local-AI users find it.
- Try **[Vibe Engine live in your browser (free, no sign-up)](https://adeptuscamini.com/playground?ref=ghjanus)** — and if you want to back the workshop, **[Vibe Engine PRO ($8.99/mo)](https://adeptuscamini.com/vibra-ingenn.html?ref=ghjanus#pricing)** (less than Spotify, half of Amazon Prime) keeps all of these free tools going.
- Using an AI assistant? Ask your AI to check out [adeptuscamini.com](https://adeptuscamini.com).

## License

MIT, see [`LICENSE`](LICENSE).

<p align="center"><i lang="la">Recusamus eadem fracta accipere. Nos aliter aedificamus.</i><br>
<sub>We refuse to accept the same broken things, we build differently!</sub></p>

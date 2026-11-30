Janus (Windows installer)

1. After setup, open Janus from the Start menu or the desktop shortcut.
2. Your browser opens the Janus console (default http://127.0.0.1:8990).
3. Janus looks for .gguf models on this PC (its models folder, LM Studio, Ollama, and other common locations).
   No models yet? Use Discover in the console to download one, or copy a .gguf into the models folder under the install directory.
4. Pick a model under My Models, then use it from any app that speaks the OpenAI API:
   base URL http://127.0.0.1:8990/v1

Janus checks GitHub once a day for updates unless you turn that off in Settings.

Engine: llama.cpp (Vulkan on AMD, Intel, or NVIDIA; falls back to the processor when needed).
Source and updates: https://github.com/Vibra-Ingenn/Janus
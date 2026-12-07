(function () {
  const API = "";
  function go(p) {
    document.querySelectorAll(".page").forEach(s => s.classList.toggle("on", s.id === "p-" + p));
    document.querySelectorAll(".nav[data-p]").forEach(n => n.classList.toggle("on", n.dataset.p === p));
  }
  window.go = go;

  function parseApiBody(text) {
    try {
      const o = JSON.parse(text);
      let err = "";
      if (typeof o.error === "string") {
        err = o.error;
      } else if (o.error && o.error.message) {
        err = o.error.message;
      }
      return { error: err || text, fix: o.janus_fix || null };
    } catch (_) {
      return { error: text, fix: null };
    }
  }

  async function j(url, opts) {
    const r = await fetch(API + url, opts);
    if (!r.ok) {
      const text = await r.text();
      const parsed = parseApiBody(text);
      const e = new Error(text);
      e.parsed = parsed;
      throw e;
    }
    return r.json();
  }

  function fmtGB(bytes) {
    if (!bytes) return "—";
    return (bytes / (1024 ** 3)).toFixed(1) + " GB";
  }

  function shortGpuName(nm) {
    nm = nm || "";
    return nm.replace(/^NVIDIA GeForce /i, "").replace(/^AMD Radeon /i, "");
  }

  function shortenMiddle(s, maxLen) {
    s = String(s || "");
    if (s.length <= maxLen) return s;
    const keep = Math.max(8, Math.floor((maxLen - 1) / 2));
    return s.slice(0, keep) + "…" + s.slice(-(maxLen - keep - 1));
  }

  async function refreshTopBar() {
    try {
      const [eng, cfg] = await Promise.all([j("/engine/status"), j("/config/settings")]);
      const pill = document.querySelector(".model-pill");
      if (!pill) return;
      const nameEl = pill.querySelector(".model-name");
      const metas = pill.querySelectorAll(".meta");
      const loading = eng.loading && eng.loading.active;
      const path = (loading && eng.loading.path) || eng.model_path || "";
      const base = path.split(/[/\\]/).pop() || path;
      const fullName = base ? base.replace(/\.gguf$/i, "") : (loading ? "Loading…" : "No model loaded");
      if (nameEl) {
        nameEl.textContent = shortenMiddle(fullName, 42);
        nameEl.title = fullName;
      }
      if (metas[0]) metas[0].textContent = eng.backend ? eng.backend.toUpperCase() : "CPU";
      const used = eng.vram_used_mb || 0;
      const ceil = eng.vram_ceil_mb || 0;
      const gpus = eng.gpus || [];
      const gpuN = eng.gpu_count || gpus.length || 0;
      const bar = pill.querySelector(".bar i");
      if (bar && ceil > 0) bar.style.width = Math.min(100, (used / ceil) * 100) + "%";
      const vramWrap = pill.querySelector(".vram");
      const vramMeta = pill.querySelector(".vram .meta");
      const devs = eng.graphics_devices || [];
      let vramLine = ceil ? "VRAM " + (used / 1024).toFixed(1) + " / " + (ceil / 1024).toFixed(1) + " GB" : "VRAM —";
      if (gpuN > 1) vramLine += " · " + gpuN + " GPUs";
      else if (devs.length > 1) vramLine = devs.length + " GPUs · " + (used / 1024).toFixed(1) + " / " + (ceil / 1024).toFixed(1) + " GB";
      if (vramMeta) {
        vramMeta.textContent = vramLine;
        vramMeta.title = vramLine;
      }
      if (vramWrap && gpus.length) {
        vramWrap.title = gpus.map(function (g) {
          const nm = g.name || "GPU";
          const buf = g.model_buffer_mib ? ", model buffer " + g.model_buffer_mib.toFixed(0) + " MiB (" + (g.model_buffer_device || "?") + ")" : "";
          return "GPU " + g.index + " " + nm + ": " + (g.used_mb / 1024).toFixed(1) + " / " + (g.total_mb / 1024).toFixed(1) + " GB, " + (g.util_pct || 0) + "% load" + (g.temp_c ? ", " + g.temp_c + "°C" : "") + buf;
        }).join("\n");
      } else if (vramWrap && devs.length) {
        vramWrap.title = devs.map(function (d) {
          return "GPU " + d.index + " " + (d.name || "GPU") + ": " + ((d.used_mib || 0) / 1024).toFixed(1) + " / " + ((d.total_mib || 0) / 1024).toFixed(1) + " GB";
        }).join("\n");
      }
      setText("#stat-loaded", base ? base.replace(/\.gguf$/i, "") : "None");
      renderStatVram(eng);
      if (eng.last_load_error) {
        renderFixLine(document.querySelector("#models-fix"), eng.last_load_error, eng.last_load_fix || null);
      }
      if (eng.vram_slider_max_mb && document.querySelector("#set-vram-ceiling")) {
        const vr = document.querySelector("#set-vram-ceiling");
        vr.max = String(eng.vram_slider_max_mb);
      }
      renderSpecSpeedFromStatus(eng);
      const endpoint = document.querySelector(".top-right .endpoint");
      if (endpoint && cfg.api_base) endpoint.textContent = cfg.api_base.replace(/^https?:\/\//, "");
    } catch (_) {}
  }

  function templateTag(status, note) {
    if (!status) return "";
    const cls = status === "Official template" ? "ok" : status.indexOf("replaced") >= 0 ? "warn" : "";
    return '<span class="tag ' + cls + '" title="' + escapeAttr(note || status) + '"><i></i>' + escapeHtml(status) + "</span>";
  }

  function safetyTag(status, note) {
    if (!status || status === "unchecked") return '<span class="tag" title="Not checked yet"><i></i>Unchecked</span>';
    if (status === "checked") return '<span class="tag ok" title="' + escapeAttr(note || "Checked — no issues found") + '"><i></i>Checked</span>';
    if (status === "look") return '<span class="tag warn" title="' + escapeAttr(note || "Template has flagged words — review before use") + '"><i></i>Look</span>';
    if (status === "blocked") return '<span class="tag bad" title="' + escapeAttr(note || "Blocked") + '"><i></i>Blocked</span>';
    return "";
  }

  // Same rule Discover uses (pkg/hfhub Fit): room for the file plus 1.5 GB = yes; up to twice the memory = partly.
  function fitTag(bytes, vramBytes) {
    if (!bytes || !vramBytes) return '<span class="note">—</span>';
    const vram = vramBytes;
    const fit = bytes + 1.5 * 1024 ** 3 <= vram ? "yes" : bytes <= 2 * vram ? "partly" : "too_big";
    const [cls, label] = FIT[fit];
    return '<span class="fit-label ' + cls + '"><i></i>' + label + "</span>";
  }

  async function refreshModels() {
    const tbody = document.querySelector("#p-models tbody");
    if (!tbody) return;
    try {
      const [data, eng] = await Promise.all([j("/models/list"), j("/engine/status")]);
      const models = data.models || [];
      refreshDraftModelOptions(models);
      const loadingInfo = eng.loading || {};
      const loadingActive = !!loadingInfo.active;
      const loadingPath = (loadingInfo.path || "").replace(/\\/g, "/").toLowerCase();
      // The engine reports C:/ paths and the list gives C:\ paths; compare them the same way.
      const budget = eng.fit_vram_bytes || eng.vram_budget_bytes || (eng.vram_ceil_mb ? eng.vram_ceil_mb * 1024 * 1024 : 0);
      const samePath = p => String(p || "").replace(/\\/g, "/").toLowerCase();
      const loadedPath = samePath(eng.model_path);
      tbody.innerHTML = "";
      if (!models.length) {
        tbody.innerHTML = '<tr><td colspan="4" class="note">No models found. Add a .gguf folder in Settings, or use Discover.</td></tr>';
      }
      for (const m of models) {
        const tr = document.createElement("tr");
        const size = m.size_bytes ? fmtGB(m.size_bytes) : "—";
        const rowPath = samePath(m.path);
        const isLoaded = !!m.loaded || (loadedPath && m.path && loadedPath === rowPath);
        const isLoadingRow = loadingActive && loadingPath && rowPath === loadingPath;
        const blocked = m.safety_status === "blocked";
        let loadBtn;
        if (isLoadingRow) {
          loadBtn = '<button class="btn sm warn" data-unload>Stop loading</button>';
        } else if (isLoaded) {
          loadBtn = '<button class="btn sm ghost" data-unload>Unload</button>';
        } else if (blocked) {
          loadBtn = '<button class="btn sm ghost" disabled title="' + escapeAttr(m.safety_note || "Blocked") + '">Load</button>';
        } else {
          loadBtn = '<button class="btn sm ghost" data-load="' + escapeAttr(m.path || m.name) + '">Load</button>';
        }
        let loadProgress = "";
        if (isLoadingRow) {
          const lp = loadProgressInfo(loadingInfo);
          loadProgress = '<div class="note">' + escapeHtml(lp.text) + '</div>' +
            (lp.pct !== null ? '<div class="progress" style="width:100%;max-width:220px;margin-top:4px"><i style="width:' + lp.pct.toFixed(1) + '%"></i></div>' : "");
        }
        tr.innerHTML =
          '<td><div class="name">' + escapeHtml(m.name) +
          (isLoaded ? ' <span class="tag live" style="margin-left:6px"><i style="background:var(--ok)"></i>Loaded</span>' : "") +
          (m.source === "ollama" ? ' <span class="tag" style="margin-left:6px">Ollama</span>' : "") +
          (m.kind === "embedding" ? ' <span class="tag warn" style="margin-left:6px" title="Turns text into numbers for search tools. It can\'t chat."><i></i>Embedding, not for chat</span>' : "") +
          (m.local_file !== false && m.safety_status ? ' <span style="margin-left:6px">' + safetyTag(m.safety_status, m.safety_note) + "</span>" : "") +
          (m.local_file !== false && m.template_status ? ' <span style="margin-left:6px">' + templateTag(m.template_status, m.template_note) + "</span>" : "") +
          '</div>' +
          (m.aliases && m.aliases.length ? '<div class="note">Same file as: ' + escapeHtml(m.aliases.join(", ")) + '</div>' : "") +
          (m.gpu_layer_parts ? '<div class="note">' + escapeHtml(m.gpu_layer_parts) + '</div>' : "") +
          (m.speed_note ? '<div class="note">' + escapeHtml(m.speed_note) + '</div>' : "") +
          (m.ctx_size ? '<div class="note">Context window: ' + m.ctx_size + ' tokens</div>' : "") +
          loadProgress +
          '<div class="path">' + escapeHtml(m.path || "") + '</div></td>' +
          '<td class="mono hide-sm">' + size + '</td>' +
          '<td style="white-space:nowrap">' + fitTag(m.size_bytes, budget) + '</td>' +
          '<td><div class="row-actions">' + loadBtn + '</div></td>';
        tbody.appendChild(tr);
      }
      tbody.querySelectorAll("[data-load]").forEach(btn => {
        btn.addEventListener("click", async () => {
          btn.disabled = true;
          btn.textContent = "Loading…";
          try {
            const resp = await j("/models/load", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ model_path: btn.getAttribute("data-load") }) });
            if (resp.status === "loading") {
              btn.textContent = "Loading…";
            }
            await refreshTopBar();
            await refreshModels();
          } catch (e) {
            const msg = errText(e);
            if (msg.indexOf("already loading") >= 0) {
              alert("This model is already loading.");
            } else {
              renderFixLine(document.querySelector("#models-fix"), msg, errFix(e));
            }
            btn.textContent = "Load";
          }
          btn.disabled = false;
        });
      });
      tbody.querySelectorAll("[data-unload]").forEach(btn => {
        btn.addEventListener("click", async () => {
          btn.disabled = true;
          try {
            await j("/models/unload", { method: "POST" });
            await refreshTopBar();
            await refreshModels();
          } catch (e) { alert(e.message); }
          btn.disabled = false;
        });
      });
      const count = document.querySelector('.nav[data-p="models"] .count');
      if (count) count.textContent = String(models.length);
      const title = document.querySelector("#p-models .panel-head .title");
      if (title) title.textContent = models.length + " models";
      setText("#stat-found", String(models.length));
    } catch (e) {
      tbody.innerHTML = '<tr><td colspan="4" class="note">' + escapeHtml(e.message) + '</td></tr>';
    }
  }

  async function refreshRequestLog() {
    const tbody = document.querySelector("#p-server .log tbody");
    const summaryEl = document.querySelector("#log-summary");
    if (!tbody) return;
    try {
      const data = await j("/config/request-log");
      const rows = data.entries || [];
      const sum = data.summary || {};
      setText("#stat-requests", String(rows.length));
      if (summaryEl) {
        if (sum.local_only) {
          summaryEl.textContent = "Cloud is switched off.";
        } else if (sum.total_today > 0 && sum.all_local) {
          summaryEl.textContent = "Today: " + sum.total_today + " requests. All stayed on this PC.";
        } else if (sum.total_today > 0 && sum.cloud) {
          const parts = Object.keys(sum.cloud).map(k => k + " " + sum.cloud[k]).join(", ");
          summaryEl.textContent = "Today: " + sum.total_today + " requests. Some went to the cloud (" + parts + ").";
        } else {
          summaryEl.textContent = "";
        }
      }
      tbody.innerHTML = "";
      if (!rows.length) {
        tbody.innerHTML = '<tr><td colspan="7" class="note">No requests yet. Point an app at the Server address.</td></tr>';
        return;
      }
      for (const e of rows.slice(0, 50)) {
        const tr = document.createElement("tr");
        const ok = e.status < 400;
        const cloud = e.where && e.where !== "This PC";
        const modelFull = e.model || "—";
        const modelShort = shortenMiddle(modelFull, 32);
        tr.innerHTML =
          "<td>" + escapeHtml(e.time) + "</td><td class=\"c\">" + escapeHtml(e.client || "—") + "</td>" +
          '<td title="' + escapeAttr(modelFull) + '">' + escapeHtml(modelShort) + "</td>" +
          '<td class="' + (cloud ? "warnline" : "") + '">' + escapeHtml(e.where || "This PC") + "</td>" +
          '<td class="hide-sm">' + escapeHtml(e.tokens || "—") + "</td><td>" + escapeHtml(e.speed || "—") + "</td>" +
          '<td><span class="tag ' + (ok ? "ok" : "bad") + '"><i></i>' + escapeHtml(String(e.status)) + "</span></td>";
        tbody.appendChild(tr);
      }
    } catch (_) {}
  }

  // "Connect your app" examples, one per tab, built from the real address.
  let snipBase = location.origin + "/v1";
  let snipTab = "python";
  const SNIPPETS = {
    python: b => ({
      note: "Install once: uv pip install openai",
      code: 'from openai import OpenAI\n' +
        'client = OpenAI(base_url="' + b + '", api_key="janus")\n' +
        'reply = client.chat.completions.create(\n' +
        '    model="local",\n' +
        '    messages=[{"role": "user", "content": "Hello"}])\n' +
        'print(reply.choices[0].message.content)'
    }),
    curl: b => ({
      note: "Works in Command Prompt, PowerShell 7 and Linux terminals.",
      code: 'curl ' + b + '/chat/completions -H "Content-Type: application/json" ' +
        '-d "{\\"model\\":\\"local\\",\\"messages\\":[{\\"role\\":\\"user\\",\\"content\\":\\"Hello\\"}]}"'
    }),
    vscode: b => ({
      note: "Continue extension: open its config.yaml and add this under models.",
      code: 'models:\n' +
        '  - name: Janus\n' +
        '    provider: openai\n' +
        '    model: local\n' +
        '    apiBase: ' + b + '\n' +
        '    apiKey: janus'
    }),
    openwebui: b => ({
      note: "Open WebUI: Settings > Connections > OpenAI API > add a connection. If Open WebUI runs in Docker, use the second address.",
      code: 'URL:  ' + b + '\n' +
        'Docker URL:  ' + b.replace(/\/\/(127\.0\.0\.1|localhost)/, "//host.docker.internal") + '\n' +
        'API key:  janus\n' +
        'Model:  local'
    }),
    vibe: b => ({
      note: "A Vibe Engine recipe step that asks the model loaded in Janus.",
      code: JSON.stringify({
        id: "ask_janus",
        action_type: "http_request",
        target: b + "/chat/completions",
        payload: {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: { model: "local", messages: [{ role: "user", content: "Hello" }] }
        },
        output: { store_as: "janus" }
      }, null, 2) + "\n\nThe reply is in {{janus.choices[0].message.content}}"
    })
  };

  function renderSnippet() {
    const code = document.querySelector("#snip-code");
    if (!code) return;
    const s = (SNIPPETS[snipTab] || SNIPPETS.python)(snipBase);
    code.textContent = s.code;
    setText("#snip-note", s.note);
  }

  async function refreshServerPanel() {
    try {
      const cfg = await j("/config/settings");
      const addrEl = document.querySelector("#p-server .field .code");
      if (addrEl && cfg.api_base) addrEl.textContent = cfg.api_base;
      if (cfg.api_base) snipBase = cfg.api_base;
      renderSnippet();
      const portInput = document.querySelector("#set-port");
      if (portInput && cfg.listen) {
        const m = cfg.listen.match(/:(\d+)$/);
        if (m) portInput.value = m[1];
      }
    } catch (_) {}
  }

  async function refreshPeers() {
    const host = document.querySelector("#tools-list");
    if (!host) return;
    try {
      const data = await j("/config/peers");
      const peers = data.peers || [];
      const srvCount0 = document.querySelector('.nav[data-p="server"] .count');
      if (srvCount0) srvCount0.textContent = "";
      if (!peers.length) {
        host.innerHTML = '<div class="note" style="padding:10px">No other\u00a0tools running. Start Terminus, Vox Vena, or Vibe Engine and they appear here.</div>';
        return;
      }
      host.innerHTML = "";
      for (const p of peers) {
        const row = document.createElement("div");
        row.className = "nav";
        row.style.cursor = "default";
        row.innerHTML = '<span style="flex:1">' + escapeHtml(p.name || p.id) + '</span><span class="count">' + (p.ok ? (p.version || "ok") : "offline") + "</span>";
        host.appendChild(row);
      }
      const srvCount = document.querySelector('.nav[data-p="server"] .count');
      if (srvCount) srvCount.textContent = peers.filter(p => p.ok).length + " apps";
    } catch (_) {}
  }

  // ---- Discover: Hugging Face search and downloads ----
  const FIT = { yes: ["ok", "Yes"], partly: ["warn", "Partly"], too_big: ["bad", "Too big"] };
  let hubRepo = "";

  function fmtCount(n) {
    if (n >= 1e6) return (n / 1e6).toFixed(1) + "M";
    if (n >= 1e3) return Math.round(n / 1e3) + "k";
    return String(n || 0);
  }
  function fmtAgo(iso) {
    const t = Date.parse(iso);
    if (!t) return "";
    const days = Math.floor((Date.now() - t) / 86400000);
    if (days < 1) return "today";
    if (days < 30) return days + (days === 1 ? " day ago" : " days ago");
    const months = Math.floor(days / 30);
    if (months < 12) return months + (months === 1 ? " month ago" : " months ago");
    return Math.floor(months / 12) + " yr ago";
  }

  async function hubSearch() {
    const q = document.querySelector("#hub-q").value.trim();
    const sort = document.querySelector("#hub-sort").value;
    const body = document.querySelector("#hub-repos");
    const count = document.querySelector("#hub-count");
    body.innerHTML = '<tr><td class="note">Searching Hugging Face…</td></tr>';
    count.textContent = "";
    try {
      const data = await j("/models/search?q=" + encodeURIComponent(q) + "&sort=" + encodeURIComponent(sort));
      const repos = data.repos || [];
      count.textContent = repos.length + (repos.length === 1 ? " repository" : " repositories");
      body.innerHTML = repos.length ? "" : '<tr><td class="note">No GGUF models found for that search.</td></tr>';
      for (const r of repos) {
        const tr = document.createElement("tr");
        tr.style.cursor = "pointer";
        tr.innerHTML = '<td><div class="name">' + escapeHtml(r.id) + '</div><div class="path">' +
          fmtCount(r.downloads) + " downloads · updated " + escapeHtml(fmtAgo(r.last_modified)) + "</div></td>";
        tr.addEventListener("click", () => {
          body.querySelectorAll("tr").forEach(x => x.style.background = "");
          tr.style.background = "var(--bg-3)";
          hubFiles(r.id);
        });
        body.appendChild(tr);
      }
    } catch (e) {
      body.innerHTML = '<tr><td class="note">' + escapeHtml(errText(e)) + "</td></tr>";
    }
  }

  async function hubFiles(repo) {
    hubRepo = repo;
    document.querySelector("#hub-repo-title").textContent = repo.split("/").pop();
    const body = document.querySelector("#hub-files");
    body.innerHTML = '<tr><td colspan="4" class="note">Loading files…</td></tr>';
    try {
      const data = await j("/models/files?repo=" + encodeURIComponent(repo));
      if (repo !== hubRepo) return;
      document.querySelector("#hub-vram").textContent = "budget " + fmtGB(data.vram_bytes);
      const files = data.files || [];
      body.innerHTML = files.length ? "" : '<tr><td colspan="4" class="note">No model files in this repository.</td></tr>';
      for (const f of files) {
        const [cls, label] = FIT[f.fit] || ["", f.fit];
        const tr = document.createElement("tr");
        const sha = (f.part_sha256 && f.part_sha256[0]) ? f.part_sha256[0].slice(0, 12) + "…" : "no published hash";
        tr.innerHTML = '<td class="mono">' + escapeHtml(f.quant || f.name) +
          (f.best ? ' <span class="tag" style="margin-left:4px">Best for this PC</span>' : "") +
          (f.parts.length > 1 ? ' <span class="note">' + f.parts.length + " parts</span>" : "") +
          '<div class="path">' + escapeHtml(f.name) + '</div>' +
          '<div class="note" title="' + escapeAttr((f.part_sha256 && f.part_sha256[0]) || "") + '">SHA-256: ' + escapeHtml(sha) + "</div></td>" +
          '<td class="mono" style="white-space:nowrap">' + fmtGB(f.size_bytes) + "</td>" +
          '<td style="white-space:nowrap"><span class="fit-label ' + cls + '"><i></i>' + label + "</span></td>" +
          '<td><button class="btn sm">Download</button></td>';
        tr.querySelector("button").addEventListener("click", (ev) => {
          if (ev.target.disabled) return;
          hubDownload(repo, f.name);
        });
        body.appendChild(tr);
      }
    } catch (e) {
      body.innerHTML = '<tr><td colspan="4" class="note">' + escapeHtml(errText(e)) + "</td></tr>";
    }
  }

  const hubRowState = new Map();

  function setHubRowProgress(repo, name, html) {
    const body = document.querySelector("#hub-files");
    if (!body) return;
    body.querySelectorAll("tr").forEach(tr => {
      const pathEl = tr.querySelector(".path");
      if (pathEl && pathEl.textContent === name) {
        const td = tr.querySelector("td:last-child");
        if (td) td.innerHTML = html;
      }
    });
  }

  async function hubDownload(repo, name) {
    const key = repo + "/" + name;
    if (hubRowState.get(key) === "downloading") return;
    hubRowState.set(key, "downloading");
    setHubRowProgress(repo, name, '<button class="btn sm" disabled title="Downloading">Downloading… 0%</button><div class="progress" style="margin-top:4px;width:100%;max-width:200px"><i style="width:0%"></i></div>');
    try {
      await j("/models/download", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ repo, name }) });
    } catch (e) {
      hubRowState.delete(key);
      setHubRowProgress(repo, name, '<button class="btn sm" data-retry-dl="' + escapeAttr(name) + '">Failed — Retry</button>');
      document.querySelectorAll('[data-retry-dl="' + name + '"]').forEach(btn => {
        btn.title = errText(e);
        btn.addEventListener("click", () => hubDownload(repo, name), { once: true });
      });
      return;
    }
    refreshDownloads();
    pollHubRow(repo, name, key);
  }

  async function pollHubRow(repo, name, key) {
    for (let i = 0; i < 120; i++) {
      try {
        const data = await j("/models/downloads");
        const job = (data.downloads || []).find(d => d.repo === repo && d.name === name);
        if (!job) break;
        const pct = job.total_bytes ? Math.min(100, (job.done_bytes / job.total_bytes) * 100) : 0;
        if (job.state === "downloading" || job.state === "paused") {
          setHubRowProgress(repo, name,
            '<button class="btn sm" disabled title="Downloading">Downloading… ' + pct.toFixed(0) + '%</button>' +
            '<div class="progress" style="margin-top:4px;width:100%;max-width:200px"><i style="width:' + pct.toFixed(1) + '%"></i></div>');
        }
        if (job.state === "done") {
          hubRowState.delete(key);
          setHubRowProgress(repo, name, '<span class="tag ok"><i></i>Downloaded</span>');
          return;
        }
        if (job.state === "failed") {
          hubRowState.delete(key);
          const label = job.error && job.error.indexOf("Hash does not match") >= 0 ? "Hash does not match - not used" : "Failed — Retry";
          setHubRowProgress(repo, name, '<button class="btn sm">' + escapeHtml(label) + "</button>");
          return;
        }
      } catch (_) {}
      await new Promise(r => setTimeout(r, 800));
    }
  }

  async function hubAction(id, action) {
    try {
      const r = await j("/models/downloads", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ id, action }) });
      if (r && r.ok === false) {
        alert(r.error || ("Could not " + action + " this download."));
      }
    } catch (e) {
      alert(errText(e));
    }
    refreshDownloads();
  }

  let lastDoneCount = 0;
  async function refreshDownloads() {
    const host = document.querySelector("#hub-downloads");
    if (!host) return;
    try {
      const data = await j("/models/downloads");
      const jobs = (data.downloads || []).filter(d => d.state !== "cancelled");
      if (!jobs.length) { host.innerHTML = '<div class="note">Nothing downloading.</div>'; return; }
      host.innerHTML = "";
      for (const d of jobs) {
        const pct = d.total_bytes ? Math.min(100, (d.done_bytes / d.total_bytes) * 100) : 0;
        const row = document.createElement("div");
        row.style.cssText = "display:flex;align-items:center;gap:12px;margin:6px 0;flex-wrap:wrap";
        let status = fmtGB(d.done_bytes) + " / " + fmtGB(d.total_bytes);
        if (d.state === "downloading" && d.bytes_per_sec) status += " · " + (d.bytes_per_sec / 1e6).toFixed(0) + " MB/s";
        if (d.state === "paused") status += " · paused";
        if (d.info) status += " · " + d.info;
        if (d.state === "done") status = "Done · in My Models";
        if (d.state === "failed") {
          const pctFail = d.total_bytes ? Math.min(100, Math.round((d.done_bytes / d.total_bytes) * 100)) : 0;
          if (d.error && d.error.indexOf("Hash does not match") >= 0) {
            status = "Hash does not match - not used";
          } else {
            status = d.error && d.error.indexOf("stopped at") >= 0
              ? d.error
              : "The download stopped at " + pctFail + "%.";
          }
        }
        let buttons = "";
        if (d.state === "downloading") buttons = '<button class="btn ghost sm" data-a="pause">Pause</button><button class="btn ghost sm" data-a="cancel">Cancel</button>';
        if (d.state === "paused") buttons = '<button class="btn ghost sm" data-a="resume">Resume</button><button class="btn ghost sm" data-a="cancel">Cancel</button>';
        if (d.state === "failed") buttons = '<button class="btn ghost sm" data-a="resume">Try again</button>';
        row.innerHTML = '<span class="mono" style="color:var(--text)">' + escapeHtml(d.name) + '</span><div class="progress"><i style="width:' + pct.toFixed(1) + '%"></i></div><span class="mono">' + escapeHtml(status) + "</span>" + buttons;
        row.querySelectorAll("[data-a]").forEach(b => b.addEventListener("click", () => {
          const a = b.getAttribute("data-a");
          hubAction(d.id, a === "resume" ? "resume" : a);
        }));
        host.appendChild(row);
      }
      const doneNow = jobs.filter(d => d.state === "done").length;
      if (doneNow !== lastDoneCount) { lastDoneCount = doneNow; refreshModels(); }
    } catch (_) {}
  }

  function errText(e) {
    if (e && e.parsed) {
      return e.parsed.error;
    }
    try {
      return parseApiBody(e.message).error || e.message;
    } catch (_) {
      return e.message;
    }
  }

  function errFix(e) {
    if (e && e.parsed) {
      return e.parsed.fix;
    }
    try {
      return parseApiBody(e.message).fix;
    } catch (_) {
      return null;
    }
  }

  function renderFixLine(host, message, fix) {
    if (!host) {
      return;
    }
    host.innerHTML = "";
    if (!message && !fix) {
      return;
    }
    const row = document.createElement("div");
    row.style.cssText = "display:flex;align-items:center;gap:10px;flex-wrap:wrap";
    if (message) {
      const msg = document.createElement("span");
      msg.className = "warnline";
      msg.textContent = message;
      row.appendChild(msg);
    }
    if (fix && fix.label) {
      const btn = document.createElement("button");
      btn.className = "btn sm ghost";
      btn.textContent = fix.label;
      btn.addEventListener("click", () => runJanusFix(fix));
      row.appendChild(btn);
    }
    host.appendChild(row);
  }

  async function runJanusFix(fix) {
    if (!fix || !fix.action) {
      return;
    }
    switch (fix.action) {
      case "load_last_model": {
        const eng = await j("/engine/status");
        const path = eng.model_path || settingsCache.JANUS_MODEL_PATH;
        if (path) {
          await j("/models/load", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ model_path: path }) });
          go("test");
          refreshTopBar();
          refreshModels();
        } else {
          go("models");
        }
        break;
      }
      case "scan_models":
        await scanPC(true);
        go("models");
        refreshModels();
        break;
      case "open_settings_keys":
        go("settings");
        document.querySelector("#set-openrouter-key")?.focus();
        break;
      case "discover_smaller":
        go("discover");
        break;
      case "resume_download":
        refreshDownloads();
        go("discover");
        break;
      default:
        break;
    }
  }

  let settingsCache = {};
  let envSetCache = {};
  let defaultDownloadDir = "";
  let cachedLocalModels = [];
  let janusStopped = false;
  const pollTimers = [];
  const CTX_SIZES = [2048, 4096, 8192, 16384, 32768, 65536, 131072];
  const MAX_TOKEN_STEPS = [512, 1024, 2048, 4096, 8192, 16384, 32768, 65536];

  function ctxIndexFromVal(n) {
    n = parseInt(n, 10) || 8192;
    let best = 2;
    for (let i = 0; i < CTX_SIZES.length; i++) {
      if (CTX_SIZES[i] <= n) best = i;
    }
    return best;
  }

  function maxTokIndexFromVal(n) {
    n = parseInt(n, 10) || 4096;
    let best = 4;
    for (let i = 0; i < MAX_TOKEN_STEPS.length; i++) {
      if (MAX_TOKEN_STEPS[i] <= n) best = i;
    }
    return best;
  }

  function fmtCtx(n) {
    return Number(n).toLocaleString("en-US");
  }

  async function refreshModelFolders() {
    const tbody = document.querySelector("#model-folders");
    if (!tbody) return;
    try {
      const data = await j("/config/model-folders");
      const rows = data.folders || [];
      if (!rows.length) {
        tbody.innerHTML = '<tr><td colspan="3" class="note">No folders configured.</td></tr>';
        return;
      }
      tbody.innerHTML = "";
      for (const f of rows) {
        const tr = document.createElement("tr");
        const mfLocked = !!envSetCache.JANUS_MODEL_SEARCH_PATHS;
        const rm = f.removable
          ? '<button class="btn ghost sm" data-rm="' + escapeAttr(f.path) + '"' + (mfLocked ? " disabled" : "") + ">Remove</button>"
          : '<span class="note">built-in</span>';
        tr.innerHTML =
          '<td class="path">' + escapeHtml(f.path) + "</td>" +
          '<td class="mono">' + f.model_count + "</td>" +
          '<td class="row-actions">' + rm + "</td>";
        tr.querySelector("[data-rm]")?.addEventListener("click", async () => {
          await j("/config/model-folders", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ action: "remove", path: f.path })
          });
          refreshModelFolders();
          refreshModels();
        });
        tbody.appendChild(tr);
      }
    } catch (_) {
      tbody.innerHTML = '<tr><td colspan="3" class="note">Could not load folders.</td></tr>';
    }
  }

  function refreshDraftModelOptions(models) {
    if (Array.isArray(models)) {
      cachedLocalModels = models.filter(m => m.local_file !== false && m.kind !== "embedding" && m.path);
    }
    const sel = document.querySelector("#set-draft-model");
    if (!sel) return;
    const current = (settingsCache.JANUS_DRAFT_MODEL || sel.value || "").trim();
    sel.innerHTML = '<option value="">None selected</option>';
    let matched = current === "";
    for (const m of cachedLocalModels) {
      const opt = document.createElement("option");
      opt.value = m.path;
      const sz = m.size_bytes ? " (" + fmtGB(m.size_bytes) + ")" : "";
      opt.textContent = (m.name || m.path) + sz;
      if (current && (m.path === current || m.path.toLowerCase() === current.toLowerCase())) {
        opt.selected = true;
        matched = true;
      }
      sel.appendChild(opt);
    }
    if (current && !matched) {
      const opt = document.createElement("option");
      opt.value = current;
      opt.textContent = current.split(/[/\\]/).pop() + " (configured)";
      opt.selected = true;
      sel.appendChild(opt);
    }
  }

  function formatTPSDiff(soloTPS, draftTPS, draftModel) {
    if (!soloTPS && !draftTPS) return "Not measured yet";
    let pct = "";
    if (soloTPS > 0 && draftTPS > 0) {
      const diff = ((draftTPS - soloTPS) / soloTPS) * 100;
      const sign = diff >= 0 ? "+" : "";
      pct = " (" + sign + diff.toFixed(0) + "%)";
    }
    const via = draftModel ? " · draft: " + draftModel.split(/[/\\]/).pop() : "";
    return "Without draft: " + soloTPS.toFixed(1) + " tok/s → With draft: " + draftTPS.toFixed(1) + " tok/s" + pct + via;
  }

  function renderSpecSpeedFromStatus(eng) {
    const el = document.querySelector("#spec-speed-readout");
    if (!el || !eng || el.dataset.measuring === "1") return;
    if (eng.spec_solo_tps > 0 || eng.spec_draft_tps > 0) {
      el.textContent = formatTPSDiff(eng.spec_solo_tps || 0, eng.spec_draft_tps || 0, eng.spec_draft_model || "");
    }
  }

  function applyEnvBadges(envSet) {
    envSet = envSet || {};
    document.querySelectorAll("[data-setting-key]").forEach(field => {
      const key = field.getAttribute("data-setting-key");
      const ctl = field.querySelector(".ctl");
      if (!ctl || !key) return;
      const isEnv = !!envSet[key];
      let badge = ctl.querySelector(".env-badge");
      if (isEnv) {
        if (!badge) {
          badge = document.createElement("span");
          badge.className = "tag warn env-badge";
          badge.textContent = "set by environment";
          ctl.appendChild(badge);
        }
        badge.title = "Pinned by environment variable " + key + ". Unset it in your environment to edit here.";
      } else if (badge) {
        badge.remove();
      }
      ctl.querySelectorAll("input, select, button").forEach(el => {
        el.disabled = isEnv;
      });
      ctl.querySelectorAll(".switch").forEach(sw => {
        sw.classList.toggle("disabled", isEnv);
        if (isEnv) sw.setAttribute("aria-disabled", "true");
        else sw.removeAttribute("aria-disabled");
      });
    });
    const mfBadge = document.querySelector("#model-folders-env-badge");
    const mfEnv = !!envSet.JANUS_MODEL_SEARCH_PATHS;
    if (mfBadge) {
      mfBadge.innerHTML = mfEnv
        ? '<span class="tag warn env-badge" title="Pinned by environment variable JANUS_MODEL_SEARCH_PATHS. Unset it in your environment to edit folders here.">set by environment</span>'
        : "";
    }
    const mfAdd = document.querySelector("#model-folder-add");
    if (mfAdd) mfAdd.disabled = mfEnv;
  }

  async function refreshSettingsForm() {
    try {
      const data = await j("/config/settings");
      settingsCache = data.values || {};
      envSetCache = data.env_set || {};
      defaultDownloadDir = data.default_download_dir || "";
      const verRow = document.querySelector("#settings-version");
      if (verRow) {
        const v = await j("/version");
        verRow.textContent = (v.current || "?") + " · " + (v.build_commit || "?") + " · built " + (v.build_time || "?");
      }
      setText("#settings-path", data.path || "—");
      bindSettingsControls();
      applyEnvBadges(envSetCache);
      refreshModelFolders();
      refreshDraftModelOptions(null);
    } catch (_) {}
  }

  function bindSettingsControls() {
    const v = settingsCache;
    const autoSw = document.querySelector("#set-auto");
    if (autoSw) autoSw.classList.toggle("on", v.JANUS_AUTO !== "0" && v.JANUS_AUTO !== "false" && v.JANUS_AUTO !== "no");
    const defer = document.querySelector("#set-defer-load");
    if (defer) {
      const on = v.JANUS_DEFER_MODEL_LOAD === "1" || v.JANUS_DEFER_MODEL_LOAD === "true";
      defer.value = on ? "1" : "0";
    }
    const backend = document.querySelector("#set-backend");
    if (backend) backend.value = (v.INFERENCE_BACKEND || "vulkan").toLowerCase();
    const gpu = document.querySelector("#set-gpu-layers");
    const gpuVal = document.querySelector("#set-gpu-layers-val");
    if (gpu) {
      const n = v.JANUS_GPU_LAYERS !== undefined && v.JANUS_GPU_LAYERS !== "" ? v.JANUS_GPU_LAYERS : "-1";
      gpu.value = n;
      if (gpuVal) gpuVal.textContent = n === "-1" || n === "99" ? "all" : n + " layers";
    }
    const vram = document.querySelector("#set-vram-ceiling");
    const vramVal = document.querySelector("#set-vram-ceiling-val");
    if (vram) {
      const mb = parseInt(v.JANUS_VRAM_CEILING_MB || "12083", 10);
      vram.value = mb;
      if (vramVal) vramVal.textContent = (mb / 1024).toFixed(1) + " GB";
    }
    const ctx = document.querySelector("#set-ctx");
    const ctxVal = document.querySelector("#set-ctx-val");
    if (ctx) {
      ctx.value = ctxIndexFromVal(v.JANUS_CTX_SIZE || "8192");
      if (ctxVal) ctxVal.textContent = fmtCtx(CTX_SIZES[ctx.value] || 8192);
    }
    const pf = document.querySelector("#set-prompt-format");
    if (pf) pf.value = v.JANUS_PROMPT_FORMAT || "";
    const think = document.querySelector("#set-think");
    if (think) think.classList.toggle("on", v.JANUS_THINK !== "false");
    const specSw = document.querySelector("#set-speculative");
    if (specSw) specSw.classList.toggle("on", v.JANUS_SPECULATIVE === "1" || v.JANUS_SPECULATIVE === "true" || v.JANUS_SPECULATIVE === "yes");
    const draftSel = document.querySelector("#set-draft-model");
    if (draftSel && v.JANUS_DRAFT_MODEL !== undefined) draftSel.value = v.JANUS_DRAFT_MODEL;
    const pcacheSw = document.querySelector("#set-prompt-cache");
    if (pcacheSw) pcacheSw.classList.toggle("on", v.JANUS_PROMPT_CACHE !== "0" && v.JANUS_PROMPT_CACHE !== "false" && v.JANUS_PROMPT_CACHE !== "no");
    const warmSw = document.querySelector("#set-warm-models");
    if (warmSw) warmSw.classList.toggle("on", v.JANUS_WARM_MODELS !== "0" && v.JANUS_WARM_MODELS !== "false" && v.JANUS_WARM_MODELS !== "no");
    const nub = document.querySelector("#set-n-ubatch");
    if (nub) nub.value = v.JANUS_N_UBATCH || "";
    const maxT = document.querySelector("#set-max-tokens");
    const maxTVal = document.querySelector("#set-max-tokens-val");
    if (maxT) {
      maxT.value = maxTokIndexFromVal(v.JANUS_MAX_TOKENS || "4096");
      if (maxTVal) maxTVal.textContent = fmtCtx(MAX_TOKEN_STEPS[maxT.value] || 4096) + " tokens";
    }
    const tmt = document.querySelector("#set-thinking-max-tokens");
    if (tmt) tmt.value = v.JANUS_THINKING_MAX_TOKENS || "";
    const rp = document.querySelector("#set-repeat-penalty");
    const rpVal = document.querySelector("#set-repeat-penalty-val");
    if (rp) {
      const raw = v.JANUS_REPEAT_PENALTY || "1.1";
      rp.value = Math.round(parseFloat(raw) * 100);
      if (rpVal) rpVal.textContent = (parseFloat(raw)).toFixed(2);
    }
    const rln = document.querySelector("#set-repeat-last-n");
    const rlnVal = document.querySelector("#set-repeat-last-n-val");
    if (rln) {
      rln.value = v.JANUS_REPEAT_LAST_N || "64";
      if (rlnVal) rlnVal.textContent = rln.value + " tokens";
    }
    const scanUser = document.querySelector("#set-scan-user-paths");
    if (scanUser) scanUser.classList.toggle("on", v.JANUS_SCAN_USER_PATHS !== "0");
    const hfDir = document.querySelector("#set-hf-download-dir");
    if (hfDir) {
      hfDir.value = v.JANUS_HF_DOWNLOAD_DIR || "";
      if (defaultDownloadDir) hfDir.placeholder = defaultDownloadDir;
    }
    const hf = document.querySelector("#set-hf-token");
    if (hf) hf.value = v.HF_TOKEN || "";
    const lan = document.querySelector("#set-bind-lan");
    if (lan) lan.classList.toggle("on", v.JANUS_BIND_LAN === "true" || v.JANUS_BIND_LAN === "1");
    const local = document.querySelector("#set-local-only");
    if (local) local.classList.toggle("on", v.JANUS_LOCAL_ONLY === "true" || v.JANUS_LOCAL_ONLY === "1");
    const upd = document.querySelector("#set-check-updates");
    if (upd) upd.classList.toggle("on", v.JANUS_CHECK_UPDATES !== "0" && v.JANUS_CHECK_UPDATES !== "false");
    const rlog = document.querySelector("#set-request-log");
    if (rlog) rlog.classList.toggle("on", v.JANUS_REQUEST_LOG !== "0" && v.JANUS_REQUEST_LOG !== "false");
    const ms = document.querySelector("#set-measure-speed");
    if (ms) ms.classList.toggle("on", v.JANUS_MEASURE_SPEED !== "0" && v.JANUS_MEASURE_SPEED !== "false");
    const authSw = document.querySelector("#set-auth");
    const authPw = document.querySelector("#set-auth-password");
    if (authSw) {
      const on = v.JANUS_AUTH === "true" || v.JANUS_AUTH === "1";
      authSw.classList.toggle("on", on);
      if (authPw) authPw.style.display = on ? "" : "none";
    }
    if (authPw && v.JANUS_ADMIN_PASSWORD) authPw.value = v.JANUS_ADMIN_PASSWORD;
    setVal("#set-ollama-url", v.OLLAMA_BASE_URL);
    setVal("#set-openrouter-key", v.OPENROUTER_API_KEY);
    setVal("#set-openai-base", v.OPENAI_BASE_URL);
    setVal("#set-anthropic-key", v.ANTHROPIC_API_KEY);
    setVal("#set-gemini-key", v.GEMINI_API_KEY);
  }

  function setVal(sel, val) {
    const el = document.querySelector(sel);
    if (el && val) el.value = val;
  }

  async function saveSetting(key, value) {
    if (envSetCache[key]) return;
    const resp = await j("/config/settings", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ values: { [key]: value } })
    });
    if (resp && resp.values) settingsCache = resp.values;
    else settingsCache[key] = value;
    if (resp && resp.env_set) {
      envSetCache = resp.env_set;
      applyEnvBadges(envSetCache);
    }
  }

  async function saveListenPort(port) {
    const host = settingsCache.JANUS_BIND_LAN === "true" || settingsCache.JANUS_BIND_LAN === "1" ? "0.0.0.0" : "127.0.0.1";
    await saveSetting("JANUS_LISTEN_ADDR", host + ":" + port);
  }

  function wireSettingsEvents() {
    document.querySelector("#set-auto")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      if (el.classList.contains("disabled")) return;
      el.classList.toggle("on");
      await saveSetting("JANUS_AUTO", el.classList.contains("on") ? "1" : "0");
    });
    document.querySelector("#set-defer-load")?.addEventListener("change", e =>
      saveSetting("JANUS_DEFER_MODEL_LOAD", e.target.value === "1" ? "1" : "0"));
    document.querySelector("#set-backend")?.addEventListener("change", e => saveSetting("INFERENCE_BACKEND", e.target.value));
    document.querySelector("#set-gpu-layers")?.addEventListener("change", e => {
      saveSetting("JANUS_GPU_LAYERS", e.target.value);
      const v = document.querySelector("#set-gpu-layers-val");
      if (v) v.textContent = e.target.value === "-1" ? "all" : e.target.value + " layers";
    });
    document.querySelector("#set-vram-ceiling")?.addEventListener("input", e => {
      const mb = e.target.value;
      const v = document.querySelector("#set-vram-ceiling-val");
      if (v) v.textContent = (mb / 1024).toFixed(1) + " GB";
    });
    document.querySelector("#set-vram-ceiling")?.addEventListener("change", e => saveSetting("JANUS_VRAM_CEILING_MB", e.target.value));
    document.querySelector("#set-ctx")?.addEventListener("input", e => {
      const n = CTX_SIZES[e.target.value] || 8192;
      const v = document.querySelector("#set-ctx-val");
      if (v) v.textContent = fmtCtx(n);
    });
    document.querySelector("#set-ctx")?.addEventListener("change", e => {
      saveSetting("JANUS_CTX_SIZE", String(CTX_SIZES[e.target.value] || 8192));
    });
    document.querySelector("#set-prompt-format")?.addEventListener("change", e => saveSetting("JANUS_PROMPT_FORMAT", e.target.value));
    document.querySelector("#set-think")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      if (el.classList.contains("disabled")) return;
      el.classList.toggle("on");
      await saveSetting("JANUS_THINK", el.classList.contains("on") ? "true" : "false");
    });
    document.querySelector("#set-speculative")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      if (el.classList.contains("disabled")) return;
      el.classList.toggle("on");
      await saveSetting("JANUS_SPECULATIVE", el.classList.contains("on") ? "1" : "0");
    });
    document.querySelector("#set-draft-model")?.addEventListener("change", async e => {
      await saveSetting("JANUS_DRAFT_MODEL", e.target.value);
    });
    document.querySelector("#btn-spec-bench")?.addEventListener("click", async () => {
      const btn = document.querySelector("#btn-spec-bench");
      const out = document.querySelector("#spec-speed-readout");
      const draftSel = document.querySelector("#set-draft-model");
      const draftModel = (draftSel && draftSel.value) || settingsCache.JANUS_DRAFT_MODEL || "";
      if (!btn || !out) return;
      btn.disabled = true;
      btn.textContent = "Measuring…";
      out.dataset.measuring = "1";
      out.textContent = "Running same prompt without and with draft model…";
      try {
        const res = await j("/engine/speculative/benchmark", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ draft_model: draftModel })
        });
        const matchNote = res.identical ? " · answers identical" : " · answers differ";
        out.textContent = formatTPSDiff(res.solo_tps || 0, res.draft_tps || 0, res.draft_model || draftModel) + matchNote;
      } catch (e) {
        out.textContent = errText(e);
      } finally {
        delete out.dataset.measuring;
        btn.disabled = false;
        btn.textContent = "Measure before / after";
      }
    });
    document.querySelector("#set-prompt-cache")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      if (el.classList.contains("disabled")) return;
      el.classList.toggle("on");
      await saveSetting("JANUS_PROMPT_CACHE", el.classList.contains("on") ? "1" : "0");
    });
    document.querySelector("#set-warm-models")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      if (el.classList.contains("disabled")) return;
      el.classList.toggle("on");
      await saveSetting("JANUS_WARM_MODELS", el.classList.contains("on") ? "1" : "0");
    });
    document.querySelector("#set-n-ubatch")?.addEventListener("change", e =>
      saveSetting("JANUS_N_UBATCH", e.target.value));
    document.querySelector("#set-max-tokens")?.addEventListener("input", e => {
      const n = MAX_TOKEN_STEPS[e.target.value] || 4096;
      const v = document.querySelector("#set-max-tokens-val");
      if (v) v.textContent = fmtCtx(n) + " tokens";
    });
    document.querySelector("#set-max-tokens")?.addEventListener("change", e =>
      saveSetting("JANUS_MAX_TOKENS", String(MAX_TOKEN_STEPS[e.target.value] || 4096)));
    document.querySelector("#set-thinking-max-tokens")?.addEventListener("change", e =>
      saveSetting("JANUS_THINKING_MAX_TOKENS", e.target.value));
    document.querySelector("#set-repeat-penalty")?.addEventListener("input", e => {
      const v = document.querySelector("#set-repeat-penalty-val");
      if (v) v.textContent = (e.target.value / 100).toFixed(2);
    });
    document.querySelector("#set-repeat-penalty")?.addEventListener("change", e =>
      saveSetting("JANUS_REPEAT_PENALTY", String(e.target.value / 100)));
    document.querySelector("#set-repeat-last-n")?.addEventListener("input", e => {
      const v = document.querySelector("#set-repeat-last-n-val");
      if (v) v.textContent = e.target.value + " tokens";
    });
    document.querySelector("#set-repeat-last-n")?.addEventListener("change", e =>
      saveSetting("JANUS_REPEAT_LAST_N", e.target.value));
    document.querySelector("#set-scan-user-paths")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      if (el.classList.contains("disabled")) return;
      el.classList.toggle("on");
      await saveSetting("JANUS_SCAN_USER_PATHS", el.classList.contains("on") ? "1" : "0");
      refreshModelFolders();
      refreshModels();
    });
    document.querySelector("#set-hf-download-dir")?.addEventListener("change", e =>
      saveSetting("JANUS_HF_DOWNLOAD_DIR", e.target.value.trim()));
    document.querySelector("#set-hf-token")?.addEventListener("change", e => saveSetting("HF_TOKEN", e.target.value));
    document.querySelector("#set-ollama-url")?.addEventListener("change", e => saveSetting("OLLAMA_BASE_URL", e.target.value));
    document.querySelector("#set-openrouter-key")?.addEventListener("change", e => saveSetting("OPENROUTER_API_KEY", e.target.value));
    document.querySelector("#set-openai-base")?.addEventListener("change", e => saveSetting("OPENAI_BASE_URL", e.target.value));
    document.querySelector("#set-anthropic-key")?.addEventListener("change", e => saveSetting("ANTHROPIC_API_KEY", e.target.value));
    document.querySelector("#set-gemini-key")?.addEventListener("change", e => saveSetting("GEMINI_API_KEY", e.target.value));
    document.querySelector("#set-bind-lan")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      el.classList.toggle("on");
      await saveSetting("JANUS_BIND_LAN", el.classList.contains("on") ? "true" : "false");
      const port = document.querySelector("#set-port")?.value || "8990";
      await saveListenPort(port);
    });
    document.querySelector("#set-local-only")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      el.classList.toggle("on");
      await saveSetting("JANUS_LOCAL_ONLY", el.classList.contains("on") ? "true" : "false");
    });
    document.querySelector("#set-check-updates")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      el.classList.toggle("on");
      await saveSetting("JANUS_CHECK_UPDATES", el.classList.contains("on") ? "1" : "0");
    });
    document.querySelector("#set-request-log")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      el.classList.toggle("on");
      await saveSetting("JANUS_REQUEST_LOG", el.classList.contains("on") ? "1" : "0");
    });
    document.querySelector("#set-request-log-clear")?.addEventListener("click", async () => {
      await j("/config/request-log", { method: "DELETE" });
      refreshRequestLog();
    });
    document.querySelector("#set-measure-speed")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      el.classList.toggle("on");
      await saveSetting("JANUS_MEASURE_SPEED", el.classList.contains("on") ? "1" : "0");
    });
    document.querySelector("#set-port")?.addEventListener("change", e => saveListenPort(e.target.value.trim()));
    document.querySelector("#set-auth")?.addEventListener("click", async e => {
      const el = e.currentTarget;
      el.classList.toggle("on");
      const on = el.classList.contains("on");
      const pw = document.querySelector("#set-auth-password");
      if (pw) pw.style.display = on ? "" : "none";
      await saveSetting("JANUS_AUTH", on ? "true" : "false");
      if (!on) await saveSetting("JANUS_ADMIN_PASSWORD", "");
    });
    document.querySelector("#set-auth-password")?.addEventListener("change", e => saveSetting("JANUS_ADMIN_PASSWORD", e.target.value));
    document.querySelector("#model-folder-add")?.addEventListener("click", addFolderPrompt);
    document.querySelector("#models-add-folder")?.addEventListener("click", addFolderPrompt);
    document.querySelector("#models-scan-pc")?.addEventListener("click", () => scanPC(true));
    document.querySelector("#models-check")?.addEventListener("click", checkAllModels);
  }

  // "Scan this PC": searches every drive for model files and adds the folders it finds.
  let scanTimer = 0;
  async function scanPC(start) {
    const btn = document.querySelector("#models-scan-pc");
    try {
      const s = start ? (await j("/models/scan-pc", { method: "POST" })).scan : await j("/models/scan-pc");
      if (s.running) {
        if (btn) btn.disabled = true;
        setText("#scan-status", "Searching this PC… " + fmtCount(s.dirs_checked) + " folders checked");
        clearTimeout(scanTimer);
        scanTimer = setTimeout(() => scanPC(false), 1500);
        return;
      }
      if (btn) btn.disabled = false;
      if (s.finished && scanTimer) { // only report a scan this page watched
        scanTimer = 0;
        const n = (s.found || []).length;
        setText("#scan-status", n ? "Scan done: added " + n + (n === 1 ? " folder" : " folders") : "Scan done: no new folders");
        refreshModels();
        refreshModelFolders();
      }
    } catch (e) {
      if (btn) btn.disabled = false;
      if (start) setText("#scan-status", errText(e));
    }
  }

  async function checkAllModels() {
    const btn = document.querySelector("#models-check");
    if (!btn) return;
    btn.disabled = true;
    btn.textContent = "Checking…";
    try {
      const data = await j("/models/check", { method: "POST" });
      const scan = document.querySelector("#scan-status");
      if (scan) scan.textContent = "Safety check: " + data.clean + " checked, " + data.look + " look, " + data.blocked + " blocked";
      await refreshModels();
    } catch (e) {
      alert(errText(e));
    }
    btn.disabled = false;
    btn.textContent = "Check models";
  }

  async function addFolderPrompt() {
    const path = window.prompt("Folder path to scan for .gguf models:");
    if (!path) return;
    try {
      await j("/config/model-folders", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action: "add", path: path.trim() })
      });
    } catch (e) { alert(errText(e)); }
    refreshModelFolders();
    refreshModels();
  }

  function setText(sel, text) {
    const el = document.querySelector(sel);
    if (el) el.textContent = text;
  }

  function renderStatVram(eng) {
    const box = document.querySelector("#stat-vram");
    if (!box) return;
    const gpus = eng.gpus || [];
    const devs = eng.graphics_devices || [];
    const ceil = eng.vram_ceil_mb || 0;
    if (!gpus.length && devs.length > 1) {
      box.innerHTML = devs.map(function (d) {
        const total = d.total_mib || 0;
        const used = d.used_mib || 0;
        const pct = total ? Math.min(100, (used / total) * 100) : 0;
        const nm = d.name || ("GPU " + d.index);
        const short = shortGpuName(nm);
        return '<div class="gpu-line" title="' + escapeAttr(nm) + '"><span class="gpu-nm">' + escapeHtml(short) + '</span>' +
          '<span class="gpu-num">' + (used / 1024).toFixed(1) + "/" + (total / 1024).toFixed(1) + ' GB</span>' +
          '<span class="bar sm"><i style="width:' + pct.toFixed(0) + '%"></i></span></div>';
      }).join("");
      return;
    }
    if (!gpus.length || gpus.length === 1) {
      const used = eng.vram_used_mb || gpus[0]?.used_mb || 0;
      const total = ceil || gpus[0]?.total_mb || 0;
      box.innerHTML = total ? (used / 1024).toFixed(1) + " / " + (total / 1024).toFixed(1) + " GB" : "—";
      return;
    }
    box.innerHTML = gpus.map(function (g) {
      const pct = g.total_mb ? Math.min(100, (g.used_mb / g.total_mb) * 100) : 0;
      const nm = g.name || ("GPU " + g.index);
      const short = shortGpuName(nm);
      return '<div class="gpu-line" title="' + escapeAttr(nm) + '"><span class="gpu-nm">' + escapeHtml(short) + '</span>' +
        '<span class="gpu-num">' + (g.used_mb / 1024).toFixed(1) + "/" + (g.total_mb / 1024).toFixed(1) + ' GB</span>' +
        '<span class="bar sm"><i style="width:' + pct.toFixed(0) + '%"></i></span></div>';
    }).join("");
  }

  function renderLivePanel(targetSel, live) {
    const el = document.querySelector(targetSel);
    if (!el) return;
    if (!live) {
      el.innerHTML = '<div class="note">Waiting for engine…</div>';
      return;
    }
  const idle = live.idle && !(live.load && live.load.active) && !(live.gen && live.gen.active);
    if (idle) {
      el.classList.remove("busy");
      el.innerHTML = '<div class="live-idle note">Quiet — nothing loading or answering right now.</div>';
      return;
    }
    el.classList.add("busy");
    let html = "";
    if (live.load && live.load.active) {
      const lp = loadProgressInfo(live.load);
      html += '<div class="live-block"><div class="live-title warn">Loading model</div>' +
        '<div class="live-stage">' + escapeHtml(lp.text) + "</div>" +
        (live.load.layer_summary ? '<div class="live-detail">' + escapeHtml(live.load.layer_summary) + "</div>" : "") +
        (lp.pct !== null ? '<div class="bar live-bar"><i style="width:' + lp.pct.toFixed(1) + '%;background:var(--accent)"></i></div>' : "") +
        "</div>";
    }
    if (live.gpus && live.gpus.length) {
      html += '<div class="live-block"><div class="live-title">Graphics cards</div><div class="live-gpus">';
      live.gpus.forEach(function (g) {
        const nm = g.name || ("GPU " + g.index);
        const short = shortGpuName(nm);
        html += '<div class="live-gpu" title="' + escapeAttr(nm) + '"><span>' + escapeHtml(short) + "</span>" +
          '<span class="mono">' + (g.used_mb / 1024).toFixed(1) + "/" + (g.total_mb / 1024).toFixed(1) + " GB · " +
          (g.util_pct || 0) + "% · " + (g.temp_c || "—") + "°C" +
          (g.model_buffer_mib ? " · model buffer " + g.model_buffer_mib.toFixed(0) + " MiB (" + escapeHtml(g.model_buffer_device || "") + ")" : "") +
          (g.offload_summary ? " · " + escapeHtml(g.offload_summary) : "") + "</span></div>";
      });
      html += "</div></div>";
    }
    if (live.gen && live.gen.active) {
      const g = live.gen;
      html += '<div class="live-block"><div class="live-title ok">Answering</div>' +
        '<div class="live-grid">' +
        '<div>Read prompt<b>' + (g.prompt_tps ? g.prompt_tps.toFixed(1) + " tok/s" : "—") + "</b></div>" +
        '<div>Writing<b>' + (g.decode_tps ? g.decode_tps.toFixed(1) + " tok/s" : "—") + "</b></div>" +
        '<div>First word<b>' + (g.ttft_ms ? Math.round(g.ttft_ms) + " ms" : "—") + "</b></div>" +
        '<div>Tokens<b>' + (g.tokens_out || 0) + "</b></div>" +
        '<div>Context<b>' + (g.context_used || "—") + " / " + (g.context_max || "—") + "</b></div>" +
        '<div>App<b>' + escapeHtml((g.client || "—").slice(0, 24)) + "</b></div></div></div>";
    }
    if (live.recent_requests && live.recent_requests.length) {
      html += '<div class="live-block"><div class="live-title">Last requests</div><table class="live-req"><tbody>';
      live.recent_requests.slice(0, 10).forEach(function (r) {
        html += "<tr><td>" + escapeHtml(r.time) + "</td><td title='" + escapeAttr(r.client) + "'>" + escapeHtml((r.client || "—").slice(0, 18)) +
          "</td><td class='mono'>" + escapeHtml(r.speed || "—") + "</td><td>" + escapeHtml(r.tokens || "—") + "</td></tr>";
      });
      html += "</tbody></table></div>";
    }
    el.innerHTML = html || '<div class="note">—</div>';
  }

  async function refreshLive() {
    try {
      const live = await j("/engine/live");
      renderLivePanel("#live-panel-models", live);
      renderLivePanel("#live-panel-test", live);
      // Rebuilding the model table every second while a model loads made the
      // page flicker (owner, 2026-11-16): refresh it when a load starts or ends,
      // and every 5 s in between.
      const active = !!(live.load && live.load.active);
      const now = Date.now();
      if (active !== liveWasLoading || (active && now - liveLastModelsRefresh > 5000)) {
        liveLastModelsRefresh = now;
        refreshTopBar();
        refreshModels();
      }
      liveWasLoading = active;
    } catch (_) {}
  }
  let liveWasLoading = false;
  let liveLastModelsRefresh = 0;

  // What to say about a load in progress. Janus maps the file into memory, so
  // bytes_done often stays near 0 until the end: then "0.0 of 8.0 GB, ~13 h
  // left" is wrong. Show the bar and time left only when the count moves.
  function loadProgressInfo(info) {
    info = info || {};
    const secs = Math.round(info.seconds || 0);
    const total = info.bytes_total || 0;
    const done = info.bytes_done || 0;
    const pct = total > 0 ? Math.min(100, (done / total) * 100) : 0;
    if (total > 0 && pct >= 2) {
      let t = "Reading " + (done / 1024 ** 3).toFixed(1) + " of " + (total / 1024 ** 3).toFixed(1) + " GB";
      if (info.eta_sec > 0 && info.eta_sec < 3600) t += " · about " + Math.round(info.eta_sec) + " s left";
      return { text: t, pct: pct };
    }
    const t = "Loading" + (total > 0 ? " " + (total / 1024 ** 3).toFixed(1) + " GB" : "") +
      (secs ? " · " + secs + " s so far" : "") + " · a big model takes 1 to 2 minutes";
    return { text: t, pct: null };
  }

  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }
  function escapeAttr(s) { return escapeHtml(s).replace(/"/g, "&quot;"); }

  function copyText(text) {
    if (navigator.clipboard) navigator.clipboard.writeText(text);
  }

  async function refreshUpdateBar() {
    const bar = document.querySelector("#update-bar");
    if (!bar) return;
    try {
      const v = await j("/version");
      const dismissed = localStorage.getItem("janus_dismiss_update") === (v.latest || "");
      if (v.behind && v.latest && !dismissed) {
        bar.style.display = "flex";
        setText("#update-bar-text", "Janus " + String(v.latest).replace(/^v/, "") + " is ready.");
        bar.dataset.url = v.update_url || "";
      } else {
        bar.style.display = "none";
      }
    } catch (_) {}
  }

  async function loadTaskPick(task) {
    const panel = document.querySelector("#task-pick-panel");
    if (!panel) return;
    panel.style.display = "block";
    panel.innerHTML = '<div class="note">Checking models on Hugging Face…</div>';
    try {
      const data = await j("/models/recommended?task=" + encodeURIComponent(task));
      const picks = data.picks || [];
      if (!picks.length) {
        panel.innerHTML =
          '<div class="note">Nothing on this list fits this PC.</div>' +
          '<div style="margin-top:8px"><button type="button" class="btn sm ghost" data-search-instead>Search instead</button></div>';
        panel.querySelector("[data-search-instead]")?.addEventListener("click", () => {
          document.querySelector("#hub-q")?.focus();
        });
        return;
      }
      const p = picks[0];
      const offlineNote = data.offline_fallback
        ? '<div class="note" style="margin-bottom:8px">Hugging Face could not be checked live; showing the built-in list.</div>'
        : "";
      const fit = p.fit === "yes" ? '<span class="tag ok"><i></i>Fits your graphics card</span>' :
        p.fit === "partly" ? '<span class="tag warn"><i></i>Will be slower: partly on the processor</span>' :
        '<span class="tag bad"><i></i>Too big for this PC</span>';
      const local = p.local_path;
      const btn = local
        ? '<button class="btn sm ghost" data-load-local="' + escapeAttr(p.local_path) + '">Load</button>'
        : '<button class="btn sm ghost" data-dl-repo="' + escapeAttr(p.repo) + '" data-dl-file="' + escapeAttr(p.file) + '">Download and load</button>';
      panel.innerHTML = offlineNote + '<div class="name">' + escapeHtml(p.file) + '</div><div class="note">' + escapeHtml(p.why) + '</div><div style="margin:8px 0">' + fit + " · " + fmtGB(p.size_bytes) + '</div>' + btn;
      panel.querySelector("[data-load-local]")?.addEventListener("click", async ev => {
        const path = ev.target.getAttribute("data-load-local");
        await j("/models/load", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ model_path: path }) });
        go("test");
        refreshTopBar();
        refreshModels();
      });
      panel.querySelector("[data-dl-repo]")?.addEventListener("click", async ev => {
        await hubDownload(ev.target.getAttribute("data-dl-repo"), ev.target.getAttribute("data-dl-file"));
      });
    } catch (e) {
      panel.innerHTML = "";
      renderFixLine(panel, errText(e), errFix(e));
    }
  }

  async function refreshVersion() {
    try {
      const v = await j("/version");
      const foot = document.querySelector(".side-foot");
      if (foot) foot.innerHTML = "Janus " + (v.current || "?") + "<br>" + (v.build_commit || "local") + " · " + (v.build_time || "");
    } catch (_) {}
  }

  async function sendTest() {
    const input = document.querySelector("#p-test .input");
    const reply = document.querySelector("#p-test .reply");
    const testFix = document.querySelector("#test-fix");
    if (!input || !reply) return;
    reply.textContent = "…";
    renderFixLine(testFix, "", null);
    const t0 = performance.now();
    try {
      const r = await fetch(API + "/v1/chat/completions", {
        method: "POST",
        headers: { "Content-Type": "application/json", "X-Client-Name": "Janus Test" },
        body: JSON.stringify({ model: "local", messages: [{ role: "user", content: input.value }], stream: false })
      });
      const text = await r.text();
      if (!r.ok) {
        const parsed = parseApiBody(text);
        reply.textContent = parsed.error;
        renderFixLine(testFix, parsed.error, parsed.fix);
        return;
      }
      const data = JSON.parse(text);
      reply.textContent = data.choices?.[0]?.message?.content || JSON.stringify(data);
      renderFixLine(testFix, "", null);
      const ms = Math.round(performance.now() - t0);
      const kv = document.querySelector("#p-test .kv");
      if (kv) kv.innerHTML = '<div>Round trip<b>' + ms + " ms</b></div>";
      refreshRequestLog();
    } catch (e) {
      reply.textContent = errText(e);
      renderFixLine(testFix, errText(e), errFix(e));
    }
  }

  document.addEventListener("DOMContentLoaded", () => {
    document.querySelector("#test-send")?.addEventListener("click", sendTest);
    document.querySelector("#hub-search")?.addEventListener("click", hubSearch);
    document.querySelector("#hub-q")?.addEventListener("keydown", e => { if (e.key === "Enter") hubSearch(); });
    document.querySelectorAll("[data-task-pick]").forEach(btn => {
      btn.addEventListener("click", () => loadTaskPick(btn.getAttribute("data-task-pick")));
    });
    document.querySelector("#update-bar-dismiss")?.addEventListener("click", async () => {
      try {
        const v = await j("/version");
        if (v.latest) localStorage.setItem("janus_dismiss_update", v.latest);
      } catch (_) {}
      const bar = document.querySelector("#update-bar");
      if (bar) bar.style.display = "none";
    });
    document.querySelector("#update-bar-open")?.addEventListener("click", () => {
      const url = document.querySelector("#update-bar")?.dataset.url;
      if (url) window.open(url, "_blank");
    });
    document.querySelector("#snip-tabs")?.addEventListener("click", e => {
      const tab = e.target.closest(".tab");
      if (!tab) return;
      snipTab = tab.dataset.snip;
      renderSnippet();
    });
    document.querySelector("#snip-copy")?.addEventListener("click", () =>
      copyText(document.querySelector("#snip-code")?.textContent || ""));
    renderSnippet();
    document.querySelectorAll("#p-server .btn.sm").forEach(btn => {
      if (btn.textContent.trim() === "Copy") {
        btn.addEventListener("click", () => {
          const code = btn.closest(".field")?.querySelector(".code");
          if (code) copyText(code.textContent);
        });
      }
    });
    document.querySelector("#log-clear")?.addEventListener("click", async () => {
      await j("/config/request-log", { method: "DELETE" });
      refreshRequestLog();
    });
    wireSettingsEvents();
    const stopDlg = document.querySelector("#stop-janus-dialog");
    const openStopDlg = () => {
      if (janusStopped) return;
      if (stopDlg && typeof stopDlg.showModal === "function") {
        stopDlg.returnValue = "";
        stopDlg.showModal();
      }
    };
    document.querySelector("#btn-stop-janus")?.addEventListener("click", openStopDlg);
    document.querySelector("#btn-stop-janus-server")?.addEventListener("click", openStopDlg);
    stopDlg?.addEventListener("close", async () => {
      const choice = stopDlg.returnValue;
      stopDlg.returnValue = "";
      if (choice !== "stop") return;
      try {
        await j("/instance/quit", { method: "POST", headers: { "X-Janus-Quit": "1" } });
        janusStopped = true;
        while (pollTimers.length) clearInterval(pollTimers.pop());
        const tag = document.querySelector("#top-server-tag");
        if (tag) {
          tag.classList.remove("live");
          tag.innerHTML = '<i style="background:var(--bad)"></i>Stopped';
        }
        document.querySelector("#btn-stop-janus")?.setAttribute("disabled", "true");
        document.querySelector("#btn-stop-janus-server")?.setAttribute("disabled", "true");
        const bar = document.querySelector("#update-bar");
        if (bar) {
          bar.style.display = "flex";
          setText("#update-bar-text", "Janus has stopped. You can close this tab.");
          document.querySelector("#update-bar-open")?.style.setProperty("display", "none");
          document.querySelector("#update-bar-dismiss")?.style.setProperty("display", "none");
        }
      } catch (e) {
        alert(errText(e));
      }
    });
    document.querySelector("#reload-model")?.addEventListener("click", async () => {
      const btn = document.querySelector("#reload-model");
      let path = settingsCache.JANUS_MODEL_PATH || "";
      if (!path) {
        try {
          const eng = await j("/engine/status");
          path = eng.model_path || "";
        } catch (_) {}
      }
      if (!path) {
        alert("No model is currently loaded or selected.");
        return;
      }
      if (btn) { btn.disabled = true; btn.textContent = "Reloading…"; }
      try {
        await j("/models/load", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ model_path: path, force: true })
        });
        await refreshTopBar();
        await refreshModels();
      } catch (e) {
        alert(errText(e));
      } finally {
        if (btn) { btn.disabled = false; btn.textContent = "Reload model"; }
      }
    });
    const reqTab = new URLSearchParams(location.search).get("tab") || location.hash.replace(/^#/, "");
    if (reqTab && document.querySelector("#p-" + reqTab)) go(reqTab);
    refreshTopBar();
    refreshModels();
    refreshVersion();
    refreshUpdateBar();
    refreshServerPanel();
    refreshRequestLog();
    refreshPeers();
    refreshSettingsForm();
    scanPC(false); // a first-run scan may already be going; show it and refresh the list when it ends
    pollTimers.push(setInterval(() => { if (!janusStopped) refreshTopBar(); }, 8000));
    refreshLive();
    pollTimers.push(setInterval(() => { if (!janusStopped) refreshLive(); }, 1000));
    pollTimers.push(setInterval(() => { if (!janusStopped) refreshRequestLog(); }, 4000));
    pollTimers.push(setInterval(() => { if (!janusStopped) refreshPeers(); }, 12000));
    refreshDownloads();
    pollTimers.push(setInterval(() => { if (!janusStopped) refreshDownloads(); }, 1500));
  });
})();

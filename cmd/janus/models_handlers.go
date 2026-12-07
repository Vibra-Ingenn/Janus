package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"janus/pkg/config"
	"janus/pkg/discover"
	"janus/pkg/engine"
)

func (r *router) handle_models_list(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}

	type modelEntry struct {
		Name           string   `json:"name"`
		Path           string   `json:"path"`
		Size           int64    `json:"size_bytes"`
		Backend        string   `json:"backend,omitempty"`
		Label          string   `json:"label,omitempty"`
		UseCase        string   `json:"use_case,omitempty"`
		HotSwap        bool     `json:"hot_swap"`
		LocalFile      bool     `json:"local_file"`
		Source         string   `json:"source,omitempty"`
		Kind           string   `json:"kind,omitempty"`
		Aliases        []string `json:"aliases,omitempty"`
		GpuParts       string   `json:"gpu_layer_parts,omitempty"`
		SpeedTPS       float64  `json:"speed_tps,omitempty"`
		SpeedNote      string   `json:"speed_note,omitempty"`
		CtxSize        uint32   `json:"ctx_size,omitempty"`
		Loaded         bool     `json:"loaded,omitempty"`
		SafetyStatus   string   `json:"safety_status,omitempty"`
		SafetyNote     string   `json:"safety_note,omitempty"`
		TemplateStatus string   `json:"template_status,omitempty"`
		TemplateNote   string   `json:"template_note,omitempty"`
	}
	var models []modelEntry

	seen := map[string]bool{}

	profiles := config.ListProfiles()

	var activeCtx uint32
	if r.provider != nil {
		if amp, ok := r.provider.(interface{ ActiveCtxSize() uint32 }); ok {
			activeCtx = amp.ActiveCtxSize()
		}
	}
	loadedResolved := ""
	if r.provider != nil {
		if amp, ok := r.provider.(interface {
			ActiveModelLoaded() bool
			ActiveModelPath() string
		}); ok && amp.ActiveModelLoaded() {
			if resolved, err := engine.ResolveModelPath(amp.ActiveModelPath()); err == nil {
				loadedResolved = resolved
			}
		}
	}
	activePath := ""
	if r.provider != nil {
		if amp, ok := r.provider.(interface{ ActiveModelPath() string }); ok {
			activePath = strings.TrimSpace(amp.ActiveModelPath())
		}
	}
	if activePath == "" {
		activePath = strings.TrimSpace(os.Getenv("JANUS_MODEL_PATH"))
	}

	for _, m := range discover.ScanLocalGGUF() {
		if seen[m.Name] {
			continue
		}
		seen[m.Name] = true
		ent := modelEntry{
			Name:      m.Name,
			Path:      m.Path,
			Size:      m.Size,
			Backend:   "vulkan",
			Label:     m.Name,
			HotSwap:   true,
			LocalFile: true,
			Source:    m.Source,
			Kind:      m.Kind,
			Aliases:   m.Aliases,
		}
		if activePath != "" && engine.PathsEquivalent(activePath, m.Path) {
			ent.Loaded = true
		} else if activePath != "" && filepath.Base(activePath) == filepath.Base(m.Path) {
			if st, err := os.Stat(m.Path); err == nil {
				if ast, err2 := os.Stat(activePath); err2 == nil && st.Size() == ast.Size() {
					ent.Aliases = append(ent.Aliases, "Same model, other copy")
				}
			}
		}
		st, note := safetyForPath(m.Path)
		ent.SafetyStatus = st
		ent.SafetyNote = note
		tst, tnote := templateFieldsForListWithSafety(m.Path, st)
		if lst, lnote := activeTemplateLabel(r.provider, m.Path); lst != "" {
			tst, tnote = lst, lnote
		}
		ent.TemplateStatus = tst
		ent.TemplateNote = tnote
		if p, ok := profiles[m.Path]; ok {
			if p.BlockCount > 0 && p.GpuLayers > 0 && p.GpuLayers < p.BlockCount {
				ent.GpuParts = fmt.Sprintf("Runs partly on your graphics card (%d of %d parts)", p.GpuLayers, p.BlockCount)
			} else if p.GpuLayers == 0 && p.BlockCount > 0 {
				ent.GpuParts = "Runs on the processor"
			}
			if p.SpeedTPS > 0 {
				ent.SpeedTPS = p.SpeedTPS
				ent.SpeedNote = fmt.Sprintf("About %.0f words a second on this PC", p.SpeedTPS)
			}
			if p.CtxSize > 0 {
				ent.CtxSize = p.CtxSize
			}
		}
		if loadedResolved != "" && m.Path == loadedResolved && activeCtx > 0 {
			ent.CtxSize = activeCtx
		}
		models = append(models, ent)
	}

	for _, entry := range list_configured_model_entries() {
		name, _ := entry["name"].(string)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		path, _ := entry["path"].(string)
		backend, _ := entry["backend"].(string)
		if path == "" && (strings.EqualFold(backend, "vulkan") || strings.EqualFold(backend, "cpu")) {
			continue
		}
		label, _ := entry["label"].(string)
		useCase, _ := entry["use_case"].(string)
		localFile := strings.EqualFold(backend, "vulkan") || strings.EqualFold(backend, "cpu")
		models = append(models, modelEntry{
			Name:      name,
			Path:      path,
			Size:      0,
			Backend:   backend,
			Label:     label,
			UseCase:   useCase,
			HotSwap:   true,
			LocalFile: localFile,
		})
	}

	backend := strings.TrimSpace(os.Getenv("INFERENCE_BACKEND"))
	if backend == "openrouter" && len(models) == 0 {
		modelName := strings.TrimSpace(os.Getenv("OPENROUTER_MODEL"))
		if modelName == "" {
			modelName = "openai/gpt-4o-mini"
		}
		models = append(models, modelEntry{
			Name:    "openrouter",
			Path:    modelName,
			Backend: "openrouter",
			HotSwap: true,
		})
		write_json(w, http.StatusOK, map[string]any{"models": models})
		return
	}

	if r.provider == nil || backend == "ollama" {
		ollamaURL := strings.TrimSpace(os.Getenv("OLLAMA_BASE_URL"))
		if ollamaURL == "" {
			ollamaURL = "http://127.0.0.1:11434"
		}
		client := new_ollama_client(ollamaURL)
		if tags, err := client.tags(req.Context()); err == nil {
			for _, m := range tags {
				if seen[m] {
					continue
				}
				seen[m] = true
				models = append(models, modelEntry{
					Name:    m,
					Path:    m,
					HotSwap: true,
				})
			}
			write_json(w, http.StatusOK, map[string]any{"models": models})
			return
		}
	}

	write_json(w, http.StatusOK, map[string]any{"models": models})
}

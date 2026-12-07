package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"janus/pkg/discover"
	"janus/pkg/engine"
	"janus/pkg/routerconfig"
)

func resolveLocalGGUF(modelRef, task string) (ggufPath string, backendID string) {
	cfg := get_backend_config()
	if cfg != nil {
		path, id := cfg.ResolveLocalGGUF(modelRef, task)
		if path != "" || id != "" {
			return path, id
		}
	}
	ref := strings.TrimSpace(modelRef)
	if ref == "" || routerconfig.IsGenericLocalRef(ref) {
		return "", ""
	}
	if p, ok := discover.LookupLocalGGUFPath(ref); ok {
		label := strings.TrimSuffix(filepath.Base(p), ".gguf")
		return p, label
	}
	if strings.HasSuffix(strings.ToLower(ref), ".gguf") {
		return ref, strings.TrimSuffix(filepath.Base(ref), ".gguf")
	}
	return "", ""
}

func (r *router) loadLocalGGUF(ggufPath string, backendID string) error {
	ggufPath = strings.TrimSpace(ggufPath)
	if ggufPath == "" {
		return nil
	}
	_, err := r.hotSwapLocalModel(ggufPath, modelSwapOptions{Label: backendID})
	return err
}

func (r *router) ensureLocalModelForChat(modelName, task string) error {
	path, backendID := resolveLocalGGUF(modelName, task)
	if path == "" && backendID == "" && !routerconfig.IsGenericLocalRef(modelName) {
		path, backendID = resolveLocalGGUF(strings.TrimSpace(modelName), task)
	}
	if path == "" && backendID == "" && !routerconfig.IsGenericLocalRef(modelName) && strings.TrimSpace(modelName) != "" {
		return fmt.Errorf("No model named %q on this PC — use a name from GET /v1/models.", strings.TrimSpace(modelName))
	}
	return r.loadLocalGGUF(path, backendID)
}

func (r *router) listLocalOpenAIModels(created int64) []oai_model_entry {
	loadedResolved := ""
	activePath := ""
	if r.provider != nil {
		if amp, ok := r.provider.(interface {
			ActiveModelLoaded() bool
			ActiveModelPath() string
		}); ok && amp.ActiveModelLoaded() {
			activePath = strings.TrimSpace(amp.ActiveModelPath())
			if resolved, err := engine.ResolveModelPath(activePath); err == nil {
				loadedResolved = resolved
			} else if activePath != "" {
				loadedResolved = activePath
			}
		}
	}
	out := make([]oai_model_entry, 0, 8)
	seen := map[string]bool{}
	for _, m := range discover.ScanLocalGGUF() {
		id := strings.TrimSuffix(m.Name, ".gguf")
		key := strings.ToLower(id)
		if seen[key] {
			continue
		}
		seen[key] = true
		ent := oai_model_entry{
			ID:      id,
			Object:  "model",
			Created: created,
			OwnedBy: "janus-local",
		}
		if loadedResolved != "" && engine.PathsEquivalent(m.Path, loadedResolved) {
			ent.Loaded = true
		} else if activePath != "" && engine.PathsEquivalent(m.Path, activePath) {
			ent.Loaded = true
		}
		out = append(out, ent)
	}
	if len(out) == 0 && activePath != "" {
		out = append(out, oai_model_entry{
			ID:      modelFileLabel(activePath),
			Object:  "model",
			Created: created,
			OwnedBy: "janus-local",
			Loaded:  true,
		})
	}
	return out
}

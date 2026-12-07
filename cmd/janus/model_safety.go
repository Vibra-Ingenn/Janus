package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"janus/pkg/discover"
	"janus/pkg/engine"
	"janus/pkg/modelcheck"
)

var (
	modelCheckMu     sync.Mutex
	modelCheckStores = map[string]*modelcheck.Store{}
)

func modelsRootForChecks() string {
	return hub_models_dir()
}

func modelCheckStore(root string) (*modelcheck.Store, error) {
	key := strings.ToLower(root)
	modelCheckMu.Lock()
	defer modelCheckMu.Unlock()
	if s, ok := modelCheckStores[key]; ok {
		return s, nil
	}
	s, err := modelcheck.OpenStore(root)
	if err != nil {
		return nil, err
	}
	modelCheckStores[key] = s
	return s, nil
}

func safetyForPath(path string) (status, note string) {
	root := modelsRootForChecks()
	store, err := modelCheckStore(root)
	if err != nil {
		return "unchecked", ""
	}
	r, ok := store.Get(path)
	if !ok {
		r = store.CheckCached(path)
	}
	switch r.Verdict {
	case modelcheck.VerdictClean:
		return "checked", r.Detail
	case modelcheck.VerdictLook:
		note = r.Detail
		if len(r.FlaggedWords) > 0 {
			note = strings.Join(r.FlaggedWords, ", ")
		}
		return "look", note
	case modelcheck.VerdictBlocked:
		return "blocked", r.Detail
	default:
		return "unchecked", ""
	}
}

func canLoadModel(path string) error {
	root := modelsRootForChecks()
	var r modelcheck.Result
	if store, err := modelCheckStore(root); err != nil {
		// Claude's review 12-01: never let a model through just because the cache can't open; check the file directly.
		r = modelcheck.CheckFile(path)
	} else {
		var ok bool
		r, ok = store.Get(path)
		if !ok {
			r = store.CheckCached(path)
		}
	}
	if r.Verdict == modelcheck.VerdictBlocked {
		return errModelBlocked(r.Detail)
	}
	return nil
}

type blockedErr string

func (e blockedErr) Error() string { return string(e) }

func errModelBlocked(detail string) error {
	if detail == "" {
		detail = "model failed the safety check"
	}
	return blockedErr("won't load — " + detail)
}

func startModelSafetyScan() {
	go func() {
		root := modelsRootForChecks()
		store, err := modelCheckStore(root)
		if err != nil {
			log.Printf("janus: model safety cache: %v", err)
			return
		}
		clean, look, blocked, _ := store.ScanDir(root)
		for _, m := range discover.ScanLocalGGUF() {
			if m.Source == "ollama" {
				continue
			}
			if _, ok := store.Get(m.Path); !ok {
				store.CheckCached(m.Path)
			}
		}
		log.Printf("janus: model safety scan in %q: %d clean, %d look, %d blocked", root, clean, look, blocked)
	}()
}

// POST /models/clean — trim trailing bytes on one local GGUF.
// Body: {"model_path":"C:\\...\\file.gguf"}
func (r *router) handle_models_clean(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var body struct {
		ModelPath string `json:"model_path"`
	}
	if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
		write_json(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
		return
	}
	path := strings.TrimSpace(body.ModelPath)
	if path == "" {
		write_json(w, http.StatusBadRequest, map[string]any{"error": "model_path required"})
		return
	}
	resolved, err := engine.ResolveModelPath(path)
	if err != nil {
		write_json(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	out, err := cleanLocalModel(resolved)
	if err != nil {
		write_json(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	write_json(w, http.StatusOK, out)
}

// POST /models/check — rescan local GGUF files (admin).
func (r *router) handle_models_check(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	root := modelsRootForChecks()
	store, err := modelCheckStore(root)
	if err != nil {
		write_json(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}
	ctx, cancel := context.WithTimeout(req.Context(), 10*time.Minute)
	defer cancel()
	done := make(chan struct{})
	var clean, look, blocked int
	go func() {
		clean, look, blocked, _ = store.ScanDir(root)
		for _, m := range discover.ScanLocalGGUF() {
			select {
			case <-ctx.Done():
				close(done)
				return
			default:
			}
			if m.Source == "ollama" {
				continue
			}
			_ = store.CheckCached(m.Path)
		}
		close(done)
	}()
	select {
	case <-done:
		write_json(w, http.StatusOK, map[string]any{
			"ok":      true,
			"clean":   clean,
			"look":    look,
			"blocked": blocked,
			"folder":  root,
		})
	case <-ctx.Done():
		write_json(w, http.StatusRequestTimeout, map[string]any{"error": "check still running — try again"})
	}
}
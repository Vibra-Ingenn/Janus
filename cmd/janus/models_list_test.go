package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"janus/pkg/modelcheck"
)

func TestHandleModelsListReflectsModifiedFile(t *testing.T) {
	root := t.TempDir()
	modelsDir := filepath.Join(root, "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(modelsDir, "sample.gguf")
	if err := modelcheck.WriteMinimalGGUF(p, "{{ bos_token }}", nil); err != nil {
		t.Fatal(err)
	}
	// Make file >= 50 MiB (minModelBytes) sparsely so ScanLocalGGUF picks it up without disk bloat.
	if err := os.Truncate(p, 52<<20); err != nil {
		t.Fatal(err)
	}

	t.Setenv("JANUS_INSTALL_ROOT", root)
	t.Setenv("JANUS_HF_DOWNLOAD_DIR", modelsDir)
	t.Setenv("JANUS_MODEL_SEARCH_PATHS", "")
	t.Setenv("JANUS_SCAN_USER_PATHS", "0")
	t.Setenv("INFERENCE_BACKEND", "vulkan")

	r := new_router(nil, "", nil)
	callList := func() string {
		req := httptest.NewRequest(http.MethodGet, "/models/list", nil)
		rec := httptest.NewRecorder()
		r.handle_models_list(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("/models/list status = %d: %s", rec.Code, rec.Body.String())
		}
		var resp struct {
			Models []struct {
				Path         string `json:"path"`
				SafetyStatus string `json:"safety_status"`
			} `json:"models"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if len(resp.Models) != 1 {
			t.Fatalf("want 1 model, got %d (%+v)", len(resp.Models), resp.Models)
		}
		return resp.Models[0].SafetyStatus
	}

	if got := callList(); got != "checked" {
		t.Fatalf("first call safety_status = %q, want checked", got)
	}
	if got := callList(); got != "checked" {
		t.Fatalf("second call safety_status = %q, want checked", got)
	}

	// Append non-zero bytes to the tail so size and mtime change.
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte{0xDE, 0xAD, 0xBE, 0xEF}); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	if got := callList(); got != "blocked" {
		t.Fatalf("after modification safety_status = %q, want blocked", got)
	}
}

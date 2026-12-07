package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"janus/pkg/engine"
	"janus/pkg/modelcheck"
)

type traceFakeProvider struct {
	activePath string
	loaded     bool
	loadCalls  []string
}

func (p *traceFakeProvider) LoadModel(path string) error {
	resolved, err := engine.ResolveModelPath(path)
	if err != nil {
		return err
	}
	p.loadCalls = append(p.loadCalls, resolved)
	p.activePath = resolved
	p.loaded = true
	return nil
}

func (p *traceFakeProvider) Tokenize(text string) ([]int32, error) {
	if !p.loaded {
		return nil, engine.ErrModelNotLoaded
	}
	return []int32{1, 2}, nil
}

func (p *traceFakeProvider) Generate(ctx context.Context, tokens []int32) (<-chan string, error) {
	if !p.loaded {
		return nil, engine.ErrModelNotLoaded
	}
	ch := make(chan string, 1)
	ch <- "hi"
	close(ch)
	return ch, nil
}

func (p *traceFakeProvider) Predict(ctx context.Context, prompt string) (string, error) {
	return "hi", nil
}

func (p *traceFakeProvider) Unload() {
	p.loaded = false
	p.activePath = ""
}

func (p *traceFakeProvider) Backend() string {
	return "vulkan"
}

func (p *traceFakeProvider) ActiveModelPath() string {
	return p.activePath
}

func (p *traceFakeProvider) ActiveModelLoaded() bool {
	return p.loaded
}

func (p *traceFakeProvider) ActiveCtxSize() uint32 {
	return 8192
}

func (p *traceFakeProvider) ActiveGPULayers() int {
	return 1
}

func (p *traceFakeProvider) ActiveBlockCount() int {
	return 1
}

func setupTwoLocalModels(t *testing.T) (gemmaPath, vibraPath, root string) {
	t.Helper()
	root = t.TempDir()
	modelsDir := filepath.Join(root, "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gemmaPath = filepath.Join(modelsDir, "gemma-4-12b-it-uncensored-Q6_K.gguf")
	vibraPath = filepath.Join(modelsDir, "Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf")
	for _, p := range []string{gemmaPath, vibraPath} {
		if err := modelcheck.WriteMinimalGGUF(p, "{{ bos_token }}", nil); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, 52<<20); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("JANUS_INSTALL_ROOT", root)
	t.Setenv("JANUS_HF_DOWNLOAD_DIR", modelsDir)
	t.Setenv("JANUS_MODEL_SEARCH_PATHS", modelsDir)
	t.Setenv("JANUS_SCAN_USER_PATHS", "0")
	t.Setenv("INFERENCE_BACKEND", "vulkan")
	return gemmaPath, vibraPath, root
}

func TestChatCompletion_hotswapToExistingLocalModel(t *testing.T) {
	gemmaPath, vibraPath, _ := setupTwoLocalModels(t)
	fake := &traceFakeProvider{activePath: gemmaPath, loaded: true}
	r := new_router(fake, gemmaPath, nil)

	body := []byte(`{"model":"Vibra-Llama-3B-Instruct-V3-Q4_K_M","messages":[{"role":"user","content":"x"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	r.handle_v1_chat_completions(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var resp oai_chat_response
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Model != "Vibra-Llama-3B-Instruct-V3-Q4_K_M" {
		t.Fatalf("response model=%q want Vibra-Llama-3B-Instruct-V3-Q4_K_M", resp.Model)
	}
	if len(fake.loadCalls) != 1 || fake.loadCalls[0] != vibraPath {
		t.Fatalf("load calls=%v want [%s]", fake.loadCalls, vibraPath)
	}
}

func TestChatCompletion_unknownModelPlainError(t *testing.T) {
	gemmaPath, _, _ := setupTwoLocalModels(t)
	fake := &traceFakeProvider{activePath: gemmaPath, loaded: true}
	r := new_router(fake, gemmaPath, nil)

	body := []byte(`{"model":"no-such-model-xyz","messages":[{"role":"user","content":"x"}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	r.handle_v1_chat_completions(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	msg, _ := payload["error"].(string)
	if msg == "" || !strings.Contains(msg, `no-such-model-xyz`) {
		t.Fatalf("error=%q want plain message naming the model", msg)
	}
	if len(fake.loadCalls) != 0 {
		t.Fatalf("expected no extra loads, got %v", fake.loadCalls)
	}
}

func TestV1Models_listsLocalGGUFWithLoadedFlag(t *testing.T) {
	gemmaPath, _, _ := setupTwoLocalModels(t)
	fake := &traceFakeProvider{activePath: gemmaPath, loaded: true}
	r := new_router(fake, gemmaPath, nil)

	req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	rec := httptest.NewRecorder()
	r.handle_v1_models(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d", rec.Code)
	}
	var resp oai_models_response
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Data) < 2 {
		t.Fatalf("want >=2 models, got %d", len(resp.Data))
	}
	loaded := 0
	seenVibra := false
	for _, e := range resp.Data {
		if e.ID == "Vibra-Llama-3B-Instruct-V3-Q4_K_M" {
			seenVibra = true
		}
		if e.Loaded {
			loaded++
			if e.ID != "gemma-4-12b-it-uncensored-Q6_K" {
				t.Fatalf("loaded id=%q unexpected", e.ID)
			}
		}
	}
	if !seenVibra {
		t.Fatal("missing Vibra model in list")
	}
	if loaded != 1 {
		t.Fatalf("loaded count=%d want 1", loaded)
	}
}
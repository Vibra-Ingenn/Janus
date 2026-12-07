package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"janus/pkg/config"
	"janus/pkg/engine"
)

const specBenchPrompt = "Explain in three clear sentences why the sky appears blue during the day."

type specBenchBackend interface {
	ActiveModelLoaded() bool
	ActiveModelPath() string
	Tokenize(text string) ([]int32, error)
	GenerateWithInfo(ctx context.Context, tokens []int32, maxNewTokens int, sp engine.SamplerParams, info *engine.GenInfo) (<-chan string, error)
	LastGenErr() error
	SetSpeculativeBypass(bypass bool)
	SetSpeculativeForceOn(on bool)
	LoadDraftWithPath(rawPath string) error
	SyncDraftModel() error
	ResetPromptCache()
}

func (r *router) handle_engine_speculative_benchmark(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodPost {
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if r.provider == nil {
		write_json(w, http.StatusServiceUnavailable, map[string]any{"error": "no local engine is running"})
		return
	}
	sb, ok := r.provider.(specBenchBackend)
	if !ok || !sb.ActiveModelLoaded() {
		write_json(w, http.StatusBadRequest, map[string]any{"error": "load a main model first before measuring speculative speed"})
		return
	}

	var body struct {
		DraftModel string `json:"draft_model"`
		MaxTokens  int    `json:"max_tokens,omitempty"`
	}
	_ = json.NewDecoder(req.Body).Decode(&body)
	draftRaw := strings.TrimSpace(body.DraftModel)
	if draftRaw == "" {
		draftRaw = strings.TrimSpace(os.Getenv("JANUS_DRAFT_MODEL"))
	}
	if draftRaw == "" {
		write_json(w, http.StatusBadRequest, map[string]any{"error": "choose a draft model first"})
		return
	}
	maxTok := body.MaxTokens
	if maxTok <= 0 || maxTok > 128 {
		maxTok = 64
	}

	mainPath, err := engine.ResolveModelPath(sb.ActiveModelPath())
	if err != nil {
		write_json(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	draftPath, err := engine.ResolveModelPath(draftRaw)
	if err != nil {
		write_json(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	if engine.PathsEquivalent(mainPath, draftPath) {
		write_json(w, http.StatusBadRequest, map[string]any{"error": "draft model must be a different (smaller) file than the main model"})
		return
	}

	r.loadMu.Lock()
	defer r.loadMu.Unlock()

	defer func() {
		sb.SetSpeculativeBypass(false)
		sb.SetSpeculativeForceOn(false)
		_ = sb.SyncDraftModel()
	}()

	if err := sb.LoadDraftWithPath(draftPath); err != nil {
		write_json(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	prompt := build_local_prompt(r.provider, []oai_message{{Role: "user", Content: specBenchPrompt}})
	tokens, err := sb.Tokenize(prompt)
	if err != nil {
		write_json(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	sp := engine.SamplerParams{Temp: 0, TopP: 1, RepeatPenalty: 1}
	ctx, cancel := context.WithTimeout(req.Context(), 120*time.Second)
	defer cancel()

	runOnce := func(useSpec bool) (text string, nTok int, tps float64, err error) {
		sb.ResetPromptCache()
		sb.SetSpeculativeBypass(!useSpec)
		sb.SetSpeculativeForceOn(useSpec)
		var info engine.GenInfo
		t0 := time.Now()
		stream, gerr := sb.GenerateWithInfo(ctx, tokens, maxTok, sp, &info)
		if gerr != nil {
			return "", 0, 0, gerr
		}
		var out strings.Builder
		for piece := range stream {
			out.WriteString(piece)
		}
		elapsed := time.Since(t0).Seconds()
		if lerr := sb.LastGenErr(); lerr != nil {
			return "", 0, 0, lerr
		}
		nTok = info.CompletionTokens
		if elapsed > 0 && nTok > 0 {
			tps = float64(nTok) / elapsed
		}
		return strings.TrimSpace(out.String()), nTok, tps, nil
	}

	soloText, soloTok, soloTPS, err := runOnce(false)
	if err != nil {
		write_json(w, http.StatusInternalServerError, map[string]any{"error": "baseline run failed: " + err.Error()})
		return
	}
	draftText, draftTok, draftTPS, err := runOnce(true)
	if err != nil {
		write_json(w, http.StatusInternalServerError, map[string]any{"error": "speculative run failed: " + err.Error()})
		return
	}

	speedupPct := 0.0
	if soloTPS > 0 {
		speedupPct = ((draftTPS - soloTPS) / soloTPS) * 100.0
	}
	_ = config.TouchProfileSpecSpeed(mainPath, engine.DisplayModelPath(draftPath), soloTPS, draftTPS)
	log.Printf("janus: speculative benchmark (%s + %s): solo=%.1f tok/s, draft=%.1f tok/s (%+.1f%%), identical=%v, tokens=%d/%d",
		engine.DisplayModelPath(mainPath), engine.DisplayModelPath(draftPath), soloTPS, draftTPS, speedupPct, soloText == draftText, soloTok, draftTok)

	write_json(w, http.StatusOK, map[string]any{
		"ok":           true,
		"main_model":   engine.DisplayModelPath(mainPath),
		"draft_model":  engine.DisplayModelPath(draftPath),
		"prompt":       specBenchPrompt,
		"solo_tps":     soloTPS,
		"draft_tps":    draftTPS,
		"speedup_pct":  speedupPct,
		"solo_tokens":  soloTok,
		"draft_tokens": draftTok,
		"identical":    soloText == draftText,
		"solo_answer":  soloText,
		"draft_answer": draftText,
	})
}

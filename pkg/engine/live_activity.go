package engine

import (
	"sync"
	"time"

	"janus/pkg/gpumem"
)

// LiveSnapshot is served by GET /engine/live (about once a second from the console).
type LiveSnapshot struct {
	Idle     bool              `json:"idle"`
	Load     LiveLoad          `json:"load"`
	Gen      LiveGen           `json:"gen"`
	GPUs     []gpumem.GPUCard  `json:"gpus,omitempty"`
	Requests []LiveRequestItem `json:"recent_requests,omitempty"`
}

type LiveLoad struct {
	Active       bool    `json:"active"`
	Stage        string  `json:"stage,omitempty"`
	ProgressPct  float64 `json:"progress_pct"`
	Seconds      float64 `json:"seconds"`
	LayerSummary string  `json:"layer_summary,omitempty"`
	BytesDone    int64   `json:"bytes_done,omitempty"`
	BytesTotal   int64   `json:"bytes_total,omitempty"`
	ETASec       float64 `json:"eta_sec,omitempty"`
}

type LiveGen struct {
	Active         bool    `json:"active"`
	Client         string  `json:"client,omitempty"`
	PromptTPS      float64 `json:"prompt_tps,omitempty"`
	DecodeTPS      float64 `json:"decode_tps,omitempty"`
	TTFTMs         float64 `json:"ttft_ms,omitempty"`
	TokensOut      int     `json:"tokens_out,omitempty"`
	ContextUsed    int     `json:"context_used,omitempty"`
	ContextMax     int     `json:"context_max,omitempty"`
}

type LiveRequestItem struct {
	Time    string `json:"time"`
	Client  string `json:"client"`
	Tokens  string `json:"tokens"`
	Speed   string `json:"speed"`
	Result  string `json:"result"`
}

var live struct {
	mu sync.RWMutex
	load LiveLoad
	gen  LiveGen
}

// BeginModelLoad marks the start of a model load on the live panel.
func BeginModelLoad() {
	live.mu.Lock()
	defer live.mu.Unlock()
	live.load = LiveLoad{
		Active:  true,
		Stage:   "Reading model file…",
		Seconds: 0,
	}
	live.gen.Active = false
}

// SetLoadStage updates loading stage text.
func SetLoadStage(stage string) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if !live.load.Active {
		return
	}
	live.load.Stage = stage
}

// SetLoadProgress sets 0–100 progress while loading.
func SetLoadProgress(pct float64) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if !live.load.Active {
		return
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	live.load.ProgressPct = pct
}

// SetLoadBytes updates byte progress on the live panel.
func SetLoadBytes(done, total int64) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if !live.load.Active {
		return
	}
	live.load.BytesDone = done
	live.load.BytesTotal = total
}

// SetLoadETA sets the estimated seconds remaining.
func SetLoadETA(sec float64) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if !live.load.Active {
		return
	}
	if sec < 0 {
		sec = 0
	}
	live.load.ETASec = sec
}

// ClearLoadBytes clears byte progress fields.
func ClearLoadBytes() {
	live.mu.Lock()
	defer live.mu.Unlock()
	live.load.BytesDone = 0
	live.load.BytesTotal = 0
	live.load.ETASec = 0
}

// SetLoadLayerSummary sets per-card layer text, e.g. "Card 1: 32 layers · Card 2: 31 layers".
func SetLoadLayerSummary(summary string) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if !live.load.Active {
		return
	}
	live.load.LayerSummary = summary
}

// EndModelLoad clears loading state.
func EndModelLoad() {
	live.mu.Lock()
	defer live.mu.Unlock()
	live.load = LiveLoad{}
}

// LiveSetGenClient records which app asked (from X-Client-Name).
func LiveSetGenClient(client string) {
	live.mu.Lock()
	defer live.mu.Unlock()
	live.gen.Client = client
}

// LiveGenBegin starts live generation metrics.
func LiveGenBegin(promptTokens, contextMax int) {
	live.mu.Lock()
	defer live.mu.Unlock()
	live.gen = LiveGen{
		Active:      true,
		Client:      live.gen.Client,
		ContextUsed: promptTokens,
		ContextMax:  contextMax,
	}
}

// LiveGenAfterPrefill records prompt throughput and starts decode timing.
func LiveGenAfterPrefill(promptTokens int, elapsed time.Duration) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if !live.gen.Active || elapsed <= 0 {
		return
	}
	live.gen.PromptTPS = float64(promptTokens) / elapsed.Seconds()
}

// LiveGenFirstToken records time-to-first-token when decode emits.
func LiveGenFirstToken(elapsed time.Duration) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if !live.gen.Active {
		return
	}
	ms := float64(elapsed.Milliseconds())
	if live.gen.TTFTMs == 0 || ms < live.gen.TTFTMs {
		live.gen.TTFTMs = ms
	}
}

// LiveGenTick updates decode speed while generation runs.
func LiveGenTick(tokensOut int, decodeElapsed time.Duration) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if !live.gen.Active || decodeElapsed <= 0 {
		return
	}
	live.gen.TokensOut = tokensOut
	live.gen.DecodeTPS = float64(tokensOut) / decodeElapsed.Seconds()
}

// LiveSetContextUsed sets prompt+completion token count in context window.
func LiveSetContextUsed(used int) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if live.gen.Active {
		live.gen.ContextUsed = used
	}
}

// LastGenSpeeds returns prompt/decode tok/s from the most recent generation.
func LastGenSpeeds() (promptTPS, decodeTPS float64) {
	live.mu.RLock()
	defer live.mu.RUnlock()
	return live.gen.PromptTPS, live.gen.DecodeTPS
}

// LiveGenEnd clears generation live state.
func LiveGenEnd(promptTokens, completionTokens int) {
	live.mu.Lock()
	defer live.mu.Unlock()
	if completionTokens > 0 && live.gen.DecodeTPS == 0 {
		// leave last known speeds
	}
	live.gen.Active = false
	live.gen.TokensOut = completionTokens
	live.gen.ContextUsed = promptTokens + completionTokens
}

// LiveSnapshotNow builds the current live view (gpus refreshed from nvidia-smi).
func LiveSnapshotNow(modelLoaded bool, recent []LiveRequestItem) LiveSnapshot {
	live.mu.RLock()
	load := live.load
	gen := live.gen
	live.mu.RUnlock()

	if load.Active {
		load.Seconds += 0 // caller may tick; console also measures wall time from stage changes
	}

	gpus := GPUsWithLoadFacts(modelLoaded)
	idle := !load.Active && !gen.Active
	return LiveSnapshot{
		Idle:     idle,
		Load:     load,
		Gen:      gen,
		GPUs:     gpus,
		Requests: recent,
	}
}

// TickLoadSeconds should be called about once a second while load is active.
func TickLoadSeconds() {
	live.mu.Lock()
	defer live.mu.Unlock()
	if live.load.Active {
		live.load.Seconds += 1
	}
}

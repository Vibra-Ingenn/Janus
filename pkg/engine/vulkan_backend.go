package engine

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"janus/pkg/bridge"
)

// VulkanBackend is the local inference Provider that runs .gguf models on the
// GPU via the llama.cpp Vulkan backend.
//
// Memory ownership contract:
//   - rawModel and rawCtx are C pointers — never touched by the Go GC.
//   - They are freed ONLY inside Unload() via bridge.LlamaLib.FreeContext /
//     FreeModel.  Never free them in a finalizer.
//   - Token slices and batchState memory are pinned with runtime.KeepAlive
//     for the duration of any DLL call that receives their address.
//
// Concurrency:
//   - stateMu (RWMutex): RLock for inference reads, Lock for Load/Unload.
//   - genMu (Mutex): serialises concurrent Generate calls — llama_context
//     is NOT thread-safe for concurrent decode calls.
type VulkanBackend struct {
	temp float64
	topP float64

	lib            *bridge.LlamaLib
	libPath        string
	nGPULayers     int
	gpuLayersFixed bool
	maxNewTokens   int    // 0 = unlimited (bounded only by context window)
	nCtxSize       uint32 // context window size; 0 = use default (16384)

	stateMu               sync.RWMutex
	loadMu                sync.Mutex
	genMu                 sync.Mutex
	errMu                 sync.Mutex
	lastGenErr            error
	rawModel              uintptr
	rawVocab              uintptr // llama_vocab* — needed by newer llama.cpp for tokenize
	rawCtx                uintptr
	loaded                bool
	modelPath             string
	chatTmpl              string // chat template used at inference (trusted or embedded)
	templateStatus        string
	templateNote          string
	pendingChatTmpl       string // survives unloadLocked until applied after load
	pendingTemplateStatus string
	pendingTemplateNote   string
	blockCount            int // transformer blocks from GGUF metadata (0 if unknown)

	cachedPrompt []int32 // last request prompt tokens (KV may extend past this until trimmed)

	draftModel         uintptr
	draftCtx           uintptr
	draftVocab         uintptr
	draftLoaded        bool
	draftPath          string
	draftTokens        []int32
	speculativeBypass  atomic.Bool
	speculativeForceOn atomic.Bool
}

// SamplerParams controls token selection for a single generation call.
// Passing them per call (instead of via SetSampler) keeps concurrent
// requests from overwriting each other's settings.
type SamplerParams struct {
	Temp          float64 // <= 0.05 means greedy
	TopP          float64 // 0 or >= 1 disables nucleus filtering
	RepeatPenalty float64 // 1.0 disables; typical 1.05–1.2
	RepeatLastN   int     // how many recent generated tokens are penalised
	Grammar       string  // non-empty GBNF grammar (llama.cpp grammar sampler)
}

func (v *VulkanBackend) grammarVocab() (*bridge.LlamaLib, uintptr) {
	vocab := v.rawVocab
	if vocab == 0 {
		vocab = v.rawModel
	}
	return v.lib, vocab
}

// DefaultRepeatPenalty returns the repetition penalty settings from
// JANUS_REPEAT_PENALTY / JANUS_REPEAT_LAST_N (defaults 1.1 and 64).
func DefaultRepeatPenalty() (penalty float64, lastN int) {
	penalty, lastN = 1.1, 64
	if s := strings.TrimSpace(os.Getenv("JANUS_REPEAT_PENALTY")); s != "" {
		if f, err := strconv.ParseFloat(s, 64); err == nil && f > 0 {
			penalty = f
		}
	}
	if s := strings.TrimSpace(os.Getenv("JANUS_REPEAT_LAST_N")); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 {
			lastN = n
		}
	}
	return penalty, lastN
}

// samplerSnapshot returns the backend-wide sampler settings set by SetSampler.
// No repetition penalty here: these settings drive the kernel/tool loops,
// whose JSON output repeats structural tokens ({ " : ,) by design. The chat
// endpoint passes its own SamplerParams with the penalty enabled.
func (v *VulkanBackend) samplerSnapshot() SamplerParams {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return SamplerParams{Temp: v.temp, TopP: v.topP, RepeatPenalty: 1.0}
}

// FormatChat renders msgs with the chat template embedded in the loaded
// model, ending with the assistant-turn header. ok is false when the model
// has no template or llama.cpp doesn't recognise it — callers should fall
// back to a fixed prompt format.
func (v *VulkanBackend) FormatChat(msgs []bridge.ChatMessage) (string, bool) {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	if !v.loaded {
		return "", false
	}
	if IsGemma4ChatTemplate(v.chatTmpl) {
		return FormatGemma4Chat(msgs, true, false), true
	}
	out, ok := v.lib.ApplyChatTemplate(v.chatTmpl, msgs, true)
	if ok && out != "" {
		return out, true
	}
	return "", false
}

// UsesGemma4Format reports whether the loaded model expects Gemma 4 turn/channel prompts.
func (v *VulkanBackend) UsesGemma4Format() bool {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return IsGemma4ChatTemplate(v.chatTmpl)
}

// SetTrustedChatTemplate records the trusted template to apply after the next load (survives unloadLocked).
func (v *VulkanBackend) SetTrustedChatTemplate(tmpl, status, note string) {
	v.stateMu.Lock()
	defer v.stateMu.Unlock()
	v.setPendingChatTemplateLocked(tmpl, status, note)
}

// ClearPendingChatTemplate removes a prior trusted override when this load uses the file template.
func (v *VulkanBackend) ClearPendingChatTemplate() {
	v.stateMu.Lock()
	defer v.stateMu.Unlock()
	v.pendingChatTmpl = ""
	v.pendingTemplateStatus = ""
	v.pendingTemplateNote = ""
}

// ActiveChatTemplate returns the template body currently used for ApplyChatTemplate (for tests and diagnostics).
func (v *VulkanBackend) ActiveChatTemplate() string {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return v.chatTmpl
}

// TemplateStatus returns the on-screen template status words for the loaded model.
func (v *VulkanBackend) TemplateStatus() (status, note string) {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return v.templateStatus, v.templateNote
}

// IsThinkingModel reports whether the loaded model's chat template uses
// <think>…</think> or Gemma 4 channel thinking.
func (v *VulkanBackend) IsThinkingModel() bool {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	if strings.Contains(v.chatTmpl, ThinkingBlockOpen) {
		return true
	}
	return IsGemma4ChatTemplate(v.chatTmpl)
}

func (v *VulkanBackend) setLastGenErr(err error) {
	v.errMu.Lock()
	defer v.errMu.Unlock()
	v.lastGenErr = err
}

func (v *VulkanBackend) LastGenErr() error {
	v.errMu.Lock()
	defer v.errMu.Unlock()
	return v.lastGenErr
}

func (v *VulkanBackend) SetLoadParams(ctxSize uint32, gpuLayers int) {
	v.stateMu.Lock()
	defer v.stateMu.Unlock()
	if ctxSize > 0 {
		v.nCtxSize = ctxSize
	}
	v.nGPULayers = gpuLayers
}

// SetLoadParamsFixed applies user-chosen layer count and skips automatic split retries.
func (v *VulkanBackend) SetLoadParamsFixed(ctxSize uint32, gpuLayers int) {
	v.stateMu.Lock()
	defer v.stateMu.Unlock()
	if ctxSize > 0 {
		v.nCtxSize = ctxSize
	}
	v.nGPULayers = gpuLayers
	v.gpuLayersFixed = true
}

func (v *VulkanBackend) ActiveBlockCount() int {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return v.blockCount
}

func (v *VulkanBackend) SetSampler(temp float64, topP float64) {
	v.stateMu.Lock()
	defer v.stateMu.Unlock()
	v.temp = temp
	v.topP = topP
}

// NewVulkanBackend creates a VulkanBackend by loading the llama.cpp shared
// library at libPath.
//
//	nGPULayers   — GPU layers to offload: -1 = all, 0 = CPU only, N = first N.
//	maxNewTokens — maximum tokens to generate per call: 0 = full context window.
func NewVulkanBackend(libPath string, nGPULayers, maxNewTokens int) (*VulkanBackend, error) {
	if libPath == "" {
		libPath = defaultLibPath()
	}

	// On newer llama.cpp builds the backends (ggml-vulkan.dll etc.) are
	// separate plugins that must be loaded before the first model load.
	// ggml_backend_load_all() lives in ggml.dll, not llama.dll.
	// We try to call it here; silence any error so older builds still work.
	bridge.TryLoadAllBackends(libPath)

	lib, err := bridge.Open(libPath)
	if err != nil {
		return nil, fmt.Errorf("vulkan_backend: open library: %w", err)
	}

	lib.BackendInit()
	if lib.BackendLoadAll != nil {
		lib.BackendLoadAll()
	}

	nCtxSize := uint32(16384)
	if s := os.Getenv("JANUS_CTX_SIZE"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			nCtxSize = uint32(n)
		}
	}

	return &VulkanBackend{
		lib:          lib,
		libPath:      libPath,
		nGPULayers:   nGPULayers,
		maxNewTokens: maxNewTokens,
		nCtxSize:     nCtxSize,
		temp:         0.7,
		topP:         0.9,
	}, nil
}

// LoadModel loads the .gguf model at path into GPU VRAM.
// On GPU OOM, automatically retries with nGPULayers=0 (CPU fallback).
// Safe to call multiple times — previous model is unloaded first.
func (v *VulkanBackend) ActiveModelPath() string {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return v.modelPath
}

func (v *VulkanBackend) ActiveModelLoaded() bool {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return v.loaded
}

func (v *VulkanBackend) ActiveCtxSize() uint32 {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	if v.nCtxSize == 0 {
		return 8192
	}
	return v.nCtxSize
}

func (v *VulkanBackend) ActiveGPULayers() int {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return v.nGPULayers
}

func contextSizesToTry(want uint32) []uint32 {
	if want == 0 {
		want = 8192
	}
	steps := []uint32{32768, 16384, 8192, 4096}
	var tries []uint32
	seen := map[uint32]bool{}
	add := func(n uint32) {
		if n > 0 && !seen[n] {
			seen[n] = true
			tries = append(tries, n)
		}
	}
	add(want)
	for _, s := range steps {
		if s <= want {
			add(s)
		}
	}
	for _, s := range steps {
		add(s)
	}
	return tries
}

func (v *VulkanBackend) LoadModel(path string) error {
	return v.loadModel(path, false)
}

// ForceLoadModel reloads path even when it is already the active model,
// picking up updated context, layer, warm-up, or speculative settings.
func (v *VulkanBackend) ForceLoadModel(path string) error {
	return v.loadModel(path, true)
}

func (v *VulkanBackend) loadModel(path string, force bool) error {
	resolved, err := ResolveModelPath(path)
	if err != nil {
		return err
	}
	if BeforeLoadModel != nil {
		if err := BeforeLoadModel(path, v); err != nil {
			return err
		}
	}

	v.loadMu.Lock()
	defer v.loadMu.Unlock()

	loadCancel.Store(false)
	BeginModelLoad()
	defer EndModelLoad()

	var doWarmup bool
	v.stateMu.Lock()
	if !force && v.loaded && v.modelPath == resolved {
		if v.rawModel != 0 {
			v.refreshPendingTrustedTemplateLocked(resolved)
			embedded := v.lib.ModelTemplate(v.rawModel)
			v.applyChatTemplateChoiceLocked(embedded)
		}
		v.stateMu.Unlock()
		log.Printf("engine: model %q is already loaded, skipping load", DisplayModelPath(resolved))
		return nil
	}
	hadModel := v.loaded
	v.stateMu.Unlock()
	if hadModel {
		v.drainInflightGeneration()
	}
	v.stateMu.Lock()
	v.unloadLocked()
	want := v.nCtxSize
	tries := contextSizesToTry(want)
	bc, _ := GGUFBlockCount(resolved)
	startLayers := v.nGPULayers
	v.stateMu.Unlock()

	fileBytes := int64(0)
	if fi, statErr := os.Stat(resolved); statErr == nil {
		fileBytes = fi.Size()
	}

	tryOnce := func(layers int) error {
		return v.tryLoadLocked(resolved, layers, tries, fileBytes)
	}

	err = tryOnce(startLayers)
	if err == nil {
		doWarmup = true
		v.stateMu.Lock()
		v.blockCount = bc
		v.stateMu.Unlock()
	} else if errors.Is(err, ErrLoadCancelled) {
		return err
	} else if !errors.Is(err, ErrGPUOOM) || v.gpuLayersFixed || startLayers == 0 {
		if errors.Is(err, ErrGPUOOM) && !v.gpuLayersFixed {
			log.Printf("janus/engine: GPU out of memory loading %q — retrying on CPU", path)
			err = tryOnce(0)
			doWarmup = err == nil
		}
	} else if bc <= 0 {
		log.Printf("janus/engine: GPU out of memory loading %q — retrying on CPU", path)
		err = tryOnce(0)
		doWarmup = err == nil
	} else {
		for _, pct := range []float64{0.75, 0.5, 0.25} {
			if LoadCancelled() {
				return ErrLoadCancelled
			}
			layers := int(float64(bc) * pct)
			if layers < 1 {
				continue
			}
			if layers >= bc {
				layers = bc - 1
			}
			log.Printf("engine: trying %d of %d layers on the graphics card, the rest on the processor", layers, bc)
			tryErr := tryOnce(layers)
			if tryErr == nil {
				err = nil
				doWarmup = true
				break
			}
			err = tryErr
			if errors.Is(tryErr, ErrLoadCancelled) {
				return tryErr
			}
			if !errors.Is(tryErr, ErrGPUOOM) {
				break
			}
		}
		if err != nil && errors.Is(err, ErrGPUOOM) {
			log.Printf("janus/engine: GPU out of memory loading %q — retrying on CPU", path)
			err = tryOnce(0)
			doWarmup = err == nil
		}
	}
	if doWarmup {
		v.stateMu.Lock()
		v.blockCount = bc
		v.stateMu.Unlock()
		v.WarmupAfterLoad()
	}
	return err
}

// tryLoadLocked loads the weights once, then tries each context size in turn
// (largest first) until one fits.
func (v *VulkanBackend) tryLoadLocked(path string, nLayers int, ctxTries []uint32, fileBytes int64) error {
	if v.lib == nil {
		return ErrLibNotFound
	}
	if LoadCancelled() {
		return ErrLoadCancelled
	}

	stopMon := BeginTrackedLoad(path, fileBytes)
	defer func() {
		stopMon()
		EndTrackedLoad()
	}()

	SetLoadStage("Reading model file…")
	SetLoadProgress(5)

	// Heap copies: a goroutine stack can move, which would leave C holding a stale address.
	paramsBuf := bridge.HeapNew[[bridge.ModelParamsBufSize]byte]()
	*paramsBuf = v.lib.ModelParamsBuffer(nLayers)
	_ = PatchModelParamsProgress(paramsBuf, fileBytes)
	paramsPtr := bridge.UnsafePtr(paramsBuf)

	log.Printf("engine: loading model %q with nGPULayers=%d", path, nLayers)
	bridge.TryLoadAllBackends(v.libPath)
	if v.lib.BackendLoadAll != nil {
		v.lib.BackendLoadAll()
	}
	logOff := janusLogPath()
	logStart := logFileSize(logOff)
	stderrLog := strings.TrimSpace(os.Getenv("JANUS_STDERR_LOG"))
	stderrStart := logFileSize(stderrLog)
	if stderrLog != "" {
		RefreshVulkanDevicesFromLog(stderrLog)
	}
	RefreshVulkanDevicesFromLog(logOff)
	model := v.lib.LoadModelFromFile(path, paramsPtr)
	ParseLoadLogFile(logOff, logStart)
	if stderrLog != "" {
		ParseLoadLogFile(stderrLog, stderrStart)
	}
	SetLoadProgress(45)
	runtime.KeepAlive(paramsBuf)

	if LoadCancelled() {
		if model != 0 {
			v.lib.FreeModel(model)
		}
		return ErrLoadCancelled
	}

	if model == 0 {
		if LoadCancelled() {
			return ErrLoadCancelled
		}
		return fmt.Errorf("this model file could not be opened — it may be corrupt or the wrong format for this build (%q)", path)
	}
	log.Printf("engine: model loaded OK (ptr=%x)", model)
	v.stateMu.Lock()
	embedded := v.lib.ModelTemplate(model)
	v.refreshPendingTrustedTemplateLocked(path)
	v.applyChatTemplateChoiceLocked(embedded)
	v.stateMu.Unlock()
	SetLoadStage("Building context cache…")
	SetLoadProgress(60)

	pl := LastLoadPlacement()
	if pl.OffloadSummary != "" {
		SetLoadStage("Placing layers on graphics cards…")
		SetLoadLayerSummary(pl.OffloadSummary)
	}
	for _, b := range pl.DeviceBuffers {
		SetLoadLayerSummary(b.Backend + " model buffer " + fmt.Sprintf("%.1f", b.ModelBufferMiB) + " MiB (from load log)")
	}

	var ctx uintptr
	var pickedCtx uint32
	for i, nCtx := range ctxTries {
		if LoadCancelled() {
			v.lib.FreeModel(model)
			return ErrLoadCancelled
		}
		ctxParams := bridge.HeapNew[bridge.LlamaContextParams]()
		*ctxParams = v.lib.ContextDefaultParams(nCtx, runtime.NumCPU())
		applyContextTune(ctxParams, path)
		log.Printf("engine: creating context: n_ctx=%d n_threads=%d n_batch=%d n_ubatch=%d", ctxParams.NCtx, ctxParams.NThreads, ctxParams.NBatch, ctxParams.NUbatch)
		ctxParamsPtr := bridge.UnsafePtr(ctxParams)
		ctx = v.lib.NewContextWithModel(model, ctxParamsPtr)
		runtime.KeepAlive(ctxParams)
		if ctx != 0 {
			v.stateMu.Lock()
			v.rawModel = model
			v.rawCtx = ctx
			v.modelPath = path
			v.nCtxSize = nCtx
			v.loaded = true
			if v.lib.ModelGetVocab != nil {
				v.rawVocab = v.lib.ModelGetVocab(model)
			}
			v.stateMu.Unlock()
			if err := v.verifyShortAnswerLocked(); err != nil {
				log.Printf("engine: context %d failed short-answer check: %v", nCtx, err)
				v.stateMu.Lock()
				v.clearMemory()
				v.lib.FreeContext(ctx)
				ctx = 0
				v.rawCtx = 0
				v.rawModel = 0
				v.loaded = false
				v.stateMu.Unlock()
				continue
			}
			pickedCtx = nCtx
			if i > 0 {
				log.Printf("janus/engine: %q fits with a %d context (asked for %d)", DisplayModelPath(path), nCtx, ctxTries[0])
			}
			break
		}
		log.Printf("engine: no room for a %d context with nGPULayers=%d", nCtx, nLayers)
	}

	if ctx == 0 {
		v.lib.FreeModel(model)
		// nLayers -1 means "all layers on the GPU", so anything but 0 used the card.
		if nLayers != 0 {
			return fmt.Errorf("graphics memory ran out while loading this model — try a smaller quant or fewer layers: %w", ErrGPUOOM)
		}
		return fmt.Errorf("this model did not pass the start-up check — try another file or a smaller quant (llama_new_context_with_model returned NULL on CPU)")
	}
	log.Printf("engine: context created OK (ptr=%x, n_ctx=%d)", ctx, pickedCtx)

	v.stateMu.Lock()
	v.rawModel = model
	v.rawCtx = ctx
	v.modelPath = path
	v.nCtxSize = pickedCtx
	if v.lib.ModelGetVocab != nil {
		v.rawVocab = v.lib.ModelGetVocab(model)
		log.Printf("engine: model vocab handle = %x", v.rawVocab)
	}
	v.loaded = true
	v.stateMu.Unlock()
	SetLoadProgress(100)
	SetLoadStage("Ready")
	if speculativeEnabled() {
		v.stateMu.Lock()
		err := v.loadDraftLocked(nLayers)
		v.stateMu.Unlock()
		if err != nil {
			log.Printf("janus/engine: draft model not loaded: %v", err)
		}
	}
	rememberWarmPath(path)
	WarmModelFile(path)

	// Track VRAM usage in the global budget (weights + KV context estimate).
	if fi, err := os.Stat(path); err == nil {
		nCtx := v.nCtxSize
		if nCtx == 0 {
			nCtx = 8192
		}
		estimate := EstimateModelVRAM(fi.Size(), nCtx)
		if claimErr := GlobalBudget.Claim("vulkan-primary", estimate); claimErr != nil {
			log.Printf("engine: VRAM budget warning: %v (model loaded anyway)", claimErr)
		}
	}

	return nil
}

// Tokenize converts text into a slice of llama token IDs.
// The returned slice is Go-owned and safe to pass to Generate.
func (v *VulkanBackend) Tokenize(text string) ([]int32, error) {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	return v.tokenizeLocked(text)
}

// Generate streams decoded token strings into the returned channel.
// The caller must drain the channel.  Cancel ctx to stop generation early.
// Returns an error immediately if the model is not loaded.
//
// Sampling uses the backend-wide settings from SetSampler; use GenerateWith
// to pass per-request settings. The KV cache is cleared before each call so
// contexts do not bleed.
func (v *VulkanBackend) Generate(ctx context.Context, tokens []int32) (<-chan string, error) {
	return v.GenerateWith(ctx, tokens, v.maxNewTokens, v.samplerSnapshot())
}

func (v *VulkanBackend) generateWithLimit(ctx context.Context, tokens []int32, maxNewTokens int) (<-chan string, error) {
	return v.GenerateWith(ctx, tokens, maxNewTokens, v.samplerSnapshot())
}

// GenInfo reports how a generation ended. It is filled in before the token
// channel closes, so it is safe to read once the channel is drained.
type GenInfo struct {
	PromptTokens     int
	CompletionTokens int
	FinishReason     string // "stop" (model ended its turn) or "length" (hit the token cap)
}

// GenerateWith is Generate with an explicit token cap (0 = backend default)
// and per-request sampler settings.
func (v *VulkanBackend) GenerateWith(ctx context.Context, tokens []int32, maxNewTokens int, sp SamplerParams) (<-chan string, error) {
	return v.GenerateWithInfo(ctx, tokens, maxNewTokens, sp, nil)
}

// GenerateWithInfo is GenerateWith that also fills info (if non-nil).
func (v *VulkanBackend) GenerateWithInfo(ctx context.Context, tokens []int32, maxNewTokens int, sp SamplerParams, info *GenInfo) (<-chan string, error) {
	if maxNewTokens <= 0 {
		maxNewTokens = v.maxNewTokens
	}
	v.stateMu.RLock()
	if !v.loaded {
		v.stateMu.RUnlock()
		return nil, ErrModelNotLoaded
	}

	if len(tokens) == 0 {
		v.stateMu.RUnlock()
		return nil, fmt.Errorf("janus/engine: Generate called with empty token slice")
	}

	ch := make(chan string, 64)
	v.setLastGenErr(nil)

	genWall := time.Now()
	ctxMax := int(v.nCtxSize)
	if ctxMax == 0 {
		ctxMax = 8192
	}
	LiveGenBegin(len(tokens), ctxMax)

	go func() {
		defer v.stateMu.RUnlock()
		defer close(ch)

		finish := "length"
		var generated []int32 // feeds the repetition penalty and usage counts
		var decodeStart time.Time
		var firstToken bool
		if info != nil {
			// Runs before close(ch), so readers see it once the channel is drained.
			defer func() {
				info.PromptTokens = len(tokens)
				info.CompletionTokens = len(generated)
				info.FinishReason = finish
			}()
		}

		v.genMu.Lock()
		defer v.genMu.Unlock()

		canReuse := sp.Grammar == ""
		reuseOff := v.beginPromptReuseLocked(tokens, canReuse)

		nCtx := int(v.lib.NCtx(v.rawCtx))

		// NVocab now takes vocab* in newer llama.cpp (b5000+)
		vocabTarget := v.rawVocab
		if vocabTarget == 0 {
			vocabTarget = v.rawModel
		}
		nVocab := int(v.lib.NVocab(vocabTarget))
		eosToken := v.lib.TokenEOS(vocabTarget)

		// End-of-turn token (ChatML <|im_end|>) — additional stop condition.
		eotToken := int32(-1)
		if v.lib.TokenEOT != nil {
			eotToken = v.lib.TokenEOT(vocabTarget)
		}

		// Compute hard stop position (context window or user-supplied limit).
		stopPos := nCtx
		if maxNewTokens > 0 {
			if lim := len(tokens) + maxNewTokens; lim < stopPos {
				stopPos = lim
			}
		}

		// --- Prefill pass ---
		// Decode input tokens in n_batch-sized chunks to avoid
		// GGML_ASSERT(n_tokens_all <= cparams.n_batch) on large prompts.
		rc, lastChunk := v.chunkedPrefill(tokens, reuseOff)
		LiveGenAfterPrefill(len(tokens), time.Since(genWall))
		if rc != 0 {
			if bridge.IsOOMResult(rc) {
				log.Printf("janus/engine: GPU OOM during prefill (rc=%d)", rc)
				v.setLastGenErr(ErrGPUOOM)
			} else {
				v.setLastGenErr(fmt.Errorf("janus/engine: prefill failed rc=%d", rc))
			}
			return
		}

		v.cachedPrompt = slices.Clone(tokens)

		// --- Generation loop ---
		pos := len(tokens)
		pieceBuf := make([]byte, pieceBufSize) // variable size => heap, never on a movable stack
		// After chunked prefill, logits are at (lastChunkSize - 1) in the last batch.
		// After single-token decode, logits are at batch index 0.
		logitsIdx := int32(lastChunk - 1)

		// String-based stop sequences (ChatML end-of-turn markers).
		stopSeqs := []string{"<end_of_turn>", "<|im_end|>", "<|end|>", "<|eot_id|>"}
		switch {
		case IsGemma4ChatTemplate(v.chatTmpl):
			stopSeqs = []string{"<turn|>", "<|turn>user", "<|turn>system", "<|turn>model"}
		case strings.Contains(v.chatTmpl, "<|channel|>"):
			// gpt-oss ("harmony" format): <|end|> only closes the analysis (thinking)
			// channel; the reply itself ends with <|return|>.
			stopSeqs = []string{"<|return|>"}
		}
		var recentBuf strings.Builder // tracks recent output for stop detection
		const recentBufCap = 32       // only need enough chars to match longest stop seq

		log.Printf("engine: generate: prefill ok, nTokens=%d nVocab=%d stopPos=%d", len(tokens), nVocab, stopPos)

		var samplerChain uintptr
		if sp.Grammar != "" {
			var chainErr error
			samplerChain, chainErr = newGrammarSamplerChain(v.lib, vocabTarget, sp)
			if chainErr != nil {
				v.setLastGenErr(chainErr)
				return
			}
			defer v.lib.SamplerFree(samplerChain)
		}

		emitToken := func(best int32) bool {
			if (v.lib.TokenIsEOG != nil && v.lib.TokenIsEOG(vocabTarget, best)) ||
				best == eosToken || (eotToken >= 0 && best == eotToken) {
				log.Printf("engine: generate: stop token at pos=%d (generated %d tokens)", pos, pos-len(tokens))
				finish = "stop"
				return false
			}
			n := v.lib.TokenToPiece(
				vocabTarget, best,
				uintptr(unsafe.Pointer(&pieceBuf[0])),
				int32(len(pieceBuf)),
				0, 0,
			)
			if n < 0 {
				pieceBuf = make([]byte, -n+1)
				n = v.lib.TokenToPiece(
					vocabTarget, best,
					uintptr(unsafe.Pointer(&pieceBuf[0])),
					int32(len(pieceBuf)),
					0, 0,
				)
			}
			runtime.KeepAlive(pieceBuf)
			if n > 0 {
				if !firstToken {
					firstToken = true
					decodeStart = time.Now()
					LiveGenFirstToken(time.Since(genWall))
				}
				if !decodeStart.IsZero() {
					LiveGenTick(len(generated), time.Since(decodeStart))
					LiveSetContextUsed(len(tokens) + len(generated))
				}
				piece := string(pieceBuf[:n])
				recentBuf.WriteString(piece)
				if recentBuf.Len() > recentBufCap {
					s := recentBuf.String()
					recentBuf.Reset()
					recentBuf.WriteString(s[len(s)-recentBufCap:])
				}
				recent := recentBuf.String()
				for _, ss := range stopSeqs {
					if strings.Contains(recent, ss) {
						log.Printf("engine: generate: stop %q at pos=%d (generated %d tokens)", ss, pos, pos-len(tokens))
						finish = "stop"
						return false
					}
				}
				select {
				case ch <- piece:
				case <-ctx.Done():
					return false
				}
			}
			return true
		}

	genLoop:
		for pos < stopPos {
			select {
			case <-ctx.Done():
				return
			default:
			}

			if (speculativeEnabled() || v.speculativeForceOn.Load()) && !v.speculativeBypass.Load() && v.draftLoaded && sp.Temp <= 0.05 && sp.Grammar == "" && samplerChain == 0 {
				prefix := append(slices.Clone(tokens), generated...)
				acc, np, nidx, serr := v.speculativeStep(pos, stopPos, vocabTarget, eosToken, eotToken, prefix, logitsIdx)
				if serr == nil && len(acc) > 0 {
					for _, best := range acc {
						generated = append(generated, best)
						if !emitToken(best) {
							generated = generated[:len(generated)-1]
							break genLoop
						}
						if !decodeStart.IsZero() {
							LiveGenTick(len(generated), time.Since(decodeStart))
							LiveSetContextUsed(len(tokens) + len(generated))
						}
					}
					logitsIdx = nidx
					pos = np
					continue
				}
			}

			// Get logits for the token that had logits enabled in the last batch.
			logitsPtr := v.lib.GetLogitsIth(v.rawCtx, logitsIdx)
			if logitsPtr == nil {
				break
			}
			var best int32
			if samplerChain != 0 {
				best = v.lib.SamplerSample(samplerChain, v.rawCtx, -1)
			} else {
				logits := unsafe.Slice((*float32)(logitsPtr), nVocab)
				recent := generated
				if sp.RepeatLastN >= 0 && len(recent) > sp.RepeatLastN {
					recent = recent[len(recent)-sp.RepeatLastN:]
				}
				best = sampleLogits(logits, sp, recent)
				runtime.KeepAlive(logits)
			}
			generated = append(generated, best)
			if (v.lib.TokenIsEOG != nil && v.lib.TokenIsEOG(vocabTarget, best)) ||
				best == eosToken || (eotToken >= 0 && best == eotToken) {
				generated = generated[:len(generated)-1]
				finish = "stop"
				break
			}
			if !emitToken(best) {
				generated = generated[:len(generated)-1]
				break
			}

			// Decode the next single token to advance the KV cache.
			next := newBatch([]int32{best}, int32(pos), true)
			rc = v.lib.Decode(v.rawCtx, next.ptr())
			runtime.KeepAlive(next)
			if rc != 0 {
				if bridge.IsOOMResult(rc) {
					v.setLastGenErr(ErrGPUOOM)
				} else {
					v.setLastGenErr(fmt.Errorf("janus/engine: decode failed rc=%d", rc))
				}
				break
			}
			logitsIdx = 0 // single-token batch: logits at index 0
			pos++
			if !decodeStart.IsZero() {
				LiveGenTick(len(generated), time.Since(decodeStart))
				LiveSetContextUsed(len(tokens) + len(generated))
			}
		}
		LiveGenEnd(len(tokens), len(generated))
		v.trimCacheToPromptLocked(len(tokens))
	}()

	return ch, nil
}

// Predict is a convenience wrapper: Tokenize → Generate → collect stream.
// The output is post-processed to strip stop sequences and thinking blocks.
func (v *VulkanBackend) Predict(ctx context.Context, prompt string) (string, error) {
	tokens, err := v.Tokenize(prompt)
	if err != nil {
		return "", err
	}

	stream, err := v.Generate(ctx, tokens)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	for tok := range stream {
		sb.WriteString(tok)
	}
	if genErr := v.LastGenErr(); genErr != nil {
		return "", genErr
	}
	return cleanOutput(sb.String()), ctx.Err()
}

// PredictWithLimit is like Predict, but lets HTTP/API callers honor a
// per-request max_tokens value without mutating the backend-wide default used
// by kernel and tool loops.
func (v *VulkanBackend) PredictWithLimit(ctx context.Context, prompt string, maxNewTokens int) (string, error) {
	return v.PredictWith(ctx, prompt, maxNewTokens, v.samplerSnapshot())
}

// PredictWith is Predict with a per-request token cap (0 = backend default)
// and per-request sampler settings.
func (v *VulkanBackend) PredictWith(ctx context.Context, prompt string, maxNewTokens int, sp SamplerParams) (string, error) {
	tokens, err := v.Tokenize(prompt)
	if err != nil {
		return "", err
	}

	stream, err := v.GenerateWith(ctx, tokens, maxNewTokens, sp)
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	for tok := range stream {
		sb.WriteString(tok)
	}
	if genErr := v.LastGenErr(); genErr != nil {
		return "", genErr
	}
	return cleanOutput(sb.String()), ctx.Err()
}

// StripStopSequences removes end-of-turn markers that may have leaked into
// generated text as plain strings.
func StripStopSequences(s string) string {
	for _, ss := range []string{"<end_of_turn>", "<|im_end|>", "<|im_end|", "<|im_end", "<|end|>", "<|eot_id|>", "<|return|>"} {
		s = strings.ReplaceAll(s, ss, "")
	}
	return s
}

// cleanOutput strips ChatML stop sequences and <think>...</think> reasoning blocks.
func cleanOutput(s string) string {
	s = StripStopSequences(s)
	// Remove reasoning blocks (non-greedy): <think>…</think> and Gemma 4's <|channel>thought…<channel|>.
	for _, tag := range [][2]string{{"<think>", "</think>"}, {"<|channel>thought", "<channel|>"}} {
		for {
			start := strings.Index(s, tag[0])
			if start == -1 {
				break
			}
			end := strings.Index(s[start:], tag[1])
			if end == -1 {
				// Unterminated block — strip from the open tag to the end.
				s = s[:start]
				break
			}
			s = s[:start] + s[start+end+len(tag[1]):]
		}
	}
	return strings.TrimSpace(s)
}

// Unload releases the llama_context and llama_model from GPU/CPU memory
// immediately.  After Unload, LoadModel must be called again before generating.
// Blocks until any in-progress Generate call completes.
// Safe to call multiple times.
func (v *VulkanBackend) Unload() {
	RequestLoadCancel()
	v.drainInflightGeneration()
	v.loadMu.Lock()
	defer v.loadMu.Unlock()
	v.stateMu.Lock()
	defer v.stateMu.Unlock()
	v.unloadLocked()
}

// drainInflightGeneration waits until any in-flight Generate or warmup call
// that holds genMu has finished, so unload does not free a live context.
func (v *VulkanBackend) drainInflightGeneration() {
	v.genMu.Lock()
	v.genMu.Unlock()
}

// clearMemory resets the model's memory module between requests.
// Prefers llama_memory_clear (new API, works with recurrent models)
// and falls back to llama_kv_cache_clear (legacy).
func (v *VulkanBackend) clearMemory() {
	if v.lib.GetMemory != nil && v.lib.MemoryClear != nil {
		mem := v.lib.GetMemory(v.rawCtx)
		if mem != 0 {
			v.lib.MemoryClear(mem, 1) // clearData = true
		}
	} else if v.lib.KVCacheClear != nil {
		v.lib.KVCacheClear(v.rawCtx)
	}
}

func (v *VulkanBackend) unloadLocked() {
	v.unloadDraftLocked()
	if v.rawCtx != 0 {
		v.clearMemory()
		v.lib.FreeContext(v.rawCtx)
		v.rawCtx = 0
	}
	if v.rawModel != 0 {
		v.lib.FreeModel(v.rawModel)
		v.rawModel = 0
	}
	v.rawVocab = 0
	v.chatTmpl = ""
	v.templateStatus = ""
	v.templateNote = ""
	v.loaded = false
	v.modelPath = ""
	v.invalidatePromptCacheLocked()
	GlobalBudget.Release("vulkan-primary")
}

// Backend returns "vulkan" for logging and routing.
func (v *VulkanBackend) Backend() string {
	return "vulkan"
}

// ensure VulkanBackend satisfies Provider at compile time.
var _ Provider = (*VulkanBackend)(nil)

// chunkedPrefill decodes tokens in n_batch-sized chunks so the prompt can
// exceed the DLL's batch limit without hitting the
// GGML_ASSERT(n_tokens_all <= cparams.n_batch) assertion.
// Only the *last* chunk requests logits (computeLast=true).
// Returns (decode return code, size of the last chunk).
// The logits index after prefill is lastChunkSize-1, NOT len(tokens)-1.
func (v *VulkanBackend) chunkedPrefill(tokens []int32, reuseCount int) (int32, int) {
	nBatch := int(v.lib.ContextDefaultParams(0, 1).NBatch)
	if nBatch <= 0 {
		nBatch = 512
	}

	tail := tokens
	posBase := int32(0)
	if reuseCount > 0 {
		if reuseCount >= len(tokens) {
			if len(tokens) == 0 {
				return 0, 0
			}
			// Entire prompt is already in KV; drop the last position and re-decode that
			// token so logits match the cached prefix (re-decode at an existing slot fails).
			promptLen := len(tokens)
			mem := v.memoryHandle()
			if v.lib.MemorySeqRm != nil && mem != 0 {
				_ = v.lib.MemorySeqRm(mem, seqIDMain, int32(promptLen-1), -1)
			}
			last := tokens[promptLen-1:]
			b := newBatch(last, int32(promptLen-1), true)
			rc := v.lib.Decode(v.rawCtx, b.ptr())
			runtime.KeepAlive(b)
			if rc != 0 {
				return rc, 1
			}
			return 0, 1
		}
		tail = tokens[reuseCount:]
		posBase = int32(reuseCount)
	}

	lastChunkSize := 0
	for off := 0; off < len(tail); off += nBatch {
		end := off + nBatch
		isLast := false
		if end >= len(tail) {
			end = len(tail)
			isLast = true
		}
		chunk := tail[off:end]
		lastChunkSize = len(chunk)
		b := newBatch(chunk, posBase+int32(off), isLast)
		rc := v.lib.Decode(v.rawCtx, b.ptr())
		runtime.KeepAlive(b)
		if rc != 0 {
			return rc, lastChunkSize
		}
	}
	return 0, lastChunkSize
}

func newBatchAllLogits(tokens []int32, startPos int32) *batchState {
	n := len(tokens)
	bs := &batchState{
		tokens:  make([]int32, n),
		pos:     make([]int32, n),
		nSeqID:  make([]int32, n),
		seqIDs:  make([]uintptr, n),
		seqID0:  []int32{0},
		logitsB: make([]int8, n),
	}
	copy(bs.tokens, tokens)
	seqID0Ptr := uintptr(unsafe.Pointer(&bs.seqID0[0]))
	for i := 0; i < n; i++ {
		bs.pos[i] = startPos + int32(i)
		bs.nSeqID[i] = 1
		bs.seqIDs[i] = seqID0Ptr
		bs.logitsB[i] = 1
	}
	bs.batch = bridge.LlamaBatch{
		NTokens: int32(n),
		Token:   uintptr(unsafe.Pointer(&bs.tokens[0])),
		Pos:     uintptr(unsafe.Pointer(&bs.pos[0])),
		NSeqID:  uintptr(unsafe.Pointer(&bs.nSeqID[0])),
		SeqID:   uintptr(unsafe.Pointer(&bs.seqIDs[0])),
		Logits:  uintptr(unsafe.Pointer(&bs.logitsB[0])),
	}
	return bs
}

// ---------------------------------------------------------------------------
// batchState — Go-owned memory backing a bridge.LlamaBatch
//
// llama_batch is passed to llama_decode by value, but on both Windows x64
// (MS ABI) and Linux x64 (SysV ABI) structs > 8 bytes are passed via a
// hidden pointer in the second parameter register.  Passing
// uintptr(unsafe.Pointer(&bs.batch)) as the second arg is ABI-correct.
//
// All slice backing arrays must remain live until after the Decode call;
// use runtime.KeepAlive(bs) to guarantee this.
// ---------------------------------------------------------------------------

type batchState struct {
	batch   bridge.LlamaBatch
	tokens  []int32
	pos     []int32
	nSeqID  []int32
	seqIDs  []uintptr // per-token pointers into seqID0
	seqID0  []int32   // always {0} — every token belongs to sequence 0
	logitsB []int8    // 1 = compute logits for this position, 0 = skip
}

// newBatch builds a batchState for the given tokens starting at startPos.
// If computeLast is true, logits are requested only for the final token
// (standard for prefill and single-token generation steps).
func newBatch(tokens []int32, startPos int32, computeLast bool) *batchState {
	n := len(tokens)
	bs := &batchState{
		tokens:  make([]int32, n),
		pos:     make([]int32, n),
		nSeqID:  make([]int32, n),
		seqIDs:  make([]uintptr, n),
		seqID0:  []int32{0},
		logitsB: make([]int8, n),
	}
	copy(bs.tokens, tokens)
	seqID0Ptr := uintptr(unsafe.Pointer(&bs.seqID0[0]))
	for i := 0; i < n; i++ {
		bs.pos[i] = startPos + int32(i)
		bs.nSeqID[i] = 1
		bs.seqIDs[i] = seqID0Ptr
	}
	if computeLast && n > 0 {
		bs.logitsB[n-1] = 1
	}
	bs.batch = bridge.LlamaBatch{
		NTokens: int32(n),
		Token:   uintptr(unsafe.Pointer(&bs.tokens[0])),
		Embd:    0,
		Pos:     uintptr(unsafe.Pointer(&bs.pos[0])),
		NSeqID:  uintptr(unsafe.Pointer(&bs.nSeqID[0])),
		SeqID:   uintptr(unsafe.Pointer(&bs.seqIDs[0])),
		Logits:  uintptr(unsafe.Pointer(&bs.logitsB[0])),
	}
	return bs
}

// ptr returns the uintptr of bs.batch for passing to lib.Decode.
func (bs *batchState) ptr() uintptr {
	return uintptr(unsafe.Pointer(&bs.batch))
}

// sampleLogits applies a repetition penalty over recent tokens, then picks a
// token by greedy argmax (temp <= 0.05) or temperature + Top-K=80 + Top-P.
// logits is read-only; penalties are applied to a copy of the affected values.
func sampleLogits(logits []float32, sp SamplerParams, recent []int32) int32 {
	nVocab := len(logits)
	temp, topP := sp.Temp, sp.TopP

	type logitEntry struct {
		id  int32
		val float32
	}
	entries := make([]logitEntry, nVocab)
	for i, l := range logits {
		entries[i] = logitEntry{id: int32(i), val: l}
	}

	// Repetition penalty (llama.cpp convention): shrink the logit of any
	// token seen recently — divide positive logits, multiply negative ones.
	// Applied to the entries copy (at most RepeatLastN ids), so logits stay
	// untouched and the per-vocab loops above/below carry no extra cost.
	if sp.RepeatPenalty > 0 && sp.RepeatPenalty != 1.0 {
		for i, id := range recent {
			if id < 0 || int(id) >= nVocab || slices.Contains(recent[:i], id) {
				continue
			}
			if l := logits[id]; l > 0 {
				entries[id].val = l / float32(sp.RepeatPenalty)
			} else {
				entries[id].val = l * float32(sp.RepeatPenalty)
			}
		}
	}

	if temp <= 0.05 {
		best := 0
		for i := 1; i < nVocab; i++ {
			if entries[i].val > entries[best].val {
				best = i
			}
		}
		return int32(best)
	}

	topK := 80

	// Partial selection sort: move the top K entries to the front.
	for i := 0; i < topK && i < nVocab; i++ {
		maxIdx := i
		for j := i + 1; j < nVocab; j++ {
			if entries[j].val > entries[maxIdx].val {
				maxIdx = j
			}
		}
		entries[i], entries[maxIdx] = entries[maxIdx], entries[i]
	}

	if len(entries) > topK {
		entries = entries[:topK]
	}

	var maxLogit float64 = float64(entries[0].val)
	var sum float64 = 0.0
	type tokenProb struct {
		id   int32
		prob float64
	}
	probs := make([]tokenProb, len(entries))
	for i, entry := range entries {
		val := math.Exp((float64(entry.val) - maxLogit) / temp)
		probs[i] = tokenProb{id: entry.id, prob: val}
		sum += val
	}

	for i := range probs {
		probs[i].prob /= sum
	}

	if topP > 0.0 && topP < 1.0 {
		var cumSum float64 = 0.0
		cutoff := len(probs)
		for i, p := range probs {
			cumSum += p.prob
			if cumSum >= topP {
				cutoff = i + 1
				break
			}
		}
		probs = probs[:cutoff]
		sum = 0.0
		for _, p := range probs {
			sum += p.prob
		}
		for i := range probs {
			probs[i].prob /= sum
		}
	}

	rVal := rand.Float64()
	var cum float64 = 0.0
	for _, p := range probs {
		cum += p.prob
		if rVal <= cum {
			return p.id
		}
	}
	return probs[0].id
}

// pieceBufSize is a variable, not a constant, so make() puts the buffer on the heap:
// a constant-size buffer can live on the goroutine stack, which Go may move while C
// still holds its address.
var pieceBufSize = 32

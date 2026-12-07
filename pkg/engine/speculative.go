package engine

import (
	"fmt"
	"log"
	"os"
	"runtime"
	"slices"
	"strings"
	"unsafe"

	"janus/pkg/bridge"
)

const speculativeDraftDepth = 4

func draftModelPath() string {
	return strings.TrimSpace(os.Getenv("JANUS_DRAFT_MODEL"))
}

func speculativeEnabled() bool {
	if draftModelPath() == "" {
		return false
	}
	s := strings.TrimSpace(os.Getenv("JANUS_SPECULATIVE"))
	return strings.EqualFold(s, "1") || strings.EqualFold(s, "true") || strings.EqualFold(s, "yes")
}

func (v *VulkanBackend) unloadDraftLocked() {
	if v.draftCtx != 0 && v.lib != nil {
		if v.lib.GetMemory != nil && v.lib.MemoryClear != nil {
			if mem := v.lib.GetMemory(v.draftCtx); mem != 0 {
				v.lib.MemoryClear(mem, 1)
			}
		}
		v.lib.FreeContext(v.draftCtx)
	}
	if v.draftModel != 0 && v.lib != nil {
		v.lib.FreeModel(v.draftModel)
	}
	v.draftModel = 0
	v.draftCtx = 0
	v.draftVocab = 0
	v.draftLoaded = false
	v.draftPath = ""
	v.draftTokens = nil
}

// DraftInfo returns whether speculative decoding is enabled, whether a draft model is loaded, and its path.
func (v *VulkanBackend) DraftInfo() (enabled bool, loaded bool, path string) {
	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	enabled = speculativeEnabled()
	loaded = v.draftLoaded
	path = DisplayModelPath(v.draftPath)
	if path == "" {
		path = DisplayModelPath(draftModelPath())
	}
	return enabled, loaded, path
}

// SetSpeculativeBypass temporarily forces solo decoding (used by benchmark comparisons).
func (v *VulkanBackend) SetSpeculativeBypass(bypass bool) {
	v.speculativeBypass.Store(bypass)
}

// SetSpeculativeForceOn temporarily enables speculative decoding for a loaded draft model.
func (v *VulkanBackend) SetSpeculativeForceOn(on bool) {
	v.speculativeForceOn.Store(on)
}

// ResetPromptCache clears the KV prompt cache so back-to-back benchmark runs
// prefill identically.
func (v *VulkanBackend) ResetPromptCache() {
	v.genMu.Lock()
	defer v.genMu.Unlock()
	v.stateMu.Lock()
	defer v.stateMu.Unlock()
	if v.rawCtx != 0 && v.lib != nil {
		v.clearMemory()
	}
	v.invalidatePromptCacheLocked()
	v.clearDraftMemoryLocked()
}

// SyncDraftModel aligns the loaded draft model with current env/settings without unloading the main model.
func (v *VulkanBackend) SyncDraftModel() error {
	v.loadMu.Lock()
	defer v.loadMu.Unlock()
	v.genMu.Lock()
	defer v.genMu.Unlock()
	v.stateMu.Lock()
	defer v.stateMu.Unlock()

	if !v.loaded {
		v.unloadDraftLocked()
		return nil
	}
	if !speculativeEnabled() {
		v.unloadDraftLocked()
		return nil
	}
	wantRaw := draftModelPath()
	wantResolved, err := ResolveModelPath(wantRaw)
	if err != nil {
		v.unloadDraftLocked()
		return err
	}
	if v.draftLoaded && PathsEquivalent(v.draftPath, wantResolved) {
		return nil
	}
	v.unloadDraftLocked()
	return v.loadDraftLocked(v.nGPULayers)
}

// LoadDraftWithPath loads the specified draft model path (or JANUS_DRAFT_MODEL if empty) alongside the active model.
func (v *VulkanBackend) LoadDraftWithPath(rawPath string) error {
	v.loadMu.Lock()
	defer v.loadMu.Unlock()
	v.genMu.Lock()
	defer v.genMu.Unlock()
	v.stateMu.Lock()
	defer v.stateMu.Unlock()

	if !v.loaded {
		return ErrModelNotLoaded
	}
	if strings.TrimSpace(rawPath) == "" {
		rawPath = draftModelPath()
	}
	if strings.TrimSpace(rawPath) == "" {
		return fmt.Errorf("no draft model selected")
	}
	resolved, err := ResolveModelPath(rawPath)
	if err != nil {
		return err
	}
	if v.draftLoaded && PathsEquivalent(v.draftPath, resolved) {
		return nil
	}
	v.unloadDraftLocked()
	return v.loadDraftPathLocked(resolved, v.nGPULayers)
}

func (v *VulkanBackend) loadDraftLocked(mainLayers int) error {
	if v.draftLoaded || v.lib == nil {
		return nil
	}
	path, err := ResolveModelPath(draftModelPath())
	if err != nil {
		return err
	}
	return v.loadDraftPathLocked(path, mainLayers)
}

func (v *VulkanBackend) loadDraftPathLocked(path string, mainLayers int) error {
	if v.lib == nil {
		return ErrLibNotFound
	}
	if v.modelPath != "" && PathsEquivalent(v.modelPath, path) {
		return fmt.Errorf("draft model cannot be the same file as the main model")
	}

	candidates := []int{0}
	if mainLayers != 0 {
		candidates = []int{-1}
		if mainLayers > 0 {
			candidates = append(candidates, mainLayers)
		}
		candidates = append(candidates, 0)
	}

	draftNCtx := v.nCtxSize
	if draftNCtx < 2048 {
		draftNCtx = 2048
	}
	if draftNCtx > 4096 {
		draftNCtx = 4096
	}

	mainVocab := v.rawVocab
	if mainVocab == 0 {
		mainVocab = v.rawModel
	}

	var lastErr error
	for _, layers := range candidates {
		paramsBuf := bridge.HeapNew[[bridge.ModelParamsBufSize]byte]()
		*paramsBuf = v.lib.ModelParamsBuffer(layers)
		model := v.lib.LoadModelFromFile(path, bridge.UnsafePtr(paramsBuf))
		runtime.KeepAlive(paramsBuf)
		if model == 0 {
			lastErr = fmt.Errorf("draft load NULL for %q (gpu_layers=%d)", path, layers)
			continue
		}
		draftVocab := model
		if v.lib.ModelGetVocab != nil {
			draftVocab = v.lib.ModelGetVocab(model)
		}
		if mainVocab != 0 && draftVocab != 0 {
			mn := int(v.lib.NVocab(mainVocab))
			dn := int(v.lib.NVocab(draftVocab))
			if mn > 0 && dn > 0 && mn != dn {
				v.lib.FreeModel(model)
				return fmt.Errorf("draft model vocabulary (%d) does not match main model (%d) — pick a draft model from the same family", dn, mn)
			}
		}
		ctxParams := bridge.HeapNew[bridge.LlamaContextParams]()
		*ctxParams = v.lib.ContextDefaultParams(draftNCtx, runtime.NumCPU())
		ctx := v.lib.NewContextWithModel(model, bridge.UnsafePtr(ctxParams))
		runtime.KeepAlive(ctxParams)
		if ctx == 0 {
			v.lib.FreeModel(model)
			lastErr = fmt.Errorf("draft context NULL for %q (gpu_layers=%d, not enough memory)", path, layers)
			continue
		}
		v.draftModel = model
		v.draftCtx = ctx
		v.draftVocab = draftVocab
		v.draftPath = path
		v.draftTokens = nil
		v.draftLoaded = true
		log.Printf("janus/engine: speculative draft ready (%s, ctx=%d, gpu_layers=%d)", DisplayModelPath(path), draftNCtx, layers)
		return nil
	}
	return lastErr
}

func (v *VulkanBackend) decodeOn(ctx uintptr, tokens []int32, startPos int32, wantLogits bool) (int32, error) {
	if len(tokens) == 0 {
		return 0, nil
	}
	b := newBatch(tokens, startPos, wantLogits)
	rc := v.lib.Decode(ctx, b.ptr())
	runtime.KeepAlive(b)
	if rc != 0 {
		return 0, fmt.Errorf("decode rc=%d", rc)
	}
	if wantLogits {
		return int32(len(tokens) - 1), nil
	}
	return 0, nil
}

func (v *VulkanBackend) greedyFromCtx(ctx uintptr, vocab uintptr, logitsIdx int32) int32 {
	ptr := v.lib.GetLogitsIth(ctx, logitsIdx)
	if ptr == nil {
		return -1
	}
	n := int(v.lib.NVocab(vocab))
	logits := unsafe.Slice((*float32)(ptr), n)
	return sampleLogits(logits, SamplerParams{Temp: 0, TopP: 1, RepeatPenalty: 1}, nil)
}

func (v *VulkanBackend) clearDraftMemoryLocked() {
	if v.lib != nil && v.draftCtx != 0 && v.lib.GetMemory != nil && v.lib.MemoryClear != nil {
		if mem := v.lib.GetMemory(v.draftCtx); mem != 0 {
			v.lib.MemoryClear(mem, 1)
		}
	}
	v.draftTokens = nil
}

func (v *VulkanBackend) syncDraftToPrompt(tokens []int32) (int32, error) {
	if !v.draftLoaded || len(tokens) == 0 {
		return 0, nil
	}
	common := commonPrefix(v.draftTokens, tokens)
	// Always decode at least the last token with wantLogits=true so logits are fresh.
	if common == len(tokens) {
		common = len(tokens) - 1
	}
	if common < len(v.draftTokens) {
		trimmed := false
		if v.lib.GetMemory != nil && v.lib.MemorySeqRm != nil {
			if mem := v.lib.GetMemory(v.draftCtx); mem != 0 {
				trimmed = v.lib.MemorySeqRm(mem, 0, int32(common), -1)
			}
		}
		if !trimmed {
			v.clearDraftMemoryLocked()
			common = 0
		}
	}
	nBatch := int(v.lib.ContextDefaultParams(0, 1).NBatch)
	if nBatch <= 0 {
		nBatch = 512
	}
	lastChunk := 0
	for off := common; off < len(tokens); off += nBatch {
		end := off + nBatch
		isLast := false
		if end >= len(tokens) {
			end = len(tokens)
			isLast = true
		}
		chunk := tokens[off:end]
		lastChunk = len(chunk)
		_, err := v.decodeOn(v.draftCtx, chunk, int32(off), isLast)
		if err != nil {
			v.clearDraftMemoryLocked()
			return 0, err
		}
	}
	v.draftTokens = slices.Clone(tokens)
	return int32(lastChunk - 1), nil
}

// speculativeStep samples the next verified token from the main model, drafts
// ahead on the small model, and verifies all drafted tokens in one main-model
// batch pass. It always advances at least 1 token (firstTok) when non-EOG.
func (v *VulkanBackend) speculativeStep(pos int, stopPos int, vocabTarget uintptr, eos int32, eot int32, prefix []int32, mainLogitsIdx int32) (accepted []int32, newPos int, logitsIdx int32, err error) {
	if !v.draftLoaded || pos >= stopPos {
		return nil, pos, mainLogitsIdx, nil
	}
	mem := v.memoryHandle()
	if mem == 0 || v.lib.MemorySeqRm == nil {
		return nil, pos, mainLogitsIdx, nil
	}
	firstTok := v.greedyFromCtx(v.rawCtx, vocabTarget, mainLogitsIdx)
	if firstTok < 0 || firstTok == eos || (eot >= 0 && firstTok == eot) ||
		(v.lib.TokenIsEOG != nil && v.lib.TokenIsEOG(vocabTarget, firstTok)) {
		return nil, pos, mainLogitsIdx, nil
	}
	if pos+1 >= stopPos {
		return nil, pos, mainLogitsIdx, nil
	}

	draftPrefix := make([]int32, len(prefix)+1)
	copy(draftPrefix, prefix)
	draftPrefix[len(prefix)] = firstTok
	dLogits, err := v.syncDraftToPrompt(draftPrefix)
	if err != nil {
		return nil, pos, mainLogitsIdx, err
	}

	dv := v.draftVocab
	if dv == 0 {
		dv = v.draftModel
	}
	depth := speculativeDraftDepth
	if pos+1+depth > stopPos {
		depth = stopPos - (pos + 1)
	}
	draft := make([]int32, 0, depth)
	dPos := len(draftPrefix)
	for i := 0; i < depth; i++ {
		tok := v.greedyFromCtx(v.draftCtx, dv, dLogits)
		if tok < 0 || tok == eos || (eot >= 0 && tok == eot) ||
			(v.lib.TokenIsEOG != nil && v.lib.TokenIsEOG(dv, tok)) {
			break
		}
		draft = append(draft, tok)
		if i+1 < depth {
			dLogits, err = v.decodeOn(v.draftCtx, []int32{tok}, int32(dPos+i), true)
			if err != nil {
				break
			}
			v.draftTokens = append(v.draftTokens, tok)
		}
	}
	if len(draft) == 0 {
		return nil, pos, mainLogitsIdx, nil
	}

	verifyBatch := make([]int32, 1+len(draft))
	verifyBatch[0] = firstTok
	copy(verifyBatch[1:], draft)
	bs := newBatchAllLogits(verifyBatch, int32(pos))
	rc := v.lib.Decode(v.rawCtx, bs.ptr())
	runtime.KeepAlive(bs)
	if rc != 0 {
		return nil, pos, mainLogitsIdx, fmt.Errorf("speculative verify rc=%d", rc)
	}

	acceptedDraft := 0
	for i, dt := range draft {
		mt := v.greedyFromCtx(v.rawCtx, vocabTarget, int32(i))
		if mt != dt {
			break
		}
		acceptedDraft++
	}
	if acceptedDraft < len(draft) {
		_ = v.lib.MemorySeqRm(mem, seqIDMain, int32(pos+1+acceptedDraft), -1)
	}

	accepted = make([]int32, 1+acceptedDraft)
	accepted[0] = firstTok
	copy(accepted[1:], draft[:acceptedDraft])
	return accepted, pos + len(accepted), int32(acceptedDraft), nil
}

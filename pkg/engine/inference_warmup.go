package engine

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"janus/pkg/bridge"
)

func inferenceWarmupEnabled() bool {
	s := strings.TrimSpace(os.Getenv("JANUS_INFERENCE_WARMUP"))
	if s == "" {
		return true
	}
	return !(strings.EqualFold(s, "0") || strings.EqualFold(s, "false") || strings.EqualFold(s, "no"))
}

// tokenizeLocked tokenizes text; caller must hold v.stateMu (read or write).
func (v *VulkanBackend) tokenizeLocked(text string) ([]int32, error) {
	if !v.loaded {
		return nil, ErrModelNotLoaded
	}
	if len(text) == 0 {
		return []int32{}, nil
	}

	maxTokens := int32(len(text) + 16)
	buf := make([]int32, maxTokens)

	tokTarget := v.rawVocab
	if tokTarget == 0 {
		tokTarget = v.rawModel
	}
	n := v.lib.Tokenize(
		tokTarget,
		text,
		int32(len(text)),
		uintptr(unsafe.Pointer(&buf[0])),
		maxTokens,
		1,
		1,
	)
	runtime.KeepAlive(buf)

	if n < 0 {
		return nil, fmt.Errorf("janus/engine: tokenize error code %d", n)
	}

	return buf[:n], nil
}

// WarmupAfterLoad runs one tiny prefill + decode so the first real request is not slow.
// Clears KV and prompt cache afterwards (same pattern as llama.cpp server warmup).
func (v *VulkanBackend) WarmupAfterLoad() {
	if !inferenceWarmupEnabled() {
		return
	}

	v.genMu.Lock()
	defer v.genMu.Unlock()

	v.stateMu.RLock()
	if !v.loaded {
		v.stateMu.RUnlock()
		return
	}
	tokens, err := v.tokenizeLocked(".")
	vocabTarget := v.rawVocab
	if vocabTarget == 0 {
		vocabTarget = v.rawModel
	}
	v.stateMu.RUnlock()
	if err != nil || len(tokens) == 0 {
		log.Printf("janus/engine: inference warmup skipped: %v", err)
		return
	}

	v.stateMu.RLock()
	defer v.stateMu.RUnlock()
	if !v.loaded {
		return
	}

	v.clearMemory()
	v.invalidatePromptCacheLocked()

	rc, lastChunk := v.chunkedPrefill(tokens, 0)
	if rc != 0 {
		log.Printf("janus/engine: inference warmup prefill failed rc=%d", rc)
		v.clearMemory()
		v.invalidatePromptCacheLocked()
		return
	}

	logitsIdx := int32(lastChunk - 1)
	logitsPtr := v.lib.GetLogitsIth(v.rawCtx, logitsIdx)
	if logitsPtr == nil {
		log.Printf("janus/engine: inference warmup: no logits")
		v.clearMemory()
		v.invalidatePromptCacheLocked()
		return
	}

	nVocab := int(v.lib.NVocab(vocabTarget))
	logits := unsafe.Slice((*float32)(logitsPtr), nVocab)
	best := sampleLogits(logits, SamplerParams{Temp: 0, TopP: 1, RepeatPenalty: 1}, nil)
	runtime.KeepAlive(logits)

	next := newBatch([]int32{best}, int32(len(tokens)), true)
	rc = v.lib.Decode(v.rawCtx, next.ptr())
	runtime.KeepAlive(next)
	if rc != 0 {
		log.Printf("janus/engine: inference warmup decode failed rc=%d", rc)
	}

	v.clearMemory()
	v.invalidatePromptCacheLocked()
	log.Printf("janus/engine: inference warmup done (KV and prompt cache cleared)")
}

// verifyShortAnswerLocked runs a short real decode (thinking off for Qwen-style models)
// to ensure KV and compute buffers fit before we mark the model loaded.
func (v *VulkanBackend) verifyShortAnswerLocked() error {
	v.stateMu.RLock()
	msgs := []bridge.ChatMessage{{Role: "user", Content: "Reply with the word OK only."}}
	gemma4 := IsGemma4ChatTemplate(v.chatTmpl)
	thinking := strings.Contains(v.chatTmpl, ThinkingBlockOpen)
	var prompt string
	var ok bool
	if gemma4 {
		prompt = FormatGemma4Chat(msgs, true, false)
		ok = true
	} else {
		prompt, ok = v.lib.ApplyChatTemplate(v.chatTmpl, msgs, true)
	}
	v.stateMu.RUnlock()
	if !ok || prompt == "" {
		if gemma4 {
			prompt = FormatGemma4Chat(msgs, true, false)
		} else {
			prompt = "<|im_start|>user\nReply with the word OK only.<|im_end|>\n<|im_start|>assistant\n"
		}
	}
	if thinking {
		prompt = AppendThinkingDisabled(prompt)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	sp := SamplerParams{Temp: 0.05, TopP: 0.9, RepeatPenalty: 1.0}
	out, err := v.PredictWith(ctx, prompt, 96, sp)
	if err != nil {
		return err
	}
	out = cleanOutput(out)
	_, content, unfinished := SplitCompletionAnswer(out)
	if unfinished {
		return fmt.Errorf("verify: ended inside reasoning block")
	}
	if !ShortAnswerOK(content) {
		return fmt.Errorf("verify: bad answer %q (raw %q)", content, truncateForLog(out, 120))
	}
	log.Printf("janus/engine: context %d passed short-answer check (answer %q)", v.nCtxSize, strings.TrimSpace(content))
	return nil
}

func truncateForLog(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

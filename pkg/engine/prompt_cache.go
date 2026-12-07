package engine

import (
	"log"
	"os"
	"strconv"
	"strings"
)

const seqIDMain int32 = 0

// promptCacheEnabled: reuse the KV cache for a repeated prompt prefix. JANUS_PROMPT_CACHE=0 turns it off.
func promptCacheEnabled() bool {
	s := strings.TrimSpace(os.Getenv("JANUS_PROMPT_CACHE"))
	if s == "" {
		return true // on by default: passed Claude's 7-case on/off check 2026-11-09 (identical answers)
	}
	return !(strings.EqualFold(s, "0") || strings.EqualFold(s, "false") || strings.EqualFold(s, "no"))
}

func commonPrefix(a, b []int32) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func (v *VulkanBackend) invalidatePromptCacheLocked() {
	v.cachedPrompt = nil
}

func (v *VulkanBackend) memoryHandle() uintptr {
	if v.lib == nil || v.lib.GetMemory == nil || v.rawCtx == 0 {
		return 0
	}
	return v.lib.GetMemory(v.rawCtx)
}

func (v *VulkanBackend) trimCacheToPromptLocked(promptLen int) {
	mem := v.memoryHandle()
	if v.lib == nil || v.lib.MemorySeqRm == nil || mem == 0 || promptLen < 0 {
		return
	}
	_ = v.lib.MemorySeqRm(mem, seqIDMain, int32(promptLen), -1)
}

func (v *VulkanBackend) beginPromptReuseLocked(tokens []int32, canReuse bool) (reuse int) {
	if !canReuse || !promptCacheEnabled() || len(v.cachedPrompt) == 0 {
		v.clearMemory()
		v.cachedPrompt = nil
		return 0
	}
	reuse = commonPrefix(v.cachedPrompt, tokens)
	if reuse == 0 {
		v.clearMemory()
		return 0
	}
	mem := v.memoryHandle()
	if v.lib.MemorySeqRm != nil && mem != 0 {
		if ok := v.lib.MemorySeqRm(mem, seqIDMain, int32(reuse), -1); !ok {
			v.clearMemory()
			reuse = 0
		}
	} else {
		v.clearMemory()
		reuse = 0
	}
	log.Printf("janus/engine: reused %d of %d prompt tokens", reuse, len(tokens))
	return reuse
}

func envInt32(key string, def int32) int32 {
	s := strings.TrimSpace(os.Getenv(key))
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return int32(n)
}

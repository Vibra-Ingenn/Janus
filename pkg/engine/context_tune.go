package engine

import (
	"encoding/binary"
	"os"
	"strconv"
	"strings"
	"unsafe"

	"janus/pkg/bridge"
	"janus/pkg/config"
)

// Offsets from offsetof() against the b12973 llama.h (type_k 104, type_v 108).
// Do not infer them from default values: several fields share the same defaults.
const (
	ctxOffFlashAttn = 52
	ctxOffTypeK     = 104
	ctxOffTypeV     = 108
)

// llama_flash_attn_type (b12973 llama.h): AUTO = -1, DISABLED = 0, ENABLED = 1.
const (
	flashAttnAuto     uint32 = 0xFFFFFFFF // -1 as a 32-bit enum
	flashAttnDisabled uint32 = 0
	flashAttnEnabled  uint32 = 1
)

func applyContextTune(p *bridge.LlamaContextParams, resolvedModel string) {
	if prof, ok := config.ProfileForPath(resolvedModel); ok && prof.NUbatch > 0 {
		p.NUbatch = prof.NUbatch
	}
	if s := strings.TrimSpace(os.Getenv("JANUS_N_UBATCH")); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			p.NUbatch = uint32(n)
		}
	}
	tk := envInt32("JANUS_KV_TYPE_K", -1)
	tv := envInt32("JANUS_KV_TYPE_V", -1)
	if prof, ok := config.ProfileForPath(resolvedModel); ok {
		if prof.KVTypeK != nil {
			tk = *prof.KVTypeK
		}
		if prof.KVTypeV != nil {
			tv = *prof.KVTypeV
		}
	}
	if tk >= 0 || tv >= 0 {
		patchKVTypes(p, tk, tv)
	}
	fa := envInt32("JANUS_FLASH_ATTN", -1)
	if prof, ok := config.ProfileForPath(resolvedModel); ok && prof.FlashAttn != nil {
		fa = *prof.FlashAttn
	}
	if fa >= 0 {
		patchFlashAttn(p, flashAttnSettingToStruct(fa))
	}
}

func flashAttnSettingToStruct(v int32) uint32 {
	switch v {
	case 0:
		return flashAttnDisabled
	case 1:
		return flashAttnEnabled
	case 2:
		// Pre-b12973 Janus wrote 2 for "off" into the struct (not llama's enum).
		return flashAttnDisabled
	default:
		return flashAttnAuto
	}
}

func patchFlashAttn(p *bridge.LlamaContextParams, mode uint32) {
	b := (*[bridge.LlamaContextParamsSize]byte)(unsafe.Pointer(p))
	binary.LittleEndian.PutUint32(b[ctxOffFlashAttn:], mode)
}

func patchKVTypes(p *bridge.LlamaContextParams, typeK, typeV int32) {
	b := (*[bridge.LlamaContextParamsSize]byte)(unsafe.Pointer(p))
	if typeK >= 0 {
		binary.LittleEndian.PutUint32(b[ctxOffTypeK:], uint32(typeK))
	}
	if typeV >= 0 {
		binary.LittleEndian.PutUint32(b[ctxOffTypeV:], uint32(typeV))
	}
}

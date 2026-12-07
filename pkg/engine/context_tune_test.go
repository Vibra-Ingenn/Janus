package engine

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"janus/pkg/bridge"
)

func TestApplyContextTune_profile_without_kv_leaves_buffer(t *testing.T) {
	dir := t.TempDir()
	orig, _ := os.Getwd()
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })

	model := filepath.Join(dir, "bench.gguf")
	doc := map[string]any{
		"profiles": map[string]any{
			model: map[string]any{
				"gpu_layers": -1,
				"ctx_size":   16384,
			},
		},
	}
	raw, _ := json.Marshal(doc)
	if err := os.MkdirAll("data", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("data/model-settings.json", raw, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("JANUS_KV_TYPE_K", "")
	t.Setenv("JANUS_KV_TYPE_V", "")
	t.Setenv("JANUS_FLASH_ATTN", "")

	p := bridge.DefaultContextParams(16384, 4)
	patchKVTypes(&p, 1, 1)
	patchFlashAttn(&p, flashAttnAuto)

	applyContextTune(&p, model)

	b := (*[bridge.LlamaContextParamsSize]byte)(unsafe.Pointer(&p))
	tk := binary.LittleEndian.Uint32(b[ctxOffTypeK:])
	tv := binary.LittleEndian.Uint32(b[ctxOffTypeV:])
	fa := binary.LittleEndian.Uint32(b[ctxOffFlashAttn:])
	if tk != 1 || tv != 1 {
		t.Fatalf("KV types changed to %d/%d, want f16 1/1", tk, tv)
	}
	if fa != flashAttnAuto {
		t.Fatalf("flash_attn changed to %d, want auto %d", fa, flashAttnAuto)
	}
}

func TestFlashAttnSettingToStruct_env_style(t *testing.T) {
	if flashAttnSettingToStruct(0) != flashAttnDisabled {
		t.Fatal("0 should map to disabled")
	}
	if flashAttnSettingToStruct(1) != flashAttnEnabled {
		t.Fatal("1 should map to enabled")
	}
	if flashAttnSettingToStruct(2) != flashAttnDisabled {
		t.Fatal("legacy 2 should map to disabled")
	}
}

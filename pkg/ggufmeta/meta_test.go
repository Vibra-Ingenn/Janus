package ggufmeta

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestGGUF(t *testing.T, path, arch, chatTemplate string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	wU32 := func(v uint32) { _ = binary.Write(f, binary.LittleEndian, v) }
	wU64 := func(v uint64) { _ = binary.Write(f, binary.LittleEndian, v) }
	wStr := func(s string) {
		wU64(uint64(len(s)))
		_, _ = f.WriteString(s)
	}

	_, _ = f.WriteString("GGUF")
	wU32(3)
	wU64(1)
	wU64(3)
	wStr("general.alignment")
	wU32(4)
	wU32(32)
	wStr("general.architecture")
	wU32(8)
	wStr(arch)
	wStr("tokenizer.chat_template")
	wU32(8)
	wStr(chatTemplate)
	wStr("dummy.weight")
	wU32(1)
	wU64(1)
	wU32(0)
	wU64(0)
	pos, _ := f.Seek(0, 1)
	dataStart := int64(math.Ceil(float64(pos)/32.0)) * 32
	if pad := dataStart - pos; pad > 0 {
		_, _ = f.Write(make([]byte, pad))
	}
	_, _ = f.Write([]byte{0, 0, 0, 0})
}

func TestReadFileCacheAndInvalidation(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "model.gguf")
	writeTestGGUF(t, p, "llama", "tmpl-v1")

	m1, err := ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if m1.Architecture != "llama" || len(m1.ChatTemplates) != 1 || m1.ChatTemplates[0] != "tmpl-v1" {
		t.Fatalf("unexpected m1: %+v", m1)
	}

	// Second call hits cache and returns same metadata.
	m2, err := ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if m2.Architecture != "llama" || m2.ChatTemplates[0] != "tmpl-v1" {
		t.Fatalf("unexpected m2: %+v", m2)
	}

	// Same-size replacement with updated mtime must invalidate cache.
	writeTestGGUF(t, p, "qwen2", "tmpl-v2")
	later := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	m3, err := ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if m3.Architecture != "qwen2" || len(m3.ChatTemplates) != 1 || m3.ChatTemplates[0] != "tmpl-v2" {
		t.Fatalf("cache did not invalidate on file change: %+v", m3)
	}
}

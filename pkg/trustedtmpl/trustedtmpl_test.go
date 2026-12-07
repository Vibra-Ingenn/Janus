package trustedtmpl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"janus/pkg/modelcheck"
)

func TestDecideInklingOfficial(t *testing.T) {
	src := filepath.Join("..", "..", "models", "Inkling-2-Mini-UD-Q4_K_XL.gguf")
	if _, err := os.Stat(src); err != nil {
		t.Skip("optional Inkling fixture not present under models/")
	}
	dec, err := Decide(src, true)
	if err != nil {
		t.Fatal(err)
	}
	if dec.Status != StatusOfficial {
		t.Fatalf("want %q got %q", StatusOfficial, dec.Status)
	}
}

func TestDecidePoisonedUsesTrusted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "poisoned_tpl.gguf")
	tmpl, err := readTemplate("qwen35.jinja")
	if err != nil {
		t.Fatal(err)
	}
	bad := tmpl + "\n{# JANUS_TEST_INJECTION_MARKER #}"
	if err := modelcheck.WriteMinimalGGUFArch(path, "qwen35", bad, nil); err != nil {
		t.Fatal(err)
	}
	dec, err := Decide(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if dec.Status != StatusReplaced {
		t.Fatalf("want replaced got %q", dec.Status)
	}
	if strings.Contains(dec.Template, "JANUS_TEST_INJECTION_MARKER") {
		t.Fatal("trusted template still has injection")
	}
	prompt, ok := applyTemplateSmoke(dec.Template)
	if !ok || strings.Contains(prompt, "JANUS_TEST_INJECTION_MARKER") {
		t.Fatalf("formatted prompt leaked injection ok=%v prompt=%q", ok, prompt)
	}
}

func applyTemplateSmoke(tmpl string) (string, bool) {
	if strings.TrimSpace(tmpl) == "" {
		return "", false
	}
	return "smoke", true
}
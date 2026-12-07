package discover

import (
	"os"
	"path/filepath"
	"testing"

	"janus/pkg/modelcheck"
)

func TestLookupLocalGGUFPath(t *testing.T) {
	root := t.TempDir()
	modelsDir := filepath.Join(root, "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	vibra := filepath.Join(modelsDir, "Vibra-Llama-3B-Instruct-V3-Q4_K_M.gguf")
	gemma := filepath.Join(modelsDir, "gemma-4-12b-it-uncensored-Q6_K.gguf")
	for _, p := range []string{vibra, gemma} {
		if err := modelcheck.WriteMinimalGGUF(p, "{{ bos_token }}", nil); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, 52<<20); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("JANUS_INSTALL_ROOT", root)
	t.Setenv("JANUS_HF_DOWNLOAD_DIR", modelsDir)
	t.Setenv("JANUS_MODEL_SEARCH_PATHS", modelsDir)
	t.Setenv("JANUS_SCAN_USER_PATHS", "0")

	got, ok := LookupLocalGGUFPath("Vibra-Llama-3B-Instruct-V3-Q4_K_M")
	if !ok || filepath.Clean(got) != filepath.Clean(vibra) {
		t.Fatalf("lookup vibra: ok=%v path=%q want %q", ok, got, vibra)
	}
	got, ok = LookupLocalGGUFPath(vibra)
	if !ok || filepath.Clean(got) != filepath.Clean(vibra) {
		t.Fatalf("lookup by path: ok=%v path=%q", ok, got)
	}
	if _, ok := LookupLocalGGUFPath("no-such-model"); ok {
		t.Fatal("expected miss for unknown name")
	}
}
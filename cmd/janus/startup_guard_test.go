package main

import (
	"os"
	"path/filepath"
	"testing"

	"janus/pkg/modelcheck"
)

// Claude's review 12-01: a blocked model set as the startup model must not load.
func TestStartupGuardBlocksBadModel(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.gguf")
	tail := make([]byte, 100)
	for i := range tail {
		tail[i] = 0x4D
	}
	if err := modelcheck.WriteMinimalGGUF(bad, "", tail); err != nil {
		t.Fatal(err)
	}
	good := filepath.Join(dir, "good.gguf")
	if err := modelcheck.WriteMinimalGGUF(good, "", nil); err != nil {
		t.Fatal(err)
	}

	t.Setenv("JANUS_DEFER_MODEL_LOAD", "0")
	t.Setenv("JANUS_MODEL_PATH", good)
	if guardStartupModel("vulkan") {
		t.Fatal("clean model was stopped")
	}
	if os.Getenv("JANUS_MODEL_PATH") != good {
		t.Fatal("clean model path was changed")
	}

	t.Setenv("JANUS_MODEL_PATH", bad)
	if !guardStartupModel("vulkan") {
		t.Fatal("blocked model was allowed to load at startup")
	}
	if os.Getenv("JANUS_MODEL_PATH") != "" || os.Getenv("JANUS_DEFER_MODEL_LOAD") != "1" {
		t.Fatalf("after block: JANUS_MODEL_PATH=%q JANUS_DEFER_MODEL_LOAD=%q", os.Getenv("JANUS_MODEL_PATH"), os.Getenv("JANUS_DEFER_MODEL_LOAD"))
	}
}

package gguftrim

import (
	"os"
	"path/filepath"
	"testing"

	"janus/pkg/modelcheck"
)

func TestTrim20KBTail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tail.gguf")
	tail := make([]byte, 20<<10)
	for i := range tail {
		tail[i] = 0xAB
	}
	if err := modelcheck.WriteMinimalGGUF(path, "ok", tail); err != nil {
		t.Fatal(err)
	}
	before, _, err := TensorRegionHash(path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := TrimFile(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.TrimmedBytes != int64(len(tail)) {
		t.Fatalf("trimmed %d want %d", res.TrimmedBytes, len(tail))
	}
	after, _, err := TensorRegionHash(path)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatalf("tensor hash changed")
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if res.TensorHash != before {
		t.Fatalf("result hash mismatch")
	}
	if !res.Quarantined {
		t.Fatal("expected quarantine copy for non-zero tail")
	}
	_ = st
}
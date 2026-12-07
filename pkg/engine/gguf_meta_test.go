package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGGUFBlockCount_realFile(t *testing.T) {
	path := filepath.Join("..", "..", "models", "custom", "Llama-3.1-8B-Lexi-Uncensored_V2_Q8.gguf")
	if _, err := os.Stat(path); err != nil {
		path = filepath.Join("..", "..", "models", "Llama-3.1-8B-Lexi-Uncensored_V2_Q8.gguf")
	}
	if _, err := os.Stat(path); err != nil {
		t.Skip("model file not present")
	}
	n, err := GGUFBlockCount(path)
	if err != nil {
		t.Fatal(err)
	}
	if n < 16 || n > 128 {
		t.Fatalf("unexpected block_count %d", n)
	}
}

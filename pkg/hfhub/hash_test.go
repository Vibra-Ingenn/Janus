package hfhub

import (
	"context"
	"crypto/sha256"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHashMismatchQuarantines(t *testing.T) {
	content := []byte(strings.Repeat("gguf-bytes-", 500))
	wrong := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/org/Tiny-GGUF/resolve/main/") {
			http.ServeContent(w, r, "x.gguf", time.Time{}, strings.NewReader(string(content)))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	old := BaseURL
	BaseURL = srv.URL
	t.Cleanup(func() { BaseURL = old })

	dir := t.TempDir()
	m := NewManager()
	f := File{
		Name: "Tiny-Q4_K_M.gguf", Size: int64(len(content)), Parts: []string{"Tiny-Q4_K_M.gguf"},
		PartSHA256: []string{wrong},
	}
	job, err := m.Start("org/Tiny-GGUF", f, dir)
	if err != nil {
		t.Fatal(err)
	}
	j := waitState(t, m, job.ID, "failed")
	if !strings.Contains(j.Error, "Hash does not match") {
		t.Fatalf("error %q", j.Error)
	}
	dest := filepath.Join(dir, "Tiny-Q4_K_M.gguf")
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("bad file should not be in models dir")
	}
	q := filepath.Join(dir, "_quarantine", "Tiny-Q4_K_M.gguf.part")
	if _, err := os.Stat(q); err != nil {
		t.Fatalf("expected quarantine part at %s", q)
	}
	_ = sha256.Sum256(content)
	_ = context.Background()
}
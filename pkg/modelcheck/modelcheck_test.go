package modelcheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerdictsOnFixtures(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name     string
		template string
		tail     []byte
		want     Verdict
	}{
		{"clean", "", nil, VerdictClean},
		{"template_iwr", "Use Invoke-WebRequest here", nil, VerdictBlocked},
		{"tail_nonzero", "", bytesRepeat(0xAB, 20<<10), VerdictBlocked},
		{"tail_zeros", "", make([]byte, 20<<10), VerdictClean},
		// Claude's review 12-01: a tiny payload under 4 KB, and "zeros first, program after" past 64 MB, must both be caught.
		{"tail_tiny_nonzero", "", bytesRepeat(0x4D, 100), VerdictBlocked},
		{"tail_zeros_then_payload", "", append(make([]byte, 65<<20), bytesRepeat(0x5A, 1024)...), VerdictBlocked},
	}
	for _, c := range cases {
		p := filepath.Join(dir, c.name+".gguf")
		if err := WriteMinimalGGUF(p, c.template, c.tail); err != nil {
			t.Fatal(err)
		}
		got := CheckFile(p)
		if got.Verdict != c.want {
			t.Fatalf("%s: verdict %q want %q detail=%q err=%q extra=%d", c.name, got.Verdict, c.want, got.Detail, got.Err, got.ExtraBytesAfter)
		}
	}
}

func bytesRepeat(b byte, n int) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}

func TestMinimalFileLayout(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.gguf")
	if err := WriteMinimalGGUF(p, "", nil); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(p)
	t.Logf("minimal size=%d", st.Size())
	r := CheckFile(p)
	t.Logf("result %+v", r)
	if r.Err != "" {
		t.Fatalf("parse err: %s", r.Err)
	}
}

func TestLookHTTP(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "http.gguf")
	if err := WriteMinimalGGUF(p, "See https://example.com for info", nil); err != nil {
		t.Fatal(err)
	}
	got := CheckFile(p)
	if got.Verdict != VerdictLook {
		t.Fatalf("want look, got %q", got.Verdict)
	}
}

func TestRealModelsDir(t *testing.T) {
	root := filepath.Join("..", "..", "models")
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		t.Skip("models dir missing")
	}
	var files []string
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && d.IsDir() && strings.EqualFold(d.Name(), "_quarantine") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".gguf") {
			files = append(files, path)
		}
		return nil
	})
	if len(files) == 0 {
		t.Skip("no gguf in models")
	}
	blocked, look := 0, 0
	for _, f := range files {
		r := CheckFile(f)
		switch r.Verdict {
		case VerdictBlocked:
			blocked++
			t.Errorf("%s blocked: %s", filepath.Base(f), r.Detail)
		case VerdictLook:
			look++
		}
	}
	t.Logf("real models: %d files, blocked=%d look=%d", len(files), blocked, look)
	if blocked > 0 {
		t.Fatal("expected all real models clean or look only")
	}
}

func TestCacheInvalidatesWhenFileChanges(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "m.gguf")
	if err := WriteMinimalGGUF(p, "{{ bos_token }}", nil); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	r1 := store.CheckCached(p)
	if r1.Verdict != VerdictClean {
		t.Fatalf("initial verdict = %q, want clean", r1.Verdict)
	}
	if _, hit := store.Get(p); !hit {
		t.Fatal("expected cache hit on unchanged file")
	}
	// Rewrite with a malicious tail; size and mtime change -> cache must miss and re-check.
	if err := WriteMinimalGGUF(p, "{{ bos_token }}", bytesRepeat(0xAB, 64)); err != nil {
		t.Fatal(err)
	}
	if _, hit := store.Get(p); hit {
		t.Fatal("expected cache miss after file changed")
	}
	r2 := store.CheckCached(p)
	if r2.Verdict != VerdictBlocked {
		t.Fatalf("after edit verdict = %q, want blocked", r2.Verdict)
	}
}

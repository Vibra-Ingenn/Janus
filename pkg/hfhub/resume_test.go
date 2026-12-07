package hfhub

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func rangeHandler(t *testing.T, content []byte) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/resolve/main/") {
			http.NotFound(w, r)
			return
		}
		rng := r.Header.Get("Range")
		if rng == "" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(content)
			return
		}
		const pref = "bytes="
		if !strings.HasPrefix(rng, pref) {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		rest := strings.TrimPrefix(rng, pref)
		start, err := strconv.ParseInt(strings.TrimSuffix(rest, "-"), 10, 64)
		if err != nil || start < 0 || start >= int64(len(content)) {
			http.Error(w, "416", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Range", "bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(int64(len(content))-1, 10)+"/"+strconv.FormatInt(int64(len(content)), 10))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(content[start:])
	}))
}

func fullOnlyHandler(t *testing.T, content []byte) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/resolve/main/") {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(content)
	}))
}

func TestResumeFromOffsetRange(t *testing.T) {
	content := []byte(strings.Repeat("x", 50000))
	srv := rangeHandler(t, content)
	old := BaseURL
	BaseURL = srv.URL
	t.Cleanup(func() { BaseURL = old; srv.Close() })

	dir := t.TempDir()
	part := filepath.Join(dir, "Tiny-Q4_K_M.gguf.part")
	if err := os.WriteFile(part, content[:12000], 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	f := File{Name: "Tiny-Q4_K_M.gguf", Size: int64(len(content)), Parts: []string{"Tiny-Q4_K_M.gguf"}, partSizes: map[string]int64{"Tiny-Q4_K_M.gguf": int64(len(content))}}
	job, err := m.Start("org/Tiny-GGUF", f, dir)
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, m, job.ID, "done")
	want := filepath.Join(dir, "Tiny-Q4_K_M.gguf")
	got, err := os.ReadFile(want)
	if err != nil || string(got) != string(content) {
		t.Fatalf("file wrong: %v len=%d", err, len(got))
	}
	if st, err := os.Stat(part); err == nil {
		t.Fatalf(".part still present size=%d", st.Size())
	}
}

func TestPauseThenResumeAction(t *testing.T) {
	content := make([]byte, 1<<20)
	srv := rangeHandler(t, content)
	old := BaseURL
	BaseURL = srv.URL
	t.Cleanup(func() { BaseURL = old; srv.Close() })

	dir := t.TempDir()
	part := filepath.Join(dir, "Tiny-Q4_K_M.gguf.part")
	if err := os.WriteFile(part, content[:65536], 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	m.dl = &http.Client{Transport: &slowTransport{next: srv.Client().Transport, delay: 8 * time.Millisecond}}
	f := File{Name: "Tiny-Q4_K_M.gguf", Size: int64(len(content)), Parts: []string{"Tiny-Q4_K_M.gguf"}, partSizes: map[string]int64{"Tiny-Q4_K_M.gguf": int64(len(content))}}
	job, err := m.Start("org/Tiny-GGUF", f, dir)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	paused := false
	for time.Now().Before(deadline) {
		if m.Pause(job.ID) {
			paused = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !paused {
		t.Fatal("pause failed")
	}
	waitState(t, m, job.ID, "paused")
	mid, err := os.Stat(part)
	if err != nil || mid.Size() < 1000 {
		t.Fatalf("expected partial .part on disk, got %v", err)
	}
	resumed, err := m.Resume(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, m, resumed.ID, "done")
}

func TestResumeWithoutRangeRestartsCleanly(t *testing.T) {
	content := []byte(strings.Repeat("z", 30000))
	srv := fullOnlyHandler(t, content)
	old := BaseURL
	BaseURL = srv.URL
	t.Cleanup(func() { BaseURL = old; srv.Close() })

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Tiny-Q4_K_M.gguf.part"), content[:8000], 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager()
	f := File{Name: "Tiny-Q4_K_M.gguf", Size: int64(len(content)), Parts: []string{"Tiny-Q4_K_M.gguf"}, partSizes: map[string]int64{"Tiny-Q4_K_M.gguf": int64(len(content))}}
	job, err := m.Start("org/Tiny-GGUF", f, dir)
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, m, job.ID, "done")
	j := m.Jobs()[0]
	if j.Info == "" {
		t.Fatal("want info line about restarting when server ignores Range")
	}
}

type slowTransport struct {
	next  http.RoundTripper
	delay time.Duration
}

func (s *slowTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if s.next == nil {
		s.next = http.DefaultTransport
	}
	if s.delay > 0 && req.Method == http.MethodGet && strings.Contains(req.URL.Path, "/resolve/main/") {
		time.Sleep(s.delay)
	}
	return s.next.RoundTrip(req)
}

func TestSHA256RejectThenRestart(t *testing.T) {
	content := []byte(strings.Repeat("b", 20000))
	srv := rangeHandler(t, content)
	old := BaseURL
	BaseURL = srv.URL
	t.Cleanup(func() { BaseURL = old; srv.Close() })

	dir := t.TempDir()
	part := filepath.Join(dir, "Tiny-Q4_K_M.gguf.part")
	if err := os.WriteFile(part, content[:5000], 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	bad := hash[:len(hash)-2] + "ff"

	m := NewManager()
	f := File{
		Name:      "Tiny-Q4_K_M.gguf",
		Size:      int64(len(content)),
		Parts:     []string{"Tiny-Q4_K_M.gguf"},
		partSHA:   map[string]string{"Tiny-Q4_K_M.gguf": bad},
		partSizes: map[string]int64{"Tiny-Q4_K_M.gguf": int64(len(content))},
	}
	job, err := m.Start("org/Tiny-GGUF", f, dir)
	if err != nil {
		t.Fatal(err)
	}
	waitState(t, m, job.ID, "done")
	got, err := os.ReadFile(filepath.Join(dir, "Tiny-Q4_K_M.gguf"))
	if err != nil || string(got) != string(content) {
		t.Fatalf("want full file after bad checksum restart: %v", err)
	}
}
package modelcheck

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type cacheEntry struct {
	SizeBytes   int64    `json:"size_bytes"`
	ModUnix     int64    `json:"mod_unix"`
	ModUnixNano int64    `json:"mod_unix_nano,omitempty"`
	Verdict     Verdict  `json:"verdict"`
	Detail      string   `json:"detail,omitempty"`
	Words       []string `json:"words,omitempty"`
}

// Store keeps cached check results keyed by absolute path.
type Store struct {
	mu     sync.RWMutex
	path   string
	byPath map[string]cacheEntry
}

func cacheFile(modelsRoot string) string {
	return filepath.Join(modelsRoot, ".janus_model_checks.json")
}

// OpenStore loads or creates the cache next to models.
func OpenStore(modelsRoot string) (*Store, error) {
	s := &Store{
		path:   cacheFile(modelsRoot),
		byPath: map[string]cacheEntry{},
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	_ = json.Unmarshal(raw, &s.byPath)
	return s, nil
}

func (s *Store) Save() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	raw, err := json.MarshalIndent(s.byPath, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, raw, 0o644)
}

func fileIdentity(path string) (size int64, modSec int64, modNano int64, ok bool) {
	st, err := os.Stat(path)
	if err != nil {
		return 0, 0, 0, false
	}
	mt := st.ModTime()
	return st.Size(), mt.Unix(), mt.UnixNano(), true
}

// Get returns a cached result if size and mtime still match.
func (s *Store) Get(path string) (Result, bool) {
	key := strings.ToLower(filepath.Clean(path))
	size, modSec, modNano, ok := fileIdentity(path)
	if !ok {
		return Result{}, false
	}
	s.mu.RLock()
	e, hit := s.byPath[key]
	s.mu.RUnlock()
	if !hit || e.SizeBytes != size {
		return Result{}, false
	}
	if e.ModUnixNano != 0 {
		if e.ModUnixNano != modNano {
			return Result{}, false
		}
	} else if e.ModUnix != modSec {
		return Result{}, false
	}
	return Result{
		Verdict:      e.Verdict,
		Detail:       e.Detail,
		FlaggedWords: append([]string(nil), e.Words...),
	}, true
}

// Put records a check result.
func (s *Store) Put(path string, r Result) error {
	key := strings.ToLower(filepath.Clean(path))
	size, modSec, modNano, ok := fileIdentity(path)
	if !ok {
		return nil
	}
	s.mu.Lock()
	s.byPath[key] = cacheEntry{
		SizeBytes:   size,
		ModUnix:     modSec,
		ModUnixNano: modNano,
		Verdict:     r.Verdict,
		Detail:      r.Detail,
		Words:       append([]string(nil), r.FlaggedWords...),
	}
	s.mu.Unlock()
	return s.Save()
}

// CheckCached runs CheckFile unless a valid cache hit exists.
func (s *Store) CheckCached(path string) Result {
	if r, ok := s.Get(path); ok {
		return r
	}
	r := CheckFile(path)
	if r.Err == "" && !r.NotGGUF {
		_ = s.Put(path, r)
	}
	return r
}

// ScanDir checks every .gguf under dir (not _quarantine). Returns counts by verdict.
func (s *Store) ScanDir(dir string) (clean, look, blocked, skipped int) {
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if d != nil && d.IsDir() && strings.EqualFold(d.Name(), "_quarantine") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".gguf") {
			return nil
		}
		r := s.CheckCached(path)
		switch r.Verdict {
		case VerdictClean:
			clean++
		case VerdictLook:
			look++
		case VerdictBlocked:
			blocked++
		default:
			skipped++
		}
		return nil
	})
	return
}

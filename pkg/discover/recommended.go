package discover

import (
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"janus/pkg/hfhub"
)

//go:embed recommended.json
var embeddedRecommended []byte

// RecommendedEntry is one curated model for a task category.
type RecommendedEntry struct {
	Repo   string `json:"repo"`
	File   string `json:"file"`
	SizeGB float64 `json:"size_gb"`
	Why    string `json:"why"`
}

type recommendedFile struct {
	CheckedAt string                        `json:"checked_at"`
	Tasks     map[string][]RecommendedEntry `json:"tasks"`
}

// LoadRecommended reads embedded recommended.json, with optional override next to the exe or in pkg/discover.
func LoadRecommended() (recommendedFile, error) {
	var out recommendedFile
	var raw []byte
	if exe, err := os.Executable(); err == nil {
		if b, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "recommended.json")); err == nil {
			raw = b
		}
	}
	if raw == nil {
		if b, err := os.ReadFile(filepath.Join("pkg", "discover", "recommended.json")); err == nil {
			raw = b
		}
	}
	if raw == nil && len(embeddedRecommended) > 0 {
		raw = embeddedRecommended
	}
	if raw == nil {
		return out, os.ErrNotExist
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	if out.Tasks == nil {
		out.Tasks = map[string][]RecommendedEntry{}
	}
	return out, nil
}

// ValidatedPick returns live-checked entries for a task, sorted best fit first.
func ValidatedPick(ctx context.Context, task string, vramBytes int64) ([]map[string]any, error) {
	doc, err := LoadRecommended()
	if err != nil {
		return nil, err
	}
	key := strings.ToLower(strings.TrimSpace(task))
	list := doc.Tasks[key]
	if len(list) == 0 {
		return nil, nil
	}
	var out []map[string]any
	for _, e := range list {
		files, err := hfhub.Files(ctx, e.Repo, vramBytes)
		if err != nil {
			continue
		}
		var match *hfhub.File
		for i := range files {
			if strings.EqualFold(files[i].Name, e.File) {
				match = &files[i]
				break
			}
		}
		if match == nil {
			continue
		}
		out = append(out, map[string]any{
			"repo":        e.Repo,
			"file":        match.Name,
			"size_bytes":  match.Size,
			"fit":         match.Fit,
			"best":        match.Best,
			"why":         e.Why,
			"checked_at":  doc.CheckedAt,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		rank := func(fit string) int {
			switch fit {
			case "yes":
				return 0
			case "partly":
				return 1
			default:
				return 2
			}
		}
		return rank(out[i]["fit"].(string)) < rank(out[j]["fit"].(string))
	})
	return out, nil
}

// TouchCheckedAt updates checked_at in the embedded file (dev tooling only).
func TouchCheckedAt() string {
	return time.Now().Format("2006-01-02")
}

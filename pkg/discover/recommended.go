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
	"janus/pkg/singleton"
)

//go:embed recommended.json
var embeddedRecommended []byte

// RecommendedEntry is one curated model for a task category.
type RecommendedEntry struct {
	Repo   string  `json:"repo"`
	File   string  `json:"file"`
	SizeGB float64 `json:"size_gb"`
	Why    string  `json:"why"`
}

type recommendedFile struct {
	CheckedAt string                        `json:"checked_at"`
	Tasks     map[string][]RecommendedEntry `json:"tasks"`
}

// LoadRecommended reads embedded recommended.json, with optional overrides:
// next to the exe, the source tree, then the install root.
func LoadRecommended() (recommendedFile, error) {
	var out recommendedFile
	var paths []string
	if exe, err := os.Executable(); err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(exe), "recommended.json"))
	}
	paths = append(paths, filepath.Join("pkg", "discover", "recommended.json"))
	if root := singleton.InstallRoot(); root != "" {
		paths = append(paths, filepath.Join(root, "pkg", "discover", "recommended.json"))
	}
	var raw []byte
	for _, p := range paths {
		if b, err := os.ReadFile(p); err == nil {
			raw = b
			break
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

func entryFromCatalog(e RecommendedEntry, doc recommendedFile, vramBytes int64, offline bool) map[string]any {
	size := int64(e.SizeGB * 1024 * 1024 * 1024)
	row := map[string]any{
		"repo":       e.Repo,
		"file":       e.File,
		"size_bytes": size,
		"fit":        hfhub.Fit(size, vramBytes),
		"why":        e.Why,
		"checked_at": doc.CheckedAt,
	}
	if offline {
		row["offline_fallback"] = true
	}
	return row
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
			out = append(out, entryFromCatalog(e, doc, vramBytes, true))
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
			out = append(out, entryFromCatalog(e, doc, vramBytes, true))
			continue
		}
		out = append(out, map[string]any{
			"repo":       e.Repo,
			"file":       match.Name,
			"size_bytes": match.Size,
			"fit":        match.Fit,
			"best":       match.Best,
			"why":        e.Why,
			"checked_at": doc.CheckedAt,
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

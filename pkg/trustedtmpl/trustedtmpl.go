package trustedtmpl

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"janus/pkg/ggufmeta"
)

//go:embed index.json
var embeddedIndex []byte

//go:embed *.jinja
var embeddedJinja embed.FS

// Status labels for the UI (words, not colour alone).
const (
	StatusOfficial   = "Official template"
	StatusReplaced   = "Template replaced"
	StatusFileChecked = "own template not available — file's template checked"
	StatusNone       = ""
)

type indexEntry struct {
	Family           string `json:"family"`
	File             string `json:"file"`
	SourceURL        string `json:"source_url"`
	SHA256           string `json:"sha256"`
	Architecture     string `json:"architecture,omitempty"`
	FilenameContains string `json:"filename_contains,omitempty"`
}

type indexDoc struct {
	Entries []indexEntry `json:"entries"`
}

// Decision is what to use when loading a model.
type Decision struct {
	Template   string
	Status     string
	Tooltip    string
	Family     string
	FileSHA256 string
	LibSHA256  string
	UseFile    bool
}

var (
	loadOnce sync.Once
	doc      indexDoc
	byFamily map[string][]indexEntry
	loadErr  error
)

func ensureLoaded() error {
	loadOnce.Do(func() {
		raw := embeddedIndex
		if exe, err := os.Executable(); err == nil {
			disk := filepath.Join(filepath.Dir(exe), "templates", "index.json")
			if b, err := os.ReadFile(disk); err == nil && len(b) > 0 {
				raw = b
			}
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			loadErr = err
			return
		}
		byFamily = map[string][]indexEntry{}
		for _, e := range doc.Entries {
			byFamily[e.Family] = append(byFamily[e.Family], e)
		}
	})
	return loadErr
}

// Decide picks the chat template for path using GGUF metadata.
func Decide(path string, safetyClean bool) (Decision, error) {
	if err := ensureLoaded(); err != nil {
		return Decision{}, err
	}
	meta, err := ggufmeta.ReadFile(path)
	if err != nil {
		return Decision{}, err
	}
	fileTmpl := strings.Join(meta.ChatTemplates, "\n")
	fileHash := ""
	if fileTmpl != "" {
		sum := sha256.Sum256([]byte(fileTmpl))
		fileHash = hex.EncodeToString(sum[:])
	}

	family := familyKey(meta.Architecture, filepath.Base(path))
	entries := byFamily[family]
	if len(entries) == 0 {
		if fileTmpl == "" {
			return Decision{Status: StatusNone}, nil
		}
		if !safetyClean {
			return Decision{}, fmt.Errorf("no trusted template and file failed safety check")
		}
		return Decision{
			Template:   fileTmpl,
			Status:     StatusFileChecked,
			Tooltip:    "No trusted template on file for family " + family + ". Using the template inside the model after a full safety check.",
			Family:     family,
			FileSHA256: fileHash,
			UseFile:    true,
		}, nil
	}

	ent := entries[0]
	if len(entries) > 1 {
		low := strings.ToLower(filepath.Base(path))
		for _, e := range entries {
			if e.FilenameContains != "" && strings.Contains(low, strings.ToLower(e.FilenameContains)) {
				ent = e
				break
			}
		}
	}

	libTmpl, err := readTemplate(ent.File)
	if err != nil {
		return Decision{}, err
	}
	libSum := sha256.Sum256([]byte(libTmpl))
	libHash := hex.EncodeToString(libSum[:])
	if ent.SHA256 != "" && !strings.EqualFold(libHash, ent.SHA256) {
		return Decision{}, fmt.Errorf("trusted template %s sha mismatch (index %s, file %s)", ent.File, ent.SHA256, libHash)
	}

	if fileHash != "" && strings.EqualFold(fileHash, libHash) {
	return Decision{
		Template:   libTmpl,
		Status:     StatusOfficial,
			Tooltip:    "Matches the maker's template (" + ent.SourceURL + ").",
			Family:     family,
			FileSHA256: fileHash,
			LibSHA256:  libHash,
		}, nil
	}

	tip := "The template inside the file did not match the maker's copy. Janus is using the trusted template from " + ent.SourceURL + "."
	if fileHash == "" {
		tip = "This model had no template in the file. Janus is using the trusted template from " + ent.SourceURL + "."
	}
	return Decision{
		Template:   libTmpl,
		Status:     StatusReplaced,
		Tooltip:    tip,
		Family:     family,
		FileSHA256: fileHash,
		LibSHA256:  libHash,
	}, nil
}

func familyKey(arch, base string) string {
	switch arch {
	case "gemma4":
		if strings.Contains(strings.ToLower(base), "26b") {
			return "gemma4_26b"
		}
		return "gemma4_12b"
	case "llama":
		return "llama3"
	default:
		return arch
	}
}

func readTemplate(name string) (string, error) {
	if exe, err := os.Executable(); err == nil {
		disk := filepath.Join(filepath.Dir(exe), "templates", name)
		if b, err := os.ReadFile(disk); err == nil {
			return string(b), nil
		}
	}
	b, err := embeddedJinja.ReadFile(name)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// IndexEntries returns loaded index rows (for tests).
func IndexEntries() ([]indexEntry, error) {
	if err := ensureLoaded(); err != nil {
		return nil, err
	}
	return doc.Entries, nil
}
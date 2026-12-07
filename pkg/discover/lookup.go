package discover

import (
	"os"
	"path/filepath"
	"strings"

	"janus/pkg/routerconfig"
)

// LookupLocalGGUFPath maps a chat "model" id (stem, alias, or .gguf path) to an on-disk file.
func LookupLocalGGUFPath(ref string) (path string, ok bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" || routerconfig.IsGenericLocalRef(ref) {
		return "", false
	}
	if strings.HasSuffix(strings.ToLower(ref), ".gguf") {
		p := ref
		if !filepath.IsAbs(p) {
			if cwd, err := os.Getwd(); err == nil {
				p = filepath.Join(cwd, p)
			}
		}
		p = filepath.Clean(p)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, true
		}
	}
	for _, m := range ScanLocalGGUF() {
		if strings.EqualFold(m.Path, ref) {
			return m.Path, true
		}
		stem := strings.TrimSuffix(m.Name, ".gguf")
		if strings.EqualFold(m.Name, ref) || strings.EqualFold(stem, ref) || sameModelName(ref, m.Name) {
			return m.Path, true
		}
		for _, a := range m.Aliases {
			if sameModelName(ref, a) || strings.EqualFold(a, ref) {
				return m.Path, true
			}
		}
		if normalizeModelRef(stem) == normalizeModelRef(ref) {
			return m.Path, true
		}
	}
	return "", false
}

func normalizeModelRef(s string) string {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".gguf")
	return strings.NewReplacer(":", "-", "_", "-", " ", "-").Replace(s)
}
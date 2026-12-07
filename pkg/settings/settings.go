package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"janus/pkg/singleton"
)

const fileName = "janus_settings.json"

var (
	envMu             sync.RWMutex
	initialProcessEnv map[string]bool
	fileMu            sync.Mutex
)

func init() {
	RefreshInitialEnv()
}

// RefreshInitialEnv snapshots which KnownKeys are currently set (non-empty) in
// the process environment. Because pkg/settings initializes before main's
// .env loader, this captures external environment overrides accurately.
func RefreshInitialEnv() {
	m := make(map[string]bool)
	for _, k := range KnownKeys {
		if v, ok := os.LookupEnv(k); ok && strings.TrimSpace(v) != "" {
			m[k] = true
		}
	}
	envMu.Lock()
	initialProcessEnv = m
	envMu.Unlock()
}

// IsEnvOverridden reports whether key was set in the process environment
// before Janus loaded its config files and still has a non-empty env value.
func IsEnvOverridden(key string) bool {
	envMu.RLock()
	setAtStart := initialProcessEnv[key]
	envMu.RUnlock()
	if !setAtStart {
		return false
	}
	v, ok := os.LookupEnv(key)
	return ok && strings.TrimSpace(v) != ""
}

// EnvOverrides returns a map of KnownKeys currently pinned by the process environment.
func EnvOverrides() map[string]bool {
	out := make(map[string]bool)
	for _, k := range KnownKeys {
		if IsEnvOverridden(k) {
			out[k] = true
		}
	}
	return out
}

// File is the console settings document (env keys → string values).
type File struct {
	Values map[string]string `json:"values"`
}

// Known keys the console may read and write.
var KnownKeys = []string{
	"JANUS_MODEL_PATH",
	"JANUS_MODEL_SEARCH_PATHS",
	"JANUS_SCAN_USER_PATHS",
	"JANUS_PC_SCAN",
	"JANUS_PC_SCANNED_AT",
	"JANUS_DEFER_MODEL_LOAD",
	"JANUS_AUTO",
	"INFERENCE_BACKEND",
	"JANUS_GPU_LAYERS",
	"JANUS_VRAM_CEILING_MB",
	"JANUS_CTX_SIZE",
	"JANUS_PROMPT_FORMAT",
	"JANUS_THINK",
	"JANUS_MAX_TOKENS",
	"JANUS_REPEAT_PENALTY",
	"JANUS_REPEAT_LAST_N",
	"JANUS_LOCAL_ONLY",
	"JANUS_LIB_PATH",
	"JANUS_LLAMA_DLL_URL",
	"JANUS_LLAMA_DLL_SHA256",
	"OLLAMA_BASE_URL",
	"OLLAMA_MODEL",
	"OPENROUTER_API_KEY",
	"OPENROUTER_BASE_URL",
	"OPENROUTER_MODEL",
	"OPENAI_API_KEY",
	"OPENAI_BASE_URL",
	"OPENAI_MODEL",
	"ANTHROPIC_API_KEY",
	"ANTHROPIC_MODEL",
	"GEMINI_API_KEY",
	"HF_TOKEN",
	"JANUS_LISTEN_ADDR",
	"JANUS_BIND_LAN",
	"JANUS_NO_BROWSER",
	"JANUS_AUTH",
	"JANUS_ADMIN_PASSWORD",
	"JANUS_UPDATE_REPO",
	"JANUS_CHECK_UPDATES",
	"JANUS_REQUEST_LOG",
	"JANUS_MEASURE_SPEED",
	"JANUS_INSTALL_ROOT",
	"JANUS_PROMPT_CACHE",
	"JANUS_WARM_MODELS",
	"JANUS_N_UBATCH",
	"JANUS_KV_TYPE_K",
	"JANUS_KV_TYPE_V",
	"JANUS_SPECULATIVE",
	"JANUS_DRAFT_MODEL",
	"JANUS_THINKING_MAX_TOKENS",
	"JANUS_HF_DOWNLOAD_DIR",
}

func settingsPath() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		return filepath.Join(dir, fileName)
	}
	return filepath.Join(singleton.InstallRoot(), fileName)
}

// Path returns where settings are stored on disk.
func Path() string {
	return settingsPath()
}

// Load reads janus_settings.json if present.
func Load() (*File, error) {
	fileMu.Lock()
	defer fileMu.Unlock()
	return loadLocked()
}

func loadLocked() (*File, error) {
	path := settingsPath()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &File{Values: map[string]string{}}, nil
		}
		return nil, err
	}
	var f File
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	if f.Values == nil {
		f.Values = map[string]string{}
	}
	return &f, nil
}

// Save writes the file next to janus.exe.
func (f *File) Save() error {
	fileMu.Lock()
	defer fileMu.Unlock()
	return f.saveLocked()
}

func (f *File) saveLocked() error {
	if f.Values == nil {
		f.Values = map[string]string{}
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(settingsPath(), b, 0o644)
}

// Apply sets process environment from saved values. Keys already set in the
// process environment (your shell, a launcher, or CI) are never overwritten.
func (f *File) Apply() {
	if f == nil || f.Values == nil {
		return
	}
	for _, k := range KnownKeys {
		if _, already := os.LookupEnv(k); already {
			continue
		}
		v, ok := f.Values[k]
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		_ = os.Setenv(k, v)
	}
}

// Snapshot returns effective values for the console (process env wins over file; file wins over .env/unset).
func Snapshot() map[string]string {
	f, _ := Load()
	out := map[string]string{}
	for _, k := range KnownKeys {
		if IsEnvOverridden(k) {
			out[k] = strings.TrimSpace(os.Getenv(k))
			continue
		}
		if f != nil && f.Values != nil {
			if v := strings.TrimSpace(f.Values[k]); v != "" {
				out[k] = v
				continue
			}
		}
		out[k] = strings.TrimSpace(os.Getenv(k))
	}
	return out
}

// IsSecret reports whether a key holds a key, token or password that must
// never be sent back to the browser in full.
func IsSecret(k string) bool {
	k = strings.ToUpper(strings.TrimSpace(k))
	for _, suf := range []string{"_KEY", "_TOKEN", "_PASSWORD", "_SECRET"} {
		if strings.HasSuffix(k, suf) {
			return true
		}
	}
	return false
}

// Mask hides a secret. Long values keep their last 4 characters so the owner
// can tell which key is saved; short ones (passwords) show nothing of the value.
func Mask(v string) string {
	if v == "" {
		return ""
	}
	if len(v) >= 16 {
		return "••••" + v[len(v)-4:]
	}
	return "••••••••"
}

// SnapshotMasked is Snapshot with every secret value masked. Use it for
// anything that goes to a browser.
func SnapshotMasked() map[string]string {
	out := Snapshot()
	for k, v := range out {
		if IsSecret(k) {
			out[k] = Mask(v)
		}
	}
	return out
}

// MergePatch updates keys from the request body and saves.
// A secret sent back in its masked form (the page saving it unchanged) keeps
// the stored value.
func MergePatch(patch map[string]string) (*File, error) {
	fileMu.Lock()
	defer fileMu.Unlock()
	f, err := loadLocked()
	if err != nil {
		return nil, err
	}
	for k, v := range patch {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		allowed := false
		for _, known := range KnownKeys {
			if known == k {
				allowed = true
				break
			}
		}
		if !allowed {
			continue
		}
		v = strings.TrimSpace(v)
		if IsSecret(k) && strings.HasPrefix(v, "••••") {
			continue // masked value echoed back: keep what is stored
		}
		if v == "" {
			delete(f.Values, k)
			if !IsEnvOverridden(k) {
				_ = os.Unsetenv(k)
			}
		} else {
			f.Values[k] = v
			if !IsEnvOverridden(k) {
				_ = os.Setenv(k, v)
			}
		}
	}
	if err := f.saveLocked(); err != nil {
		return nil, err
	}
	f.Apply()
	return f, nil
}

// IntEnv reads an integer env var with default.
func IntEnv(key string, def int) int {
	s := strings.TrimSpace(os.Getenv(key))
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

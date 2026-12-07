package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ModelSettings is persisted when the user hot-swaps models in the UI.
type ModelSettings struct {
	ModelPath string `json:"model_path"`
	CtxSize   uint32 `json:"ctx_size,omitempty"`
	GpuLayers int    `json:"gpu_layers,omitempty"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// ModelProfile remembers load params and optional speed for one file.
type ModelProfile struct {
	GpuLayers       int     `json:"gpu_layers,omitempty"`
	CtxSize         uint32  `json:"ctx_size,omitempty"`
	BlockCount      int     `json:"block_count,omitempty"`
	SpeedTPS        float64 `json:"speed_tps,omitempty"`
	SpeedMeasuredAt string  `json:"speed_measured_at,omitempty"`
	SpeedGPU        string  `json:"speed_gpu,omitempty"`
	NUbatch         uint32  `json:"n_ubatch,omitempty"`
	KVTypeK         *int32  `json:"kv_type_k,omitempty"`
	KVTypeV         *int32  `json:"kv_type_v,omitempty"`
	FlashAttn       *int32  `json:"flash_attn,omitempty"`
	AutotuneNote    string  `json:"autotune_note,omitempty"`
	SpecSoloTPS     float64 `json:"spec_solo_tps,omitempty"`
	SpecDraftTPS    float64 `json:"spec_draft_tps,omitempty"`
	SpecDraftModel  string  `json:"spec_draft_model,omitempty"`
	SpecMeasuredAt  string  `json:"spec_measured_at,omitempty"`
}

type modelSettingsDoc struct {
	Active   ModelSettings           `json:"active,omitempty"`
	Profiles map[string]ModelProfile `json:"profiles,omitempty"`
}

const modelSettingsFile = "data/model-settings.json"

var modelSettingsMu sync.Mutex

func modelSettingsPath() string {
	return filepath.Join(".", modelSettingsFile)
}

func readDocLocked() modelSettingsDoc {
	data, err := os.ReadFile(modelSettingsPath())
	if err != nil {
		return modelSettingsDoc{Profiles: map[string]ModelProfile{}}
	}
	var doc modelSettingsDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		var legacy ModelSettings
		if json.Unmarshal(data, &legacy) == nil && legacy.ModelPath != "" {
			return modelSettingsDoc{Active: legacy, Profiles: map[string]ModelProfile{}}
		}
		return modelSettingsDoc{Profiles: map[string]ModelProfile{}}
	}
	if doc.Profiles == nil {
		doc.Profiles = map[string]ModelProfile{}
	}
	if doc.Active.ModelPath == "" {
		var legacy ModelSettings
		if json.Unmarshal(data, &legacy) == nil && legacy.ModelPath != "" {
			doc.Active = legacy
		}
	}
	return doc
}

func writeDocLocked(doc modelSettingsDoc) error {
	if err := os.MkdirAll(filepath.Dir(modelSettingsPath()), 0o755); err != nil {
		return err
	}
	if doc.Profiles == nil {
		doc.Profiles = map[string]ModelProfile{}
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(modelSettingsPath(), data, 0o644)
}

func withDoc(fn func(*modelSettingsDoc) error) error {
	modelSettingsMu.Lock()
	defer modelSettingsMu.Unlock()
	doc := readDocLocked()
	if err := fn(&doc); err != nil {
		return err
	}
	return writeDocLocked(doc)
}

// LoadModelSettings reads the last UI-selected model (empty struct if missing).
func LoadModelSettings() ModelSettings {
	modelSettingsMu.Lock()
	defer modelSettingsMu.Unlock()
	return readDocLocked().Active
}

// SaveModelSettings writes the active model choice so restarts and the UI agree.
func SaveModelSettings(s ModelSettings) error {
	return withDoc(func(doc *modelSettingsDoc) error {
		doc.Active = s
		return nil
	})
}

// ProfileForPath returns saved load params for a resolved model path.
func ProfileForPath(resolvedPath string) (ModelProfile, bool) {
	modelSettingsMu.Lock()
	defer modelSettingsMu.Unlock()
	p, ok := readDocLocked().Profiles[resolvedPath]
	return p, ok
}

// SaveProfileForPath stores load params and optional speed for a model file.
func SaveProfileForPath(resolvedPath string, p ModelProfile) error {
	return withDoc(func(doc *modelSettingsDoc) error {
		if doc.Profiles == nil {
			doc.Profiles = map[string]ModelProfile{}
		}
		doc.Profiles[resolvedPath] = p
		return nil
	})
}

// ListProfiles returns all saved profiles (for My Models UI).
func ListProfiles() map[string]ModelProfile {
	modelSettingsMu.Lock()
	defer modelSettingsMu.Unlock()
	doc := readDocLocked()
	out := make(map[string]ModelProfile, len(doc.Profiles))
	for k, v := range doc.Profiles {
		out[k] = v
	}
	return out
}

// TouchProfileSpeed updates speed fields for a path.
func TouchProfileSpeed(resolvedPath string, tps float64, gpuName string) error {
	return withDoc(func(doc *modelSettingsDoc) error {
		if doc.Profiles == nil {
			doc.Profiles = map[string]ModelProfile{}
		}
		p := doc.Profiles[resolvedPath]
		p.SpeedTPS = tps
		p.SpeedMeasuredAt = time.Now().UTC().Format(time.RFC3339)
		p.SpeedGPU = gpuName
		doc.Profiles[resolvedPath] = p
		return nil
	})
}

// TouchProfileSpecSpeed records measured speculative decoding solo vs draft tok/s.
func TouchProfileSpecSpeed(resolvedPath, draftPath string, soloTPS, draftTPS float64) error {
	return withDoc(func(doc *modelSettingsDoc) error {
		if doc.Profiles == nil {
			doc.Profiles = map[string]ModelProfile{}
		}
		p := doc.Profiles[resolvedPath]
		p.SpecSoloTPS = soloTPS
		p.SpecDraftTPS = draftTPS
		p.SpecDraftModel = draftPath
		p.SpecMeasuredAt = time.Now().UTC().Format(time.RFC3339)
		doc.Profiles[resolvedPath] = p
		return nil
	})
}

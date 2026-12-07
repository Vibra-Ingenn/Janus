package main

import (
	"fmt"
	"strings"

	"janus/pkg/engine"
	"janus/pkg/gguftrim"
	"janus/pkg/trustedtmpl"
)

func templateDecisionForPath(path string) (trustedtmpl.Decision, bool, error) {
	st, _ := safetyForPath(path)
	return templateDecisionWithSafety(path, st)
}

func templateDecisionWithSafety(path, safetyStatus string) (trustedtmpl.Decision, bool, error) {
	clean := safetyStatus == "checked" || safetyStatus == "look"
	dec, err := trustedtmpl.Decide(path, clean)
	if err != nil {
		return dec, clean, err
	}
	return dec, clean, nil
}

func trustedTemplateDecision(path string) (tmpl, status, note string, ok bool) {
	dec, clean, err := templateDecisionForPath(path)
	if err != nil {
		return "", "", "", false
	}
	if dec.Status == trustedtmpl.StatusFileChecked && !dec.UseFile && dec.Template == "" {
		return "", "", "", false
	}
	if dec.Status == trustedtmpl.StatusFileChecked && !clean {
		return "", "", "", false
	}
	return dec.Template, dec.Status, dec.Tooltip, true
}

func applyTemplateBeforeLoad(provider interface{}, path string) error {
	dec, clean, err := templateDecisionForPath(path)
	if err != nil {
		return err
	}
	if dec.Status == trustedtmpl.StatusFileChecked && !dec.UseFile && dec.Template == "" {
		return fmt.Errorf("won't load — no trusted template and the file did not pass a full safety check")
	}
	if dec.Status == trustedtmpl.StatusFileChecked && !clean {
		return fmt.Errorf("won't load — no trusted template for this family")
	}
	type setter interface {
		SetTrustedChatTemplate(tmpl, status, note string)
		ClearPendingChatTemplate()
	}
	if s, ok := provider.(setter); ok {
		if dec.Template != "" {
			s.SetTrustedChatTemplate(dec.Template, dec.Status, dec.Tooltip)
		} else {
			s.ClearPendingChatTemplate()
		}
	}
	return nil
}

func cleanLocalModel(path string) (map[string]any, error) {
	root := modelsRootForChecks()
	trim, err := gguftrim.TrimFile(path, root)
	if err != nil {
		return nil, err
	}
	store, _ := modelCheckStore(root)
	if store != nil {
		_ = store.Put(path, store.CheckCached(path))
	}
	out := map[string]any{
		"ok":            true,
		"path":          path,
		"trimmed_bytes": trim.TrimmedBytes,
		"tensor_sha256": trim.TensorHash,
		"quarantined":   trim.Quarantined,
	}
	if trim.QuarantinePath != "" {
		out["quarantine_path"] = trim.QuarantinePath
	}
	return out, nil
}

func templateFieldsForList(path string) (status, note string) {
	st, _ := safetyForPath(path)
	return templateFieldsForListWithSafety(path, st)
}

func templateFieldsForListWithSafety(path, safetyStatus string) (status, note string) {
	dec, clean, err := templateDecisionWithSafety(path, safetyStatus)
	if err != nil || dec.Status == "" {
		return "", ""
	}
	if dec.Status == trustedtmpl.StatusFileChecked && !clean {
		return "", ""
	}
	return dec.Status, dec.Tooltip
}

func providerTemplateStatus(provider interface{}) (status, note string) {
	type reader interface {
		TemplateStatus() (string, string)
	}
	if r, ok := provider.(reader); ok {
		return r.TemplateStatus()
	}
	return "", ""
}

// ActiveModelTemplateLabel combines loaded-model status when this path is active.
func activeTemplateLabel(provider interface{}, modelPath string) (status, note string) {
	if provider == nil {
		return "", ""
	}
	type amp interface {
		ActiveModelPath() string
	}
	ap, ok := provider.(amp)
	if !ok {
		return "", ""
	}
	active := strings.TrimSpace(ap.ActiveModelPath())
	if active == "" || !engine.PathsEquivalent(active, modelPath) {
		return "", ""
	}
	return providerTemplateStatus(provider)
}
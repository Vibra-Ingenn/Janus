package main

import (
	"net/http"
	"path/filepath"
	"strings"

	"janus/pkg/config"
)

type janusFix struct {
	Label  string `json:"label"`
	Action string `json:"action"`
	Detail string `json:"detail,omitempty"`
}

func writeAPIError(w http.ResponseWriter, status int, message string, fix *janusFix) {
	body := map[string]any{"error": message}
	if fix != nil {
		body["janus_fix"] = fix
	}
	write_json(w, status, body)
}

func writeLocalModelLoadError(w http.ResponseWriter, err error) {
	msg := err.Error()
	fix := (*janusFix)(nil)
	lower := strings.ToLower(msg)
	if strings.Contains(lower, "start-up check") ||
		strings.Contains(lower, "corrupt") || strings.Contains(lower, "wrong format") {
		fix = &janusFix{Label: "Pick another model", Action: "scan_models", Detail: msg}
	} else if strings.Contains(lower, "out of memory") || strings.Contains(lower, "graphics memory ran out") {
		fix = &janusFix{Label: "Show smaller versions", Action: "discover_smaller", Detail: msg}
	}
	writeAPIError(w, http.StatusInternalServerError, msg, fix)
}

func writeNoModelLoaded(w http.ResponseWriter) {
	last := lastUsedModelLabel()
	label := "Load last model"
	detail := ""
	if last != "" {
		label = "Load " + last
		detail = last
	}
	writeAPIError(w, http.StatusServiceUnavailable, "No model is loaded.", &janusFix{
		Label:  label,
		Action: "load_last_model",
		Detail: detail,
	})
}

func lastUsedModelLabel() string {
	s := strings.TrimSpace(config.LoadModelSettings().ModelPath)
	if s == "" {
		return ""
	}
	base := filepath.Base(s)
	base = strings.TrimSuffix(base, ".gguf")
	return base
}

func writeMissingModelFile(w http.ResponseWriter, name string) {
	writeAPIError(w, http.StatusNotFound, "Can't find "+name+". It may have been moved.", &janusFix{
		Label:  "Scan for models again",
		Action: "scan_models",
	})
}

func writeCloudKeyMissing(w http.ResponseWriter, service string) {
	writeAPIError(w, http.StatusBadGateway, "No key for "+service+" yet.", &janusFix{
		Label:  "Add key in Settings",
		Action: "open_settings_keys",
	})
}

func writeCloudKeyRejected(w http.ResponseWriter, service string) {
	writeAPIError(w, http.StatusBadGateway, service+" said the key is wrong.", &janusFix{
		Label:  "Check key in Settings",
		Action: "open_settings_keys",
	})
}

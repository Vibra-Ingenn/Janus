package main

import (
	"fmt"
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

func janusFixForLocalLoad(err error) *janusFix {
	if err == nil {
		return nil
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "start-up check") ||
		strings.Contains(lower, "corrupt") || strings.Contains(lower, "wrong format") {
		return &janusFix{Label: "Pick another model", Action: "scan_models", Detail: err.Error()}
	}
	if strings.Contains(lower, "null") || strings.Contains(lower, "vram") ||
		strings.Contains(lower, "out of memory") || strings.Contains(lower, "too big") ||
		strings.Contains(lower, "graphics memory ran out") {
		return &janusFix{Label: "Show smaller versions", Action: "discover_smaller", Detail: err.Error()}
	}
	return nil
}

func writeLocalModelLoadError(w http.ResponseWriter, err error) {
	msg := err.Error()
	writeAPIError(w, http.StatusInternalServerError, msg, janusFixForLocalLoad(err))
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

func writeDownloadStopped(w http.ResponseWriter, pct int) {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	msg := fmt.Sprintf("The download stopped at %d%%.", pct)
	writeAPIError(w, http.StatusBadGateway, msg, &janusFix{
		Label:  "Resume",
		Action: "resume_download",
	})
}

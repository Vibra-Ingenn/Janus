package main

import (
	"net/http"
	"os"
	"strconv"
	"strings"

	"janus/pkg/discover"
	"janus/pkg/engine"
)

func (r *router) handle_models_recommended(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	task := strings.TrimSpace(req.URL.Query().Get("task"))
	if task == "" {
		write_json(w, http.StatusBadRequest, map[string]any{"error": "task required (chat, writing, coding, reading)"})
		return
	}
	vram := engine.VRAMCeilingBytesFromEnv()
	picks, err := discover.ValidatedPick(req.Context(), task, vram)
	if err != nil {
		write_json(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	local := discover.ScanLocalGGUF()
	byName := map[string]string{}
	for _, m := range local {
		byName[strings.ToLower(m.Name)] = m.Path
	}
	offline := false
	for _, p := range picks {
		name, _ := p["file"].(string)
		if path, ok := byName[strings.ToLower(name)]; ok {
			p["local_path"] = path
		}
		if v, _ := p["offline_fallback"].(bool); v {
			offline = true
		}
	}
	write_json(w, http.StatusOK, map[string]any{"task": task, "picks": picks, "offline_fallback": offline})
}

func measureSpeedAfterLoadEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("JANUS_MEASURE_SPEED")))
	if v == "0" || v == "false" || v == "no" {
		return false
	}
	return true
}

func requestLogEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("JANUS_REQUEST_LOG")))
	if v == "0" || v == "false" || v == "no" {
		return false
	}
	return true
}

func updatesCheckEnabled() bool {
	if localOnlyEnabled() {
		return false
	}
	v := strings.ToLower(strings.TrimSpace(os.Getenv("JANUS_CHECK_UPDATES")))
	if v == "0" || v == "false" || v == "no" {
		return false
	}
	return true
}

func localOnlyEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("JANUS_LOCAL_ONLY")))
	return v == "1" || v == "true" || v == "yes"
}

func envInt(key string, def int) int {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

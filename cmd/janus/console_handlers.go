package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"janus/pkg/auth"
	"janus/pkg/registry"
	"janus/pkg/reqlog"
	"janus/pkg/settings"
)

func (r *router) handle_config_settings(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		total, cloud, allLocal := reqlog.TodaySummary()
		write_json(w, http.StatusOK, map[string]any{
			"path":                 settings.Path(),
			"values":               settings.SnapshotMasked(),
			"env_set":              settings.EnvOverrides(),
			"default_download_dir": defaultHubModelsDir(),
			"keys":                 settings.KnownKeys,
			"listen":               janus_listen_addr(),
			"api_base":             "http://" + janus_listen_addr() + "/v1",
			"request_log_summary": map[string]any{
				"total_today": total,
				"cloud":       cloud,
				"all_local":   allLocal,
				"local_only":  localOnlyEnabled(),
			},
		})
	case http.MethodPost:
		var body struct {
			Values map[string]string `json:"values"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			write_json(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		if _, err := settings.MergePatch(body.Values); err != nil {
			write_json(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if v, ok := body.Values["JANUS_REQUEST_LOG"]; ok {
			reqlog.SetDiskEnabled(!(strings.EqualFold(v, "0") || strings.EqualFold(v, "false") || strings.EqualFold(v, "no")))
		}
		_, hasSpec := body.Values["JANUS_SPECULATIVE"]
		_, hasDraft := body.Values["JANUS_DRAFT_MODEL"]
		if hasSpec || hasDraft {
			if sp, ok := r.provider.(interface{ SyncDraftModel() error }); ok {
				if err := sp.SyncDraftModel(); err != nil {
					log.Printf("janus: speculative draft sync: %v", err)
				}
			}
		}
		write_json(w, http.StatusOK, map[string]any{
			"ok":      true,
			"values":  settings.SnapshotMasked(),
			"env_set": settings.EnvOverrides(),
		})
	default:
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (r *router) handle_request_log(w http.ResponseWriter, req *http.Request) {
	switch req.Method {
	case http.MethodGet:
		total, cloud, allLocal := reqlog.TodaySummary()
		write_json(w, http.StatusOK, map[string]any{
			"entries": reqlog.List(),
			"paused":  reqlog.Paused(),
			"disk":    reqlog.DiskEnabled(),
			"summary": map[string]any{
				"total_today": total,
				"cloud":       cloud,
				"all_local":   allLocal,
				"local_only":  localOnlyEnabled(),
			},
		})
	case http.MethodDelete:
		reqlog.Clear()
		write_json(w, http.StatusOK, map[string]any{"ok": true})
	case http.MethodPost:
		var body struct {
			Paused *bool `json:"paused"`
		}
		_ = json.NewDecoder(req.Body).Decode(&body)
		if body.Paused != nil {
			reqlog.SetPaused(*body.Paused)
		}
		write_json(w, http.StatusOK, map[string]any{"ok": true, "paused": reqlog.Paused()})
	default:
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (r *router) handle_config_peers(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	write_json(w, http.StatusOK, map[string]any{"peers": registry.ListPeers("janus")})
}

// requestLogAuth lets any signed-in user read the request log (GET) but
// needs an admin to pause it (POST) or clear it (DELETE).
// When sign-in is off (the default) nothing changes.
func requestLogAuth(next http.HandlerFunc) http.HandlerFunc {
	read := auth.Middleware(auth.RoleReadonly, next)
	write := auth.Middleware(auth.RoleAdmin, next)
	return func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case http.MethodGet, http.MethodHead:
			read(w, req)
		default:
			write(w, req)
		}
	}
}

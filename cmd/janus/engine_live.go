package main

import (
	"net/http"

	"janus/pkg/engine"
	"janus/pkg/reqlog"
)

func (r *router) handle_engine_live(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		write_json(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	engine.TickLoadSeconds()
	modelLoaded := false
	if r.provider != nil {
		if amp, ok := r.provider.(interface{ ActiveModelLoaded() bool }); ok {
			modelLoaded = amp.ActiveModelLoaded()
		}
	}
	entries := reqlog.List()
	var recent []engine.LiveRequestItem
	for i := 0; i < len(entries) && i < 10; i++ {
		e := entries[i]
		recent = append(recent, engine.LiveRequestItem{
			Time:   e.Time,
			Client: e.Client,
			Tokens: e.Tokens,
			Speed:  e.Speed,
			Result: e.Result,
		})
	}
	write_json(w, http.StatusOK, engine.LiveSnapshotNow(modelLoaded, recent))
}

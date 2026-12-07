package main

import (
	"context"
	"path/filepath"
	"strings"

	"janus/pkg/reqlog"
	"janus/pkg/routerconfig"
)

func (r *router) chatResponseModelID(requested string) string {
	if r.provider != nil {
		type active interface {
			ActiveModelLoaded() bool
			ActiveModelPath() string
		}
		if amp, ok := r.provider.(active); ok && amp.ActiveModelLoaded() {
			if path := strings.TrimSpace(amp.ActiveModelPath()); path != "" {
				return modelFileLabel(path)
			}
		}
	}
	req := strings.TrimSpace(requested)
	if req != "" && !routerconfig.IsGenericLocalRef(req) {
		return req
	}
	if req != "" {
		return req
	}
	return "local"
}

func (r *router) requestLogModelLabel(requested string) string {
	if id := r.chatResponseModelID(requested); id != "" {
		return id
	}
	return strings.TrimSpace(requested)
}

func modelFileLabel(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, ".gguf")
}

func (r *router) logRequestModel(ctx context.Context, requested string) {
	if label := r.requestLogModelLabel(requested); label != "" {
		reqlog.SetModel(ctx, label)
	}
}
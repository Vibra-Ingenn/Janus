package reqlog

import (
	"context"
	"sync"
)

type metaHolder struct {
	mu     sync.Mutex
	where  string
	model  string
	tokens string
	speed  string
}

type ctxKey struct{}

func attachMeta(r context.Context) (context.Context, *metaHolder) {
	h := &metaHolder{}
	return context.WithValue(r, ctxKey{}, h), h
}

func metaFrom(ctx context.Context) *metaHolder {
	h, _ := ctx.Value(ctxKey{}).(*metaHolder)
	return h
}

// SetWhere records where this request was handled (call from route handlers).
func SetWhere(ctx context.Context, where string) {
	if h := metaFrom(ctx); h != nil && where != "" {
		h.mu.Lock()
		h.where = where
		h.mu.Unlock()
	}
}

// SetModel overrides the model name stored for this request.
func SetModel(ctx context.Context, model string) {
	if h := metaFrom(ctx); h != nil && model != "" {
		h.mu.Lock()
		h.model = model
		h.mu.Unlock()
	}
}

// SetTokens sets a human-readable token summary for this request.
func SetTokens(ctx context.Context, tokens string) {
	if h := metaFrom(ctx); h != nil && tokens != "" {
		h.mu.Lock()
		h.tokens = tokens
		h.mu.Unlock()
	}
}

// SetSpeed sets model throughput for this request (overrides wall-clock duration in the log).
func SetSpeed(ctx context.Context, speed string) {
	if h := metaFrom(ctx); h != nil && speed != "" {
		h.mu.Lock()
		h.speed = speed
		h.mu.Unlock()
	}
}

func readMeta(ctx context.Context) (where, model, tokens, speed string) {
	h := metaFrom(ctx)
	if h == nil {
		return "", "", "", ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.where, h.model, h.tokens, h.speed
}

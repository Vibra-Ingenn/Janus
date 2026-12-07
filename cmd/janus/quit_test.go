package main

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestHandleInstanceQuitGuards(t *testing.T) {
	var called atomic.Bool
	r := new_router(nil, "", nil)
	r.onQuit = func() { called.Store(true) }
	handler := originGuard(http.HandlerFunc(r.handle_instance_quit))

	// GET refused
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8997/instance/quit", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", rec.Code)
	}

	// Missing X-Janus-Quit header refused
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8997/instance/quit", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing header status = %d, want 403", rec.Code)
	}

	// Cross-site Origin refused by originGuard
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8997/instance/quit", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("X-Janus-Quit", "1")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", rec.Code)
	}

	// Non-loopback RemoteAddr refused when auth is disabled
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8997/instance/quit", nil)
	req.RemoteAddr = "192.168.1.50:50000"
	req.Header.Set("X-Janus-Quit", "1")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("remote IP status = %d, want 403", rec.Code)
	}
	if called.Load() {
		t.Fatal("onQuit should not have been called on rejected requests")
	}

	// Valid same-origin loopback POST succeeds and invokes onQuit
	req = httptest.NewRequest(http.MethodPost, "http://127.0.0.1:8997/instance/quit", nil)
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Origin", "http://127.0.0.1:8997")
	req.Header.Set("X-Janus-Quit", "1")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid POST status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if called.Load() {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if !called.Load() {
		t.Fatal("expected onQuit to be called after valid POST /instance/quit")
	}
}

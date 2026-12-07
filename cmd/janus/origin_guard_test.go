package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOriginGuard(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	h := originGuard(ok)

	cases := []struct {
		name, method, host, origin string
		want                       int
	}{
		{"cross-site POST refused", "POST", "127.0.0.1:8990", "https://evil.example", 403},
		{"Origin null refused", "POST", "127.0.0.1:8990", "null", 403},
		{"other port refused", "POST", "127.0.0.1:8990", "http://127.0.0.1:3000", 403},
		{"same-origin POST works", "POST", "127.0.0.1:8990", "http://127.0.0.1:8990", 200},
		{"localhost vs 127.0.0.1 same port works", "POST", "127.0.0.1:8990", "http://localhost:8990", 200},
		{"LAN same-origin POST works", "POST", "192.168.1.20:8990", "http://192.168.1.20:8990", 200},
		{"no Origin (API client) works", "POST", "127.0.0.1:8990", "", 200},
		{"cross-site GET allowed (read-only, CORS protects body)", "GET", "127.0.0.1:8990", "https://evil.example", 200},
		{"rebinding Host refused", "GET", "evil.example:8990", "", 403},
		{"rebinding Host refused on POST", "POST", "evil.example:8990", "http://evil.example:8990", 403},
		{"IPv6 loopback works", "POST", "[::1]:8990", "http://[::1]:8990", 200},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, "/config/settings", strings.NewReader(`{"values":{}}`))
		req.Host = c.host
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: got %d want %d", c.name, rec.Code, c.want)
		}
	}
}

package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"janus/pkg/auth"
)

var authReady bool

// setupAuth turns sign-in on with an admin, a readonly user and a key for each.
func setupAuth(t *testing.T) (adminKey, roKey string) {
	t.Helper()
	t.Setenv("JANUS_ADMIN_PASSWORD", "test-admin-pass")
	if !authReady {
		auth.Init(t.TempDir())
		_ = auth.Get().AddUser("ro", "test-ro-pass", auth.RoleReadonly)
		authReady = true
	}
	var err error
	if adminKey, err = auth.Get().GenerateAPIKey("admin"); err != nil {
		t.Fatal(err)
	}
	if roKey, err = auth.Get().GenerateAPIKey("ro"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("JANUS_AUTH", "true")
	return
}

func call(h http.HandlerFunc, method, key string) int {
	req := httptest.NewRequest(method, "/x", nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	h(w, req)
	return w.Code
}

func okHandler(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) }

func TestChatNeedsSignInWhenAuthOn(t *testing.T) {
	_, ro := setupAuth(t)
	h := auth.Middleware(auth.RoleReadonly, okHandler)
	if c := call(h, "POST", ""); c != http.StatusUnauthorized {
		t.Errorf("no credentials: got %d, want 401", c)
	}
	if c := call(h, "POST", "bogus"); c != http.StatusUnauthorized {
		t.Errorf("bad key: got %d, want 401", c)
	}
	if c := call(h, "POST", ro); c != http.StatusOK {
		t.Errorf("valid key: got %d, want 200", c)
	}
}

func TestChatOpenWhenAuthOff(t *testing.T) {
	t.Setenv("JANUS_AUTH", "")
	h := auth.Middleware(auth.RoleReadonly, okHandler)
	if c := call(h, "POST", ""); c != http.StatusOK {
		t.Errorf("auth off: got %d, want 200", c)
	}
}

func TestRequestLogWritesNeedAdmin(t *testing.T) {
	admin, ro := setupAuth(t)
	h := requestLogAuth(okHandler)
	if c := call(h, "GET", ro); c != http.StatusOK {
		t.Errorf("readonly GET: got %d, want 200", c)
	}
	for _, m := range []string{"DELETE", "POST"} {
		if c := call(h, m, ro); c != http.StatusForbidden {
			t.Errorf("readonly %s: got %d, want 403", m, c)
		}
		if c := call(h, m, ""); c != http.StatusUnauthorized {
			t.Errorf("anonymous %s: got %d, want 401", m, c)
		}
		if c := call(h, m, admin); c != http.StatusOK {
			t.Errorf("admin %s: got %d, want 200", m, c)
		}
	}
}

func TestRequestLogUnchangedWhenAuthOff(t *testing.T) {
	t.Setenv("JANUS_AUTH", "")
	h := requestLogAuth(okHandler)
	if c := call(h, "DELETE", ""); c != http.StatusOK {
		t.Errorf("auth off DELETE: got %d, want 200", c)
	}
}

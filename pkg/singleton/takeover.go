package singleton

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A freshly built janus.exe replaces an older copy of itself that is still running, so a rebuild never
// needs closing anything by hand. Only a copy started from the same exe file is replaced; any other
// Janus on the port is left alone.

// TakeoverHeader carries the exe path; browsers can't send it cross-site without a CORS preflight,
// which Janus never approves, so web pages can't shut Janus down.
const TakeoverHeader = "X-Janus-Takeover"

// OnShutdown is an optional hook set by cmd/janus so /instance/shutdown drains HTTP
// connections and unloads the engine cleanly instead of calling raw os.Exit.
var OnShutdown func()

var startedAt = time.Now()

// Instance describes this running Janus.
type Instance struct {
	PID     int       `json:"pid"`
	Exe     string    `json:"exe"`
	Started time.Time `json:"started"`
}

func selfExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return filepath.Clean(exe)
}

// Self returns this process's instance info.
func Self() Instance { return Instance{PID: os.Getpid(), Exe: selfExe(), Started: startedAt} }

// HandleInstance serves GET /instance.
func HandleInstance(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(Self())
}

// HandleShutdown serves POST /instance/shutdown for a newer build taking over. It only accepts
// requests from this PC, with no browser Origin, that name this exe in TakeoverHeader.
func HandleShutdown(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if r.Method != http.MethodPost || ip == nil || !ip.IsLoopback() || r.Header.Get("Origin") != "" ||
		!sameJanusFile(selfExe(), filepath.Clean(r.Header.Get(TakeoverHeader))) {
		http.Error(w, "not allowed", http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"ok":true}`))
	go func() {
		time.Sleep(200 * time.Millisecond)
		if OnShutdown != nil {
			OnShutdown()
			return
		}
		os.Exit(0)
	}()
}

// sameJanusFile is true for this exe, or the "janus.old.exe" build.ps1 moved it to during a rebuild.
// Slashes are normalised so a Windows path still matches when the test runs on Linux.
// Linux's " (deleted)" suffix (when a binary is swapped while running) is also stripped.
func sameJanusFile(other, me string) bool {
	other = slashClean(strings.TrimSuffix(other, " (deleted)"))
	me = slashClean(strings.TrimSuffix(me, " (deleted)"))
	if strings.EqualFold(other, me) {
		return true
	}
	return strings.EqualFold(slashDir(other), slashDir(me)) && strings.EqualFold(slashBase(other), "janus.old.exe")
}

func slashClean(p string) string {
	p = strings.ReplaceAll(p, `\`, `/`)
	for strings.Contains(p, "//") {
		p = strings.ReplaceAll(p, "//", "/")
	}
	return strings.TrimRight(p, "/")
}

func slashDir(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	return p[:i]
}

func slashBase(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return p
	}
	return p[i+1:]
}

// ReplaceIfStale asks the Janus at baseURL to shut down when it was started from this same exe file
// and that file has been rebuilt since. It returns true once the port at listenAddr is free.
func ReplaceIfStale(baseURL, listenAddr string) bool {
	baseURL = strings.TrimRight(baseURL, "/")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/instance", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	var other Instance
	err = json.NewDecoder(resp.Body).Decode(&other)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		return false // an older Janus without /instance: leave it alone
	}
	me := selfExe()
	st, err := os.Stat(me)
	if err != nil || !sameJanusFile(other.Exe, me) || !st.ModTime().After(other.Started) {
		return false
	}
	sreq, _ := http.NewRequest(http.MethodPost, baseURL+"/instance/shutdown", nil)
	sreq.Header.Set(TakeoverHeader, me)
	sresp, err := http.DefaultClient.Do(sreq)
	if err != nil {
		return false
	}
	sresp.Body.Close()
	if sresp.StatusCode != http.StatusOK {
		return false
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if portFree(listenAddr) {
			return true
		}
		time.Sleep(150 * time.Millisecond)
	}
	return false
}

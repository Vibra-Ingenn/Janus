package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// AppVersion is the current release. Bump this on every release so deployed
// instances can detect that an update is available.
const AppVersion = "0.4.0"

const defaultUpdateRepo = "Vibra-Ingenn/Janus"

var (
	buildTime   = "dev"
	buildCommit = "local"
)

// VersionInfo is returned by GET /version and polled by the WebUI.
type VersionInfo struct {
	Current     string `json:"current"`
	BuildTime   string `json:"build_time,omitempty"`
	BuildCommit string `json:"build_commit,omitempty"`
	Latest      string `json:"latest,omitempty"`
	UpdateURL   string `json:"update_url,omitempty"`
	Behind      bool   `json:"behind"`
	Repo        string `json:"repo,omitempty"`
}

var (
	globalVersionInfo VersionInfo
	versionMu         sync.RWMutex
	lastUpdateCheck   time.Time
)

func init() {
	globalVersionInfo = VersionInfo{
		Current:     AppVersion,
		BuildTime:   buildTime,
		BuildCommit: buildCommit,
	}
}

func updateRepoFromEnv() string {
	if r := strings.TrimSpace(os.Getenv("JANUS_UPDATE_REPO")); r != "" {
		return r
	}
	return defaultUpdateRepo
}

// checkForUpdates queries the GitHub releases API for a newer version.
func checkForUpdates() {
	if !updatesCheckEnabled() {
		log.Printf("version: update checks off (settings or Use only this PC)")
		return
	}
	repo := updateRepoFromEnv()

	versionMu.Lock()
	if !lastUpdateCheck.IsZero() && time.Since(lastUpdateCheck) < 24*time.Hour {
		versionMu.Unlock()
		return
	}
	lastUpdateCheck = time.Now()
	versionMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.github.com/repos/"+repo+"/releases/latest", nil)
	if err != nil {
		log.Printf("version: update check error: %v", err)
		return
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "janus/"+AppVersion)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("version: update check failed (network): %v", err)
		return
	}
	defer resp.Body.Close()

	var release struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&release); err != nil {
		log.Printf("version: update check: bad response: %v", err)
		return
	}

	latest := strings.TrimPrefix(release.TagName, "v")
	current := strings.TrimPrefix(AppVersion, "v")
	behind := versionOlder(current, latest)

	versionMu.Lock()
	globalVersionInfo.Repo = repo
	globalVersionInfo.Latest = release.TagName
	globalVersionInfo.UpdateURL = release.HTMLURL
	globalVersionInfo.Behind = behind
	versionMu.Unlock()

	if behind {
		log.Printf("version: UPDATE AVAILABLE %s → %s — %s", AppVersion, release.TagName, release.HTMLURL)
	} else {
		log.Printf("version: up to date (%s)", AppVersion)
	}
}

func startUpdateChecker() {
	go checkForUpdates()
	go func() {
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for range t.C {
			checkForUpdates()
		}
	}()
}

func (r *router) handle_version(w http.ResponseWriter, req *http.Request) {
	versionMu.RLock()
	info := globalVersionInfo
	versionMu.RUnlock()
	write_json(w, http.StatusOK, info)
}

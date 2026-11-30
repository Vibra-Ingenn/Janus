package reqlog

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"janus/pkg/singleton"
)

const logFileName = "data/request_log.jsonl"
const keepDays = 30

var (
	diskEnabled = true
	diskMu      sync.Mutex
)

// Init loads persisted entries and trims lines older than keepDays.
func Init() {
	path := logPath()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	trimOldLines(path)
	loadRecent(path)
}

func logPath() string {
	root := singleton.InstallRoot()
	if root == "" {
		root = "."
	}
	return filepath.Join(root, logFileName)
}

func loadRecent(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	var lines []Entry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			lines = append(lines, e)
		}
	}
	if len(lines) == 0 {
		return
	}
	mu.Lock()
	entries = lines
	if len(entries) > maxEntries {
		entries = entries[len(entries)-maxEntries:]
	}
	mu.Unlock()
}

func trimOldLines(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	cutoff := time.Now().AddDate(0, 0, -keepDays)
	var kept []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		var e Entry
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		t, err := time.Parse(time.RFC3339, e.TimeISO)
		if err != nil {
			t, err = time.Parse("2006-01-02", e.TimeISO)
		}
		if err == nil && t.Before(cutoff) {
			continue
		}
		kept = append(kept, line)
	}
	f.Close()
	if len(kept) == 0 {
		_ = os.Remove(path)
		return
	}
	_ = os.WriteFile(path, []byte(strings.Join(kept, "\n")+"\n"), 0o644)
}

func appendDisk(e Entry) {
	if !diskEnabled || paused {
		return
	}
	diskMu.Lock()
	defer diskMu.Unlock()
	path := logPath()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	b, _ := json.Marshal(e)
	_, _ = f.Write(append(b, '\n'))
	f.Close()
}

// SetDiskEnabled toggles persistence (settings).
func SetDiskEnabled(on bool) {
	diskEnabled = on
}

// DiskEnabled reports whether new lines are appended to disk.
func DiskEnabled() bool {
	return diskEnabled
}

// TodaySummary counts requests since local midnight.
func TodaySummary() (total int, cloud map[string]int, allLocal bool) {
	cloud = map[string]int{}
	start := time.Now()
	start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())
	mu.RLock()
	defer mu.RUnlock()
	for _, e := range entries {
		t, err := time.Parse(time.RFC3339, e.TimeISO)
		if err != nil {
			continue
		}
		if t.Before(start) {
			continue
		}
		total++
		w := strings.TrimSpace(e.Where)
		if w == "" || w == "This PC" {
			continue
		}
		if strings.Contains(w, "fallback") {
			cloud["fallback"]++
			continue
		}
		name := w
		if i := strings.Index(name, " ("); i > 0 {
			name = name[:i]
		}
		cloud[name]++
	}
	allLocal = total > 0 && len(cloud) == 0
	return total, cloud, allLocal
}

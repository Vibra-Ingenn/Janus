package engine

import (
	"io"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
)

const warmMaxPaths = 3

var (
	warmMu   sync.Mutex
	warmRing []string
)

func modelWarmEnabled() bool {
	s := strings.TrimSpace(os.Getenv("JANUS_WARM_MODELS"))
	if s == "" {
		return true
	}
	return !(strings.EqualFold(s, "0") || strings.EqualFold(s, "false") || strings.EqualFold(s, "no"))
}

func memAvailableBytes() int64 {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "MemAvailable:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				kb, err := strconv.ParseInt(fields[1], 10, 64)
				if err == nil {
					return kb * 1024
				}
			}
		}
	}
	return 0
}

// WarmModelFile reads a GGUF through the OS page cache so later loads skip disk.
func WarmModelFile(resolvedPath string) {
	if !modelWarmEnabled() || resolvedPath == "" {
		return
	}
	fi, err := os.Stat(resolvedPath)
	if err == nil {
		avail := memAvailableBytes()
		if avail > 0 && fi.Size() > avail/2 {
			log.Printf("engine: skip file warm-up for %s (%d bytes): file larger than half of free RAM (%d bytes)",
				DisplayModelPath(resolvedPath), fi.Size(), avail)
			return
		}
	}
	go func() {
		f, err := os.Open(resolvedPath)
		if err != nil {
			return
		}
		defer f.Close()
		n, err := io.Copy(io.Discard, f)
		if err == nil {
			log.Printf("engine: warmed model file cache for %s (%d bytes read)", DisplayModelPath(resolvedPath), n)
		}
	}()
}

func rememberWarmPath(path string) {
	if !modelWarmEnabled() {
		return
	}
	warmMu.Lock()
	defer warmMu.Unlock()
	for _, p := range warmRing {
		if p == path {
			return
		}
	}
	warmRing = append(warmRing, path)
	if len(warmRing) > warmMaxPaths {
		drop := warmRing[0]
		warmRing = warmRing[1:]
		for _, p := range warmRing {
			if p != drop {
				WarmModelFile(p)
			}
		}
	}
}

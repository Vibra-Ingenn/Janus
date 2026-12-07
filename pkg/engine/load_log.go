package engine

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// DeviceBuffer is one backend's model weight buffer size from llama.cpp load logs.
type DeviceBuffer struct {
	Backend       string  `json:"backend"`
	ModelBufferMiB float64 `json:"model_buffer_mib"`
}

// VulkanDevice is one line from ggml_vulkan: N = Name (...) in the load log.
type VulkanDevice struct {
	Index int    `json:"index"`
	Name  string `json:"name"`
}

// LoadPlacement is parsed from llama.cpp stderr during model load (facts only).
type LoadPlacement struct {
	OffloadedLayers int    `json:"offloaded_layers,omitempty"`
	TotalLayers     int    `json:"total_layers,omitempty"`
	OffloadSummary  string `json:"offload_summary,omitempty"`
	DeviceBuffers   []DeviceBuffer `json:"device_buffers,omitempty"`
	VulkanDevices   []VulkanDevice `json:"vulkan_devices,omitempty"`
}

var (
	loadPlacementMu sync.RWMutex
	lastPlacement   LoadPlacement
)

func resetLoadPlacement() {
	loadPlacementMu.Lock()
	lastPlacement = LoadPlacement{}
	loadPlacementMu.Unlock()
}

func clearLoadBuffers() {
	loadPlacementMu.Lock()
	lastPlacement.DeviceBuffers = nil
	lastPlacement.OffloadSummary = ""
	lastPlacement.OffloadedLayers = 0
	lastPlacement.TotalLayers = 0
	loadPlacementMu.Unlock()
}

// LastLoadPlacement returns metrics from the most recent load attempt.
func LastLoadPlacement() LoadPlacement {
	loadPlacementMu.RLock()
	defer loadPlacementMu.RUnlock()
	return lastPlacement
}

var (
	reOffloaded = regexp.MustCompile(`offloaded\s+(\d+)/(\d+)\s+layers to GPU`)
	reOffloading = regexp.MustCompile(`offloading\s+(\d+)\s+repeating layers to GPU`)
	reModelBuf   = regexp.MustCompile(`^\S+:\s+(\S+)\s+model buffer size\s*=\s*([\d.]+)\s+MiB`)
	reVulkanDev  = regexp.MustCompile(`(?i)^ggml_vulkan:\s*(\d+)\s*=\s*(.+?)\s*\(`)
)

func parseLoadLogLine(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if m := reOffloaded.FindStringSubmatch(line); len(m) == 3 {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		loadPlacementMu.Lock()
		lastPlacement.OffloadedLayers = a
		lastPlacement.TotalLayers = b
		lastPlacement.OffloadSummary = m[1] + "/" + m[2] + " layers offloaded to GPU"
		loadPlacementMu.Unlock()
	}
	if m := reOffloading.FindStringSubmatch(line); len(m) == 2 {
		n, _ := strconv.Atoi(m[1])
		loadPlacementMu.Lock()
		if lastPlacement.OffloadSummary == "" {
			lastPlacement.OffloadSummary = "offloading " + m[1] + " repeating layers to GPU"
		}
		_ = n
		loadPlacementMu.Unlock()
	}
	if m := reModelBuf.FindStringSubmatch(line); len(m) == 3 {
		miB, _ := strconv.ParseFloat(m[2], 64)
		loadPlacementMu.Lock()
		lastPlacement.DeviceBuffers = append(lastPlacement.DeviceBuffers, DeviceBuffer{
			Backend:        m[1],
			ModelBufferMiB: miB,
		})
		loadPlacementMu.Unlock()
	}
	if m := reVulkanDev.FindStringSubmatch(line); len(m) == 3 {
		idx, _ := strconv.Atoi(m[1])
		name := strings.TrimSpace(m[2])
		loadPlacementMu.Lock()
		updated := false
		for i, d := range lastPlacement.VulkanDevices {
			if d.Index == idx {
				lastPlacement.VulkanDevices[i].Name = name
				updated = true
				break
			}
		}
		if !updated {
			lastPlacement.VulkanDevices = append(lastPlacement.VulkanDevices, VulkanDevice{Index: idx, Name: name})
		}
		loadPlacementMu.Unlock()
	}
}

func parseLoadLogLines(lines []string) {
	clearLoadBuffers()
	for _, line := range lines {
		parseLoadLogLine(line)
	}
}

// RefreshVulkanDevicesFromLog tail-scans path for ggml_vulkan device lines (emitted at backend init).
func RefreshVulkanDevicesFromLog(path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	ParseLoadLogTail(path, 800)
}

// ParseLoadLogFile reads new lines appended after offsetBytes in path (llama.cpp stderr is teed to janus.log).
func ParseLoadLogTail(path string, maxLines int) {
	if maxLines <= 0 {
		maxLines = 400
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if len(lines) > maxLines {
			lines = lines[1:]
		}
	}
	parseLoadLogLines(lines)
}

func ParseLoadLogFile(path string, offsetBytes int64) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	if offsetBytes > 0 {
		if _, err := f.Seek(offsetBytes, io.SeekStart); err != nil {
			return
		}
	}
	sc := bufio.NewScanner(f)
	var lines []string
	for sc.Scan() {
		lines = append(lines, sc.Text())
	}
	parseLoadLogLines(lines)
}

func janusLogPath() string {
	return filepath.Join("logs", "janus.log")
}

func logFileSize(path string) int64 {
	fi, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return fi.Size()
}

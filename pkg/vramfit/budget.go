package vramfit

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	HeadroomBytes     = int64(1536) << 20
	CeilingEnvVar     = "JANUS_VRAM_CEILING_MB"
	DefaultCeilingMiB = int64(12083)
	liveProbeTTL      = 3 * time.Second
)

var (
	budgetOnce   sync.Once
	budgetMiB    int64
	summary      string
	devices      []Device
	liveMu       sync.Mutex
	liveDevices  []Device
	liveProbedAt time.Time
)

// Device is one graphics card Janus can use for model weights.
type Device struct {
	Index    int    `json:"index"`
	Name     string `json:"name"`
	TotalMiB int64  `json:"total_mib"`
	UsedMiB  int64  `json:"used_mib,omitempty"`
	FreeMiB  int64  `json:"free_mib,omitempty"`
	Enabled  bool   `json:"enabled"`
}

// Warm probes GPUs once and caches the combined budget.
func Warm() {
	ensureBudget()
}

// Summary is a short line for the UI, e.g. "2 graphics cards, 24 GB".
func Summary() string {
	ensureBudget()
	return summary
}

// Devices returns the last probed device list.
func Devices() []Device {
	ensureBudget()
	out := make([]Device, len(devices))
	copy(out, devices)
	return out
}

// LiveDevices returns a fresh per-GPU VRAM snapshot (cached briefly for 3s).
func LiveDevices() []Device {
	ensureBudget()
	liveMu.Lock()
	defer liveMu.Unlock()
	if time.Since(liveProbedAt) >= liveProbeTTL || len(liveDevices) == 0 {
		if fresh := probeGraphicsDevices(); len(fresh) > 0 {
			liveDevices = fresh
			liveProbedAt = time.Now()
		} else if len(liveDevices) == 0 && len(devices) > 0 {
			liveDevices = make([]Device, len(devices))
			copy(liveDevices, devices)
			liveProbedAt = time.Now()
		}
	}
	out := make([]Device, len(liveDevices))
	copy(out, liveDevices)
	return out
}

// BudgetBytes is total graphics memory for fit checks (all enabled GPUs).
func BudgetBytes() int64 {
	ensureBudget()
	return budgetMiB * 1024 * 1024
}

// Fit says whether a model runs fully ("yes"), partly on CPU ("partly"), or is too big.
func Fit(fileBytes, vramBytes int64) string {
	switch {
	case vramBytes <= 0:
		return "partly"
	case fileBytes+HeadroomBytes <= vramBytes:
		return "yes"
	case fileBytes <= vramBytes*2:
		return "partly"
	default:
		return "too_big"
	}
}

// ResetForTest clears cached probe results (unit tests only).
func ResetForTest() {
	budgetOnce = sync.Once{}
	budgetMiB = 0
	summary = ""
	devices = nil
	liveMu.Lock()
	liveDevices = nil
	liveProbedAt = time.Time{}
	liveMu.Unlock()
}

func ensureBudget() {
	budgetOnce.Do(func() {
		devices = probeGraphicsDevices()
		if mb := manualCeilingMiB(); mb > 0 {
			budgetMiB = mb
		} else {
			budgetMiB = sumEnabledDeviceMiB(devices)
			if budgetMiB <= 0 {
				budgetMiB = DefaultCeilingMiB
			}
		}
		summary = formatSummary(devices, budgetMiB)
	})
}

func manualCeilingMiB() int64 {
	raw := strings.TrimSpace(os.Getenv(CeilingEnvVar))
	if raw == "" {
		return 0
	}
	mb, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || mb <= 0 {
		return 0
	}
	return mb
}

func sumEnabledDeviceMiB(devs []Device) int64 {
	var sum int64
	for _, d := range devs {
		if d.Enabled && d.TotalMiB > 0 {
			sum += d.TotalMiB
		}
	}
	return sum
}

func formatSummary(devs []Device, budgetMiB int64) string {
	n := 0
	for _, d := range devs {
		if d.Enabled {
			n++
		}
	}
	if n <= 1 {
		return ""
	}
	gb := float64(budgetMiB) / 1024.0
	return strconv.Itoa(n) + " graphics cards, " + strconv.FormatFloat(gb, 'f', 0, 64) + " GB"
}
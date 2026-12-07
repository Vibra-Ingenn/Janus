// Package gpumem reads graphics memory from the OS (nvidia-smi) and computes multi-card budgets.
package gpumem

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// VRAMSafetyMarginPerGPU is held back per graphics card for driver and desktop use (~512 MiB each).
const VRAMSafetyMarginPerGPU int64 = 512 * 1024 * 1024

// DefaultVRAMCeilingMiB is the single-card fallback when nvidia-smi is unavailable.
const DefaultVRAMCeilingMiB = 12083

// DefaultVRAMCeiling is DefaultVRAMCeilingMiB in bytes.
const DefaultVRAMCeiling = DefaultVRAMCeilingMiB * 1024 * 1024

// VRAMCeilingEnvVar overrides Janus's internal VRAM budget in MiB.
const VRAMCeilingEnvVar = "JANUS_VRAM_CEILING_MB"

// GPUCard is one graphics adapter Janus may use for model weights.
type GPUCard struct {
	Index   int    `json:"index"`
	Name    string `json:"name"`
	TotalMB int64  `json:"total_mb"`
	UsedMB  int64  `json:"used_mb"`
	FreeMB  int64  `json:"free_mb"`
	UtilPct int    `json:"util_pct"`
	TempC            int     `json:"temp_c"`
	ModelBufferMiB   float64 `json:"model_buffer_mib,omitempty"`
	ModelBufferDev   string  `json:"model_buffer_device,omitempty"`
	OffloadSummary   string  `json:"offload_summary,omitempty"`
}

var gpuProbe struct {
	mu    sync.Mutex
	at    time.Time
	cards []GPUCard
	err   error
}

// ScanGPUs lists NVIDIA cards via nvidia-smi when available. On failure or no tool, returns nil.
func ScanGPUs() []GPUCard {
	gpuProbe.mu.Lock()
	defer gpuProbe.mu.Unlock()
	if time.Since(gpuProbe.at) < time.Second {
		if gpuProbe.err != nil {
			return nil
		}
		out := make([]GPUCard, len(gpuProbe.cards))
		copy(out, gpuProbe.cards)
		return out
	}
	cards, err := queryNvidiaSMIGPUs()
	gpuProbe.at = time.Now()
	gpuProbe.cards = cards
	gpuProbe.err = err
	if err != nil {
		return nil
	}
	out := make([]GPUCard, len(cards))
	copy(out, cards)
	return out
}

func queryNvidiaSMIGPUs() ([]GPUCard, error) {
	if runtime.GOOS == "windows" {
		return queryNvidiaSMIWindows()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nvidia-smi",
		"--query-gpu=index,name,memory.used,memory.total,utilization.gpu,temperature.gpu",
		"--format=csv,noheader,nounits")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseNvidiaSMICSV(out)
}

func queryNvidiaSMIWindows() ([]GPUCard, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "nvidia-smi.exe",
		"--query-gpu=index,name,memory.used,memory.total,utilization.gpu,temperature.gpu",
		"--format=csv,noheader,nounits")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	return parseNvidiaSMICSV(out)
}

func parseNvidiaSMICSV(raw []byte) ([]GPUCard, error) {
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	var cards []GPUCard
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		r := csv.NewReader(strings.NewReader(line))
		r.TrimLeadingSpace = true
		fields, err := r.Read()
		if err != nil || len(fields) < 6 {
			continue
		}
		idx, _ := strconv.Atoi(strings.TrimSpace(fields[0]))
		used, _ := strconv.ParseInt(strings.TrimSpace(fields[2]), 10, 64)
		total, _ := strconv.ParseInt(strings.TrimSpace(fields[3]), 10, 64)
		util, _ := strconv.Atoi(strings.TrimSpace(fields[4]))
		tempF, _ := strconv.ParseFloat(strings.TrimSpace(fields[5]), 64)
		temp := int(tempF + 0.5)
		free := total - used
		if free < 0 {
			free = 0
		}
		name := strings.TrimSpace(fields[1])
		cards = append(cards, GPUCard{
			Index:   idx,
			Name:    name,
			UsedMB:  used,
			TotalMB: total,
			FreeMB:  free,
			UtilPct: util,
			TempC:   temp,
		})
	}
	if len(cards) == 0 {
		return nil, errors.New("no gpu rows")
	}
	return cards, nil
}

// SplitVRAMBudgetBytes is the sum of all detected card totals minus per-card safety margin.
// JANUS_VRAM_CEILING_MB still overrides when set.
func SplitVRAMBudgetBytes() int64 {
	raw := strings.TrimSpace(os.Getenv(VRAMCeilingEnvVar))
	if raw != "" {
		mb, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || mb <= 0 {
			return DefaultVRAMCeiling
		}
		return mb * 1024 * 1024
	}
	cards := ScanGPUs()
	if len(cards) == 0 {
		return DefaultVRAMCeiling
	}
	var sum int64
	for _, c := range cards {
		sum += c.TotalMB * 1024 * 1024
	}
	sum -= int64(len(cards)) * VRAMSafetyMarginPerGPU
	if sum < 0 {
		sum = 0
	}
	return sum
}

// VRAMSliderMaxMiB is the top of the Settings budget slider (sum of card totals, or fallback).
func VRAMSliderMaxMiB() int64 {
	cards := ScanGPUs()
	if len(cards) == 0 {
		return DefaultVRAMCeilingMiB
	}
	var sum int64
	for _, c := range cards {
		sum += c.TotalMB
	}
	return sum
}

// ModelFit matches Discover / Hugging Face labelling (1.5 GiB headroom for context).
func ModelFit(fileBytes, vramBytes int64) string {
	const headroom = int64(1536) << 20
	switch {
	case vramBytes <= 0:
		return "partly"
	case fileBytes+headroom <= vramBytes:
		return "yes"
	case fileBytes <= vramBytes*2:
		return "partly"
	default:
		return "too_big"
	}
}

// FormatVRAMTopBar returns e.g. "VRAM 20.8 / 23.9 GB · 2 GPUs".
func FormatVRAMTopBar(usedMiB, budgetMiB int64, gpuCount int) string {
	const mb = 1024.0
	u := float64(usedMiB) / mb
	c := float64(budgetMiB) / mb
	if gpuCount <= 1 {
		return fmt.Sprintf("VRAM %.1f / %.1f GB", u, c)
	}
	return fmt.Sprintf("VRAM %.1f / %.1f GB · %d GPUs", u, c, gpuCount)
}

// TooltipLines returns one line per card for a hover tooltip.
func TooltipLines(cards []GPUCard) string {
	var b bytes.Buffer
	for _, c := range cards {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		extra := ""
		if c.ModelBufferMiB > 0 {
			extra = fmt.Sprintf(", model buffer %.0f MiB (%s)", c.ModelBufferMiB, c.ModelBufferDev)
		} else if c.OffloadSummary != "" {
			extra = ", " + c.OffloadSummary
		}
		fmt.Fprintf(&b, "GPU %d %s: %.1f / %.1f GB used, %d%% load, %d°C%s",
			c.Index, c.Name,
			float64(c.UsedMB)/1024, float64(c.TotalMB)/1024,
			c.UtilPct, c.TempC, extra)
	}
	return b.String()
}

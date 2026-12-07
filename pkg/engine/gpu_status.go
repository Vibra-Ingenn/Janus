package engine

import (
	"regexp"
	"strconv"
	"strings"

	"janus/pkg/gpumem"
)

var reVulkanIdx = regexp.MustCompile(`(?i)vulkan(\d+)`)

// GPUsWithLoadFacts merges nvidia-smi cards with llama load-log device buffers (when loaded).
func GPUsWithLoadFacts(loaded bool) []gpumem.GPUCard {
	cards := gpumem.ScanGPUs()
	if len(cards) == 0 {
		return nil
	}
	if !loaded {
		return cards
	}
	pl := LastLoadPlacement()
	if len(pl.DeviceBuffers) == 0 && pl.OffloadSummary == "" {
		return cards
	}
	for _, buf := range pl.DeviceBuffers {
		cardIdx := matchVulkanBufferToCard(buf.Backend, pl.VulkanDevices, cards)
		if cardIdx < 0 || cardIdx >= len(cards) {
			continue
		}
		cards[cardIdx].ModelBufferMiB = buf.ModelBufferMiB
		cards[cardIdx].ModelBufferDev = buf.Backend
	}
	if pl.OffloadSummary != "" && len(cards) > 0 {
		cards[0].OffloadSummary = pl.OffloadSummary
	}
	return cards
}

func vulkanBackendIndex(backend string) int {
	m := reVulkanIdx.FindStringSubmatch(strings.TrimSpace(backend))
	if len(m) != 2 {
		return -1
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return -1
	}
	return n
}

func matchVulkanBufferToCard(backend string, devices []VulkanDevice, cards []gpumem.GPUCard) int {
	vk := vulkanBackendIndex(backend)
	if vk < 0 {
		return -1
	}
	devName := ""
	for _, d := range devices {
		if d.Index == vk {
			devName = d.Name
			break
		}
	}
	if devName == "" {
		return -1
	}
	normDev := normalizeGPUName(devName)
	best := -1
	for i, c := range cards {
		normCard := normalizeGPUName(c.Name)
		if normDev == normCard || strings.Contains(normDev, normCard) || strings.Contains(normCard, normDev) {
			return i
		}
		if gpuNamesOverlap(normDev, normCard) && best < 0 {
			best = i
		}
	}
	return best
}

func normalizeGPUName(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, " ("); i > 0 {
		s = s[:i]
	}
	for _, p := range []string{"NVIDIA GeForce ", "AMD Radeon ", "NVIDIA ", "AMD "} {
		if strings.HasPrefix(s, p) {
			s = strings.TrimPrefix(s, p)
			break
		}
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func gpuNamesOverlap(a, b string) bool {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" || b == "" {
		return false
	}
	if strings.Contains(a, b) || strings.Contains(b, a) {
		return true
	}
	aw := strings.Fields(a)
	bw := strings.Fields(b)
	if len(aw) >= 2 && len(bw) >= 2 && aw[0] == bw[0] && aw[1] == bw[1] {
		return true
	}
	return false
}

package engine

import "testing"

func TestParseLoadLogLines(t *testing.T) {
	lines := []string{
		"ggml_vulkan: 1 = NVIDIA GeForce RTX 5070 Ti Laptop GPU (NVIDIA) | uma: 0",
		"ggml_vulkan: 2 = NVIDIA GeForce RTX 3060 (NVIDIA) | uma: 0",
		"load_tensors: offloading 17 repeating layers to GPU",
		"load_tensors: offloaded 17/17 layers to GPU",
		"load_tensors:   Vulkan1 model buffer size =   385.34 MiB",
		"load_tensors:   Vulkan2 model buffer size =   377.46 MiB",
	}
	parseLoadLogLines(lines)
	pl := LastLoadPlacement()
	if pl.OffloadSummary != "17/17 layers offloaded to GPU" {
		t.Fatalf("summary=%q", pl.OffloadSummary)
	}
	if len(pl.DeviceBuffers) != 2 || pl.DeviceBuffers[0].ModelBufferMiB < 380 {
		t.Fatalf("buffers=%v", pl.DeviceBuffers)
	}
	if len(pl.VulkanDevices) != 2 || pl.VulkanDevices[0].Name == "" {
		t.Fatalf("vulkan devices=%v", pl.VulkanDevices)
	}
}

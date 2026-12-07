package engine

import (
	"testing"

	"janus/pkg/gpumem"
)

func TestMatchVulkanBufferByDeviceName(t *testing.T) {
	devices := []VulkanDevice{
		{Index: 1, Name: "NVIDIA GeForce RTX 5070 Ti Laptop GPU"},
		{Index: 2, Name: "NVIDIA GeForce RTX 3060"},
	}
	cards := []gpumem.GPUCard{
		{Index: 0, Name: "NVIDIA GeForce RTX 5070 Ti Laptop GPU"},
		{Index: 1, Name: "NVIDIA GeForce RTX 3060"},
	}
	if got := matchVulkanBufferToCard("Vulkan1", devices, cards); got != 0 {
		t.Fatalf("Vulkan1 want card 0, got %d", got)
	}
	if got := matchVulkanBufferToCard("Vulkan2", devices, cards); got != 1 {
		t.Fatalf("Vulkan2 want card 1, got %d", got)
	}
}

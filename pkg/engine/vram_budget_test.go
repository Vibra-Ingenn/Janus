package engine

import (
	"testing"

	"janus/pkg/vramfit"
)

func TestVRAMCeilingBytesFromEnv(t *testing.T) {
	vramfit.ResetForTest()
	t.Setenv(VRAMCeilingEnvVar, "9728")
	got := VRAMCeilingBytesFromEnv()
	want := int64(9728 * 1024 * 1024)
	if got != want {
		t.Fatalf("VRAMCeilingBytesFromEnv() = %d, want %d", got, want)
	}
}

func TestVRAMCeilingBytesFromEnvFallsBackOnInvalidValue(t *testing.T) {
	vramfit.ResetForTest()
	t.Setenv(VRAMCeilingEnvVar, "nope")
	got := VRAMCeilingBytesFromEnv()
	if got <= 0 {
		t.Fatalf("VRAMCeilingBytesFromEnv() = %d, want positive budget", got)
	}
}


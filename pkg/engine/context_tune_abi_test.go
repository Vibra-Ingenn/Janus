package engine

import "testing"

// Values and offsets checked with offsetof()/llama.h from llama.cpp b12973.
func TestB12973ABIConstants(t *testing.T) {
	if modelProgressCBOffset != 48 || modelProgressDataOffset != 56 {
		t.Fatalf("progress callback offsets %d/%d, want 48/56", modelProgressCBOffset, modelProgressDataOffset)
	}
	if ctxOffFlashAttn != 52 || ctxOffTypeK != 104 || ctxOffTypeV != 108 {
		t.Fatal("context offsets drifted from b12973")
	}
	cases := map[int32]uint32{0: 0, 1: 1, 2: 0, -1: 0xFFFFFFFF}
	for in, want := range cases {
		if got := flashAttnSettingToStruct(in); got != want {
			t.Errorf("flash setting %d -> %d, want %d", in, got, want)
		}
	}
}

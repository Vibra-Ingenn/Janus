package vramfit

import "testing"

const gb = int64(1) << 30

func TestFitMultiGPU(t *testing.T) {
	cases := []struct {
		file, vram int64
		want       string
	}{
		{11 * gb, 12 * gb, "partly"},
		{(155 * gb) / 10, 24 * gb, "yes"},
		{30 * gb, 24 * gb, "partly"},
	}
	for _, c := range cases {
		if got := Fit(c.file, c.vram); got != c.want {
			t.Errorf("Fit(%d,%d)=%s want %s", c.file, c.vram, got, c.want)
		}
	}
}
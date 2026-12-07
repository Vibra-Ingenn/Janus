package main

import "testing"

func TestVersionOlder(t *testing.T) {
	cases := []struct {
		cur, lat string
		want     bool
	}{
		{"0.3.0", "v0.2.1", false},
		{"0.3.0", "v0.3.1", true},
		{"0.3.0", "v0.3.0", false},
		{"0.10.0", "0.9.0", false},
		{"0.2.0", "0.2.1", true},
		{"1.0.0", "v1.0.1", true},
	}
	for _, c := range cases {
		if got := versionOlder(c.cur, c.lat); got != c.want {
			t.Errorf("versionOlder(%q,%q)=%v want %v", c.cur, c.lat, got, c.want)
		}
	}
}

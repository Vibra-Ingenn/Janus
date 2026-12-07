package main

import (
	"strconv"
	"strings"
)

// versionOlder reports whether cur is strictly older than lat (simple numeric semver).
func versionOlder(cur, lat string) bool {
	cur = strings.TrimSpace(strings.TrimPrefix(cur, "v"))
	lat = strings.TrimSpace(strings.TrimPrefix(lat, "v"))
	if cur == "" || lat == "" || cur == lat {
		return false
	}
	cp := parseVersionParts(cur)
	lp := parseVersionParts(lat)
	for i := 0; i < 3; i++ {
		if cp[i] < lp[i] {
			return true
		}
		if cp[i] > lp[i] {
			return false
		}
	}
	return false
}

func parseVersionParts(s string) [3]int {
	var out [3]int
	parts := strings.Split(s, ".")
	for i := 0; i < len(parts) && i < 3; i++ {
		n, _ := strconv.Atoi(strings.TrimSpace(parts[i]))
		out[i] = n
	}
	return out
}

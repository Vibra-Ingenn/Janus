//go:build windows

package vramfit

import (
	"bytes"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func probeGraphicsDevices() []Device {
	cmd := exec.Command("nvidia-smi",
		"--query-gpu=index,name,memory.total,memory.used,memory.free",
		"--format=csv,noheader,nounits")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	devs := make([]Device, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 3 {
			continue
		}
		idx, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
		name := strings.TrimSpace(parts[1])
		total, _ := strconv.ParseInt(strings.TrimSpace(parts[2]), 10, 64)
		used := int64(0)
		free := int64(0)
		if len(parts) > 3 {
			used, _ = strconv.ParseInt(strings.TrimSpace(parts[3]), 10, 64)
		}
		if len(parts) > 4 {
			free, _ = strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64)
		} else if total > used {
			free = total - used
		}
		if total <= 0 {
			continue
		}
		devs = append(devs, Device{
			Index:    idx,
			Name:     name,
			TotalMiB: total,
			UsedMiB:  used,
			FreeMiB:  free,
			Enabled:  true,
		})
	}
	return devs
}

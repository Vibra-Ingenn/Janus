//go:build !windows

package vramfit

func probeGraphicsDevices() []Device {
	return nil
}
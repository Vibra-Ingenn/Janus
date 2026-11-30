package engine

import "janus/pkg/vramfit"

func SyncVRAMBudgetFromProbe() {
	vramfit.Warm()
	if GlobalBudget != nil {
		GlobalBudget.SetCeiling(vramfit.BudgetBytes())
	}
}

func VRAMBudgetBytes() int64 {
	return vramfit.BudgetBytes()
}

func GPUSummary() string {
	return vramfit.Summary()
}

func GPUDevices() []vramfit.Device {
	return vramfit.Devices()
}

func LiveGPUDevices() []vramfit.Device {
	return vramfit.LiveDevices()
}

func Fit(fileBytes, vramBytes int64) string {
	return vramfit.Fit(fileBytes, vramBytes)
}
package gpumem

import "testing"

func TestModelFitCPUOnly(t *testing.T) {
	if ModelFit(4<<30, 0) != "partly" {
		t.Fatal("zero budget should be partly")
	}
}

func TestModelFitOneCard(t *testing.T) {
	vram := int64(12 * 1024 * 1024 * 1024)
	small := int64(6 * 1024 * 1024 * 1024)
	if ModelFit(small, vram) != "yes" {
		t.Fatalf("6GB on 12GB want yes")
	}
	huge := int64(30 * 1024 * 1024 * 1024)
	if ModelFit(huge, vram) != "too_big" {
		t.Fatalf("30GB on 12GB want too_big")
	}
}

func TestModelFitTwoTwelveGBCards(t *testing.T) {
	budget := 2*(12<<30) - 2*VRAMSafetyMarginPerGPU
	file15_3 := int64(153 * 100 * 1024 * 1024)
	got := ModelFit(file15_3, budget)
	if got != "yes" {
		t.Fatalf("15.3 GB file on dual 12GB budget: Fit=%q want yes (budget=%.1f GB)", got, float64(budget)/(1<<30))
	}
}

func TestSplitVRAMBudgetNoSMI(t *testing.T) {
	t.Setenv(VRAMCeilingEnvVar, "")
	b := SplitVRAMBudgetBytes()
	if b < 0 {
		t.Fatal("negative budget")
	}
}

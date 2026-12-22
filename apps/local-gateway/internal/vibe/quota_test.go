package vibe

import "testing"

func TestParseWindowUnitStrategy(t *testing.T) {
	cases := []struct {
		name string
		in   map[string]any
		want float64
	}{
		// the "always 100%" bug: utilization:1 means 1%, not 100%.
		{"utilization=1 → 1%", map[string]any{"utilization": float64(1)}, 0.01},
		{"utilization=0.42 fraction", map[string]any{"utilization": float64(0.42)}, 0.42},
		{"utilization=87 percent", map[string]any{"utilization": float64(87)}, 0.87},
		{"used_percent=63", map[string]any{"used_percent": float64(63)}, 0.63},
		{"usedPercent=5", map[string]any{"usedPercent": float64(5)}, 0.05},
	}
	for _, c := range cases {
		got := parseWindow(c.in)
		if got == nil {
			t.Fatalf("%s: nil window", c.name)
		}
		if diff := got.Utilization - c.want; diff > 1e-9 || diff < -1e-9 {
			t.Errorf("%s: utilization = %v, want %v", c.name, got.Utilization, c.want)
		}
	}
	if parseWindow(map[string]any{}) != nil {
		t.Error("empty object should yield nil window")
	}
}

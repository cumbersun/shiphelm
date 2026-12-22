package usage

import (
	"encoding/json"
	"testing"
)

func TestParseClaudeWindows_fiveHourSevenDay(t *testing.T) {
	raw := `{"five_hour":{"utilization":0.3,"resets_at":1700000000},"seven_day":{"used_percent":5},"plan_type":"max"}`
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	p, s := parseClaudeWindows(m)
	if p == nil || p.UsedPercent != 30 {
		t.Fatalf("five_hour: %+v", p)
	}
	if s == nil || s.UsedPercent != 5 {
		t.Fatalf("seven_day: %+v", s)
	}
}

func TestParseClaudeWindows_primarySecondary(t *testing.T) {
	raw := `{"primary":{"used_percent":42,"window_minutes":300},"secondary":{"used_percent":10,"window_minutes":10080}}`
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	p, s := parseClaudeWindows(m)
	if p == nil || p.UsedPercent != 42 {
		t.Fatalf("primary: %+v", p)
	}
	if s == nil || s.UsedPercent != 10 {
		t.Fatalf("secondary: %+v", s)
	}
}

func TestParseCodexWindows_shortLongSlots(t *testing.T) {
	raw := `{"rate_limit":{"primary_window":{"used_percent":20,"limit_window_seconds":18000},"secondary_window":{"used_percent":8,"limit_window_seconds":604800}}}`
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	p, s := parseCodexWindows(m)
	if p == nil || p.UsedPercent != 20 {
		t.Fatalf("primary: %+v", p)
	}
	if s == nil || s.UsedPercent != 8 {
		t.Fatalf("secondary: %+v", s)
	}
}

func TestParseCodexWindows_freePlanSingleWindow(t *testing.T) {
	// Free 用户可能只有 7d primary —— 应落到 secondary 槽位而非错误的 5h primary
	raw := `{"rate_limit":{"primary_window":{"used_percent":12,"limit_window_seconds":604800}}}`
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatal(err)
	}
	p, s := parseCodexWindows(m)
	if p != nil {
		t.Fatalf("expected no short primary, got %+v", p)
	}
	if s == nil || s.UsedPercent != 12 {
		t.Fatalf("secondary: %+v", s)
	}
}

func TestParseUtilization_utilizationField(t *testing.T) {
	m := map[string]any{"utilization": 0.42}
	if got := parseUtilization(m); got != 42 {
		t.Fatalf("got %v", got)
	}
	m2 := map[string]any{"utilization": 1.0}
	if got := parseUtilization(m2); got != 1 {
		t.Fatalf("utilization=1 should mean 1%%, got %v", got)
	}
}

package usage

import (
	"strconv"
	"time"
)

// utilSlot 解析后的单窗口利用率与重置时间（0..1）。
type utilSlot struct {
	utilization   float64
	resetAt       *time.Time
	windowSeconds int
}

func floatFromAny(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return -1
	}
}

func intFromAny(v any, fallback int) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	default:
		return fallback
	}
}

func timeFromAny(v any) *time.Time {
	switch n := v.(type) {
	case float64:
		t := unixFromNumber(int64(n))
		return &t
	case int:
		t := unixFromNumber(int64(n))
		return &t
	case int64:
		t := unixFromNumber(n)
		return &t
	case string:
		if parsed, err := time.Parse(time.RFC3339, n); err == nil {
			return &parsed
		}
		if epoch, err := strconv.ParseInt(n, 10, 64); err == nil && epoch > 0 {
			t := unixFromNumber(epoch)
			return &t
		}
	default:
		return nil
	}
	return nil
}

func unixFromNumber(n int64) time.Time {
	if n > 1e12 {
		return time.UnixMilli(n)
	}
	return time.Unix(n, 0)
}

func stringField(m map[string]any, key string) string {
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func clampPercent(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func windowLabel(minutes int) string {
	switch {
	case minutes <= 360:
		return "5 小时"
	case minutes <= 1440:
		return "今日"
	default:
		return "本周"
	}
}

// parseUtilization 按字段名解析利用率，返回 0..100 的 used_percent。
func parseUtilization(m map[string]any) float64 {
	if u := floatFromAny(m["used_percent"]); u >= 0 {
		return clampPercent(u)
	}
	if u := floatFromAny(m["usedPercent"]); u >= 0 {
		return clampPercent(u)
	}
	if u := floatFromAny(m["used_percentage"]); u >= 0 {
		return clampPercent(u)
	}
	if u := floatFromAny(m["percentage"]); u >= 0 {
		return clampPercent(u)
	}
	if u := floatFromAny(m["utilization"]); u >= 0 {
		if u >= 1 {
			return clampPercent(u)
		}
		return clampPercent(u * 100)
	}
	return -1
}

func parseUtilSlot(m map[string]any) *utilSlot {
	if m == nil {
		return nil
	}
	used := parseUtilization(m)
	if used < 0 {
		return nil
	}
	resetKey := m["resets_at"]
	if resetKey == nil {
		resetKey = m["reset_at"]
	}
	if resetKey == nil {
		resetKey = m["resetAt"]
	}
	windowSeconds := 0
	if s := intFromAny(m["limit_window_seconds"], 0); s > 0 {
		windowSeconds = s
	} else if mins := intFromAny(m["windowDurationMins"], 0); mins > 0 {
		windowSeconds = mins * 60
	} else if mins := intFromAny(m["window_duration_mins"], 0); mins > 0 {
		windowSeconds = mins * 60
	} else if mins := intFromAny(m["window_minutes"], 0); mins > 0 {
		windowSeconds = mins * 60
	}
	return &utilSlot{
		utilization:   used / 100,
		resetAt:       timeFromAny(resetKey),
		windowSeconds: windowSeconds,
	}
}

func windowFromSlot(slot *utilSlot, defaultMinutes int) *Window {
	if slot == nil {
		return nil
	}
	mins := defaultMinutes
	if slot.windowSeconds > 0 {
		mins = slot.windowSeconds / 60
		if mins <= 0 {
			mins = defaultMinutes
		}
	}
	used := clampPercent(slot.utilization * 100)
	return &Window{
		UsedPercent:      used,
		RemainingPercent: clampPercent(100 - used),
		WindowMinutes:    mins,
		ResetsAt:         slot.resetAt,
		Label:            windowLabel(mins),
	}
}

// assignShortLongWindows 按窗口时长分 primary(短) / secondary(长)，兼容 Free 仅 7d 的情况。
func assignShortLongWindows(w1, w2 *utilSlot, shortDefaultMin, longDefaultMin int) (primary, secondary *Window) {
	const oneDay = 24 * 60 * 60
	isShort := func(w *utilSlot) bool {
		return w != nil && (w.windowSeconds <= 0 || w.windowSeconds < oneDay)
	}
	for _, w := range []*utilSlot{w1, w2} {
		if w == nil {
			continue
		}
		if isShort(w) && primary == nil {
			primary = windowFromSlot(w, shortDefaultMin)
		} else if secondary == nil {
			secondary = windowFromSlot(w, longDefaultMin)
		} else if primary == nil {
			primary = windowFromSlot(w, shortDefaultMin)
		}
	}
	return primary, secondary
}

func parseClaudeWindows(body map[string]any) (primary, secondary *Window) {
	wFive := parseUtilSlot(asMap(body["five_hour"]))
	if wFive == nil {
		wFive = parseUtilSlot(asMap(body["fiveHour"]))
	}
	wSeven := parseUtilSlot(asMap(body["seven_day"]))
	if wSeven == nil {
		wSeven = parseUtilSlot(asMap(body["sevenDay"]))
	}
	if wFive != nil || wSeven != nil {
		return windowFromSlot(wFive, 300), windowFromSlot(wSeven, 7*24*60)
	}
	wPrimary := parseUtilSlot(asMap(body["primary"]))
	wSecondary := parseUtilSlot(asMap(body["secondary"]))
	if wPrimary != nil || wSecondary != nil {
		p := windowFromSlot(wPrimary, 300)
		s := windowFromSlot(wSecondary, 7*24*60)
		if p != nil {
			p.Label = "5 小时"
		}
		if s != nil {
			s.Label = "本周"
		}
		return p, s
	}
	return nil, nil
}

func parseCodexWindows(body map[string]any) (primary, secondary *Window) {
	rate, _ := body["rate_limit"].(map[string]any)
	w1 := parseUtilSlot(asMap(rate["primary_window"]))
	if w1 == nil {
		w1 = parseUtilSlot(asMap(rate["primary"]))
	}
	w2 := parseUtilSlot(asMap(rate["secondary_window"]))
	if w2 == nil {
		w2 = parseUtilSlot(asMap(rate["secondary"]))
	}
	return assignShortLongWindows(w1, w2, 300, 7*24*60)
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

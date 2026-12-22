package vibe

import (
	"sync"
	"sync/atomic"
	"time"
)

const quotaInterval = 60 * time.Second

// QuotaPoller periodically fetches Claude + Codex usage and pushes snapshots into
// the store. Cursor has no usage endpoint (observe-only). Best-effort: any failure
// degrades to a snapshot with LastError set — it never blocks the approval loop.
type QuotaPoller struct {
	store   *Store
	enabled atomic.Bool
	once    sync.Once
	stop    chan struct{}
}

func NewQuotaPoller(store *Store) *QuotaPoller {
	return &QuotaPoller{store: store, stop: make(chan struct{})}
}

// SetEnabled starts/stops the 60s polling loop. Called when the Vibe panel mounts/unmounts.
func (p *QuotaPoller) SetEnabled(enabled bool) {
	p.enabled.Store(enabled)
	if enabled {
		p.once.Do(func() { go p.loop() })
		go p.tick() // immediate fetch on enable
	}
}

func (p *QuotaPoller) loop() {
	t := time.NewTicker(quotaInterval)
	defer t.Stop()
	for {
		select {
		case <-p.stop:
			return
		case <-t.C:
			if p.enabled.Load() {
				p.tick()
			}
		}
	}
}

func (p *QuotaPoller) tick() {
	p.store.SetQuota(fetchClaudeUsage())
	p.store.SetQuota(fetchCodexUsage())
}

// parseWindow normalises one rolling-window object into a QuotaWindow.
//
// Unit strategy (ported from Orbit quota/claude.ts + codex.ts): decide by field
// NAME, never by magnitude. The /usage endpoint sometimes sends `utilization: 1`
// meaning 1% (not 100%), so we divide by 100 when utilization >= 1. This is the
// fix for the "always 100%" bug.
func parseWindow(raw any) *QuotaWindow {
	d, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	var util float64
	have := false
	if v, ok := numField(d, "utilization"); ok {
		if v >= 1 {
			v = v / 100
		}
		util, have = v, true
	} else if v, ok := numField(d, "used_percent"); ok {
		util, have = v/100, true
	} else if v, ok := numField(d, "usedPercent"); ok {
		util, have = v/100, true
	} else if v, ok := numField(d, "used_percentage"); ok {
		util, have = v/100, true
	}
	if !have {
		return nil
	}
	if util < 0 {
		util = 0
	}
	if util > 1 {
		util = 1
	}
	w := &QuotaWindow{Utilization: util}
	for _, k := range []string{"resets_at", "resetAt", "reset_at"} {
		if v, ok := numField(d, k); ok {
			ts := int64(v)
			if ts < 1e12 {
				ts *= 1000
			}
			w.ResetAt = &ts
			break
		}
	}
	if v, ok := numField(d, "limit_window_seconds"); ok {
		s := int64(v)
		w.WindowSeconds = &s
	} else if v, ok := numField(d, "windowDurationMins"); ok {
		s := int64(v) * 60
		w.WindowSeconds = &s
	}
	return w
}

func numField(m map[string]any, k string) (float64, bool) {
	if f, ok := m[k].(float64); ok {
		return f, true
	}
	return 0, false
}

func strField(m map[string]any, k string) *string {
	if s, ok := m[k].(string); ok && s != "" {
		return &s
	}
	return nil
}

package metrics

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func TestAbeeMetricsRecordProxyAndLarkOutcomes(t *testing.T) {
	registry := prometheus.NewRegistry()
	if err := initAbeeMetrics(registry); err != nil {
		t.Fatalf("initAbeeMetrics() error = %v", err)
	}

	IncAbeeProxyReject("/api/abee/limen/threads", "unauthorized")
	ObserveAbeeProxyCall("/api/abee/limen/threads/:id/runs/stream", "2xx", 1500*time.Millisecond)
	IncAbeeLarkMessage()
	ObserveAbeeLarkTurn("success", 2*time.Second)
	ObserveAbeeLarkFirstReply(400 * time.Millisecond)
	IncAbeeLarkStreamEvent("messages")
	IncAbeeLarkContinuation("dismiss")
	ObserveAbeeLimenCall("runs_stream", "2xx", 3*time.Second)

	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	found := make(map[string]*dto.MetricFamily, len(families))
	for _, family := range families {
		found[family.GetName()] = family
	}
	for _, name := range []string{
		"aicp_abee_proxy_requests_total",
		"aicp_abee_proxy_duration_milliseconds",
		"aicp_abee_lark_messages_total",
		"aicp_abee_lark_turns_total",
		"aicp_abee_lark_turn_duration_milliseconds",
		"aicp_abee_lark_first_reply_milliseconds",
		"aicp_abee_lark_stream_events_total",
		"aicp_abee_lark_continuations_total",
		"aicp_abee_limen_calls_total",
		"aicp_abee_limen_call_duration_milliseconds",
	} {
		if found[name] == nil {
			t.Errorf("missing metric family %q", name)
		}
	}
	if got := counterByLabel(t, found, "aicp_abee_proxy_requests_total", "result", "unauthorized"); got != 1 {
		t.Errorf("unauthorized rejects = %v, want 1", got)
	}
	if got := counterByLabel(t, found, "aicp_abee_proxy_requests_total", "result", "2xx"); got != 1 {
		t.Errorf("2xx proxy calls = %v, want 1", got)
	}
	if got := histogramCount(t, found, "aicp_abee_proxy_duration_milliseconds", "route", "/api/abee/limen/threads/:id/runs/stream"); got != 1 {
		t.Errorf("proxy duration samples = %v, want 1", got)
	}
	if got := counterByLabel(t, found, "aicp_abee_lark_turns_total", "result", "success"); got != 1 {
		t.Errorf("successful turns = %v, want 1", got)
	}
	if got := counterByLabel(t, found, "aicp_abee_lark_continuations_total", "kind", "dismiss"); got != 1 {
		t.Errorf("dismiss continuations = %v, want 1", got)
	}
}

func counterByLabel(t *testing.T, families map[string]*dto.MetricFamily, name, label, value string) float64 {
	t.Helper()
	family := families[name]
	if family == nil {
		t.Fatalf("missing family %s", name)
	}
	for _, metric := range family.Metric {
		for _, item := range metric.GetLabel() {
			if item.GetName() == label && item.GetValue() == value {
				return metric.GetCounter().GetValue()
			}
		}
	}
	return 0
}

func histogramCount(t *testing.T, families map[string]*dto.MetricFamily, name, label, value string) uint64 {
	t.Helper()
	family := families[name]
	if family == nil {
		t.Fatalf("missing family %s", name)
	}
	for _, metric := range family.Metric {
		for _, item := range metric.GetLabel() {
			if item.GetName() == label && item.GetValue() == value {
				return metric.GetHistogram().GetSampleCount()
			}
		}
	}
	return 0
}

package metrics

import (
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func TestCollaborationMetricsExposeRequiredFamilies(t *testing.T) {
	registry := prometheus.NewRegistry()
	if err := initCollaborationMetrics(registry); err != nil {
		t.Fatalf("initCollaborationMetrics() error = %v", err)
	}

	ObserveCollaborationAssessmentAttempt("succeeded", 150*time.Millisecond)
	SetCollaborationAssessmentPending(3)
	IncCollaborationNotificationTask("ts_customer_service", "succeeded")
	ObserveCollaborationNotificationDeliveryLatency("ts_customer_service", 2*time.Second)
	IncCollaborationNotificationRetry("ts_customer_service")
	IncCollaborationNotificationFailedFinal("ts_customer_service")

	families, err := registry.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	found := make(map[string]*dto.MetricFamily, len(families))
	for _, family := range families {
		found[family.GetName()] = family
	}
	for _, name := range []string{
		"aicp_collaboration_assessment_attempt_total",
		"aicp_collaboration_assessment_duration_ms",
		"aicp_collaboration_assessment_pending_count",
		"aicp_collaboration_notification_task_total",
		"aicp_collaboration_notification_delivery_latency_ms",
		"aicp_collaboration_notification_retry_total",
		"aicp_collaboration_notification_failed_final_total",
	} {
		if found[name] == nil {
			t.Errorf("missing metric family %q", name)
		}
	}
	assertMetricValue(t, found, "aicp_collaboration_assessment_attempt_total", 1)
	assertMetricValue(t, found, "aicp_collaboration_assessment_pending_count", 3)
	assertMetricValue(t, found, "aicp_collaboration_notification_task_total", 1)
	assertMetricValue(t, found, "aicp_collaboration_notification_retry_total", 1)
	assertMetricValue(t, found, "aicp_collaboration_notification_failed_final_total", 1)
	assertHistogramSample(t, found, "aicp_collaboration_assessment_duration_ms")
	assertHistogramSample(t, found, "aicp_collaboration_notification_delivery_latency_ms")
}

func assertMetricValue(t *testing.T, families map[string]*dto.MetricFamily, name string, want float64) {
	t.Helper()
	family := families[name]
	if family == nil || len(family.Metric) != 1 {
		t.Fatalf("metric family %q = %#v", name, family)
	}
	metric := family.Metric[0]
	got := metric.GetCounter().GetValue()
	if family.GetType() == dto.MetricType_GAUGE {
		got = metric.GetGauge().GetValue()
	}
	if got != want {
		t.Errorf("metric %q = %v, want %v", name, got, want)
	}
}

func assertHistogramSample(t *testing.T, families map[string]*dto.MetricFamily, name string) {
	t.Helper()
	family := families[name]
	if family == nil || len(family.Metric) != 1 || family.Metric[0].GetHistogram().GetSampleCount() != 1 {
		t.Errorf("histogram %q must contain one sample", name)
	}
}

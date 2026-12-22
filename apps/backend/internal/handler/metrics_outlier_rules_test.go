package handler

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsOutlierRulesParseAndEcho(t *testing.T) {
	f := parseMetricsFilter(httptest.NewRequest("GET", "/?deliveryCycleMinDays=0.25&deliveryCycleMaxDays=40&deliveryStageWaitMaxDays=12.5", nil))
	got := f.echo()
	if got.DeliveryCycleMinDays != 0.25 || got.DeliveryCycleMaxDays != 40 || got.DeliveryStageWaitMaxDays != 12.5 {
		t.Fatalf("effective rules not echoed: %+v", got)
	}
	defaults := parseMetricsFilter(httptest.NewRequest("GET", "/", nil)).echo()
	if defaults.DeliveryCycleMinDays != 0.1 || defaults.DeliveryCycleMaxDays != 31 || defaults.DeliveryStageWaitMaxDays != 31 {
		t.Fatalf("unexpected defaults: %+v", defaults)
	}
	for _, query := range []string{
		"deliveryCycleMinDays=NaN&deliveryCycleMaxDays=Infinity&deliveryStageWaitMaxDays=-1",
		"deliveryCycleMinDays=40&deliveryCycleMaxDays=20",
		"deliveryCycleMinDays=-1&deliveryCycleMaxDays=0&deliveryStageWaitMaxDays=garbage",
	} {
		f := parseMetricsFilter(httptest.NewRequest("GET", "/?"+query, nil)).echo()
		if f.DeliveryCycleMinDays != 0.1 || f.DeliveryCycleMaxDays != 31 || f.DeliveryStageWaitMaxDays != 31 {
			t.Fatalf("invalid rules must fall back to safe defaults: %+v", f)
		}
	}
}

func TestMetricsOutlierRulesPropagateToAllDeliveryQueries(t *testing.T) {
	rules := deliveryOutlierRules{MinDays: 0.25, MaxDays: 40, StageWaitDays: 12.5}
	queries := map[string]string{
		"summary":    deliveryCycleOverviewQuery("r.deleted_at is null", true, rules),
		"shared":     deliveryCycleSharedAggregatesQuery("r.deleted_at is null", true, rules),
		"segments":   deliveryCycleSegmentsQuery("r.deleted_at is null", true, rules),
		"roles":      deliveryCycleRoleSegmentsQuery("r.deleted_at is null", true, rules),
		"priority":   deliveryCyclePrioritySegmentsQuery("r.deleted_at is null", true, rules),
		"complexity": deliveryCycleComplexitySegmentsQuery("r.deleted_at is null", true, rules),
		"forms":      deliveryCycleFormSegmentsQuery("r.deleted_at is null", true, rules),
		"trend":      deliveryCycleTrendQuery("r.deleted_at is null", true, rules),
		"details":    deliveryCycleDetailsQuery("r.deleted_at is null", "", 1, true, metricsPage{Limit: 20}, rules),
		"business":   businessDeliveryAggregateQuery("r.deleted_at is null", "r.deleted_at is null", "true", true, rules),
	}
	for name, query := range queries {
		if !strings.Contains(query, "between 21600 and 3456000") || !strings.Contains(query, "interval '12.5 days'") {
			t.Errorf("%s does not use the selected rules", name)
		}
	}
	exclusions := deliveryCycleExclusionsQuery("r.deleted_at is null", true, metricsPage{Limit: 20}, rules)
	if !strings.Contains(exclusions, "< 21600") || !strings.Contains(exclusions, "> 3456000") || !strings.Contains(exclusions, "interval '12.5 days'") {
		t.Fatal("exclusions disagree with effective rules")
	}
	reason := deliveryCycleExclusionReasonText("delivery_cycle_too_long", rules)
	if !strings.Contains(reason, "40 天") {
		t.Fatalf("stale exclusion reason: %s", reason)
	}
	disabled := deliveryCycleOverviewQuery("r.deleted_at is null", false, rules)
	if strings.Contains(disabled, "between 21600") || strings.Contains(disabled, "abnormal_delivery_stage_waits") {
		t.Fatal("disabled exclusion must ignore configured limits")
	}
}

func TestConfiguredDeliveryMinimumDoesNotChangeNodeDurationMinimum(t *testing.T) {
	rules := deliveryOutlierRules{MinDays: 7, MaxDays: 31, StageWaitDays: 12}
	query := nodeDwellSampleBoundsJoinWhere("sample", true, rules)
	if !strings.Contains(query, "sample.dwell_seconds >= 8640") || !strings.Contains(query, "sample.waiting_seconds <= 1036800") {
		t.Fatalf("unexpected node validity rules: %s", query)
	}
}

package metrics

import (
	"context"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

func TestObserveGatewayPullRoleDoesNotWaitForLookup(t *testing.T) {
	beforeBE := gatewayCounter(t, "aicp_gateway_pull_roles_total", "role_key", "BE")
	beforeFE := gatewayCounter(t, "aicp_gateway_pull_roles_total", "role_key", "FE")
	beforeUnknown := gatewayCounter(t, "aicp_gateway_pull_roles_total", "role_key", "unknown")
	entered := make(chan struct{})
	release := make(chan struct{})

	started := time.Now()
	ObserveGatewayPullRole("user-1", func(context.Context, string) ([]string, error) {
		close(entered)
		<-release
		return []string{" BE ", "BE", "FE", ""}, nil
	})
	if time.Since(started) > 200*time.Millisecond {
		t.Fatal("role lookup blocked the caller")
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("role lookup did not start")
	}
	if got := gatewayCounter(t, "aicp_gateway_pull_roles_total", "role_key", "BE") - beforeBE; got != 0 {
		t.Fatalf("role recorded before lookup finished: %v", got)
	}
	close(release)
	waitForGatewayCounter(t, "aicp_gateway_pull_roles_total", "role_key", "BE", beforeBE+1)
	if got := gatewayCounter(t, "aicp_gateway_pull_roles_total", "role_key", "FE") - beforeFE; got != 1 {
		t.Fatalf("FE roles = %v, want 1", got)
	}

	ObserveGatewayPullRole("user-2", func(context.Context, string) ([]string, error) {
		return nil, context.DeadlineExceeded
	})
	waitForGatewayCounter(t, "aicp_gateway_pull_roles_total", "role_key", "unknown", beforeUnknown+1)
}

func waitForGatewayCounter(t *testing.T, name, label, value string, want float64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if gatewayCounter(t, name, label, value) == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s{%s=%s} = %v, want %v", name, label, value, gatewayCounter(t, name, label, value), want)
}

func TestGatewayMetricsRecordLaunchPullVersionAndCallback(t *testing.T) {
	launchesBefore := gatewayCounter(t, "aicp_gateway_launches_total", "platform", "cursor")
	pullsBefore := gatewayCounter(t, "aicp_gateway_pulls_total", "result", "4xx")
	versionsBefore := gatewayCounter(t, "aicp_gateway_versions_total", "parse", "unparsed")
	callbacksBefore := gatewayCounter(t, "aicp_gateway_callbacks_total", "result", "duplicate")
	latencyBefore := gatewayHistogramCount(t, "aicp_gateway_pull_latency_milliseconds")
	durationBefore := gatewayHistogramCount(t, "aicp_gateway_callback_duration_milliseconds")

	IncGatewayLaunch(" Cursor ")
	IncGatewayPull("components", "codex-cli", 400)
	IncGatewayVersion("components", "local-dev")
	IncGatewayVersion("prompt", "v0.4.2")
	if got := GatewayStatusCallbackResult("running", "running"); got != "duplicate" {
		t.Fatalf("repeated status = %q, want duplicate", got)
	}
	IncGatewayCallback("status", "duplicate")
	if got := GatewayResultCallbackResult("success"); got != "duplicate" {
		t.Fatalf("repeated result = %q, want duplicate", got)
	}
	ObserveGatewayResultDuration(time.Now().Add(-2*time.Second).Unix(), time.Now(), "duplicate")
	ObserveGatewayFirstPull("pending", time.Now().Add(-1500*time.Millisecond), time.Now())
	ObserveGatewayFirstPull("running", time.Now().Add(-time.Second), time.Now())

	if got := gatewayCounter(t, "aicp_gateway_launches_total", "platform", "cursor") - launchesBefore; got != 1 {
		t.Fatalf("cursor launches = %v, want 1", got)
	}
	if got := gatewayCounter(t, "aicp_gateway_pulls_total", "result", "4xx") - pullsBefore; got != 1 {
		t.Fatalf("4xx pulls = %v, want 1", got)
	}
	if got := gatewayCounter(t, "aicp_gateway_versions_total", "parse", "unparsed") - versionsBefore; got != 1 {
		t.Fatalf("unparsed versions = %v, want 1", got)
	}
	if version, parse := gatewayVersionLabel("local-dev"); version != "unparsed" || parse != "unparsed" {
		t.Fatalf("local-dev label = %s/%s, want unparsed/unparsed", version, parse)
	}
	if version, parse := gatewayVersionLabel("v0.4.2"); version != "0.4.2" || parse != "ok" {
		t.Fatalf("v0.4.2 label = %s/%s, want 0.4.2/ok", version, parse)
	}
	if got := gatewayCounter(t, "aicp_gateway_callbacks_total", "result", "duplicate") - callbacksBefore; got != 1 {
		t.Fatalf("duplicate callbacks = %v, want 1", got)
	}
	if got := gatewayHistogramCount(t, "aicp_gateway_pull_latency_milliseconds") - latencyBefore; got != 1 {
		t.Fatalf("first-pull samples = %v, want 1", got)
	}
	if got := gatewayHistogramCount(t, "aicp_gateway_callback_duration_milliseconds") - durationBefore; got != 1 {
		t.Fatalf("callback duration samples = %v, want 1", got)
	}
}

func gatewayCounter(t *testing.T, name, label, value string) float64 {
	t.Helper()
	family := gatewayFamily(t, name)
	if family == nil {
		return 0
	}
	var total float64
	for _, metric := range family.Metric {
		for _, item := range metric.GetLabel() {
			if item.GetName() == label && item.GetValue() == value {
				total += metric.GetCounter().GetValue()
			}
		}
	}
	return total
}

func gatewayHistogramCount(t *testing.T, name string) uint64 {
	t.Helper()
	family := gatewayFamily(t, name)
	if family == nil {
		return 0
	}
	var total uint64
	for _, metric := range family.Metric {
		total += metric.GetHistogram().GetSampleCount()
	}
	return total
}

func gatewayFamily(t *testing.T, name string) *dto.MetricFamily {
	t.Helper()
	families, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatalf("Gather() error = %v", err)
	}
	for _, family := range families {
		if family.GetName() == name {
			return family
		}
	}
	return nil
}

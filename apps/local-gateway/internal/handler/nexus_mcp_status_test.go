package handler

import "testing"

func TestDetectNexusMCPStatusNeedsToken(t *testing.T) {
	t.Setenv("NEXUS_TOKEN", "")

	status := detectNexusMCPStatus()

	if status.Status != "needs_token" {
		t.Fatalf("status = %q, want needs_token", status.Status)
	}
	if status.Error == "" {
		t.Fatal("expected token setup guidance")
	}
}

func TestDetectNexusMCPStatusTokenOnlyIsNotReady(t *testing.T) {
	t.Setenv("NEXUS_TOKEN", "token")

	status := detectNexusMCPStatus()

	if status.Status != "mcp_unavailable" {
		t.Fatalf("status = %q, want mcp_unavailable", status.Status)
	}
	if !status.TokenConfigured || status.HostConfigured {
		t.Fatalf("unexpected readiness details: %#v", status)
	}
}

func TestDetectNexusMCPStatusAcceptsReportedReadyFromHost(t *testing.T) {
	t.Setenv("NEXUS_MCP_HEALTH_STATUS", "ready")

	status := detectNexusMCPStatus()

	if status.Status != "ready" {
		t.Fatalf("status = %q, want ready", status.Status)
	}
	if status.TokenConfigured || !status.HostConfigured || status.HealthCheckMode != "reported" {
		t.Fatalf("unexpected readiness details: %#v", status)
	}
}

func TestDetectNexusMCPStatusReadyWithCommandHealth(t *testing.T) {
	t.Setenv("NEXUS_TOKEN", "token")
	t.Setenv("NEXUS_MCP_SEARCH_HEALTH_CMD", "printf 'ready'")

	status := detectNexusMCPStatus()

	if status.Status != "ready" {
		t.Fatalf("status = %q, want ready", status.Status)
	}
	if !status.TokenConfigured || !status.HostConfigured || status.HealthCheckMode != "command" {
		t.Fatalf("unexpected readiness details: %#v", status)
	}
}

func TestDetectNexusMCPStatusUsesReportedHostStatus(t *testing.T) {
	t.Setenv("NEXUS_TOKEN", "token")
	t.Setenv("NEXUS_MCP_HEALTH_STATUS", "token_expired")
	t.Setenv("NEXUS_MCP_HEALTH_ERROR", "token expired")

	status := detectNexusMCPStatus()

	if status.Status != "token_expired" {
		t.Fatalf("status = %q, want token_expired", status.Status)
	}
	if status.Error == "" {
		t.Fatal("expected error detail")
	}
}

func TestNexusMCPStatusFromTextCoversErrorStates(t *testing.T) {
	cases := map[string]string{
		"permission_denied":  "permission_denied",
		"index unavailable":  "search_unavailable",
		"connection refused": "mcp_unavailable",
	}
	for input, want := range cases {
		got := nexusMCPStatusFromText(input, "")
		if got.Status != want {
			t.Fatalf("input %q status = %q, want %q", input, got.Status, want)
		}
	}
}

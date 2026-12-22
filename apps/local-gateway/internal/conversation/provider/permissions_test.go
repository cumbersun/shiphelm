package provider

import (
	"context"
	"testing"
	"time"
)

func TestPermissionModes(t *testing.T) {
	for _, tc := range []struct{ mode, policy, sandbox, reviewer string }{{"ask", "on-request", "workspace-write", "user"}, {"auto", "on-request", "workspace-write", "auto_review"}, {"full", "never", "danger-full-access", "user"}, {"", "on-request", "workspace-write", "user"}} {
		p, e := codexPermissionParams(tc.mode)
		if e != nil || p["approvalPolicy"] != tc.policy || p["sandbox"] != tc.sandbox || p["approvalsReviewer"] != tc.reviewer {
			t.Fatalf("%s: %v %v", tc.mode, p, e)
		}
	}
	if _, e := codexPermissionParams("other"); e == nil {
		t.Fatal("unknown permissions accepted")
	}
}
func TestApprovalBrokerScopesAndConsumesOnce(t *testing.T) {
	b := NewApprovalBroker()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan bool, 1)
	go func() { ok, _ := b.Request(ctx, "run", "command", map[string]any{"command": "pwd"}); result <- ok }()
	var rows []ApprovalRequest
	for i := 0; i < 100; i++ {
		rows = b.Pending("run")
		if len(rows) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(rows) != 1 {
		t.Fatal("missing request")
	}
	if b.Decide("other", rows[0].ID, true) == nil {
		t.Fatal("wrong run accepted")
	}
	if e := b.Decide("run", rows[0].ID, false); e != nil {
		t.Fatal(e)
	}
	if <-result {
		t.Fatal("denial ignored")
	}
	if b.Decide("run", rows[0].ID, true) == nil {
		t.Fatal("duplicate approval")
	}
	if len(b.Pending("run")) != 0 {
		t.Fatal("stale request")
	}
}

func TestApprovalCancellationAndGrantScope(t *testing.T) {
	b := NewApprovalBroker()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := b.Request(ctx, "r", "permissions", map[string]any{}); done <- err }()
	var rows []ApprovalRequest
	for i := 0; i < 100; i++ {
		rows = b.Pending("r")
		if len(rows) > 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if len(rows) != 1 {
		t.Fatal("missing approval")
	}
	cancel()
	if b.Decide("r", rows[0].ID, true) == nil {
		t.Fatal("cancelled run approved")
	}
	if <-done == nil {
		t.Fatal("missing cancellation")
	}
	p := map[string]any{"permissions": map[string]any{"network": map[string]any{"enabled": true}, "fileSystem": map[string]any{"write": []string{"/explicit"}}}}
	deny := codexApprovalResult("item/permissions/requestApproval", p, false).(map[string]any)
	if len(deny["permissions"].(map[string]any)) != 0 {
		t.Fatal("denial granted access")
	}
	allow := codexApprovalResult("item/permissions/requestApproval", p, true).(map[string]any)
	if allow["scope"] != "turn" {
		t.Fatal("session-wide grant")
	}
	decision := codexApprovalResult("item/commandExecution/requestApproval", map[string]any{"availableDecisions": []any{"cancel"}}, true).(map[string]any)
	if decision["decision"] == "accept" {
		t.Fatal("unsupported decision granted")
	}
}

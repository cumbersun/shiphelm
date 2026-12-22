package bugprogressv1

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	taskenginev1 "gateai_aicp/packages/data-platform-contract/taskengine/v1"
)

func TestBugEventRoundTripAndIsolation(t *testing.T) {
	event := Event{EventID: "event-1", EventType: EventTypeTriggered, SchemaVersion: 1,
		WorkspaceID: "space-1", BugID: "bug-1", WorkItemType: "bug", ProgressRevision: 3,
		OccurredAt: time.Date(2026, 10, 22, 1, 0, 0, 0, time.UTC), TriggerCause: CauseFieldChanged,
		ChangedFields: []string{"status", "assigneeUserIds"}, OldAssigneeUserIDs: []string{"a"}, NewAssigneeUserIDs: []string{"b", "c"}}
	raw, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeEvent(raw)
	if err != nil || decoded.BugID != event.BugID || len(decoded.NewAssigneeUserIDs) != 2 {
		t.Fatalf("decoded=%+v err=%v", decoded, err)
	}
	if _, err := taskenginev1.DecodeEvent(raw); err == nil {
		t.Fatal("old task decoder accepted Bug event")
	}
	if !strings.Contains(string(raw), `"progressRevision":3`) {
		t.Fatalf("wire contract changed: %s", raw)
	}
	for _, payload := range []string{
		strings.Replace(string(raw), `"workItemType":"bug"`, `"workItemType":"requirement"`, 1),
		strings.Replace(string(raw), `"progressRevision":3`, `"progressRevision":0`, 1),
		strings.Replace(string(raw), `"status"`, `"comment"`, 1),
		strings.TrimSuffix(string(raw), "}") + `,"taskKind":"bug"}`,
		string(raw) + `{}`,
	} {
		if _, err := DecodeEvent([]byte(payload)); err == nil {
			t.Fatalf("accepted malformed event: %s", payload)
		}
	}
}

func TestBugContextNormalization(t *testing.T) {
	for severity, priority := range map[string]string{"blocker": "P0", "critical": "P1", "major": "P2", "minor": "P3", "trivial": "P4"} {
		if got := Priority(severity); got != priority {
			t.Fatalf("%s: %s", severity, got)
		}
	}
	if Priority("invalid") != "" {
		t.Fatal("invalid severity must not become P3")
	}
	if !IsOnline("prod") || !IsOnline("canary") || IsOnline("test") || IsOnline("") {
		t.Fatal("online phase mismatch")
	}
	ids := CanonicalIDs([]string{"b", "a", "b", "", " a "})
	if strings.Join(ids, ",") != "a,b" {
		t.Fatalf("ids=%v", ids)
	}
	if CanonicalIDs(nil) == nil {
		t.Fatal("empty assignees must serialize as []")
	}
}

package taskprogress

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
)

// Both services check the shared Go contract against fixed JSON wire examples.
func TestBugProgressJSONContract(t *testing.T) {
	raw, err := os.ReadFile("../../../../docs/requirements/2026/REQ-5908/contract/bug-progress-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixtures map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]any{
		"event": &bugv1.Event{}, "context": &bugv1.Context{}, "removedContext": &bugv1.Context{},
		"resultRequest": &bugv1.ResultRequest{}, "dataErrorResult": &bugv1.Result{}, "resultResponse": &bugv1.ResultResponse{},
		"scanRequest": &bugv1.ScanRequest{}, "scanResponse": &bugv1.ScanResponse{}, "emptyScanResponse": &bugv1.ScanResponse{},
	} {
		t.Run(name, func(t *testing.T) {
			decoder := json.NewDecoder(bytes.NewReader(fixtures[name]))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(target); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(target)
			if err != nil {
				t.Fatal(err)
			}
			var expected, got any
			if err := json.Unmarshal(fixtures[name], &expected); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(encoded, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(expected, got) {
				t.Fatalf("wire fields, omission or array shape changed: %s", encoded)
			}
		})
	}
	var event bugv1.Event
	if err := json.Unmarshal(fixtures["event"], &event); err != nil {
		t.Fatal(err)
	}
	if err := event.Validate(); err != nil {
		t.Fatal(err)
	}
	var request bugv1.ResultRequest
	if err := json.Unmarshal(fixtures["resultRequest"], &request); err != nil {
		t.Fatal(err)
	}
	if err := ValidateBugResult(request.BugID, request); err != nil {
		t.Fatal(err)
	}
	// Unmarshal into a fresh value so omitted deadline fields are absent too.
	var dataError bugv1.Result
	if err := json.Unmarshal(fixtures["dataErrorResult"], &dataError); err != nil {
		t.Fatal(err)
	}
	request.Result = dataError
	if err := ValidateBugResult(request.BugID, request); err != nil {
		t.Fatal(err)
	}
}

func TestBugProtocolNormalizationAndEventValidation(t *testing.T) {
	for severity, priority := range map[string]string{"blocker": "P0", "critical": "P1", "major": "P2", "minor": "P3", "trivial": "P4", "invalid": ""} {
		if got := bugv1.Priority(severity); got != priority {
			t.Fatalf("severity %s: got %s", severity, got)
		}
	}
	if !bugv1.IsOnline("prod") || !bugv1.IsOnline("canary") || bugv1.IsOnline("test") {
		t.Fatal("online phase changed")
	}
	if ids := bugv1.CanonicalIDs([]string{"b", "a", "b", "", " a "}); strings.Join(ids, ",") != "a,b" || bugv1.CanonicalIDs(nil) == nil {
		t.Fatal("handlers must be canonical JSON arrays")
	}
	event := bugv1.Event{EventID: "event", EventType: bugv1.EventTypeTriggered, SchemaVersion: 1, WorkspaceID: "space", BugID: "bug", WorkItemType: "bug", ProgressRevision: 1,
		OccurredAt: validBugResult().ContextFetchedAt, TriggerCause: bugv1.CauseFieldChanged, ChangedFields: []string{"status"}, OldAssigneeUserIDs: []string{}, NewAssigneeUserIDs: []string{}}
	for name, mutate := range map[string]func(*bugv1.Event){
		"wrong version":  func(e *bugv1.Event) { e.SchemaVersion = 2 },
		"wrong type":     func(e *bugv1.Event) { e.WorkItemType = "requirement" },
		"zero revision":  func(e *bugv1.Event) { e.ProgressRevision = 0 },
		"missing fields": func(e *bugv1.Event) { e.ChangedFields = nil },
		"comment change": func(e *bugv1.Event) { e.ChangedFields = []string{"comment"} },
		"wrong cause":    func(e *bugv1.Event) { e.TriggerCause = "DAILY_SCAN" },
		"null handlers":  func(e *bugv1.Event) { e.NewAssigneeUserIDs = nil },
	} {
		t.Run(name, func(t *testing.T) {
			bad := event
			mutate(&bad)
			if err := bad.Validate(); err == nil {
				t.Fatal("invalid event accepted")
			}
		})
	}
}

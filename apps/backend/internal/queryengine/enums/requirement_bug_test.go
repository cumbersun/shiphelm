package enums

import "testing"

func TestRequirementBugOptionsReuseBugStatusAndSeverity(t *testing.T) {
	status, ok := GetStaticFieldOptions("requirement_bug", "status")
	if !ok {
		t.Fatal("requirement_bug status options missing")
	}
	if len(status) != len(BugStatusOptions) {
		t.Fatalf("status options=%d, want %d", len(status), len(BugStatusOptions))
	}

	severity, ok := GetStaticFieldOptions("requirement_bug", "severity")
	if !ok {
		t.Fatal("requirement_bug severity options missing")
	}
	if len(severity) != len(BugSeverityOptions) {
		t.Fatalf("severity options=%d, want %d", len(severity), len(BugSeverityOptions))
	}
}

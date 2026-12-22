package transflow

import (
	"testing"
	"time"
)

func TestInferFinalStatus(t *testing.T) {
	for _, status := range []string{"COMPLETED", "TERMINATED", "CANCELLED", " completed "} {
		if !InferFinal(status) {
			t.Fatalf("InferFinal(%q) = false", status)
		}
	}
	for _, status := range []string{"TRANSLATING", "PENDING", "UNKNOWN_NEW_STATUS", ""} {
		if InferFinal(status) {
			t.Fatalf("InferFinal(%q) = true", status)
		}
	}
}

func TestInferFinalStatusUsesCallbackLabelForNumericEnums(t *testing.T) {
	for _, label := range []string{"已完成", "已终止", "已取消", "COMPLETED", "TERMINATED", "CANCELLED"} {
		if !InferFinalStatus("9", label) {
			t.Fatalf("InferFinalStatus with terminal label %q = false", label)
		}
	}
	if InferFinalStatus("3", "中到英翻译中") {
		t.Fatal("non-terminal callback label was classified as final")
	}
}

func TestUnknownStatusIsReportedOnceAndRemainsNonFinal(t *testing.T) {
	status := "UNRECOGNISED_TEST_STATUS"
	if !FirstUnknownStatus(status) {
		t.Fatal("first unknown status was not reported")
	}
	if FirstUnknownStatus(status) {
		t.Fatal("unknown status was reported more than once")
	}
	if InferFinal(status) || FirstUnknownStatus("TRANSLATING") || FirstUnknownStatus("COMPLETED") {
		t.Fatal("known statuses were classified incorrectly")
	}
}

func TestSnapshotValidation(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	valid := Snapshot{
		RequirementID:     "req-1",
		OrderID:           "tf-1",
		AssociationStatus: AssociationActive,
		UpdatedAt:         now,
		Order: OrderSnapshot{
			TaskTitle:  "Title",
			StatusCode: "TRANSLATING",
			DetailURL:  "https://trans-flow.halftrust.xyz/translation-tasks/tf-1",
			CreatedAt:  now.Add(-time.Hour),
		},
		LinkedAt: &now,
	}
	if err := valid.Validate("trans-flow.halftrust.xyz"); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}

	invalid := valid
	invalid.Order.DetailURL = "http://trans-flow.halftrust.xyz/translation-tasks/tf-1"
	if err := invalid.Validate("trans-flow.halftrust.xyz"); err == nil {
		t.Fatal("insecure detail URL accepted")
	}
	invalid = valid
	invalid.Order.DetailURL = "https://evil.example/translation-tasks/tf-1"
	if err := invalid.Validate("trans-flow.halftrust.xyz"); err == nil {
		t.Fatal("unexpected detail URL host accepted")
	}
	invalid = valid
	invalid.LinkedAt = nil
	if err := invalid.Validate("trans-flow.halftrust.xyz"); err == nil {
		t.Fatal("ACTIVE snapshot without linkedAt accepted")
	}
}

func TestValidOrderIDRejectsURIReservedCharacters(t *testing.T) {
	for _, id := range []string{
		"689da2445781c697b6b2ed0c&",
		"689da2445781c697b6b2ed0c&type=1",
		"689da2445781c697b6b2ed0c?",
		"id/../other",
		"id%26",
	} {
		if ValidOrderID(id) {
			t.Fatalf("ValidOrderID(%q) = true", id)
		}
	}
	for _, id := range []string{"689da2445781c697b6b2ed0c", "689da2445781c697b6b2ed0", "tf-1"} {
		if !ValidOrderID(id) {
			t.Fatalf("ValidOrderID(%q) = false", id)
		}
	}
}

func TestNormalizeUsersMergesRolesWithStableOrder(t *testing.T) {
	got := NormalizeUsers([]UserRef{
		{UserKey: "rock", Roles: []string{"PM", "BE"}},
		{UserKey: "elroy", Roles: []string{"FE"}},
		{UserKey: "rock", Roles: []string{"BE", "DEV"}},
		{UserKey: "", Roles: []string{"QC"}},
	})
	if len(got) != 2 || got[0].UserKey != "elroy" || got[1].UserKey != "rock" {
		t.Fatalf("users = %+v", got)
	}
	wantRoles := []string{"BE", "DEV", "PM"}
	for i := range wantRoles {
		if got[1].Roles[i] != wantRoles[i] {
			t.Fatalf("roles = %v, want %v", got[1].Roles, wantRoles)
		}
	}
}

package productacceptance

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAlertNoticeDetailsSanitizeAndDeduplicate(t *testing.T) {
	notice := AlertNotice{}
	issue := AlertIssue{Kind: "selection", ID: "private-selection", RequirementID: "private-requirement", RunID: "private-run", Stage: "generation", ReasonCode: "generation_failed", Reason: "requirement PMO missing or ambiguous: token=private-secret"}
	appendAlertNoticeDetail(&notice, issue, false)
	issue.ID = "another-selection"
	appendAlertNoticeDetail(&notice, issue, false)
	if len(notice.Details) != 1 || notice.Details[0].ReasonCode != "requirement_pmo_unavailable" {
		t.Fatalf("failure not classified or deduplicated: %+v", notice)
	}
	appendAlertNoticeDetail(&notice, AlertIssue{Kind: "delivery", Stage: "stage-private-secret", ReasonCode: "password=private-secret", Reason: "SELECT * FROM private_table"}, true)
	if len(notice.Details) != 2 || notice.Details[1].Stage != "notification" || !notice.Details[1].Resolved {
		t.Fatalf("unsafe stage or recovery detail: %+v", notice)
	}
	body, _ := json.Marshal(notice)
	for _, bad := range []string{"private-secret", "private-selection", "private-requirement", "private-run", "SELECT", "private_table"} {
		if strings.Contains(string(body), bad) {
			t.Fatalf("private diagnostic escaped projection: %s", body)
		}
	}
}

func TestLeaderMappingDepthNotice(t *testing.T) {
	for _, reason := range []string{"leader_mapping_requires_first_level_business", "leader_mapping_requires_first_or_second_level_business"} {
		notice := AlertNotice{}
		appendAlertNoticeDetail(&notice, AlertIssue{Kind: "selection", ReasonCode: "generation_failed", Reason: "Leader resolution: " + reason}, false)
		if len(notice.Details) != 1 || notice.Details[0].ReasonCode != "business_hierarchy_invalid" {
			t.Fatalf("mapping depth diagnostic lost: %+v", notice)
		}
	}
}

package productacceptance

import "strings"

func appendAlertNoticeDetail(notice *AlertNotice, issue AlertIssue, resolved bool) {
	code := issue.ReasonCode
	if code == "generation_failed" {
		for _, known := range []struct{ match, code string }{
			{"requirement PMO missing or ambiguous", "requirement_pmo_unavailable"},
			{"leader_mapping_missing", "leader_mapping_missing"},
			{"leader_user_missing_inactive_or_ambiguous", "leader_user_missing_inactive_or_ambiguous"},
			{"business_hierarchy_cycle", "business_hierarchy_invalid"},
			{"business_hierarchy_missing_or_inactive", "business_hierarchy_invalid"},
			{"leader_mapping_requires_first_level_business", "business_hierarchy_invalid"},
			{"leader_mapping_requires_first_or_second_level_business", "business_hierarchy_invalid"},
			{"locked reviewer is not an active", "reviewer_unavailable"},
			{"locked reviewer is no longer", "reviewer_unavailable"},
			{"locked Owner is no longer qualified", "reviewer_unavailable"},
			{"frozen business", "business_scope_invalid"},
			{"frozen space", "business_scope_invalid"},
		} {
			if strings.Contains(issue.Reason, known.match) {
				code = known.code
				break
			}
		}
	}
	// Unknown diagnostics remain in the private delivery payload. Only short
	// machine codes can cross into the external notification adapter.
	if len(code) > 64 {
		code = ""
	}
	for _, char := range code {
		if (char < 'a' || char > 'z') && (char < '0' || char > '9') && char != '_' {
			code = ""
			break
		}
	}
	stage := issue.Stage
	switch stage {
	case "eligibility", "assignment", "generation", "notification", "schedule", "reconciliation":
	default:
		switch issue.Kind {
		case "candidate":
			stage = "eligibility"
		case "selection":
			stage = "generation"
		case "delivery":
			stage = "notification"
		case "missed_schedule":
			stage = "schedule"
		default:
			stage = "reconciliation"
		}
	}
	detail := AlertNoticeDetail{Stage: stage, ReasonCode: code, Resolved: resolved}
	for _, existing := range notice.Details {
		if existing == detail {
			return
		}
	}
	if len(notice.Details) < 10 {
		notice.Details = append(notice.Details, detail)
	}
}

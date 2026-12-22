package fieldwriter

import "testing"

func TestRequirementReviewCatalog(t *testing.T) {
	for _, key := range []string{"info_review_complexity", "info_review_requirement_type", "info_review_client_types", "info_review_sites", "project_id", "lead_business_id", "iteration_id", "collaboration_business_ids", "actual_proposer", "follower_user_ids"} {
		w, ok := WorkflowLookup("requirement", key)
		if !ok {
			t.Errorf("missing review field %s", key)
			continue
		}
		optional := key == "iteration_id" || key == "collaboration_business_ids" || key == "actual_proposer" || key == "follower_user_ids"
		if w.Required == optional {
			t.Errorf("wrong required rule: %s", key)
		}
	}
}
func TestReviewMultiValueValidation(t *testing.T) {
	for _, tc := range []struct {
		key   string
		value any
		valid bool
	}{
		{"info_review_sites", []string{"NONE"}, true}, {"info_review_sites", []string{"NONE", "MAIN"}, false},
		{"info_review_client_types", []string{}, false}, {"info_review_client_types", []string{"APP"}, true},
		{"info_review_client_types", []string{"APP", "APP"}, false}, {"follower_user_ids", []string{}, true},
		{"iteration_id", "", true}, {"project_id", "", false}, {"project_id", "not-an-id", false},
	} {
		w, ok := WorkflowLookup("requirement", tc.key)
		if !ok {
			t.Errorf("missing %s", tc.key)
			continue
		}
		if (ValidateValue(w, tc.value) == nil) != tc.valid {
			t.Errorf("%s %v", tc.key, tc.value)
		}
	}
}

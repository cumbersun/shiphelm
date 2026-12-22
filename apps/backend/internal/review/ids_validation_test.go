package review

import (
	"errors"
	"regexp"
	"testing"
)

func TestNewMessageIDUsesNanoIDContract(t *testing.T) {
	pattern := regexp.MustCompile(`^[A-Za-z0-9_-]{21}$`)
	seen := make(map[string]struct{}, 100)
	for i := 0; i < 100; i++ {
		id, err := NewMessageID()
		if err != nil {
			t.Fatalf("NewMessageID() error = %v", err)
		}
		if !pattern.MatchString(id) {
			t.Fatalf("message ID %q does not match the NanoID contract", id)
		}
		if _, duplicate := seen[id]; duplicate {
			t.Fatalf("unexpected duplicate message ID %q", id)
		}
		seen[id] = struct{}{}
	}
}

func TestNormalizeStoreErrorMapsDriverFailuresToUnavailable(t *testing.T) {
	err := normalizeStoreError(errors.New("connection reset"))
	typed, ok := IsReviewError(err)
	if !ok || typed.HTTPStatus != 503 || typed.Code != "REVIEW_STORAGE_UNAVAILABLE" {
		t.Fatalf("unexpected normalized error: %#v", err)
	}
}

func TestBuildFieldChangesUsesTypedSnapshot(t *testing.T) {
	values := ConfirmValues{
		Title: "标题", Description: "描述", Priority: "P2", Complexity: "L2",
		RequirementType: "其它", ClientTypes: []string{"web"},
	}
	changes := buildFieldChanges(ReviewSourceSnapshot{EditableFields: ReviewSnapshotEditableFields{
		Title: "标题", Description: "描述", Priority: "P2", Complexity: "L2",
		RequirementType: "其它", ClientTypes: []string{"web"},
	}}, &AISuggestion{Values: values}, RequirementInfoValues{
		Title: values.Title, Description: values.Description, Priority: values.Priority,
		Complexity: values.Complexity, RequirementType: values.RequirementType, ClientTypes: values.ClientTypes,
	})
	if len(changes) != 6 {
		t.Fatalf("field change count = %d", len(changes))
	}
	for _, change := range changes {
		if change.ChangedFromSource || change.ChangedFromSuggestion {
			t.Fatalf("unchanged field %s marked changed: %+v", change.Field, change)
		}
	}
}

func TestValidateConfirmValues(t *testing.T) {
	valid := ConfirmValues{
		Title: "需求审查", Description: "完整描述", Priority: "P2", Complexity: "L2",
		RequirementType: "AI/网关/成本中心/内部工具", ClientTypes: []string{"web", "APP", "BE"},
	}
	if err := ValidateConfirmValues(valid); err != nil {
		t.Fatalf("valid values rejected: %v", err)
	}
	invalid := valid
	invalid.ClientTypes = []string{"web", "web"}
	if err := ValidateConfirmValues(invalid); err == nil {
		t.Fatal("duplicate clientTypes should be rejected")
	}
	invalid.ClientTypes = []string{"服务端"}
	if err := ValidateConfirmValues(invalid); err == nil {
		t.Fatal("localized clientTypes should be rejected")
	}
}

func TestNormalizeAndValidateRequirementInfoValues(t *testing.T) {
	values := NormalizeRequirementInfoValues(RequirementInfoValues{
		Title: " 需求审查 ", Description: " 完整描述 ", Priority: "P2", Complexity: "L2",
		RequirementType: "AI/网关/成本中心/内部工具", ClientTypes: []string{" web ", "APP"},
		ProjectID: " project-1 ", InitiatingBusinessID: " business-1 ", LeadBusinessID: " business-2 ",
		CollaborationBusinessIDs: []string{" business-1 ", "business-3", "business-3", "business-2"},
		ActualProposer:           " 业务方张三 ",
		FollowerUserIDs:          []string{" user-1 ", "user-1", ""},
		RelatedVersionsText:      " BE_2025.12.23 ",
	})
	if values.Title != "需求审查" || values.ActualProposer != "业务方张三" || values.RelatedVersionsText != "BE_2025.12.23" {
		t.Fatalf("scalar values were not trimmed: %+v", values)
	}
	if len(values.CollaborationBusinessIDs) != 2 || values.CollaborationBusinessIDs[0] != "business-1" || values.CollaborationBusinessIDs[1] != "business-3" {
		t.Fatalf("collaboration business IDs were not normalized: %#v", values.CollaborationBusinessIDs)
	}
	if len(values.FollowerUserIDs) != 1 || values.FollowerUserIDs[0] != "user-1" {
		t.Fatalf("follower user IDs were not normalized: %#v", values.FollowerUserIDs)
	}
	if err := ValidateRequirementInfoValues(values); err != nil {
		t.Fatalf("valid requirement info values rejected: %v", err)
	}
}

func TestValidateRequirementInfoValuesAllowsOptionalBusinessLines(t *testing.T) {
	values := NormalizeRequirementInfoValues(RequirementInfoValues{
		Title: "需求审查", Description: "完整描述", Priority: "P2", Complexity: "L2",
		RequirementType: "AI/网关/成本中心/内部工具", ClientTypes: []string{"web"},
		ProjectID: "project-1", LeadBusinessID: "business-2",
		CollaborationBusinessIDs: []string{"business-1", "business-2"},
	})
	if err := ValidateRequirementInfoValues(values); err != nil {
		t.Fatalf("optional initiating and collaboration businesses were rejected: %v", err)
	}
	if values.InitiatingBusinessID != "" || len(values.CollaborationBusinessIDs) != 1 || values.CollaborationBusinessIDs[0] != "business-1" {
		t.Fatalf("optional business lines were normalized unexpectedly: %+v", values)
	}
}

func TestValidateRequirementInfoValuesStillRequiresMandatoryFields(t *testing.T) {
	valid := RequirementInfoValues{
		Title: "需求审查", Description: "完整描述", Priority: "P2", Complexity: "L2",
		RequirementType: "AI/网关/成本中心/内部工具", ClientTypes: []string{"web"},
		ProjectID: "project-1", LeadBusinessID: "business-1",
	}
	tests := []struct {
		name   string
		mutate func(*RequirementInfoValues)
	}{
		{name: "title", mutate: func(values *RequirementInfoValues) { values.Title = "" }},
		{name: "description", mutate: func(values *RequirementInfoValues) { values.Description = "" }},
		{name: "priority", mutate: func(values *RequirementInfoValues) { values.Priority = "" }},
		{name: "complexity", mutate: func(values *RequirementInfoValues) { values.Complexity = "" }},
		{name: "requirement type", mutate: func(values *RequirementInfoValues) { values.RequirementType = "" }},
		{name: "client types", mutate: func(values *RequirementInfoValues) { values.ClientTypes = nil }},
		{name: "project", mutate: func(values *RequirementInfoValues) { values.ProjectID = "" }},
		{name: "lead business", mutate: func(values *RequirementInfoValues) { values.LeadBusinessID = "" }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			values := valid
			test.mutate(&values)
			if err := ValidateRequirementInfoValues(values); err == nil {
				t.Fatalf("missing mandatory %s was accepted", test.name)
			}
		})
	}
}

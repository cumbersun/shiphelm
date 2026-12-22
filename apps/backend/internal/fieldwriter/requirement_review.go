package fieldwriter

import (
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gateai_aicp/apps/backend/internal/queryengine/fieldtype"
	"gateai_aicp/apps/backend/internal/review"
	"github.com/google/uuid"
)

// Review fields reuse the information-review vocabulary and ordinary requirement
// PATCH mappings. Relation selections carry IDs, never labels supplied by AI.
func requirementReviewCatalog() []Writer {
	fields := []Writer{
		{FieldKey: "info_review_complexity", Label: "复杂度", UpdateKey: "infoReviewComplexity", Required: true, FormType: "SINGLE_SELECT"},
		{FieldKey: "info_review_requirement_type", Label: "需求类型", UpdateKey: "infoReviewRequirementType", Required: true, FormType: "SINGLE_SELECT"},
		{FieldKey: "info_review_client_types", Label: "所属端", UpdateKey: "infoReviewClientTypes", Required: true, FormType: "MULTI_SELECT"},
		{FieldKey: "info_review_sites", Label: "所属站点", UpdateKey: "infoReviewSites", Required: true, FormType: "MULTI_SELECT", ExclusiveOption: "NONE"},
		{FieldKey: "project_id", Label: "所属项目", UpdateKey: "projectId", Required: true, FormType: "SINGLE_SELECT", OptionsSource: "PROJECTS"},
		{FieldKey: "lead_business_id", Label: "主导业务线", UpdateKey: "leadBusinessId", Required: true, FormType: "SINGLE_SELECT", OptionsSource: "BUSINESS_LINES"},
		{FieldKey: "iteration_id", Label: "所属迭代", UpdateKey: "iterationId", FormType: "SINGLE_SELECT", OptionsSource: "ITERATIONS"},
		{FieldKey: "collaboration_business_ids", Label: "协作业务线", UpdateKey: "businessIds", FormType: "MULTI_SELECT", OptionsSource: "BUSINESS_LINES"},
		{FieldKey: "actual_proposer", Label: "需求提出人", UpdateKey: "actualProposer", FormType: "TEXT"},
		{FieldKey: "follower_user_ids", Label: "关注人", UpdateKey: "followerUserIds", FormType: "MULTI_SELECT", OptionsSource: "USERS"},
	}
	options := map[string][]string{"info_review_complexity": review.Complexities, "info_review_requirement_type": review.RequirementTypes, "info_review_client_types": review.ClientTypes, "info_review_sites": review.Sites}
	for i := range fields {
		fields[i].EntityType = "requirement"
		fields[i].DataType = fieldtype.FieldText
		for _, value := range options[fields[i].FieldKey] {
			label := value
			if fields[i].FieldKey == "info_review_complexity" {
				label = map[string]string{"L1": "L1 配置/文案/参数级", "L2": "L2 功能/规则级", "L3": "L3 跨端/跨系统级", "L4": "L4 建站/专项级"}[value]
			}
			if fields[i].FieldKey == "info_review_client_types" && value == "BE" {
				label = "服务端"
			}
			if fields[i].FieldKey == "info_review_sites" {
				for _, option := range enums.RequirementSiteOptions {
					if option.Value == value {
						label = option.DisplayName
					}
				}
			}
			fields[i].Options = append(fields[i].Options, enums.EnumOption{Value: value, DisplayName: label})
		}
	}
	return fields
}

func stringSelections(value any) ([]string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var values []string
	if err = json.Unmarshal(raw, &values); err != nil || values == nil {
		return nil, fmt.Errorf("expected an array of strings")
	}
	return values, nil
}
func validateSelections(w Writer, value any) error {
	values, err := stringSelections(value)
	if err != nil {
		return err
	}
	if w.Required && len(values) == 0 {
		return fmt.Errorf("%s is required", w.FieldKey)
	}
	seen := map[string]bool{}
	for _, v := range values {
		if seen[v] || v == "" {
			return fmt.Errorf("invalid selection for %s", w.FieldKey)
		}
		seen[v] = true
		if w.OptionsSource != "" {
			if _, err := uuid.Parse(v); err != nil {
				return err
			}
		} else {
			found := false
			for _, o := range w.Options {
				if o.Value == v {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("invalid selection for %s", w.FieldKey)
			}
		}
	}
	if seen[w.ExclusiveOption] && len(values) > 1 {
		return fmt.Errorf("%s must be exclusive", w.ExclusiveOption)
	}
	return nil
}

// WorkflowCatalog includes relation writers that are not ordinary query-grid
// PATCH fields. Keep query editability unchanged when opening Workflow fields.
func WorkflowCatalog(entity string) []Writer {
	fields := Catalog(entity)
	if entity == "requirement" {
		fields = append(fields, requirementReviewCatalog()...)
	}
	return fields
}
func WorkflowLookup(entity, key string) (Writer, bool) {
	for _, w := range WorkflowCatalog(entity) {
		if w.FieldKey == key {
			return w, true
		}
	}
	return Writer{}, false
}

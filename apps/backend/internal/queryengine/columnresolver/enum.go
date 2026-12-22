package columnresolver

import (
	"context"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/enums"
	"gorm.io/gorm"
)

// EnumResolver 将枚举码批量解析为展示名。
// DictResolver.Type = DictResolverTypeEnum；靠 ResolveArgs.Entity + FieldKey 选码表。
type EnumResolver struct{ DB *gorm.DB }

var _ queryengine.DictResolver = (*EnumResolver)(nil)

func (r *EnumResolver) Type() queryengine.DictResolverType {
	return queryengine.DictResolverTypeEnum
}

func (r *EnumResolver) Resolve(ctx context.Context, values []string, args queryengine.ResolveArgs) (map[string]string, error) {
	out := make(map[string]string, len(values))
	if len(values) == 0 {
		return out, nil
	}
	if args.Entity == "requirement" && args.FieldKey == "workflow_template" && r.DB != nil {
		var templates []struct{ TemplateKey, Name string }
		if err := r.DB.WithContext(ctx).Table("requirement_templates").
			Select("DISTINCT ON (template_key) template_key, name").
			Where("template_key IN ? AND deleted_at IS NULL", values).
			Order("template_key, (status = 'PUBLISHED') DESC, version DESC").
			Scan(&templates).Error; err != nil {
			return nil, err
		}
		for _, tpl := range templates {
			out[tpl.TemplateKey] = tpl.Name
		}
		return out, nil
	}
	table := enumLabels(args.Entity, args.FieldKey)
	for _, v := range values {
		if label, ok := table[v]; ok {
			out[v] = label
		}
	}
	return out, nil
}

func enumLabels(entity, fieldKey string) map[string]string {
	var opts []enums.EnumOption
	switch entity + "." + fieldKey {
	case "mission.task_type":
		opts = enums.MissionTaskTypeOptions
	case "mission.acceptance_result":
		opts = enums.MissionAcceptanceResultOptions
	case "feedback.feedback_type":
		opts = enums.FeedbackTypeOptions
	case "feedback.stage":
		opts = enums.FeedbackStageOptions
	case "feedback.list_state":
		opts = enums.FeedbackListStateOptions
	case "bug.severity", "requirement_bug.severity":
		opts = enums.BugSeverityOptions
	case "bug.bug_type":
		opts = append(append([]enums.EnumOption{}, enums.BugTypeOptions...), enums.BugTypeLegacyOptions...)
	case "bug.client_type":
		opts = enums.BugClientTypeOptions
	case "bug.discovery_method":
		opts = enums.BugDiscoveryMethodOptions
	case "bug.discovery_phase":
		opts = enums.BugDiscoveryPhaseOptions
	case "bug.reproducible":
		opts = enums.BugReproducibleOptions
	case "bug.auto_source":
		opts = enums.BugAutoSourceOptions
	case "bug.resolution_reason":
		opts = enums.BugResolutionOptions
	case "project.is_closed":
		opts = enums.ProjectIsClosedOptions
	case "project.project_type":
		opts = enums.ProjectTypeOptions
	case "project.project_source":
		opts = enums.ProjectSourceOptions
	case "requirement.info_review_requirement_type":
		opts = enums.RequirementTypeOptions
	case "requirement.info_review_complexity":
		opts = enums.RequirementComplexityOptions
	case "requirement.info_review_client_types":
		opts = enums.RequirementClientTypeOptions
	case "requirement.review_result":
		opts = enums.RequirementReviewResultOptions
	case "requirement.info_review_sites":
		opts = enums.RequirementSiteOptions
	default:
		return map[string]string{}
	}
	out := make(map[string]string, len(opts))
	for _, opt := range opts {
		out[opt.Value] = opt.DisplayName
	}
	return out
}

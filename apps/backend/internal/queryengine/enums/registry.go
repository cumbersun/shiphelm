package enums

// StaticFieldOptions 静态枚举字段的定义序（声明顺序即组头排序顺序）。
// key: entity → fieldKey → options。
// 与 /api/query/options 静态分支同源，避免 groups 排序与 options 漂移。
var StaticFieldOptions = map[string]map[string][]EnumOption{
	"feedback": {
		"feedback_type": FeedbackTypeOptions,
		"stage":         FeedbackStageOptions,
		"list_state":    FeedbackListStateOptions,
	},
	"requirement": {
		"status":                       RequirementStatusOptions,
		"regional_publicity":           {{Value: "是", DisplayName: "是"}, {Value: "否", DisplayName: "否"}, {Value: "暂定", DisplayName: "暂定"}},
		"regional_operations":          {{Value: "是", DisplayName: "是"}, {Value: "否", DisplayName: "否"}},
		"regional_source":              {{Value: "高层", DisplayName: "高层"}, {Value: "运营", DisplayName: "运营"}, {Value: "商务", DisplayName: "商务"}, {Value: "合规", DisplayName: "合规"}, {Value: "其他", DisplayName: "其他"}},
		"priority":                     RequirementPriorityOptions,
		"involved_roles":               RequirementInvolvedRolesOptions,
		"info_review_sites":            RequirementSiteOptions,
		"info_review_requirement_type": RequirementTypeOptions,
		"info_review_complexity":       RequirementComplexityOptions,
		"info_review_client_types":     RequirementClientTypeOptions,
		"review_result":                RequirementReviewResultOptions,
	},
	"bug": {
		"status":            BugStatusOptions,
		"severity":          BugSeverityOptions,
		"bug_type":          BugTypeOptions,
		"client_type":       BugClientTypeOptions,
		"discovery_method":  BugDiscoveryMethodOptions,
		"discovery_phase":   BugDiscoveryPhaseOptions,
		"reproducible":      BugReproducibleOptions,
		"auto_source":       BugAutoSourceOptions,
		"resolution_reason": BugResolutionOptions,
	},
	"requirement_bug": {
		"status":   BugStatusOptions,
		"severity": BugSeverityOptions,
	},
	"project": {
		"status":         ProjectStatusOptions,
		"priority":       ProjectPriorityOptions,
		"project_type":   ProjectTypeOptions,
		"project_source": ProjectSourceOptions,
		"health_status":  ProjectHealthStatusOptions,
		"project_level":  ProjectLevelOptions,
		"is_closed":      ProjectIsClosedOptions,
	},
	"requirement_node": {
		"status": RequirementNodeStatusOptions,
	},
	"workflow_task": {
		"status": WorkflowTaskStatusOptions,
	},
	"mission": {
		"status":            MissionSelectableStatusOptions,
		"task_type":         MissionTaskTypeOptions,
		"acceptance_result": MissionAcceptanceResultOptions,
		"priority":          MissionPriorityOptions,
	},
}

// GetStaticFieldOptions 返回字段静态枚举定义；不存在则 ok=false。
func GetStaticFieldOptions(entity, fieldKey string) ([]EnumOption, bool) {
	byField, ok := StaticFieldOptions[entity]
	if !ok {
		return nil, false
	}
	opts, ok := byField[fieldKey]
	if !ok || len(opts) == 0 {
		return nil, false
	}
	return opts, true
}

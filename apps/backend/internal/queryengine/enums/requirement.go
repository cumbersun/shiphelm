package enums

import "gateai_aicp/apps/backend/internal/review"

var RequirementPriorityOptions = []EnumOption{
	{Value: "P0", DisplayName: "P0"},
	{Value: "P1", DisplayName: "P1"},
	{Value: "P2", DisplayName: "P2"},
	{Value: "P3", DisplayName: "P3"},
}

var RequirementStatusOptions = []EnumOption{
	{Value: "completed", DisplayName: "已完成"},
	{Value: "in_progress", DisplayName: "进行中"},
	{Value: "terminated", DisplayName: "已终止"},
	{Value: "suspended", DisplayName: "挂起"},
}

var RequirementSiteOptions = []EnumOption{
	{Value: "MAIN", DisplayName: "主站"},
	{Value: "AU", DisplayName: "AU"},
	{Value: "TR", DisplayName: "TR"},
	{Value: "UK", DisplayName: "UK"},
	{Value: "BS", DisplayName: "BS"},
	{Value: "BR", DisplayName: "BR"},
	{Value: "AE", DisplayName: "AE"},
	{Value: "JP", DisplayName: "JP"},
	{Value: "EU", DisplayName: "EU"},
	{Value: "MG", DisplayName: "MG"},
	{Value: "VN", DisplayName: "VN"},
	{Value: "REGIONAL_GLOBAL", DisplayName: "分站全局"},
	{Value: "NONE", DisplayName: "不涉及"},
}

var RequirementInvolvedRolesOptions = []EnumOption{
	{Value: "PMO", DisplayName: "PMO"},
	{Value: "PD", DisplayName: "PD"},
	{Value: "DEV", DisplayName: "DEV"},
	{Value: "QC", DisplayName: "QC"},
	{Value: "UI", DisplayName: "UI"},
	{Value: "OPS", DisplayName: "OPS"},
	{Value: "TS", DisplayName: "TS"},
	{Value: "TST", DisplayName: "TST"},
}

var RequirementTypeOptions = requirementTypeOptions()

func requirementTypeOptions() []EnumOption {
	options := make([]EnumOption, 0, len(review.RequirementTypes))
	for _, value := range review.RequirementTypes {
		options = append(options, EnumOption{Value: value, DisplayName: value})
	}
	return options
}

var RequirementComplexityOptions = []EnumOption{
	{Value: "L1", DisplayName: "L1 配置/文案/参数级"},
	{Value: "L2", DisplayName: "L2 功能/规则级"},
	{Value: "L3", DisplayName: "L3 跨端/跨系统级"},
	{Value: "L4", DisplayName: "L4 建站/专项级"},
}

var RequirementClientTypeOptions = []EnumOption{
	{Value: "web", DisplayName: "web"}, {Value: "APP", DisplayName: "APP"},
	{Value: "H5", DisplayName: "H5"}, {Value: "BE", DisplayName: "服务端"},
}

var RequirementReviewResultOptions = []EnumOption{
	{Value: "unreviewed", DisplayName: "未评审"},
	{Value: "passed", DisplayName: "评审通过"},
	{Value: "failed", DisplayName: "评审不通过"},
}

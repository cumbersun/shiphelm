package enums

var MissionPriorityOptions = []EnumOption{
	{Value: "P0", DisplayName: "P0"},
	{Value: "P1", DisplayName: "P1"},
	{Value: "P2", DisplayName: "P2"},
	{Value: "P3", DisplayName: "P3"},
}

var MissionStatusOptions = []EnumOption{
	{Value: "pending", DisplayName: "待处理"},
	{Value: "in_progress", DisplayName: "处理中"},
	{Value: "completed", DisplayName: "已完成"},
	{Value: "canceled", DisplayName: "已取消"},
}

// Canceled review tasks remain queryable without offering a generic write action.
var MissionSelectableStatusOptions = MissionStatusOptions

var MissionTaskTypeOptions = []EnumOption{{Value: "normal", DisplayName: "普通任务"}, {Value: "acceptance", DisplayName: "验收任务"}}
var MissionAcceptanceResultOptions = []EnumOption{{Value: "unselected", DisplayName: "未选择"}, {Value: "passed", DisplayName: "通过"}, {Value: "conditional_passed", DisplayName: "条件通过"}, {Value: "failed", DisplayName: "不通过"}, {Value: "not_required", DisplayName: "不需要复验"}}

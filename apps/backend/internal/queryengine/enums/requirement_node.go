package enums

// Runtime node states differ from both requirement and workflow-task states.
var RequirementNodeStatusOptions = []EnumOption{
	{Value: "pending", DisplayName: "待开始"},
	{Value: "active", DisplayName: "进行中"},
	{Value: "done", DisplayName: "已完成"},
	{Value: "skipped", DisplayName: "已跳过"},
	{Value: "terminated", DisplayName: "已终止"},
}

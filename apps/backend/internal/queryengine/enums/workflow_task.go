package enums

// Workflow tasks are work_items; missions have a separate lifecycle and schema.
var WorkflowTaskStatusOptions = []EnumOption{
	{Value: "pending", DisplayName: "待处理"},
	{Value: "in_progress", DisplayName: "处理中"},
	{Value: "completed", DisplayName: "已完成"},
	{Value: "skipped", DisplayName: "已跳过"},
}

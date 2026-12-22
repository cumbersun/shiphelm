package enums

var FeedbackTypeOptions = []EnumOption{
	{Value: "suggestion", DisplayName: "建议单"},
	{Value: "issue", DisplayName: "问题单"},
}

var FeedbackStageOptions = []EnumOption{
	{Value: "pending_acceptance", DisplayName: "待受理"},
	{Value: "processing", DisplayName: "受理中"},
	{Value: "pending_confirmation", DisplayName: "确认中"},
	{Value: "pending_review", DisplayName: "审核中"},
	{Value: "closed", DisplayName: "已关闭"},
}

var FeedbackListStateOptions = []EnumOption{
	{Value: "terminated", DisplayName: "已终止"},
	{Value: "pending_acceptance", DisplayName: "待受理"},
	{Value: "processing", DisplayName: "受理中"},
	{Value: "pending_confirmation", DisplayName: "确认中"},
	{Value: "pending_review", DisplayName: "审核中"},
	{Value: "suspended", DisplayName: "已挂起"},
	{Value: "closed", DisplayName: "已关闭"},
}

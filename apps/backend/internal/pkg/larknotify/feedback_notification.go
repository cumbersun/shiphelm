package larknotify

// FeedbackNotificationCard shares the original Bug notification presentation.
// Delivery is synchronous in the feedback outbox worker so receipts are retained.
type FeedbackNotificationCard struct {
	FeedbackNo, Title, CreatorName, AssigneeNames, StatusLabel, ActionLine, DetailURL string
}

func BuildFeedbackNotificationCard(p FeedbackNotificationCard) map[string]interface{} {
	return buildWorkItemNotificationCard(workItemNotificationCard{Kind: "反馈", Number: p.FeedbackNo, Title: p.Title, CreatorName: p.CreatorName, AssigneeNames: p.AssigneeNames, StatusLabel: p.StatusLabel, ActionLine: p.ActionLine, DefaultNote: "请查看反馈详情", Heading: "📋 反馈通知", ButtonLabel: "查看反馈"}, p.DetailURL)
}

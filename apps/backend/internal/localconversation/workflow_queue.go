package localconversation

// Archive is only a display operation for Workflow. Already submitted messages
// continue, but an explicit queue pause still takes precedence.
func CanDispatchConversation(c Conversation) bool {
	return !c.QueuePaused && (c.Status == "active" || (c.Status == "archived" && c.WorkflowStepID != nil))
}

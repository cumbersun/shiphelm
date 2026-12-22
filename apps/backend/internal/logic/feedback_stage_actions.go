package logic

import "gateai_aicp/apps/backend/internal/repo"

func canAcceptFeedback(row *repo.FeedbackTicketRecord) bool {
	return row != nil && row.TerminatedAt == nil && row.DeletedAt == nil && (row.FeedbackType == "suggestion" || row.FeedbackType == "issue") && row.Stage == "pending_acceptance" && row.CurrentStep == "acceptance" && !row.IsSuspended
}

func acceptFeedback(row *repo.FeedbackTicketRecord) error {
	if !canAcceptFeedback(row) {
		return ErrFeedbackInvalidAction
	}
	row.Stage, row.CurrentStep = "processing", "suggestion_evaluation"
	if row.FeedbackType == "issue" {
		row.CurrentStep = "issue_evaluation"
	}
	row.NodeAttempt++
	row.ProcessingGeneration++
	row.ProcessingSubmitted = false
	return nil
}

func canResumeFeedback(row *repo.FeedbackTicketRecord) bool {
	if row == nil || !row.IsSuspended || row.TerminatedAt != nil || row.DeletedAt != nil {
		return false
	}
	return (row.FeedbackType == "suggestion" && row.Stage == "processing" && row.CurrentStep == "suggestion_evaluation") ||
		(row.FeedbackType == "issue" && row.Stage == "processing" && (row.CurrentStep == "issue_evaluation" || row.CurrentStep == "issue_processing")) ||
		(row.FeedbackType == "issue" && row.Stage == "pending_confirmation" && row.CurrentStep == "ts_confirmation")
}

func resumeFeedback(row *repo.FeedbackTicketRecord) error {
	if !canResumeFeedback(row) {
		return ErrFeedbackInvalidAction
	}
	row.IsSuspended, row.SuspendReason = false, nil
	return nil
}

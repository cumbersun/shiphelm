package logic

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"gateai_aicp/apps/backend/internal/repo"
)

var ErrFeedbackInvalidAction = errors.New("feedback action is not allowed at the current node")

type feedbackResultValidity struct {
	SubmissionID     string `json:"submissionId"`
	SubmittedVersion int64  `json:"submittedVersion"`
	CycleNo          int    `json:"cycleNo"`
	NodeAttempt      int    `json:"nodeAttempt"`
	Valid            bool   `json:"valid"`
}

// Apply inside the shared mutation transaction after permission and version
// checks. Saving the ticket increments version; this transition only changes
// the node instance and validity pointers, never immutable submissions.
func returnIssueToProcessing(ticket *repo.FeedbackTicketRecord) error {
	if ticket == nil || ticket.FeedbackType != "issue" || ticket.Stage != "pending_confirmation" || ticket.CurrentStep != "ts_confirmation" || ticket.IsSuspended {
		return ErrFeedbackInvalidAction
	}
	var validity map[string]feedbackResultValidity
	decoder := json.NewDecoder(bytes.NewReader(ticket.NodeResultValidity))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&validity); err != nil {
		return fmt.Errorf("invalid feedback result validity: %w", err)
	}
	if validity == nil {
		return errors.New("feedback result validity must be an object")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return errors.New("feedback result validity has trailing content")
	}
	for key, result := range validity {
		switch key {
		case "issueEvaluation", "issueProcessing", "confirmation", "review":
			result.Valid = false
			validity[key] = result
		default:
			return errors.New("unknown issue feedback result module")
		}
	}
	encoded, err := json.Marshal(validity)
	if err != nil {
		return err
	}
	ticket.NodeResultValidity = repo.JSONBytes(encoded)
	ticket.Stage = "processing"
	ticket.CurrentStep = "issue_evaluation"
	ticket.NodeAttempt++
	ticket.ProcessingGeneration++
	ticket.ProcessingSubmitted = false
	return nil
}

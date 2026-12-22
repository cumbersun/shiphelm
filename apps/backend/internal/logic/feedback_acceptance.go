package logic

import (
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
)

// The existing mutation owns the row lock, participant writes and stage update.
// Omitted IDs preserve defaults for older clients; an explicit empty selection
// is always a required-field error, even when a default existed previously.
func (l *LifecycleAPILogic) prepareFeedbackAcceptance(row *repo.FeedbackTicketRecord, selected *[]string) ([]ActivityFieldChange, error) {
	role := feedbackEvaluationRole(row.FeedbackType)
	people, err := l.svcCtx.FeedbackRepo.Participants(l.ctx, row.ID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, p := range people {
		if strings.EqualFold(p.RoleCode, role) {
			ids = append(ids, p.UserID)
		}
	}
	if selected != nil {
		ids = *selected
	}
	if len(ids) == 0 {
		return nil, feedbackFieldError("acceptorUserIds", "请选择"+role+"受理人")
	}
	if selected == nil {
		return nil, nil
	}
	next := []FeedbackParticipantInput{}
	for _, p := range people {
		if !strings.EqualFold(p.RoleCode, role) {
			next = append(next, FeedbackParticipantInput{RoleCode: p.RoleCode, UserID: p.UserID})
		}
	}
	for _, id := range ids {
		next = append(next, FeedbackParticipantInput{RoleCode: role, UserID: id})
	}
	before, after, err := l.replaceFeedbackParticipants(row, next)
	if errors.Is(err, ErrFeedbackActionRequest) {
		return nil, feedbackFieldError("acceptorUserIds", "请选择有效的"+role+"受理人")
	}
	if err != nil {
		return nil, err
	}
	return []ActivityFieldChange{{Field: "participants", Label: "参与人员", OldValue: before, NewValue: after}}, nil
}

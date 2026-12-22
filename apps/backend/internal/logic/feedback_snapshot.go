package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"strings"
)

func (l *LifecycleAPILogic) feedbackSubmissionSnapshot(before *repo.FeedbackTicketRecord, data any, attachments []string) ([]byte, error) {
	base := types.FeedbackDetailBase{Participants: []types.FeedbackParticipant{}, CurrentAssignees: []types.FeedbackParticipant{}, Links: []types.FeedbackLink{}}
	if targets, system := l.ctx.Value(feedbackSystemSnapshotKey{}).([]repo.FeedbackDependency); system {
		people, err := l.svcCtx.FeedbackRepo.Participants(l.ctx, before.ID)
		if err != nil {
			return nil, err
		}
		for _, p := range people {
			person := types.FeedbackParticipant{ID: p.ID, RoleCode: p.RoleCode, UserID: p.UserID}
			if p.Name != nil {
				person.Name = *p.Name
			}
			if p.AvatarURL != nil {
				person.AvatarURL = *p.AvatarURL
			}
			base.Participants = append(base.Participants, person)
			if strings.EqualFold(p.RoleCode, feedbackNodeRole(before)) {
				base.CurrentAssignees = append(base.CurrentAssignees, person)
			}
		}
		for _, target := range targets {
			base.Links = append(base.Links, types.FeedbackLink{ID: target.LinkID, Source: target.Source, TargetID: target.ID, TargetType: target.Kind, Number: target.Number, Title: target.Title, Status: target.Status})
		}
	} else if err := fillFeedbackDetailRelations(l.ctx, l.svcCtx, before, &base); err != nil {
		return nil, err
	}
	return json.Marshal(types.FeedbackSnapshot[any]{Data: data, AttachmentIDs: attachments, Links: base.Links, Participants: base.Participants, Handlers: base.CurrentAssignees})
}

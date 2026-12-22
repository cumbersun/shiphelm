package logic

import (
	"context"
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

var ErrFeedbackAssociationScope = errors.New("feedback associations must be in the same space and use the matching target type")

type feedbackLinkState int

const (
	feedbackLinkCandidate feedbackLinkState = iota
	feedbackLinkSaved
)

func feedbackSupportsLinkType(row *repo.FeedbackTicketRecord, kind string) bool {
	return row != nil && row.SpaceID != "" &&
		(row.FeedbackType == "suggestion" && kind == "requirement" || row.FeedbackType == "issue" && kind == "bug")
}

func validateFeedbackAssociationScope(row *repo.FeedbackTicketRecord, kind, space string) error {
	if !feedbackSupportsLinkType(row, kind) || row.SpaceID != strings.TrimSpace(space) {
		return ErrFeedbackAssociationScope
	}
	return nil
}

// A legacy Bug can match more than one space. Resolve it in the context of
// this feedback ticket without assigning a permanent space to the Bug.
func feedbackBugSpace(ctx context.Context, service *svc.ServiceContext, bug *model.Bugs, feedbackSpace string, state feedbackLinkState) (string, error) {
	if bug == nil || bug.DeletedAt.Valid {
		return "", nil
	}
	if bug.SpaceId.Valid {
		return bug.SpaceId.String, nil
	}
	if bug.PrimaryBusinessId != "" && feedbackSpace != "" {
		if service.DefaultDB == nil {
			return "", repo.ErrFeedbackTransactionRequired
		}
		var matches bool
		if err := service.DefaultDB.WithContext(ctx).Raw("SELECT "+model.BugPrimaryBusinessInSpaceSQL("?", "?"), bug.PrimaryBusinessId, feedbackSpace).Scan(&matches).Error; err != nil {
			return "", err
		}
		if matches {
			return feedbackSpace, nil
		}
	}
	// Previously saved associations could qualify through the parent requirement alone.
	if state == feedbackLinkSaved && bug.RequirementId.Valid && service.RequirementsModel != nil {
		return service.RequirementsModel.GetSpaceIDByRequirementID(ctx, bug.RequirementId.String)
	}
	return "", nil
}

func (l *LifecycleAPILogic) ensureFeedbackLinkTargetReadable(kind, id string) error {
	if strings.TrimSpace(id) == "" || l.svcCtx == nil {
		return ErrFeedbackActionRequest
	}
	switch kind {
	case "requirement":
		return l.EnsureRequirementReadable(id)
	case "bug":
		return l.EnsureBugReadable(id)
	default:
		return ErrFeedbackAssociationScope
	}
}

func (l *LifecycleAPILogic) validateFeedbackAssociationTarget(row *repo.FeedbackTicketRecord, kind, id string, state feedbackLinkState) error {
	if row == nil {
		return ErrFeedbackAssociationScope
	}
	if err := l.ensureFeedbackLinkTargetReadable(kind, id); err != nil {
		return err
	}
	space := ""
	switch kind {
	case "requirement":
		var err error
		space, err = l.svcCtx.RequirementsModel.GetSpaceIDByRequirementID(l.ctx, id)
		if err != nil {
			return err
		}
	case "bug":
		bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, id)
		if err != nil {
			return err
		}
		space, err = feedbackBugSpace(l.ctx, l.svcCtx, bug, row.SpaceID, state)
		if err != nil {
			return err
		}
	default:
		return ErrFeedbackAssociationScope
	}
	return validateFeedbackAssociationScope(row, kind, space)
}

// Active relations remain editable; closed and suspended feedback is read-only.
func feedbackLinksReadOnly(row *repo.FeedbackTicketRecord) bool {
	return row == nil || row.IsSuspended || row.Stage == "closed" || row.TerminatedAt != nil || row.DeletedAt != nil
}

func authorizeFeedbackWrite(ctx context.Context, service *svc.ServiceContext, row *repo.FeedbackTicketRecord) error {
	if feedbackLinksReadOnly(row) {
		return ErrFeedbackActionDenied
	}
	if _, err := readAuthorizedFeedback(ctx, service, row.ID); err != nil {
		return err
	}
	return authorizeFeedbackLinkEditor(ctx, service, row)
}

func authorizeFeedbackLinkEditor(ctx context.Context, service *svc.ServiceContext, row *repo.FeedbackTicketRecord) error {
	actor, _ := GetUserIDFromCtx(ctx)
	if row.CreatedBy == actor {
		return nil
	}
	participants, err := service.FeedbackRepo.Participants(ctx, row.ID)
	if err != nil {
		return err
	}
	if feedbackWatcherOnly(participants, actor) {
		return ErrFeedbackActionDenied
	}
	if authorizeFeedbackDemoAction(ctx, service, row) == nil {
		return nil
	}
	for _, p := range participants {
		if p.UserID == actor && !strings.EqualFold(p.RoleCode, "WATCHER") {
			return nil
		}
	}
	return ErrFeedbackActionDenied
}

type FeedbackLinkRequest struct {
	TargetType      string `json:"targetType"`
	TargetID        string `json:"targetId"`
	ExpectedVersion *int64 `json:"expectedVersion"`
}

func ChangeFeedbackLink(ctx context.Context, service *svc.ServiceContext, id, linkID, key, fingerprint string, request FeedbackLinkRequest) (*FeedbackActionResponse, error) {
	if request.ExpectedVersion == nil || *request.ExpectedVersion < 1 {
		return nil, ErrFeedbackActionRequest
	}
	action := "link"
	if linkID != "" {
		action = "unlink"
	}
	l := NewLifecycleAPILogic(ctx, service)
	receipt, err := l.withFeedbackMutation(feedbackMutationInput{FeedbackID: id, Key: key, Fingerprint: fingerprint, Action: action, ExpectedVersion: request.ExpectedVersion},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) error {
			return authorizeFeedbackWrite(tx.ctx, tx.svcCtx, row)
		},
		func(tx *LifecycleAPILogic, r repo.FeedbackMutationReceipt) error {
			_, e := readAuthorizedFeedback(tx.ctx, tx.svcCtx, r.FeedbackID)
			return e
		},
		func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			result := feedbackMutationResult{Ticket: row}
			links, err := tx.svcCtx.FeedbackRepo.Links(tx.ctx, row.ID)
			if err != nil {
				return result, err
			}
			if linkID != "" {
				for _, link := range links {
					if link.ID == linkID {
						actor, _ := GetUserIDFromCtx(tx.ctx)
						if err := tx.svcCtx.FeedbackRepo.DeleteLink(tx.ctx, row.ID, linkID, actor); err != nil {
							return result, err
						}
						result.LinkID = linkID
						result.Changes = []ActivityFieldChange{{Field: "links", Label: "关联", OldValue: linkID, NewValue: nil}}
						return result, nil
					}
				}
				return result, ErrFeedbackInvalidAction
			}
			for _, link := range links {
				if link.RequirementID != nil && request.TargetType == "requirement" && *link.RequirementID == request.TargetID || link.BugID != nil && request.TargetType == "bug" && *link.BugID == request.TargetID {
					result.LinkID = link.ID
					return result, tx.validateFeedbackAssociationTarget(row, request.TargetType, request.TargetID, feedbackLinkSaved)
				}
			}
			if err := tx.validateExistingFeedbackLinkCandidate(row, request.TargetType, request.TargetID); err != nil {
				return result, err
			}
			actor, _ := GetUserIDFromCtx(tx.ctx)
			link := &repo.FeedbackLinkRecord{FeedbackID: row.ID, Source: "existing", CreatedBy: actor}
			if request.TargetType == "requirement" {
				link.RequirementID = &request.TargetID
			} else {
				link.BugID = &request.TargetID
			}
			if err := tx.svcCtx.FeedbackRepo.CreateLink(tx.ctx, link); err != nil {
				return result, err
			}
			result.LinkID = link.ID
			result.Changes = []ActivityFieldChange{{Field: "links", Label: "关联", OldValue: nil, NewValue: request.TargetID}}
			return result, nil
		})
	if err != nil {
		return nil, err
	}
	detail, err := GetFeedbackDetail(ctx, service, receipt.FeedbackID)
	if err != nil {
		return nil, err
	}
	return &FeedbackActionResponse{OperationID: receipt.OperationID, Detail: detail}, nil
}

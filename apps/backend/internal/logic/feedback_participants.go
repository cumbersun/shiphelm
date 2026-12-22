package logic

import (
	"context"
	"strings"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type FeedbackParticipantInput struct {
	RoleCode string `json:"roleCode"`
	UserID   string `json:"userId"`
}

// Assigning node duties is reserved to the creator or a TS participant. A QC/PD
// participant may edit basic information but cannot grant itself reviewer duties.
func authorizeFeedbackParticipantEdit(ctx context.Context, service *svc.ServiceContext, row *repo.FeedbackTicketRecord) error {
	if err := authorizeFeedbackWrite(ctx, service, row); err != nil {
		return err
	}
	actor, _ := GetUserIDFromCtx(ctx)
	if actor == row.CreatedBy || authorizeFeedbackDemoAction(ctx, service, row) == nil {
		return nil
	}
	people, err := service.FeedbackRepo.Participants(ctx, row.ID)
	if err != nil {
		return err
	}
	for _, person := range people {
		if person.UserID == actor && strings.EqualFold(person.RoleCode, "TS") {
			return nil
		}
	}
	return ErrFeedbackActionDenied
}

func validateFeedbackParticipants(people []FeedbackParticipantInput) error {
	seen := map[string]bool{}
	for _, person := range people {
		if uuid.Validate(person.UserID) != nil {
			return ErrFeedbackActionRequest
		}
		switch person.RoleCode {
		case "TS", "PD", "QC", "TSCheck", "PMO", "WATCHER":
		default:
			return ErrFeedbackActionRequest
		}
		key := person.RoleCode + ":" + person.UserID
		if seen[key] {
			return ErrFeedbackActionRequest
		}
		seen[key] = true
	}
	return nil
}

// The caller owns the parent row lock and actual shared SQL transaction.
func (l *LifecycleAPILogic) replaceFeedbackParticipants(row *repo.FeedbackTicketRecord, people []FeedbackParticipantInput) ([]FeedbackParticipantInput, []FeedbackParticipantInput, error) {
	if err := validateFeedbackParticipants(people); err != nil {
		return nil, nil, err
	}
	actor, _ := GetUserIDFromCtx(l.ctx)
	current, err := l.svcCtx.FeedbackRepo.Participants(l.ctx, row.ID)
	if err != nil {
		return nil, nil, err
	}
	// Missing resource-pool matches are allowed on creation. Once assigned, the
	// current stage must retain a handler; PMO and watchers do not count.
	if role := feedbackNodeRole(row); role != "" {
		assigned := false
		for _, person := range current {
			if strings.EqualFold(person.RoleCode, role) {
				assigned = true
				break
			}
		}
		found := false
		for _, person := range people {
			if strings.EqualFold(person.RoleCode, role) {
				found = true
				break
			}
		}
		if assigned && !found {
			return nil, nil, feedbackFieldError("participants", "当前处理人至少保留一人")
		}
	}
	wanted := map[string]bool{}
	for _, person := range people {
		var count int64
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("users").Where("id=? AND deleted_at IS NULL AND LOWER(status)='active'", person.UserID).Count(&count).Error; err != nil {
			return nil, nil, err
		}
		if count != 1 {
			return nil, nil, ErrFeedbackActionRequest
		}
		wanted[person.RoleCode+":"+person.UserID] = true
	}
	before := make([]FeedbackParticipantInput, 0, len(current))
	for _, person := range current {
		before = append(before, FeedbackParticipantInput{RoleCode: person.RoleCode, UserID: person.UserID})
		key := person.RoleCode + ":" + person.UserID
		if wanted[key] {
			delete(wanted, key)
			continue
		}
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Model(&repo.FeedbackParticipantRecord{}).Where("id=? AND feedback_id=? AND deleted_at IS NULL", person.ID, row.ID).Updates(map[string]any{"deleted_at": gorm.Expr("now()"), "deleted_by": actor}).Error; err != nil {
			return nil, nil, err
		}
	}
	for _, person := range people {
		if !wanted[person.RoleCode+":"+person.UserID] {
			continue
		}
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Create(&repo.FeedbackParticipantRecord{ID: uuid.NewString(), FeedbackID: row.ID, RoleCode: person.RoleCode, UserID: person.UserID, CreatedBy: actor}).Error; err != nil {
			return nil, nil, err
		}
	}
	return before, people, nil
}

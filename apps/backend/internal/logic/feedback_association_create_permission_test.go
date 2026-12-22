package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
)

type feedbackCreateScopeStore struct {
	repo.FeedbackRepository
	row  *repo.FeedbackTicketRecord
	role string
}

func (s feedbackCreateScopeStore) FindOne(context.Context, string) (*repo.FeedbackTicketRecord, error) {
	return s.row, nil
}
func (s feedbackCreateScopeStore) Participants(context.Context, string) ([]repo.FeedbackParticipantRecord, error) {
	if s.role == "" {
		return nil, nil
	}
	return []repo.FeedbackParticipantRecord{{UserID: "actor", RoleCode: s.role}}, nil
}

func TestFeedbackAssociationCreateScopeRequiresLinkPermissionAndStaysLocal(t *testing.T) {
	for _, role := range []string{"QC", "PD", "TS", "TSCheck", "WATCHER", ""} {
		t.Run(role, func(t *testing.T) {
			row := &repo.FeedbackTicketRecord{ID: "feedback", SpaceID: "space", FeedbackType: "suggestion", Stage: "processing", CreatedBy: "creator"}
			store := feedbackCreateScopeStore{row: row, role: role}
			service := &svc.ServiceContext{FeedbackRepo: store}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space"}})
			l := NewLifecycleAPILogic(ctx, service)
			scoped, err := l.withFeedbackAssociationCreateScope(row)
			allowed := role != "WATCHER" && role != ""
			if (err == nil) != allowed {
				t.Fatalf("role %s: %v", role, err)
			}
			if !allowed {
				return
			}
			if err := ensureCallerMayCreateInSpace(scoped.ctx, service, "space"); err != nil {
				t.Fatal("feedback duty holder denied", err)
			}
			if err := ensureCallerMayCreateInSpace(scoped.ctx, service, "other"); err == nil {
				t.Fatal("grant escaped feedback space")
			}
			if err := ensureCallerMayCreateInSpace(l.ctx, service, "space"); err == nil {
				t.Fatal("grant leaked into ordinary creation")
			}
			changed := context.WithValue(scoped.ctx, ctxkey.UserIDKey, "other")
			if err := ensureCallerMayCreateInSpace(changed, service, "space"); err == nil {
				t.Fatal("grant escaped actor")
			}
			row.Stage = "closed"
			if _, err := l.withFeedbackAssociationCreateScope(row); err == nil {
				t.Fatal("closed feedback may create")
			}
			row.Stage = "processing"
			row.IsSuspended = true
			if _, err := l.withFeedbackAssociationCreateScope(row); err == nil {
				t.Fatal("suspended feedback may create")
			}
		})
	}
}

package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"gorm.io/gorm"
)

type feedbackAuditReader struct {
	repo.FeedbackRepository
	ticket *repo.FeedbackTicketRecord
	err    error
	calls  int
}

func (f *feedbackAuditReader) FindOne(_ context.Context, id string) (*repo.FeedbackTicketRecord, error) {
	f.calls++
	if f.ticket == nil || id != f.ticket.ID {
		return nil, gorm.ErrRecordNotFound
	}
	return f.ticket, f.err
}

type feedbackAuditList struct {
	model.AuditLogsModel
	calls         int
	filter        model.AuditLogsFilter
	offset, limit int
}

func (f *feedbackAuditList) Count(_ context.Context, filter model.AuditLogsFilter) (int64, error) {
	f.calls++
	f.filter = filter
	return 0, nil
}

func (f *feedbackAuditList) FindList(_ context.Context, filter model.AuditLogsFilter, offset, limit int) ([]*model.AuditLogs, error) {
	f.calls++
	f.filter, f.offset, f.limit = filter, offset, limit
	return []*model.AuditLogs{}, nil
}

func TestFeedbackAuditReadRequiresAuthenticatedAuthorizedSpace(t *testing.T) {
	for _, test := range []struct {
		name        string
		user        string
		permissions map[string]any
		id          string
		repoErr     error
		allowed     bool
	}{
		{"business member without admin role", "reader", map[string]any{"authorized_space_ids": []string{"space-a"}, "owner_authorized_business_ids": []string{"business-a"}}, "feedback-id", nil, true},
		{"admin still requires scope", "admin", map[string]any{"is_system_admin": true, "authorized_space_ids": []string{"space-a"}}, "feedback-id", nil, true},
		{"foreign space", "reader", map[string]any{"authorized_space_ids": []string{"space-b"}}, "feedback-id", nil, false},
		{"empty scope", "reader", map[string]any{"authorized_space_ids": []string{}}, "feedback-id", nil, false},
		{"missing permissions", "reader", nil, "feedback-id", nil, false},
		{"malformed scope", "reader", map[string]any{"authorized_space_ids": "space-a"}, "feedback-id", nil, false},
		{"admin flag alone", "admin", map[string]any{"is_system_admin": true}, "feedback-id", nil, false},
		{"anonymous cannot use injected scope", "", map[string]any{"authorized_space_ids": []string{"space-a"}}, "feedback-id", nil, false},
		{"unscoped listing is denied", "admin", map[string]any{"is_system_admin": true, "authorized_space_ids": []string{"space-a"}}, "", nil, false},
		{"unknown resource", "reader", map[string]any{"authorized_space_ids": []string{"space-a"}}, "feedback-id", gorm.ErrRecordNotFound, false},
		{"repository failure", "reader", map[string]any{"authorized_space_ids": []string{"space-a"}}, "feedback-id", errors.New("database unavailable"), false},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, test.user)
			if test.permissions != nil {
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, test.permissions)
			}
			reader := &feedbackAuditReader{ticket: &repo.FeedbackTicketRecord{ID: "feedback-id", SpaceID: "space-a", BusinessID: stringPtr("business-a")}, err: test.repoErr}
			logs := &feedbackAuditList{}
			service := &svc.ServiceContext{FeedbackRepo: reader}
			service.AuditLogsModel = logs
			items, total, err := NewAuditLogLogic(ctx, service).ListAuditLogs("feedback", test.id, "save", 2, 10)
			if test.allowed {
				if err != nil || total != 0 || items == nil || len(items) != 0 {
					t.Fatalf("items=%+v total=%d error=%v", items, total, err)
				}
				if logs.calls != 2 || logs.filter.ResourceType != "FEEDBACK" || logs.filter.ResourceID != test.id || logs.filter.ActionType != "save" || logs.offset != 10 || logs.limit != 10 {
					t.Fatalf("audit query lost resource scope or paging: %+v", logs)
				}
			} else {
				if err == nil {
					t.Fatal("unauthorized audit read succeeded")
				}
				if logs.calls != 0 {
					t.Fatalf("denied request queried audit storage: %d calls", logs.calls)
				}
			}
			if test.repoErr != nil && !errors.Is(test.repoErr, gorm.ErrRecordNotFound) && !errors.Is(err, test.repoErr) {
				t.Fatalf("repository error concealed: %v", err)
			}
		})
	}
}

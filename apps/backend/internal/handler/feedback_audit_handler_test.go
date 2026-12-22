package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"gorm.io/gorm"
)

type feedbackAuditHandlerRepository struct {
	repo.FeedbackRepository
	spaceID string
	err     error
	calls   int
}

func (f *feedbackAuditHandlerRepository) FindOne(_ context.Context, id string) (*repo.FeedbackTicketRecord, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return &repo.FeedbackTicketRecord{ID: id, SpaceID: f.spaceID, CreatedBy: "reader"}, nil
}

type feedbackAuditHandlerLogs struct {
	model.AuditLogsModel
	calls         int
	filter        model.AuditLogsFilter
	offset, limit int
}

func (f *feedbackAuditHandlerLogs) Count(_ context.Context, filter model.AuditLogsFilter) (int64, error) {
	f.calls++
	f.filter = filter
	return 0, nil
}

func (f *feedbackAuditHandlerLogs) FindList(_ context.Context, filter model.AuditLogsFilter, offset, limit int) ([]*model.AuditLogs, error) {
	f.calls++
	f.filter, f.offset, f.limit = filter, offset, limit
	return []*model.AuditLogs{}, nil
}

func TestFeedbackAuditHandlerContractAndSpaceIsolation(t *testing.T) {
	for _, test := range []struct {
		name, user, spaceID, resourceID string
		permissions                     map[string]any
		err                             error
		status                          int
	}{
		{"authorized reader", "reader", "space-a", "feedback-id", map[string]any{"authorized_space_ids": []string{"space-a"}}, nil, 200},
		{"forged request space cannot grant access", "reader", "space-b", "feedback-id", map[string]any{"authorized_space_ids": []string{"space-a"}}, nil, 403},
		{"admin flag cannot replace scope", "admin", "space-a", "feedback-id", map[string]any{"is_system_admin": true}, nil, 403},
		{"anonymous", "", "space-a", "feedback-id", map[string]any{"authorized_space_ids": []string{"space-a"}}, nil, 401},
		{"missing resource", "reader", "space-a", "", map[string]any{"authorized_space_ids": []string{"space-a"}}, nil, 400},
		{"missing permission context", "reader", "space-a", "feedback-id", nil, nil, 403},
		{"unknown feedback", "reader", "space-a", "feedback-id", map[string]any{"authorized_space_ids": []string{"space-a"}}, gorm.ErrRecordNotFound, 403},
		{"storage failure", "reader", "space-a", "feedback-id", map[string]any{"authorized_space_ids": []string{"space-a"}}, errors.New("private database connection details"), 500},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := &feedbackAuditHandlerRepository{spaceID: test.spaceID, err: test.err}
			logs := &feedbackAuditHandlerLogs{}
			service := &svc.ServiceContext{FeedbackRepo: reader}
			service.AuditLogsModel = logs
			request := httptest.NewRequest(http.MethodGet, "/api/audit-logs?resourceType=feedback&resourceId="+test.resourceID+"&actionType=save&page=2&pageSize=500&spaceId=space-b", nil)
			ctx := context.WithValue(request.Context(), ctxkey.UserIDKey, test.user)
			if test.permissions != nil {
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, test.permissions)
			}
			recorder := httptest.NewRecorder()
			GetAuditLogsHandler(service)(recorder, request.WithContext(ctx))
			if recorder.Code != test.status {
				t.Fatalf("status=%d want=%d body=%s", recorder.Code, test.status, recorder.Body.String())
			}
			if strings.Contains(recorder.Body.String(), "private database") {
				t.Fatalf("internal failure exposed: %s", recorder.Body.String())
			}
			if test.status != 200 {
				if logs.calls != 0 {
					t.Fatalf("denied request read %d audit queries", logs.calls)
				}
				return
			}
			var body struct {
				Code int `json:"code"`
				Data struct {
					Total    int64             `json:"total"`
					Page     int               `json:"page"`
					PageSize int               `json:"pageSize"`
					List     []json.RawMessage `json:"list"`
				} `json:"data"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Code != 200 || body.Data.Total != 0 || body.Data.Page != 2 || body.Data.PageSize != 100 || body.Data.List == nil || len(body.Data.List) != 0 {
				t.Fatalf("audit response contract changed: %s", recorder.Body.String())
			}
			if logs.filter.ResourceType != "FEEDBACK" || logs.filter.ResourceID != "feedback-id" || logs.filter.ActionType != "save" || logs.offset != 100 || logs.limit != 100 {
				t.Fatalf("incorrect query boundary: %+v", logs)
			}
		})
	}
}

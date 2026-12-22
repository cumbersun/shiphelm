package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type feedbackHistoryStore struct {
	repo.FeedbackRepository
	space    string
	rows     []repo.FeedbackSubmissionRecord
	err      error
	calls    int
	before   int64
	beforeID string
	limit    int
}

func (s *feedbackHistoryStore) FindOne(_ context.Context, id string) (*repo.FeedbackTicketRecord, error) {
	return &repo.FeedbackTicketRecord{ID: id, SpaceID: s.space, CreatedBy: "reader", NodeResultValidity: repo.JSONBytes(`{"issueEvaluation":{"submissionId":"00000000-0000-0000-0000-000000000004","valid":true}}`)}, nil
}
func (s *feedbackHistoryStore) Submissions(_ context.Context, id string, before int64, beforeID string, limit int) ([]repo.FeedbackSubmissionRecord, error) {
	s.calls++
	s.before = before
	s.beforeID = beforeID
	s.limit = limit
	if id != "feedback-a" {
		panic("history lost feedback scope")
	}
	return s.rows, s.err
}
func feedbackHistoryRequest(service *svc.ServiceContext, user, space, query string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/feedbacks/feedback-a/history"+query, nil)
	r = pathvar.WithVars(r, map[string]string{"id": "feedback-a"})
	ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
	w := httptest.NewRecorder()
	GetFeedbackHistoryHandler(service)(w, r.WithContext(ctx))
	return w
}
func TestFeedbackHistoryHandlerContract(t *testing.T) {
	s := &feedbackHistoryStore{space: "space-a", rows: []repo.FeedbackSubmissionRecord{{ID: "00000000-0000-0000-0000-000000000004", FeedbackID: "feedback-a", ModuleKey: "issueEvaluation", Action: "submit_issue_evaluation", SubmittedBy: "qc", SubmittedAt: time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC), SubmittedVersion: 4, CycleNo: 1, NodeAttempt: 2, Snapshot: repo.JSONBytes(`{"data":{"comment":"QC"},"attachmentIds":[]}`)}}}
	service := &svc.ServiceContext{FeedbackRepo: s}
	w := feedbackHistoryRequest(service, "reader", "space-a", "?pageSize=1")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	var body struct {
		Code int `json:"code"`
		Data struct {
			Items []struct {
				ID       string          `json:"id"`
				Valid    bool            `json:"valid"`
				Snapshot json.RawMessage `json:"snapshot"`
			} `json:"items"`
			NextCursor string `json:"nextCursor"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != 200 || len(body.Data.Items) != 1 || !body.Data.Items[0].Valid || !strings.Contains(string(body.Data.Items[0].Snapshot), "QC") || body.Data.NextCursor == "" {
		t.Fatal(w.Body.String())
	}
	s.rows = nil
	w = feedbackHistoryRequest(service, "reader", "space-a", "?pageSize=1&cursor="+body.Data.NextCursor)
	if w.Code != 200 || s.before != 4 || s.beforeID != "00000000-0000-0000-0000-000000000004" || s.limit != 1 || !strings.Contains(w.Body.String(), `"items":[]`) {
		t.Fatal(w.Code, w.Body.String(), s)
	}
}
func TestFeedbackHistoryHandlerDenialsAndFailures(t *testing.T) {
	for _, tc := range []struct {
		name, user, scope, query string
		err                      error
		status                   int
	}{
		{"anonymous", "", "space-a", "", nil, 401},
		{"foreign scope", "reader", "space-b", "", nil, 403},
		{"bad cursor", "reader", "space-a", "?cursor=forged", nil, 400},
		{"invalid page size", "reader", "space-a", "?pageSize=101", nil, 400},
		{"database failure", "reader", "space-a", "", errors.New("private database"), 500},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &feedbackHistoryStore{space: "space-a", err: tc.err}
			w := feedbackHistoryRequest(&svc.ServiceContext{FeedbackRepo: s}, tc.user, tc.scope, tc.query)
			if w.Code != tc.status || strings.Contains(w.Body.String(), "private database") {
				t.Fatal(w.Code, w.Body.String())
			}
			if tc.status != 500 && s.calls != 0 {
				t.Fatal("denied request queried submissions")
			}
		})
	}
}

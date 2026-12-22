package logic

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
)

type feedbackHistoryStore struct {
	repo.FeedbackRepository
	ticket        *repo.FeedbackTicketRecord
	rows          []repo.FeedbackSubmissionRecord
	beforeVersion int64
	calls         int
}

func (s *feedbackHistoryStore) FindOne(context.Context, string) (*repo.FeedbackTicketRecord, error) {
	return s.ticket, nil
}
func (s *feedbackHistoryStore) Submissions(_ context.Context, _ string, version int64, _ string, _ int) ([]repo.FeedbackSubmissionRecord, error) {
	s.calls++
	s.beforeVersion = version
	return s.rows, nil
}

func TestFeedbackHistorySeparatesDisplaySequenceFromConcurrencyCursor(t *testing.T) {
	id, first, last := uuid.NewString(), uuid.NewString(), uuid.NewString()
	store := &feedbackHistoryStore{ticket: &repo.FeedbackTicketRecord{ID: id, SpaceID: "space", CreatedBy: "reader", NodeResultValidity: repo.JSONBytes(`{"review":{"submissionId":"` + first + `","submittedVersion":23,"valid":true}}`)}, rows: []repo.FeedbackSubmissionRecord{
		{ID: first, FeedbackID: id, ModuleKey: "review", SubmittedVersion: 23, DisplayVersion: 4, Snapshot: repo.JSONBytes(`{}`)},
		{ID: last, FeedbackID: id, ModuleKey: "confirmation", SubmittedVersion: 17, DisplayVersion: 3, Snapshot: repo.JSONBytes(`{}`)},
	}}
	service := &svc.ServiceContext{FeedbackRepo: store}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space"}})
	result, err := ListFeedbackHistory(ctx, service, id, "", 2)
	if err != nil || len(result.Items) != 2 {
		t.Fatal(result, err)
	}
	body, err := json.Marshal(result)
	if err != nil || !strings.Contains(string(body), `"submittedVersion":23,"displayVersion":4`) || !result.Items[0].Valid {
		t.Fatal(string(body), err)
	}
	encoded, err := base64.RawURLEncoding.DecodeString(result.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	var cursor feedbackHistoryCursor
	if json.Unmarshal(encoded, &cursor) != nil || cursor.Version != 17 || cursor.ID != last {
		t.Fatal(string(encoded))
	}
	if _, err := ListFeedbackHistory(ctx, service, id, result.NextCursor, 2); err != nil || store.beforeVersion != 17 {
		t.Fatal(store.beforeVersion, err)
	}
	denied := context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"other"}})
	before := store.calls
	if _, err := ListFeedbackHistory(denied, service, id, "", 2); !errors.Is(err, ErrFeedbackReadDenied) || store.calls != before {
		t.Fatal("foreign scope queried history", err)
	}
}

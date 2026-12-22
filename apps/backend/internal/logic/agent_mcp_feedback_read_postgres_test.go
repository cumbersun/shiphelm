package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
"gorm.io/gorm"
	"testing"
)

func TestV2FeedbackReadPostgresScopeAndDynamicRules(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	actor, foreign, space, other := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	must(db.Exec("INSERT INTO spaces(id) VALUES(?),(?)", space, other).Error)
	must(db.Exec("INSERT INTO users(id,username) VALUES(?,'reader'),(?,'other')", actor, foreign).Error)
	service := &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db)}
	rows := []*repo.FeedbackTicketRecord{{ID: uuid.NewString(), SpaceID: space, FeedbackType: "issue", Title: "visible", CreatedBy: actor, UpdatedBy: actor}, {ID: uuid.NewString(), SpaceID: space, FeedbackType: "issue", Title: "hidden same space", CreatedBy: foreign, UpdatedBy: foreign}, {ID: uuid.NewString(), SpaceID: other, FeedbackType: "issue", Title: "foreign space", CreatedBy: actor, UpdatedBy: actor}}
	for _, row := range rows {
		must(db.Transaction(func(tx *gorm.DB)error{return repo.NewFeedbackRepository(tx).Create(context.Background(), row)}))
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}, "owner_authorized_business_ids": []string{}, "authorized_business_ids": []string{}})
	l := NewAgentMCPLogic(ctx, service)
	detail, e := l.GetAgentFeedback(rows[0].ID)
	must(e)
	for _, key := range []string{"version", "allowedActions", "fieldRules", "blockedReasons", "url"} {
		if _, ok := detail[key]; !ok {
			t.Fatal("dynamic contract lost", key)
		}
	}
	for _, row := range rows[1:] {
		_, e = l.GetAgentFeedback(row.ID)
		if !errors.Is(e, ErrFeedbackReadDenied) {
			t.Fatalf("scope bypass or wrong denial %s: %v", row.Title, e)
		}
	}
	byNo, e := l.GetAgentFeedback(rows[0].FeedbackNo)
	must(e)
	if byNo["id"] != rows[0].ID {
		t.Fatal("FB-number resolved wrong ticket")
	}
	t.Log("actual feedback detail snapshot: dynamic rules preserved; same-space foreign user and cross-space owner denied")
}

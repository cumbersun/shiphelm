package logic

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
)

type feedbackLinkRequirements struct {
	model.RequirementsModel
	space string
}

func (m *feedbackLinkRequirements) FindOne(context.Context, string) (*model.Requirements, error) {
	return &model.Requirements{Id: "req", CreatedBy: sql.NullString{String: "actor", Valid: true}}, nil
}
func (m *feedbackLinkRequirements) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	return m.space, nil
}

func TestFeedbackAssociationSameSpaceWithoutConclusionOrNodeGate(t *testing.T) {
	for _, stage := range []string{"pending_acceptance", "processing", "pending_confirmation", "pending_review", "closed"} {
		for _, suspended := range []bool{false, true} {
			for _, conclusion := range []string{"有效建议", "无效建议", "无法判断", "长期规划", "计划支持"} {
				row := &repo.FeedbackTicketRecord{FeedbackType: "suggestion", SpaceID: "space", Stage: stage, IsSuspended: suspended, NodeData: repo.JSONBytes(`{"suggestionEvaluation":{"conclusion":"` + conclusion + `"}}`)}
				if err := validateFeedbackAssociationScope(row, "requirement", "space"); err != nil {
					t.Fatalf("%s/%v/%s: %v", stage, suspended, conclusion, err)
				}
				if err := validateFeedbackAssociationScope(row, "requirement", "other"); !errors.Is(err, ErrFeedbackAssociationScope) {
					t.Fatal(err)
				}
			}
		}
	}
	if err := validateFeedbackAssociationScope(nil, "requirement", "space"); err == nil {
		t.Fatal("nil feedback accepted")
	}
	if err := validateFeedbackAssociationScope(&repo.FeedbackTicketRecord{FeedbackType: "issue", SpaceID: "space"}, "bug", "space"); err != nil {
		t.Fatal(err)
	}
	if err := validateFeedbackAssociationScope(&repo.FeedbackTicketRecord{FeedbackType: "suggestion", SpaceID: "space"}, "bug", "space"); err == nil {
		t.Fatal("wrong target type accepted")
	}
}

func TestFeedbackAssociationRetainsRequirementObjectPermission(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
	service := &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementsModel: &feedbackLinkRequirements{space: "space"}}}
	l := NewLifecycleAPILogic(ctx, service)
	row := &repo.FeedbackTicketRecord{FeedbackType: "suggestion", SpaceID: "space", Stage: "closed"}
	if err := l.validateFeedbackAssociationTarget(row, "requirement", "req", feedbackLinkCandidate); err != nil {
		t.Fatal(err)
	}
	service.RequirementsModel = &feedbackLinkRequirements{space: "other"}
	if err := l.validateFeedbackAssociationTarget(row, "requirement", "req", feedbackLinkCandidate); !errors.Is(err, ErrFeedbackAssociationScope) {
		t.Fatal(err)
	}
	service.RequirementsModel = &feedbackLinkRequirements{space: "space"}
	l = NewLifecycleAPILogic(context.WithValue(ctx, ctxkey.UserIDKey, "stranger"), service)
	if err := l.validateFeedbackAssociationTarget(row, "requirement", "req", feedbackLinkCandidate); err == nil {
		t.Fatal("object permission bypassed")
	}
}

func TestFeedbackAssociationLegacyBugChecksPrimaryBusinessMapping(t *testing.T) {
	db, mock := newGormMock(t)
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	bug := &model.Bugs{Id: "bug", PrimaryBusinessId: "lead", CreatedBy: sql.NullString{String: "actor", Valid: true}}
	service := &svc.ServiceContext{DefaultDB: db, ModelStores: svc.ModelStores{BugsModel: &visibilityBugsModel{byID: map[string]*model.Bugs{"bug": bug}}}}
	l := NewLifecycleAPILogic(withScopedUser("actor", nil), service)
	row := &repo.FeedbackTicketRecord{FeedbackType: "issue", SpaceID: "space"}
	for _, match := range []bool{true, false} {
		mock.ExpectQuery("SELECT .*space_business").WithArgs("lead", "space").WillReturnRows(sqlmock.NewRows([]string{"matches"}).AddRow(match))
		err := l.validateFeedbackAssociationTarget(row, "bug", bug.Id, feedbackLinkCandidate)
		if match && err != nil || !match && !errors.Is(err, ErrFeedbackAssociationScope) {
			t.Fatalf("business mapping %v: %v", match, err)
		}
	}
	dbErr := errors.New("space mapping unavailable")
	mock.ExpectQuery("SELECT .*space_business").WithArgs("lead", "space").WillReturnError(dbErr)
	if err := l.validateFeedbackAssociationTarget(row, "bug", bug.Id, feedbackLinkCandidate); !errors.Is(err, dbErr) {
		t.Fatalf("lookup error = %v, want %v", err, dbErr)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestFeedbackUnlinkRetainsSpaceParticipantAndFrozenGuards(t *testing.T) {
	for _, tc := range []struct {
		name, role, space, stage string
		suspended, allowed       bool
	}{
		{"assigned QC", "QC", "space", "processing", false, true},
		{"watcher", "WATCHER", "space", "processing", false, false},
		{"unassigned", "", "space", "processing", false, false},
		{"foreign space", "QC", "foreign", "processing", false, false},
		{"closed", "QC", "space", "closed", false, false},
		{"suspended", "QC", "space", "pending_confirmation", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := &repo.FeedbackTicketRecord{ID: "feedback", SpaceID: "space", FeedbackType: "issue", CreatedBy: "creator", Stage: tc.stage, IsSuspended: tc.suspended}
			store := &feedbackRoleFake{row: row, people: []repo.FeedbackParticipantRecord{{UserID: "actor", RoleCode: tc.role}}}
			if tc.role == "" {
				store.people = nil
			}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "actor")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{tc.space}})
			err := authorizeFeedbackWrite(ctx, &svc.ServiceContext{FeedbackRepo: store}, row)
			if (err == nil) != tc.allowed {
				t.Fatalf("allowed=%v err=%v", tc.allowed, err)
			}
		})
	}
}

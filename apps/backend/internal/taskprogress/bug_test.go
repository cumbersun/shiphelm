package taskprogress

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func bugTestDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return gdb, mock
}

func validBugResult() bugv1.ResultRequest {
	now := time.Date(2026, 10, 22, 2, 0, 0, 0, time.UTC)
	return bugv1.ResultRequest{BugID: "10000000-0000-4000-8000-000000000001", WorkspaceID: "20000000-0000-4000-8000-000000000001",
		SourceRevision: 1, EngineGeneration: 1, CalculationID: "bug-calc-1", ContextFetchedAt: now, TriggerCause: bugv1.CauseFieldChanged,
		Result: bugv1.Result{SourceRevision: 1, RuleID: "B04", RuleVersion: "bug-v1", ResultType: "ACTION_REQUIRED", Urgency: "RED", ActionRequired: true,
			NextHandlerUserIDs: []string{"30000000-0000-4000-8000-000000000001"}, ActionCode: "FIX_AND_CLOSE", ActionText: "立即修复并关闭", ReasonText: "线上 P0 应立即处理",
			Sources: map[string]string{"severity": "blocker", "status": "new"}, EvaluatedAt: now, CalculationState: bugv1.StateValid}}
}

func TestBugContextIndependentOfRequirementAndComments(t *testing.T) {
	db, mock := bugTestDB(t)
	now := time.Date(2026, 10, 22, 2, 0, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT.*FROM bugs b").WithArgs("bug-1").WillReturnRows(sqlmock.NewRows([]string{"bug_id", "workspace_id", "bug_no", "status", "severity", "discovery_phase", "created_at", "progress_revision", "assignees"}).AddRow("bug-1", "space-1", "BUG-1", "resolved", "critical", "prod", now, 3, `["b","a","b"]`))
	s := NewService(db, nil)
	s.now = func() time.Time { return now }
	c, err := s.GetBugContext(context.Background(), "bug-1")
	if err != nil {
		t.Fatal(err)
	}
	if c.RequirementID != "" || c.Status != "resolved" || c.ProgressRevision != 3 || c.Priority != "P1" || !c.IsOnline || c.WorkItemType != "bug" || strings.Join(c.AssigneeUserIDs, ",") != "a,b" {
		t.Fatalf("context=%+v", c)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateBugResultRejectsMalformedOrContradictoryResults(t *testing.T) {
	if err := ValidateBugResult(validBugResult().BugID, validBugResult()); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*bugv1.ResultRequest){
		"wrong subject":       func(r *bugv1.ResultRequest) { r.BugID = "other" },
		"zero revision":       func(r *bugv1.ResultRequest) { r.SourceRevision = 0 },
		"mismatched revision": func(r *bugv1.ResultRequest) { r.Result.SourceRevision = 2 },
		"green action":        func(r *bugv1.ResultRequest) { r.Result.Urgency = "GREEN" },
		"null handlers":       func(r *bugv1.ResultRequest) { r.Result.NextHandlerUserIDs = nil },
		"unknown cause":       func(r *bugv1.ResultRequest) { r.TriggerCause = "DAILY_SCAN" },
		"overlong text":       func(r *bugv1.ResultRequest) { r.Result.ActionText = strings.Repeat("修", 31) },
		"error with action": func(r *bugv1.ResultRequest) {
			r.Result.CalculationState = bugv1.StateDataError
			r.Result.ErrorCode = "BAD_STATUS"
		},
		"timer in past": func(r *bugv1.ResultRequest) { r.Result.NextEvaluationAt = &r.Result.EvaluatedAt },
	} {
		t.Run(name, func(t *testing.T) {
			r := validBugResult()
			edit(&r)
			if !errors.Is(ValidateBugResult(validBugResult().BugID, r), ErrInvalidResult) {
				t.Fatal("accepted invalid result")
			}
		})
	}
}

func TestBugSemanticHashAndPublicationWindow(t *testing.T) {
	r := validBugResult().Result
	r.NextHandlerUserIDs = []string{"b", "a", "b"}
	h := bugSemanticHash(r)
	r.EvaluatedAt = r.EvaluatedAt.Add(time.Minute)
	r.NextHandlerUserIDs = []string{"a", "b"}
	r.SourceRevision++
	if bugSemanticHash(r) != h {
		t.Fatal("clock, input revision or handler order changed semantic hash")
	}
	r.ReasonText = "线上 P0 需要确认"
	if bugSemanticHash(r) == h {
		t.Fatal("basis change did not change hash")
	}
}

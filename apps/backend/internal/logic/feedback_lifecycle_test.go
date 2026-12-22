package logic

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestREQ10237HandlingTimeAndRestart(t *testing.T) {
	now := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	row := &repo.FeedbackTicketRecord{FeedbackType: "issue", Stage: "processing", CurrentStep: "issue_evaluation", CreatedAt: now.Add(-2 * time.Hour), IsSuspended: true, NodeData: repo.JSONBytes(`{"issueEvaluation":{"comment":"保留"}}`)}
	if ms, running := feedbackHandlingDuration(row, now); ms != int64(2*time.Hour/time.Millisecond) || !running {
		t.Fatal(ms, running)
	}
	if _, err := applyFeedbackLifecycle(row, "terminate", "creator", now); err != nil {
		t.Fatal(err)
	}
	if ms, running := feedbackHandlingDuration(row, now.Add(5*time.Hour)); ms != int64(2*time.Hour/time.Millisecond) || running {
		t.Fatal(ms, running)
	}
	if _, err := applyFeedbackLifecycle(row, "restart", "creator", now.Add(5*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if ms, running := feedbackHandlingDuration(row, now.Add(6*time.Hour)); ms != int64(3*time.Hour/time.Millisecond) || !running {
		t.Fatal(ms, running)
	}
	if !row.IsSuspended || row.CurrentStep != "issue_evaluation" || string(row.NodeData) != `{"issueEvaluation":{"comment":"保留"}}` {
		t.Fatalf("restart lost state: %#v", row)
	}
	if _, err := applyFeedbackLifecycle(row, "restart", "creator", now.Add(6*time.Hour)); err == nil {
		t.Fatal("repeated restart must not deduct twice")
	}
	closed := now.Add(6 * time.Hour)
	row.Stage = "closed"
	row.ClosedAt = &closed
	if ms, running := feedbackHandlingDuration(row, now.Add(10*time.Hour)); ms != int64(3*time.Hour/time.Millisecond) || running {
		t.Fatal(ms, running)
	}
	if _, err := applyFeedbackLifecycle(row, "terminate", "creator", now); err == nil {
		t.Fatal("closed ticket terminated")
	}
}

func TestREQ10237TerminatedActivityIsReadOnly(t *testing.T) {
	l, _ := feedbackActivityLogic("reader", []string{"space-a"})
	now := time.Now()
	l.svcCtx.FeedbackRepo = &feedbackRoleFake{row: &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("business-a"), Stage: "processing", TerminatedAt: &now}}
	readOnly, err := l.feedbackActivityReadOnly("feedback", "feedback-a")
	if err != nil || !readOnly {
		t.Fatal(readOnly, err)
	}
}

func TestREQ10237LegacyClosedDurationDoesNotKeepRunning(t *testing.T) {
	created := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	row := &repo.FeedbackTicketRecord{Stage: "closed", CreatedAt: created, UpdatedAt: created.Add(2 * time.Hour)}
	ms, running := feedbackHandlingDuration(row, created.Add(10*time.Hour))
	if running || ms != int64(2*time.Hour/time.Millisecond) {
		t.Fatal(ms, running)
	}
}

func TestREQ10237LifecycleActivitySentences(t *testing.T) {
	for action, want := range map[string]string{"terminate": "终止了反馈单", "restart": "重启了反馈单", "rollback_node": "回滚了反馈节点"} {
		detail := &ActivityEventDetailInput{}
		detail = enrichActivityEventDetail(context.Background(), nil, "feedback", "feedback_"+action, detail)
		if detail.Sentence == nil || detail.Sentence.Verb != want {
			t.Fatalf("%s: %#v", action, detail.Sentence)
		}
	}
}

func TestREQ10237RollbackOneStagePreservesDraftAndInvalidatesDownstream(t *testing.T) {
	for _, kind := range []string{"suggestion", "issue"} {
		for _, stage := range []string{"processing", "pending_confirmation", "pending_review"} {
			step := map[string]string{"processing": "suggestion_evaluation", "pending_confirmation": "ts_confirmation", "pending_review": "ts_review"}[stage]
			if kind == "issue" && stage == "processing" {
				step = "issue_evaluation"
			}
			row := &repo.FeedbackTicketRecord{FeedbackType: kind, Stage: stage, CurrentStep: step, NodeData: repo.JSONBytes(`{"confirmation":{"comment":"原内容"}}`), NodeResultValidity: repo.JSONBytes(`{"confirmation":{"submissionId":"s","valid":true}}`), NodeAttempt: 3, ProcessingSubmitted: true}
			if _, err := applyFeedbackLifecycle(row, "rollback_node", "handler", time.Now()); err != nil {
				t.Fatal(kind, stage, err)
			}
			want := map[string]string{"processing": "pending_acceptance", "pending_confirmation": "processing", "pending_review": "pending_confirmation"}[stage]
			if row.Stage != want || row.NodeAttempt != 4 || row.ProcessingSubmitted || string(row.NodeData) != `{"confirmation":{"comment":"原内容"}}` {
				t.Fatalf("bad rollback: %#v", row)
			}
			var validity map[string]types.FeedbackResultValidity
			if err := json.Unmarshal(row.NodeResultValidity, &validity); err != nil || validity["confirmation"].Valid {
				t.Fatal(validity, err)
			}
		}
	}
}

func TestREQ10237LifecyclePermissionsUseExactSpaceAndActiveParticipation(t *testing.T) {
	row := &repo.FeedbackTicketRecord{ID: "f", SpaceID: "s", CreatedBy: "creator", FeedbackType: "issue", Stage: "pending_review", CurrentStep: "ts_review"}
	removedAt := time.Now()
	service := &svc.ServiceContext{FeedbackRepo: &feedbackRoleFake{row: row, people: []repo.FeedbackParticipantRecord{
		{UserID: "ts", RoleCode: "TS"}, {UserID: "qc", RoleCode: "QC"}, {UserID: "watcher", RoleCode: "WATCHER"},
		{UserID: "removed", RoleCode: "PMO", DeletedAt: &removedAt},
	}}}
	for _, tc := range []struct {
		actor   string
		spaces  []string
		managed []string
		isAdmin bool
		allowed bool
	}{
		{"creator", []string{"s"}, nil, false, false},
		{"viewer", []string{"s"}, nil, false, false},
		{"ts", []string{"s"}, nil, false, true},
		{"qc", []string{"s"}, nil, false, true},
		{"watcher", []string{"s"}, nil, false, true},
		{"removed", []string{"s"}, nil, false, false},
		{"other-space-admin", []string{"s"}, []string{"other"}, false, false},
		{"space-admin", []string{"s"}, []string{"s"}, false, true},
		{"system-admin", []string{"s"}, nil, true, true},
		{"watcher", []string{"other"}, nil, false, false},
	} {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, tc.actor)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": tc.spaces, "managed_space_ids": tc.managed, "is_system_admin": tc.isAdmin})
		err := authorizeFeedbackLifecycleAction(ctx, service, row)
		if (err == nil) != tc.allowed {
			t.Errorf("%s spaces=%v managed=%v: %v", tc.actor, tc.spaces, tc.managed, err)
		}
	}
}

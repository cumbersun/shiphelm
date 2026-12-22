package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestIssueReturnProcessingPostgresPreservesQCAndHistory(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test database")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	id, qcID, processingID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	qcSnapshot := repo.JSONBytes(`{"data":{"comment":"QC 已确认 Bug"},"attachmentIds":[]}`)
	processingSnapshot := repo.JSONBytes(`{"data":{"rootCause":"原处理根因"},"attachmentIds":[]}`)
	draft := repo.JSONBytes(`{"issueEvaluation":{"comment":"QC 草稿"},"issueProcessing":{"rootCause":"原处理根因"},"confirmation":{"comment":"需要重新处理"}}`)
	err = gdb.Transaction(func(tx *gorm.DB) error {
		r := repo.NewFeedbackRepository(tx)
		row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "问题单退回测试", CreatedBy: actor, UpdatedBy: actor}
		if err := r.Create(context.Background(), row); err != nil {
			return err
		}
		for i, submission := range []*repo.FeedbackSubmissionRecord{
			{ID: qcID, FeedbackID: id, ModuleKey: "issueEvaluation", Action: "submit_issue_evaluation", Snapshot: qcSnapshot, NodeAttempt: 2},
			{ID: processingID, FeedbackID: id, ModuleKey: "issueProcessing", Action: "submit_processing", Snapshot: processingSnapshot, NodeAttempt: 3},
		} {
			submission.SubmittedBy, submission.CycleNo, submission.SubmittedVersion, submission.OperationID = actor, 1, int64(i+1), uuid.NewString()
			if err := r.CreateSubmission(context.Background(), submission); err != nil {
				return err
			}
		}
		row.Stage, row.CurrentStep, row.NodeAttempt = "pending_confirmation", "ts_confirmation", 4
		row.NodeData = draft
		validity, err := json.Marshal(map[string]feedbackResultValidity{
			"issueEvaluation": {SubmissionID: qcID, SubmittedVersion: 1, CycleNo: 1, NodeAttempt: 2, Valid: true},
			"issueProcessing": {SubmissionID: processingID, SubmittedVersion: 2, CycleNo: 1, NodeAttempt: 3, Valid: true},
		})
		if err != nil {
			return err
		}
		row.NodeResultValidity = repo.JSONBytes(validity)
		return r.Save(context.Background(), row, 1)
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{space}})
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	l := NewLifecycleAPILogic(ctx, service)
	version := int64(2)
	input := feedbackMutationInput{FeedbackID: id, Key: uuid.NewString(), Fingerprint: "issue-return", Action: "return_processing", ExpectedVersion: &version}
	// Role permission is a dependency of the action service, not of the transition.
	authorize := func(*LifecycleAPILogic, *repo.FeedbackTicketRecord) error { return nil }
	read := func(tx *LifecycleAPILogic, receipt repo.FeedbackMutationReceipt) error {
		_, err := readAuthorizedFeedback(tx.ctx, tx.svcCtx, receipt.FeedbackID)
		return err
	}
	mutate := func(tx *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
		oldAttempt := row.NodeAttempt
		if err := returnIssueToProcessing(row); err != nil {
			return feedbackMutationResult{}, err
		}
		submission := &repo.FeedbackSubmissionRecord{FeedbackID: id, ModuleKey: "confirmation", Action: "return_processing", SubmittedBy: actor, CycleNo: row.CycleNo, NodeAttempt: oldAttempt, SubmittedVersion: row.Version + 1, OperationID: activityOperationID(tx.ctx), Snapshot: repo.JSONBytes(`{"data":{"comment":"需要重新处理"},"attachmentIds":[]}`)}
		if err := tx.svcCtx.FeedbackRepo.CreateSubmission(tx.ctx, submission); err != nil {
			return feedbackMutationResult{}, err
		}
		return feedbackMutationResult{Ticket: row, SubmissionID: submission.ID}, nil
	}
	receipt, err := l.withFeedbackMutation(input, authorize, read, mutate)
	if err != nil {
		t.Fatal(err)
	}
	latest, err := service.FeedbackRepo.FindOne(ctx, id)
	if err != nil || latest.Stage != "processing" || latest.CurrentStep != "issue_evaluation" || latest.Version != 3 || latest.CycleNo != 1 || latest.NodeAttempt != 5 {
		t.Fatalf("latest=%+v error=%v", latest, err)
	}
	if string(latest.NodeData) != string(draft) {
		var actual, want any
		if json.Unmarshal(latest.NodeData, &actual) != nil || json.Unmarshal(draft, &want) != nil {
			t.Fatal("draft is not JSON")
		}
		a, _ := json.Marshal(actual)
		b, _ := json.Marshal(want)
		if string(a) != string(b) {
			t.Fatalf("draft was overwritten: %s", latest.NodeData)
		}
	}
	var validity map[string]feedbackResultValidity
	if err := json.Unmarshal(latest.NodeResultValidity, &validity); err != nil {
		t.Fatal(err)
	}
	if validity["issueEvaluation"].SubmissionID != qcID || validity["issueEvaluation"].Valid || validity["issueProcessing"].SubmissionID != processingID || validity["issueProcessing"].Valid {
		t.Fatalf("invalid rollback result pointers: %+v", validity)
	}
	history, err := service.FeedbackRepo.Submissions(ctx, id, 0, "", 20)
	if err != nil || len(history) != 3 {
		t.Fatalf("history=%+v error=%v", history, err)
	}
	for _, row := range history {
		if row.ID == qcID || row.ID == processingID {
			var snapshot struct {
				Data map[string]string `json:"data"`
			}
			if err := json.Unmarshal(row.Snapshot, &snapshot); err != nil {
				t.Fatal(err)
			}
			if row.ID == qcID && snapshot.Data["comment"] != "QC 已确认 Bug" {
				t.Fatal("QC snapshot changed")
			}
			if row.ID == processingID && snapshot.Data["rootCause"] != "原处理根因" {
				t.Fatal("processing snapshot changed")
			}
		}
	}
	never := func(*LifecycleAPILogic, *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
		t.Fatal("successful replay mutated feedback")
		return feedbackMutationResult{}, nil
	}
	if replay, err := l.withFeedbackMutation(input, authorize, read, never); err != nil || replay != receipt {
		t.Fatalf("replay=%+v error=%v", replay, err)
	}
	input.Key = uuid.NewString()
	if _, err := l.withFeedbackMutation(input, authorize, read, never); !errors.Is(err, repo.ErrFeedbackVersionConflict) {
		t.Fatalf("stale return=%v", err)
	}
	version = 3
	if _, err := l.withFeedbackMutation(input, authorize, read, mutate); !errors.Is(err, ErrFeedbackInvalidAction) {
		t.Fatalf("return after leaving confirmation=%v", err)
	}
	for _, query := range []string{`SELECT count(*) FROM audit_logs WHERE resource_id=$1`, `SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectId'=$1`} {
		var count int
		if err := db.QueryRow(query, id).Scan(&count); err != nil || count != 1 {
			t.Fatalf("duplicate effects count=%d error=%v", count, err)
		}
	}
}

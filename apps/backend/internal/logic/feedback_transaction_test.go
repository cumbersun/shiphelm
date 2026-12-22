package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackSharedTransactionPostgres(t *testing.T) {
	dsn := os.Getenv("FEEDBACK_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable REQ-4364 database")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatalf("non-test database: %q %v", database, err)
	}
	outboxDDL, err := os.ReadFile("../../sql/migrations/add_activity_outbox.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(outboxDDL)); err != nil {
		t.Fatal(err)
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	logic := NewLifecycleAPILogic(context.Background(), service)
	const actor = "00000000-0000-0000-0000-000000000001"
	const space = "00000000-0000-0000-0000-000000000002"
	key := uuid.NewString()
	firstID := ""
	for _, success := range []bool{true, false} {
		t.Run(map[bool]string{true: "commit", false: "audit failure rolls back all writes"}[success], func(t *testing.T) {
			id := uuid.NewString()
			attachmentID := uuid.NewString()
			requirementID := uuid.NewString()
			operationID := uuid.NewString()
			err := logic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
				ticket := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "suggestion", Title: "建议", Description: "描述", CreatedBy: actor, UpdatedBy: actor}
				if err := tx.svcCtx.FeedbackRepo.Create(tx.ctx, ticket); err != nil {
					return err
				}
				if ticket.FeedbackNo == "" || ticket.Version != 1 {
					t.Fatalf("created=%+v", ticket)
				}
				locked, err := tx.svcCtx.FeedbackRepo.Lock(tx.ctx, id)
				if err != nil {
					return err
				}
				locked.Title = "已保存"
				locked.Stage = "processing"
				locked.CurrentStep = "suggestion_evaluation"
				locked.NodeAttempt = 2
				if err := tx.svcCtx.FeedbackRepo.Save(tx.ctx, locked, 1); err != nil {
					return err
				}
				if err := tx.svcCtx.FeedbackRepo.Save(tx.ctx, locked, 1); !errors.Is(err, repo.ErrFeedbackVersionConflict) {
					t.Fatalf("stale save=%v", err)
				}
				submission := &repo.FeedbackSubmissionRecord{FeedbackID: id, ModuleKey: "suggestionEvaluation", Action: "submit_processing", SubmittedBy: actor, CycleNo: 1, NodeAttempt: 2, SubmittedVersion: 2, Snapshot: repo.JSONBytes(`{"data":{"reply":"正式结果"},"attachmentIds":[]}`), OperationID: operationID}
				if err := tx.svcCtx.FeedbackRepo.CreateSubmission(tx.ctx, submission); err != nil {
					return err
				}
				if err := tx.svcCtx.DefaultDB.Exec(`INSERT INTO requirements (id) VALUES (?)`, requirementID).Error; err != nil {
					return err
				}
				if err := tx.svcCtx.FeedbackRepo.CreateLink(tx.ctx, &repo.FeedbackLinkRecord{FeedbackID: id, RequirementID: &requirementID, Source: "created", CreatedBy: actor}); err != nil {
					return err
				}
				// sqlx and GORM must use the exact same underlying SQL transaction.
				if _, err := tx.svcCtx.AttachmentsModel.Insert(tx.ctx, &model.Attachments{Id: attachmentID, EntityType: "requirement", EntityId: id, FileUrl: "https://old.example/file", FileName: "旧附件", CreatedAt: time.Now()}); err != nil {
					return err
				}
				if _, err := tx.svcCtx.ActivityOutboxRepo.CreateInTx(tx.ctx, tx.svcCtx.DefaultDB, repo.CreateActivityOutboxInput{OperationID: operationID, EventPayload: json.RawMessage(`{"objectType":"feedback"}`)}); err != nil {
					return err
				}
				return tx.svcCtx.FeedbackRepo.AppendReceipt(tx.ctx, repo.FeedbackReceiptInput{FeedbackID: id, ActorID: actor, Action: "create", Context: repo.FeedbackAuditContext{SpaceID: space, OperationID: operationID, IdempotencyKey: key, RequestFingerprint: "fingerprint", VersionAfter: 2, Receipt: repo.FeedbackMutationReceipt{FeedbackID: id, SubmissionID: submission.ID, OperationID: operationID, HTTPStatus: 201}}})
			})
			if success && err != nil {
				t.Fatal(err)
			}
			if !success && err == nil {
				t.Fatal("duplicate audit key must abort transaction")
			}
			want := 0
			if success {
				want = 1
				firstID = id
			}
			for _, query := range []string{`SELECT count(*) FROM feedback_tickets WHERE id=$1`, `SELECT count(*) FROM feedback_node_submissions WHERE feedback_id=$1`, `SELECT count(*) FROM feedback_links WHERE feedback_id=$1`, `SELECT count(*) FROM attachments WHERE entity_id=$1`, `SELECT count(*) FROM audit_logs WHERE resource_id=$1`} {
				var count int
				if err := db.QueryRow(query, id).Scan(&count); err != nil || count != want {
					t.Fatalf("%s count=%d err=%v", query, count, err)
				}
			}
			var requirements int
			if err := db.QueryRow(`SELECT count(*) FROM requirements WHERE id=$1`, requirementID).Scan(&requirements); err != nil || requirements != want {
				t.Fatalf("requirement core row count=%d err=%v", requirements, err)
			}
			var count int
			if err := db.QueryRow(`SELECT count(*) FROM activity_outbox WHERE operation_id=$1`, operationID).Scan(&count); err != nil || count != want {
				t.Fatalf("outbox count=%d err=%v", count, err)
			}
		})
	}
	receipt, err := service.FeedbackRepo.FindReceipt(context.Background(), actor, key)
	if err != nil || receipt == nil || receipt.Receipt.FeedbackID != firstID {
		t.Fatalf("receipt=%+v err=%v", receipt, err)
	}
	history, err := service.FeedbackRepo.Submissions(context.Background(), firstID, 0, "", 20)
	if err != nil || len(history) != 1 {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	var snapshot struct {
		Data struct {
			Reply string `json:"reply"`
		} `json:"data"`
		AttachmentIDs []string `json:"attachmentIds"`
	}
	if err := json.Unmarshal(history[0].Snapshot, &snapshot); err != nil || snapshot.Data.Reply != "正式结果" || snapshot.AttachmentIDs == nil {
		t.Fatalf("snapshot=%+v err=%v", snapshot, err)
	}
}

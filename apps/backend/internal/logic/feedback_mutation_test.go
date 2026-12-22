package logic

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackMutationConcurrentCreationReplayAndPermissions(t *testing.T) {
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
		t.Fatal("refusing non-test database")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	const actor = "00000000-0000-0000-0000-000000000001"
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), ActivityOutboxRepo: repo.NewActivityOutboxRepository(gdb)}
	logic := NewLifecycleAPILogic(ctx, service)
	key := uuid.NewString()
	input := feedbackMutationInput{Key: key, Fingerprint: "create-fingerprint", Action: "create"}
	writePermission := func(*LifecycleAPILogic, *repo.FeedbackTicketRecord) error { return nil }
	readPermission := func(*LifecycleAPILogic, repo.FeedbackMutationReceipt) error { return nil }
	barrier := make(chan struct{})
	var started atomic.Int32
	create := func(tx *LifecycleAPILogic, _ *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
		if started.Add(1) == 2 {
			close(barrier)
		}
		<-barrier
		row := &repo.FeedbackTicketRecord{SpaceID: "00000000-0000-0000-0000-000000000002", FeedbackType: "suggestion", Title: "幂等创建", Description: "原文", CreatedBy: actor, UpdatedBy: actor}
		if err := tx.svcCtx.FeedbackRepo.Create(tx.ctx, row); err != nil {
			return feedbackMutationResult{}, err
		}
		return feedbackMutationResult{Ticket: row, HTTPStatus: 201}, nil
	}
	var receipts [2]repo.FeedbackMutationReceipt
	var failures [2]error
	var wait sync.WaitGroup
	for i := 0; i < 2; i++ {
		wait.Add(1)
		go func(i int) {
			defer wait.Done()
			receipts[i], failures[i] = logic.withFeedbackMutation(input, writePermission, readPermission, create)
		}(i)
	}
	wait.Wait()
	if failures[0] != nil || failures[1] != nil || receipts[0].FeedbackID == "" || receipts[0] != receipts[1] {
		t.Fatalf("receipts=%+v errors=%v", receipts, failures)
	}
	for _, query := range []string{`SELECT count(*) FROM feedback_tickets WHERE id=$1`, `SELECT count(*) FROM audit_logs WHERE resource_id=$1`, `SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectId'=$1`} {
		var count int
		if err := db.QueryRow(query, receipts[0].FeedbackID).Scan(&count); err != nil || count != 1 {
			t.Fatalf("count=%d err=%v query=%s", count, err, query)
		}
	}
	neverMutate := func(*LifecycleAPILogic, *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
		t.Error("replay executed mutation")
		return feedbackMutationResult{}, errors.New("unexpected mutation")
	}
	version := int64(1)
	_, err = logic.withFeedbackMutation(feedbackMutationInput{FeedbackID: receipts[0].FeedbackID, Key: uuid.NewString(), Fingerprint: "patch-fingerprint", Action: "save", ExpectedVersion: &version}, writePermission, readPermission, func(_ *LifecycleAPILogic, row *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
		row.Title = "后来修改"
		return feedbackMutationResult{Ticket: row}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := logic.withFeedbackMutation(input, writePermission, readPermission, neverMutate)
	if err != nil || replayed != receipts[0] {
		t.Fatalf("replay=%+v err=%v", replayed, err)
	}
	latest, err := service.FeedbackRepo.FindOne(ctx, replayed.FeedbackID)
	if err != nil || latest.Title != "后来修改" || latest.Version != 2 {
		t.Fatalf("latest=%+v err=%v", latest, err)
	}
	input.Fingerprint = "different-content"
	if _, err := logic.withFeedbackMutation(input, writePermission, readPermission, neverMutate); !errors.Is(err, ErrFeedbackIdempotencyConflict) {
		t.Fatalf("same key different content=%v", err)
	}
	input.Fingerprint = "create-fingerprint"
	denied := errors.New("read permission revoked")
	if _, err := logic.withFeedbackMutation(input, writePermission, func(*LifecycleAPILogic, repo.FeedbackMutationReceipt) error { return denied }, neverMutate); !errors.Is(err, denied) {
		t.Fatalf("revoked replay permission=%v", err)
	}
	if _, err := logic.withFeedbackMutation(feedbackMutationInput{FeedbackID: replayed.FeedbackID, Key: uuid.NewString(), Fingerprint: "stale", Action: "save", ExpectedVersion: &version}, writePermission, readPermission, neverMutate); !errors.Is(err, repo.ErrFeedbackVersionConflict) {
		t.Fatalf("stale version=%v", err)
	}
	t.Run("failed transaction never returns a success receipt", func(t *testing.T) {
		id := uuid.NewString()
		failed, err := logic.withFeedbackMutation(feedbackMutationInput{Key: uuid.NewString(), Fingerprint: "failed-create", Action: "create"}, writePermission, readPermission, func(tx *LifecycleAPILogic, _ *repo.FeedbackTicketRecord) (feedbackMutationResult, error) {
			row := &repo.FeedbackTicketRecord{ID: id, SpaceID: "00000000-0000-0000-0000-000000000002", FeedbackType: "suggestion", Title: "应当回滚", CreatedBy: actor, UpdatedBy: actor}
			if err := tx.svcCtx.FeedbackRepo.Create(tx.ctx, row); err != nil {
				return feedbackMutationResult{}, err
			}
			// Fail serialization after the wrapper has assembled the receipt.
			return feedbackMutationResult{Ticket: row, Changes: []ActivityFieldChange{{Field: "title", NewValue: make(chan int)}}}, nil
		})
		if err == nil || failed != (repo.FeedbackMutationReceipt{}) {
			t.Fatalf("failed transaction returned success IDs: %+v err=%v", failed, err)
		}
		var count int
		if err := db.QueryRow(`SELECT count(*) FROM feedback_tickets WHERE id=$1`, id).Scan(&count); err != nil || count != 0 {
			t.Fatalf("failed creation persisted: count=%d err=%v", count, err)
		}
	})
}

func TestFeedbackMutationFailsClosedWithoutTransactionOrAuthorizers(t *testing.T) {
	logic := NewLifecycleAPILogic(context.Background(), &svc.ServiceContext{})
	if _, err := logic.withFeedbackMutation(feedbackMutationInput{}, nil, nil, nil); err == nil {
		t.Fatal("unconfigured mutation must fail")
	}
}

package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

type fakeBugCommentStore struct {
	docs  map[string]bugAbeeCommentDocument
	calls int
	err   error
}

func TestBugAbeeMongoReceiptLookupContract(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("published", func(mt *mtest.T) {
		store := mongoBugCommentStore{db: mt.DB}
		mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch, bson.D{{Key: "id", Value: "comment-1"}}))
		id, err := store.Find(context.Background(), "intent-1", "bug-1")
		if err != nil || id != "comment-1" {
			mt.Fatalf("id=%s err=%v", id, err)
		}
		filter := mt.GetStartedEvent().Command.Lookup("filter").Document()
		for key, want := range map[string]string{"_id": "bug_progress:intent-1", "object_type": "bug", "object_id": "bug-1"} {
			if filter.Lookup(key).StringValue() != want {
				mt.Fatalf("filter=%s", filter)
			}
		}
	})
	mt.Run("absent", func(mt *mtest.T) {
		mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch))
		id, err := (mongoBugCommentStore{db: mt.DB}).Find(context.Background(), "intent-1", "bug-1")
		if id != "" || err != nil {
			mt.Fatalf("id=%s err=%v", id, err)
		}
	})
}

func (s *fakeBugCommentStore) Create(_ context.Context, doc bugAbeeCommentDocument) (string, error) {
	s.calls++
	if s.err != nil {
		return "", s.err
	}
	if s.docs == nil {
		s.docs = map[string]bugAbeeCommentDocument{}
	}
	if old, ok := s.docs[doc.Origin.RefID]; ok {
		return old.ID, nil
	}
	s.docs[doc.Origin.RefID] = doc
	return doc.ID, nil
}

func (s *fakeBugCommentStore) Find(_ context.Context, intentID, bugID string) (string, error) {
	if s.err != nil {
		return "", s.err
	}
	if doc, ok := s.docs[intentID]; ok && doc.ObjectID == bugID {
		return doc.ID, nil
	}
	return "", nil
}

func TestBugAbeeReconcilesPublishedIntentAfterResultChanges(t *testing.T) {
	db, mock := bugTestDB(t)
	r := validBugResult()
	doc := buildBugAbeeComment("uncertain", "result-B", r)
	store := &fakeBugCommentStore{docs: map[string]bugAbeeCommentDocument{"uncertain": doc}}
	worker := NewBugAbeeWorker(db, nil)
	worker.comments = store
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id::text FROM bugs.*FOR UPDATE").WithArgs(r.BugID).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(r.BugID))
	mock.ExpectQuery("SELECT o.id::text.*FROM bug_progress_abee_outbox o").WithArgs("uncertain", "owner").WillReturnRows(sqlmock.NewRows([]string{"id", "semantic_hash", "current_hash", "source_revision", "current_revision", "bug_revision", "engine_generation", "current_generation", "calculation_state", "bug_status", "last_published_semantic_hash"}).AddRow("uncertain", "B", "A", 1, 2, 2, 2, 3, "VALID", "new", "A"))
	mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='SUCCEEDED'").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE bug_progress_current SET last_published_semantic_hash").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := worker.project(context.Background(), r.BugID, "uncertain", "owner"); err != nil {
		t.Fatal(err)
	}
	if store.calls != 0 {
		t.Fatal("reconciliation wrote another comment")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugAbeeKeepsReturnToPublishedStateWhileAnEarlierReceiptIsUncertain(t *testing.T) {
	db, mock := bugTestDB(t)
	s := NewService(db, nil)
	s.EnableBugAbee()
	r := validBugResult()
	mock.ExpectQuery("SELECT EXISTS.*bug_progress_abee_outbox").WithArgs(r.BugID).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
	mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='CANCELLED'.*attempts=0").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT id::text FROM bug_progress_abee_outbox.*attempts=0").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec("INSERT INTO bug_progress_abee_outbox").WillReturnResult(sqlmock.NewResult(0, 1))
	status, err := s.saveBugIntent(db, r, "result-A", "A", bugCurrentRow{LastPublishedSemanticHash: "A", AbeeCommentID: "previous-A"})
	if err != nil || status != "PENDING" {
		t.Fatalf("status=%s err=%v", status, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugAbeeDocumentUsesBugSubjectAndMultipleHandlers(t *testing.T) {
	r := validBugResult()
	r.Result.NextHandlerUserIDs = append(r.Result.NextHandlerUserIDs, "30000000-0000-4000-8000-000000000002")
	doc := buildBugAbeeComment("intent-1", "result-1", r)
	raw, err := bson.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var m bson.M
	if err := bson.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	if m["object_type"] != "bug" || m["object_id"] != r.BugID || m["task_progress"] != nil || m["mentions"] != nil || strings.Contains(doc.Content.Raw, "activity-mention-") {
		t.Fatalf("document=%v", m)
	}
	if doc.Origin.Type != "bug_progress" || doc.Origin.RefID != "intent-1" || len(doc.BugProgress.NextHandlerUserIDs) != 2 {
		t.Fatalf("document=%+v", doc)
	}
	if again := buildBugAbeeComment("intent-1", "result-1", r); again.ID != doc.ID {
		t.Fatal("retry changed comment ID")
	}
}

func TestBugAbeeProjectionRechecksCurrentBeforeMongoAndRetriesReceipt(t *testing.T) {
	for _, scenario := range []string{"success", "stale", "closed", "same-as-published", "mongo-failed", "receipt-failed", "commit-failed"} {
		t.Run(scenario, func(t *testing.T) {
			outcome := map[string]string{"success": "published", "stale": "cancelled", "closed": "cancelled", "same-as-published": "deduplicated", "mongo-failed": "failed", "receipt-failed": "failed", "commit-failed": "failed"}[scenario]
			labels := map[string]string{"stage": "abee", "outcome": outcome}
			before := bugMetricValue(t, "aicp_bug_progress_deliveries_total", labels, "counter")
			beforeDuration := bugMetricValue(t, "aicp_bug_progress_delivery_duration_seconds", labels, "count")
			db, mock := bugTestDB(t)
			store := &fakeBugCommentStore{}
			worker := NewBugAbeeWorker(db, nil)
			worker.comments = store
			r := validBugResult()
			payload, _ := json.Marshal(r)
			gen, status, published := int64(1), "new", ""
			if scenario == "stale" {
				gen = 2
			}
			if scenario == "closed" {
				status = "closed"
			}
			if scenario == "same-as-published" {
				published = "hash"
			}
			failure := errors.New("dependency unavailable")
			if scenario == "mongo-failed" {
				store.err = failure
			}
			expectProjection := func(receiptFailure bool) {
				mock.ExpectBegin()
				mock.ExpectQuery("SELECT id::text FROM bugs.*FOR UPDATE").WithArgs(r.BugID).WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(r.BugID))
				mock.ExpectQuery("SELECT o.id::text.*FROM bug_progress_abee_outbox o").WithArgs("intent-1", "owner").WillReturnRows(sqlmock.NewRows([]string{"id", "result_id", "payload", "source_revision", "engine_generation", "semantic_hash", "current_revision", "current_generation", "current_hash", "calculation_state", "bug_revision", "bug_status", "last_published_semantic_hash"}).AddRow("intent-1", "result-1", payload, 1, 1, "hash", 1, gen, "hash", "VALID", 1, status, published))
				if scenario == "stale" || scenario == "closed" || scenario == "same-as-published" {
					mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='CANCELLED'").WillReturnResult(sqlmock.NewResult(0, 1))
					if scenario == "same-as-published" {
						mock.ExpectExec("UPDATE bug_progress_current SET abee_projection_status='SUCCEEDED'").WillReturnResult(sqlmock.NewResult(0, 1))
					}
					mock.ExpectCommit()
					return
				}
				if scenario == "mongo-failed" {
					mock.ExpectRollback()
					return
				}
				if receiptFailure {
					mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='SUCCEEDED'").WillReturnError(failure)
					mock.ExpectRollback()
					return
				}
				mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='SUCCEEDED'").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("UPDATE bug_progress_current SET last_published_semantic_hash").WillReturnResult(sqlmock.NewResult(0, 1))
				commit := mock.ExpectCommit()
				if scenario == "commit-failed" {
					commit.WillReturnError(failure)
				}
			}
			expectProjection(scenario == "receipt-failed")
			err := worker.project(context.Background(), r.BugID, "intent-1", "owner")
			if got := bugMetricValue(t, "aicp_bug_progress_deliveries_total", labels, "counter"); got != before+1 {
				t.Fatalf("projection outcome not observed: got %v, before %v", got, before)
			}
			if bugMetricValue(t, "aicp_bug_progress_delivery_duration_seconds", labels, "count") != beforeDuration+1 {
				t.Fatal("attempt duration missing")
			}
			if scenario == "mongo-failed" || scenario == "receipt-failed" || scenario == "commit-failed" {
				if !errors.Is(err, failure) {
					t.Fatalf("err=%v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if scenario == "receipt-failed" {
				reconciledLabels := map[string]string{"stage": "abee", "outcome": "reconciled"}
				beforeReconciled := bugMetricValue(t, "aicp_bug_progress_deliveries_total", reconciledLabels, "counter")
				expectProjection(false)
				if err := worker.project(context.Background(), r.BugID, "intent-1", "owner"); err != nil {
					t.Fatal(err)
				}
				if store.calls != 1 || len(store.docs) != 1 {
					t.Fatalf("calls=%d docs=%d", store.calls, len(store.docs))
				}
				if bugMetricValue(t, "aicp_bug_progress_deliveries_total", reconciledLabels, "counter") != beforeReconciled+1 {
					t.Fatal("recovered receipt not observed separately from a new publication")
				}
			}
			if (scenario == "stale" || scenario == "closed" || scenario == "same-as-published") && store.calls != 0 {
				t.Fatal("stale intent was published")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBugAbeeMetricsUseStoredNotBefore(t *testing.T) {
	db, mock := bugTestDB(t)
	r := validBugResult()
	r.TriggerCause = bugv1.CauseSuspendedDay
	payload, _ := json.Marshal(r)
	w := NewBugAbeeWorker(db, nil)
	w.comments = &fakeBugCommentStore{}
	labels := map[string]string{"schedule": "immediate", "outcome": "published"}
	before := bugMetricValue(t, "aicp_bug_progress_abee_receipt_lag_seconds", labels, "count")
	beforeSum := bugMetricValue(t, "aicp_bug_progress_abee_receipt_lag_seconds", labels, "sum")
	mock.ExpectBegin()
	mock.ExpectQuery("SELECT id::text FROM bugs.*FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(r.BugID))
	mock.ExpectQuery("SELECT o.id::text.*o.send_not_before.*FROM bug_progress_abee_outbox o").WillReturnRows(sqlmock.NewRows([]string{"id", "result_id", "payload", "source_revision", "engine_generation", "semantic_hash", "current_revision", "current_generation", "current_hash", "calculation_state", "bug_revision", "bug_status", "send_not_before"}).AddRow("intent", "result", payload, 1, 1, "hash", 1, 1, "hash", "VALID", 1, "new", time.Now().Add(-2*time.Minute)))
	mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='SUCCEEDED'").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE bug_progress_current SET last_published_semantic_hash").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	if err := w.project(context.Background(), r.BugID, "intent", "owner"); err != nil {
		t.Fatal(err)
	}
	if bugMetricValue(t, "aicp_bug_progress_abee_receipt_lag_seconds", labels, "count") != before+1 {
		t.Fatal("scheduled receipt lag missing")
	}
	if lag := bugMetricValue(t, "aicp_bug_progress_abee_receipt_lag_seconds", labels, "sum") - beforeSum; lag < 120 || lag > 130 {
		t.Fatalf("lag=%v: must use persisted not-before, not original evaluation time or attempt duration", lag)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

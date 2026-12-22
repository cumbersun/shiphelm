package taskprogress

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/DATA-DOG/go-sqlmock"
)

func reminderTime(value string) time.Time {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return t
}

func reminderResult(suspended, overdue bool) bugv1.ResultRequest {
	r := validBugResult()
	r.TriggerCause = bugv1.CauseScan
	r.Result.Sources["discoveryPhase"] = "prod"
	r.Result.EvaluatedAt = reminderTime("2026-10-30T08:00:00+08:00")
	deadline := r.Result.EvaluatedAt.Add(-time.Hour)
	r.Result.DeadlineAt = &deadline
	if suspended {
		r.TriggerCause = bugv1.CauseSuspendedDay
		r.Result.DeadlineAt = nil
		r.Result.Sources["status"] = "suspended"
		r.Result.RuleID, r.Result.Urgency = "B03", "YELLOW"
		r.Result.ActionCode = "CONFIRM_SCHEDULE"
		if !overdue {
			r.Result.RuleID, r.Result.Urgency, r.Result.ActionRequired = "B02", "GREEN", false
			r.Result.ResultType, r.Result.ActionCode, r.Result.ActionText = "NO_ACTION", "NONE", ""
		}
	} else if !overdue {
		deadline = r.Result.EvaluatedAt.Add(time.Hour)
		r.Result.Urgency = "YELLOW"
	}
	return r
}

func TestBugAbeeDailyReminderEnqueue(t *testing.T) {
	yesterday := reminderTime("2026-10-29T18:00:00+08:00")
	today := reminderTime("2026-10-30T07:30:00+08:00")
	for _, tc := range []struct {
		name               string
		suspended, overdue bool
		evaluated          string
		published          *time.Time
		want               bool
	}{
		{"suspended overdue at eight", true, true, "", &yesterday, false},
		{"normal overdue at eight", false, true, "", &yesterday, true},
		{"suspended within fourteen days", true, false, "", &yesterday, false},
		{"normal within repair deadline", false, false, "", &yesterday, false},
		{"before eight", false, true, "2026-10-30T07:59:59+08:00", &yesterday, false},
		{"catch up after eight", false, true, "2026-10-30T10:05:00+08:00", &yesterday, true},
		{"UTC evaluation at eight", false, true, "2026-10-30T00:00:00Z", &yesterday, true},
		{"suspended several days later", true, true, "2026-11-02T08:00:00+08:00", &yesterday, false},
		{"same day already published", true, true, "", &today, false},
		{"same day normal published", false, true, "", &today, false},
		{"no publication receipt", false, true, "", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := bugTestDB(t)
			s := NewService(db, nil)
			s.EnableBugAbee()
			r := reminderResult(tc.suspended, tc.overdue)
			if tc.evaluated != "" {
				r.Result.EvaluatedAt = reminderTime(tc.evaluated)
			}
			mock.ExpectQuery("SELECT EXISTS.*bug_progress_abee_outbox").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
			mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='CANCELLED'.*attempts=0").WithArgs(r.BugID, "same", tc.want).WillReturnResult(sqlmock.NewResult(0, 0))
			if tc.want {
				mock.ExpectQuery("SELECT id::text FROM bug_progress_abee_outbox.*attempts=0").WillReturnRows(sqlmock.NewRows([]string{"id"}))
				mock.ExpectExec("INSERT INTO bug_progress_abee_outbox").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			status, err := s.saveBugIntent(db, r, "result", "same", bugCurrentRow{LastPublishedSemanticHash: "same", AbeeCommentID: "previous", AbeePublishedAt: tc.published})
			if err != nil {
				t.Fatal(err)
			}
			want := "SUCCEEDED"
			if tc.want {
				want = "PENDING"
			}
			if status != want {
				t.Fatalf("status=%s want=%s", status, want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBugAbeeDailyReminderDelivery(t *testing.T) {
	for _, tc := range []struct {
		name               string
		suspended, overdue bool
		published          string
		status             string
		changedRevision    bool
		offlineYellow      bool
		sameOffline        bool
		deleted            bool
		want               bool
	}{
		{name: "overdue suspended", suspended: true, overdue: true, published: "2026-10-29T18:00:00+08:00", status: "suspended"},
		{name: "overdue normal", overdue: true, published: "2026-10-29T18:00:00+08:00", status: "new", want: true},
		{name: "already sent today", overdue: true, published: "2026-10-30T08:00:01+08:00", status: "new"},
		{name: "within suspension limit", suspended: true, published: "2026-10-29T18:00:00+08:00", status: "suspended"},
		{name: "closed before delivery", overdue: true, published: "2026-10-29T18:00:00+08:00", status: "closed"},
		{name: "updated before delivery", overdue: true, published: "2026-10-29T18:00:00+08:00", status: "new", changedRevision: true},
		{name: "deleted before delivery", overdue: true, published: "2026-10-29T18:00:00+08:00", status: "new", deleted: true},
		{name: "changed offline yellow", published: "2026-10-29T18:00:00+08:00", status: "new", offlineYellow: true, want: true},
		{name: "unchanged offline yellow next day", published: "2026-10-29T18:00:00+08:00", status: "new", offlineYellow: true, sameOffline: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := bugTestDB(t)
			r := reminderResult(tc.suspended, tc.overdue)
			hash := "same"
			if tc.offlineYellow {
				r.Result.Sources["discoveryPhase"] = "test"
				if !tc.sameOffline {
					hash = "changed"
				}
			}
			var deletedAt *time.Time
			if tc.deleted {
				deletedAt = &r.Result.EvaluatedAt
			}
			payload, _ := json.Marshal(r)
			store := &fakeBugCommentStore{}
			w := NewBugAbeeWorker(db, nil)
			w.comments = store
			revision := int64(1)
			if tc.changedRevision {
				revision = 2
			}
			mock.ExpectBegin()
			mock.ExpectQuery("SELECT id::text FROM bugs.*FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(r.BugID))
			mock.ExpectQuery("SELECT o.id::text.*FROM bug_progress_abee_outbox o").WillReturnRows(sqlmock.NewRows([]string{"id", "result_id", "payload", "source_revision", "engine_generation", "semantic_hash", "current_revision", "current_generation", "current_hash", "calculation_state", "bug_revision", "bug_status", "last_published_semantic_hash", "abee_published_at", "deleted_at"}).AddRow("intent", "result", payload, 1, 1, hash, 1, 1, hash, "VALID", revision, tc.status, "same", reminderTime(tc.published), deletedAt))
			if tc.want {
				mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='SUCCEEDED'").WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec("UPDATE bug_progress_current SET last_published_semantic_hash").WillReturnResult(sqlmock.NewResult(0, 1))
			} else {
				mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='CANCELLED'").WillReturnResult(sqlmock.NewResult(0, 1))
				if tc.status != "closed" && !tc.changedRevision && !tc.deleted {
					mock.ExpectExec("UPDATE bug_progress_current SET abee_projection_status='SUCCEEDED'").WillReturnResult(sqlmock.NewResult(0, 1))
				}
			}
			mock.ExpectCommit()
			if err := w.project(context.Background(), r.BugID, "intent", "owner"); err != nil {
				t.Fatal(err)
			}
			if (store.calls == 1) != tc.want {
				t.Fatalf("comments=%d wantPublish=%v", store.calls, tc.want)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBugAbeeChangedConclusionEnqueue(t *testing.T) {
	for _, tc := range []struct {
		name, phase              string
		suspended, overdue, send bool
	}{
		{"offline yellow", "test", false, false, true},
		{"unset phase yellow", "", false, false, true},
		{"offline red", "test", false, true, true},
		{"online yellow", "prod", false, false, true},
		{"canary yellow", "canary", false, false, true},
		{"suspended yellow", "test", true, true, true},
		{"suspended green", "test", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock := bugTestDB(t)
			s := NewService(db, nil)
			s.EnableBugAbee()
			r := reminderResult(tc.suspended, tc.overdue)
			r.Result.Sources["discoveryPhase"] = tc.phase
			r.Result.EvaluatedAt = reminderTime("2026-10-30T07:00:00+08:00")
			mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='CANCELLED'.*attempts=0").WithArgs(r.BugID, "changed", tc.send).WillReturnResult(sqlmock.NewResult(0, 1))
			if tc.send {
				mock.ExpectQuery("SELECT id::text FROM bug_progress_abee_outbox.*attempts=0").WillReturnRows(sqlmock.NewRows([]string{"id"}))
				mock.ExpectExec("INSERT INTO bug_progress_abee_outbox").WithArgs(sqlmock.AnyArg(), r.BugID, r.WorkspaceID, "result", r.SourceRevision, r.EngineGeneration, "changed", sqlmock.AnyArg(), r.Result.EvaluatedAt).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			status, err := s.saveBugIntent(db, r, "result", "changed", bugCurrentRow{})
			want := "NOT_REQUIRED"
			if tc.send {
				want = "PENDING"
			}
			if err != nil || status != want {
				t.Fatalf("status=%s want=%s err=%v", status, want, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBugAbeeDailyReminderReceiptRetryDoesNotRepublish(t *testing.T) {
	db, mock := bugTestDB(t)
	r := reminderResult(false, true)
	payload, _ := json.Marshal(r)
	comments := &fakeBugCommentStore{}
	w := NewBugAbeeWorker(db, nil)
	w.comments = comments
	failure := errors.New("receipt unavailable")
	for attempt := 0; attempt < 2; attempt++ {
		mock.ExpectBegin()
		mock.ExpectQuery("SELECT id::text FROM bugs.*FOR UPDATE").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(r.BugID))
		mock.ExpectQuery("SELECT o.id::text.*FROM bug_progress_abee_outbox o").WillReturnRows(sqlmock.NewRows([]string{"id", "result_id", "payload", "source_revision", "engine_generation", "semantic_hash", "current_revision", "current_generation", "current_hash", "calculation_state", "bug_revision", "bug_status", "last_published_semantic_hash", "abee_published_at"}).AddRow("intent", "result", payload, 1, 1, "same", 1, 1, "same", "VALID", 1, "new", "same", reminderTime("2026-10-29T08:00:00+08:00")))
		if attempt == 0 {
			mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='SUCCEEDED'").WillReturnError(failure)
			mock.ExpectRollback()
		} else {
			mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='SUCCEEDED'").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec("UPDATE bug_progress_current SET last_published_semantic_hash").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
		}
		err := w.project(context.Background(), r.BugID, "intent", "owner")
		if (attempt == 0 && !errors.Is(err, failure)) || (attempt == 1 && err != nil) {
			t.Fatalf("attempt=%d err=%v", attempt, err)
		}
	}
	if comments.calls != 1 {
		t.Fatalf("retry published %d comments", comments.calls)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugAbeeOfflineYellowUnchangedScan(t *testing.T) {
	published := reminderTime("2026-10-29T07:00:00+08:00")
	for _, at := range []string{
		"2026-10-29T07:05:00+08:00",
		"2026-10-30T07:55:00+08:00",
		"2026-10-30T08:00:00+08:00",
		"2026-10-30T08:05:00+08:00",
	} {
		t.Run(at, func(t *testing.T) {
			db, mock := bugTestDB(t)
			s := NewService(db, nil)
			s.EnableBugAbee()
			r := reminderResult(false, false)
			r.Result.Sources["discoveryPhase"] = "test"
			r.Result.EvaluatedAt = reminderTime(at)
			mock.ExpectQuery("SELECT EXISTS.*bug_progress_abee_outbox").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
			mock.ExpectExec("UPDATE bug_progress_abee_outbox SET state='CANCELLED'.*attempts=0").WithArgs(r.BugID, "same", false).WillReturnResult(sqlmock.NewResult(0, 0))
			status, err := s.saveBugIntent(db, r, "result", "same", bugCurrentRow{
				LastPublishedSemanticHash: "same", AbeeCommentID: "previous", AbeePublishedAt: &published,
			})
			if err != nil || status != "SUCCEEDED" {
				t.Fatalf("unchanged offline yellow: status=%s err=%v", status, err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

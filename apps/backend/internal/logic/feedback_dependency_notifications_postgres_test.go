package logic

import (
	"context"
	"errors"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/queryengine"
	"gateai_aicp/apps/backend/internal/queryengine/operator"
	queryfeedback "gateai_aicp/apps/backend/internal/queryengine/sources/feedback"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestFeedbackRapidDependencyNotificationsPostgres(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	for _, kind := range []string{"bug", "requirement"} {
		t.Run(kind, func(t *testing.T) {
			actor, space, project, target, id := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			db.Exec("INSERT INTO spaces(id) VALUES (?)", space)
			db.Exec("INSERT INTO users(id,username) VALUES (?,'notification tester')", actor)
			db.Exec("INSERT INTO projects(id,space_id) VALUES (?,?)", project, space)
			table, initial, role, feedbackKind := "bugs", "closed", "QC", "issue"
			states := []string{"reopened", "resolved", "closed"}
			if kind == "requirement" {
				table, initial, role, feedbackKind = "requirements", "ACTIVE", "PD", "suggestion"
				states = []string{"DONE", "ACTIVE", "TERMINATED", "ACTIVE"}
				db.Exec("INSERT INTO requirements(id,requirement_no,title,status,project_id) VALUES (?,'REQ-notice','fixture',?,?)", target, initial, project)
			} else {
				db.Exec("INSERT INTO bugs(id,bug_no,title,status,space_id) VALUES (?,'BUG-notice','fixture',?,?)", target, initial, space)
			}
			row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: feedbackKind, Title: "Rapid regression", Description: "fixture", CreatedBy: actor, UpdatedBy: actor}
			if err := db.Transaction(func(tx *gorm.DB) error {
				r := repo.NewFeedbackRepository(tx)
				if err := r.Create(ctx, row); err != nil {
					return err
				}
				row.Stage = "closed"
				row.CurrentStep = "closed"
				if err := r.Save(ctx, row, row.Version); err != nil {
					return err
				}
				for _, rc := range []string{role, "TS", "WATCHER"} {
					if err := tx.Exec("INSERT INTO feedback_participants (id,feedback_id,role_code,user_id,created_by) VALUES (?,?,?,?,?)", uuid.NewString(), id, rc, actor, actor).Error; err != nil {
						return err
					}
				}
				link := &repo.FeedbackLinkRecord{FeedbackID: id, Source: "existing", CreatedBy: actor}
				if kind == "bug" {
					link.BugID = &target
				} else {
					link.RequirementID = &target
				}
				return r.CreateLink(ctx, link)
			}); err != nil {
				t.Fatal(err)
			}
			count := func() int64 {
				var n int64
				if err := db.Raw("SELECT COUNT(DISTINCT event_payload->>'dedupeKey') FROM activity_outbox WHERE event_payload->>'objectId'=? AND event_payload->'feedbackCardNotification'->>'action'='linked_status_changed'", id).Scan(&n).Error; err != nil {
					t.Fatal(err)
				}
				return n
			}
			send := func(tx *gorm.DB, old, new string) error {
				if err := tx.Exec("UPDATE "+table+" SET status=?,updated_at=clock_timestamp() WHERE id=?", new, target).Error; err != nil {
					return err
				}
				service := &svc.ServiceContext{DefaultDB: tx, FeedbackRepo: repo.NewFeedbackRepository(tx), ActivityOutboxRepo: repo.NewActivityOutboxRepository(tx)}
				event := kind + "_status_changed"
				action := "status_flow"
				if new == "TERMINATED" {
					event = "requirement_terminated"
					action = "terminate"
				}
				return enqueueActivityEvent(ctx, service, CreateActivityEventCommand{ObjectType: kind, ObjectID: target, EventType: event, ActionType: action, Actor: ActivityEventActorInput{Type: activityActorSystem, SystemKey: "codrive_system"}, OccurredAt: time.Now().UTC(), Source: "system", OperationID: uuid.NewString(), DedupeKey: uuid.NewString(), Detail: &ActivityEventDetailInput{Changes: []ActivityFieldChange{{Field: "status", OldValue: old, NewValue: new}}}})
			}
			old := initial
			if kind == "requirement" {
				service := &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db), ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
				if err := enqueueRequirementStatusActivityEventWithDisplay(ctx, service, target, "设计中", "待评审", time.Now().UTC()); err != nil {
					t.Fatal(err)
				}
				if got := count(); got != 0 {
					t.Fatalf("ACTIVE requirement node transition leaked %d feedback notices", got)
				}
				var ownActivity int64
				if err := db.Raw("SELECT count(*) FROM activity_outbox WHERE event_payload->>'objectId'=? AND event_payload->>'eventType'='requirement_status_changed'", target).Scan(&ownActivity).Error; err != nil || ownActivity != 1 {
					t.Fatalf("requirement node activity was lost: %d %v", ownActivity, err)
				}
			}
			for _, state := range states {
				if err := db.Transaction(func(tx *gorm.DB) error { return send(tx, old, state) }); err != nil {
					t.Fatal(err)
				}
				old = state
			}
			if got := count(); got != int64(len(states)) {
				t.Fatalf("rapid status changes persisted %d notices, want %d", got, len(states))
			}
			targets, err := repo.NewFeedbackProgressionRepository(db).Dependencies(ctx, row, false)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Transaction(func(tx *gorm.DB) error {
				if err := tx.Exec("SET LOCAL TIME ZONE 'Asia/Shanghai'").Error; err != nil {
					return err
				}
				shifted, err := repo.NewFeedbackProgressionRepository(tx).Dependencies(ctx, row, false)
				if err != nil {
					return err
				}
				if !shifted[0].UpdatedAt.Equal(targets[0].UpdatedAt) || shifted[0].UpdatedAt.Location() != time.UTC || feedbackDependencyRevision(shifted) != feedbackDependencyRevision(targets) {
					t.Fatalf("database timezone changed the dependency event: %+v %+v", targets, shifted)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			covered, err := feedbackDependencyNoticesCovered(ctx, db, row, targets, time.Time{})
			if err != nil || !covered {
				t.Fatalf("committed revisions not covered: %v %v", covered, err)
			}
			// Completing AI review also touches updated_at after the terminal
			// lifecycle event. The observer must not announce that same state again.
			touched := append([]repo.FeedbackDependency{}, targets...)
			touched[0].UpdatedAt = touched[0].UpdatedAt.Add(500 * time.Millisecond)
			covered, err = feedbackDependencyNoticesCovered(ctx, db, row, touched, time.Now().Add(-time.Minute))
			if err != nil || !covered {
				t.Fatalf("timestamp-only follow-up duplicated the committed status: %v %v", covered, err)
			}
			// A past DONE/closed notice must not suppress a later genuine return
			// to that state when its source callback is unavailable.
			covered, err = feedbackDependencyNoticesCovered(ctx, db, row, touched, time.Now().Add(time.Second))
			if err != nil || covered {
				t.Fatalf("historical same-state notice hid a new transition: %v %v", covered, err)
			}
			// Two concurrent mutations can each see the other's previous value.
			other := targets[0]
			other.ID = uuid.NewString()
			first := append([]repo.FeedbackDependency{}, targets...)
			first = append(first, other)
			second := append([]repo.FeedbackDependency{}, first...)
			first[1].Status = "old-other"
			second[0].Status = "old-first"
			l := NewLifecycleAPILogic(ctx, &svc.ServiceContext{DefaultDB: db, FeedbackRepo: repo.NewFeedbackRepository(db), ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)})
			job := &repo.FeedbackProgressionJob{ID: uuid.NewString(), ProcessingGeneration: row.ProcessingGeneration}
			for _, snapshot := range [][]repo.FeedbackDependency{first, second} {
				if err := l.writeFeedbackProgressionEvent(row, job, snapshot, feedbackDependencyRevision(snapshot), "linked_status_changed", nil, ""); err != nil {
					t.Fatal(err)
				}
			}
			combined := append(append([]repo.FeedbackDependency{}, targets...), other)
			covered, err = feedbackDependencyNoticesCovered(ctx, db, row, combined, time.Time{})
			if err != nil || !covered {
				t.Fatalf("concurrent revisions not covered: %v %v", covered, err)
			}
			combined[0].Status = "unannounced"
			covered, err = feedbackDependencyNoticesCovered(ctx, db, row, combined, time.Time{})
			if err != nil || covered {
				t.Fatalf("unannounced revision incorrectly suppressed: %v %v", covered, err)
			}
			beforeRollback := count()
			rollback := errors.New("rollback fixture")
			_ = db.Transaction(func(tx *gorm.DB) error {
				if err := send(tx, old, states[0]); err != nil {
					return err
				}
				return rollback
			})
			if got := count(); got != beforeRollback {
				t.Fatalf("rollback leaked notification: %d", got)
			}
		})
	}
}

func TestFeedbackCurrentAssigneeFilterPostgres(t *testing.T) {
	db := feedbackProgressionTestDB(t)
	ctx := context.Background()
	id, space, a, b, watch := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	db.Exec("INSERT INTO spaces(id) VALUES (?)", space)
	for _, u := range []struct{ id, name string }{{a, "Alice"}, {b, "Bob"}, {watch, "Watcher"}} {
		db.Exec("INSERT INTO users(id,username) VALUES (?,?)", u.id, u.name)
	}
	if err := db.Transaction(func(tx *gorm.DB) error {
		r := repo.NewFeedbackRepository(tx)
		row := &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: "issue", Title: "filter fixture", Description: "fixture", CreatedBy: a, UpdatedBy: a}
		if err := r.Create(ctx, row); err != nil {
			return err
		}
		row.Stage = "processing"
		row.CurrentStep = "issue_evaluation"
		if err := r.Save(ctx, row, row.Version); err != nil {
			return err
		}
		for _, p := range []struct{ role, id string }{{"QC", a}, {"QC", b}, {"TS", a}, {"WATCHER", watch}} {
			if err := tx.Exec("INSERT INTO feedback_participants(id,feedback_id,role_code,user_id,created_by) VALUES (?,?,?,?,?)", uuid.NewString(), id, p.role, p.id, a).Error; err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		value string
		op    operator.OperatorType
		want  int64
	}{{a, operator.OpEquals, 1}, {b, operator.OpEquals, 1}, {"Alice", operator.OpEquals, 1}, {watch, operator.OpEquals, 0}, {a, operator.OpNotEquals, 0}, {watch, operator.OpNotEquals, 1}} {
		cond, args, err := (queryfeedback.CurrentAssigneesResolver{}).BuildFilterSQL(queryengine.ResolveContext{}, tc.op, tc.value)
		if err != nil {
			t.Fatal(err)
		}
		var count int64
		if err := db.Table("feedback_tickets f").Where("f.id=?", id).Where(cond, args...).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != tc.want {
			t.Fatalf("%s %s=%d want %d", tc.op, tc.value, count, tc.want)
		}
	}
}

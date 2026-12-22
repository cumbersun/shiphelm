package review

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/event"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type skipTestExecutor struct{ calls chan struct{} }

func (e *skipTestExecutor) Execute(context.Context, ReviewSourceSnapshot, string, string, string, string) (*LimenExecution, error) {
	e.calls <- struct{}{}
	return &LimenExecution{Suggestion: AISuggestion{}}, nil
}

func TestTriggerAsyncSkipAutomaticAI(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		name        string
		skip, stale bool
	}{
		{name: "whitelist", skip: true},
		{name: "normal"},
		{name: "stale round", skip: true, stale: true},
	} {
		skip := tc.skip
		finished := make(chan struct{})
		commands := 0
		monitor := &event.CommandMonitor{Succeeded: func(context.Context, *event.CommandSucceededEvent) {
			commands++
			if commands == 10 {
				close(finished)
			}
		}}
		mt.RunOpts(tc.name, mtest.NewOptions().ClientOptions(options.Client().SetMonitor(monitor)), func(mt *mtest.T) {
			sqlDB, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer sqlDB.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
			if err != nil {
				mt.Fatal(err)
			}
			mock.ExpectQuery("(?s)SELECT r.id, r.title.*FROM requirements r").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "title"}).AddRow("req-1", "Test"))
			mock.ExpectQuery("(?s)SELECT b.id::text.*FROM requirement_business").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
			mock.ExpectQuery("(?s)SELECT.*FROM requirement_participants").WithArgs("req-1").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}))
			instance := bson.D{{Key: "instanceId", Value: "instance-1"}, {Key: "currentRoundId", Value: "round-1"}}
			round := bson.D{{Key: "roundId", Value: "round-1"}, {Key: "instanceId", Value: "instance-1"}, {Key: "status", Value: RoundWaitingAI}, {Key: "currentAttemptNo", Value: 1}, {Key: "attempts", Value: bson.A{bson.D{{Key: "attemptNo", Value: 1}, {Key: "status", Value: AttemptQueued}}}}}
			cursor := func(doc bson.D) bson.D {
				return mtest.CreateCursorResponse(0, mt.DB.Name()+".test", mtest.FirstBatch, doc)
			}
			success := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
			mt.AddMockResponses(cursor(instance), cursor(round), cursor(instance), cursor(instance))
			if tc.stale {
				mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 0}, bson.E{Key: "nModified", Value: 0}))
			} else if skip {
				mt.AddMockResponses(success, cursor(round), success)
			} else {
				// execute: running, load round, provider metadata, success, load round, instance update.
				mt.AddMockResponses(success, cursor(round), success, success, cursor(round), success)
			}
			executor := &skipTestExecutor{calls: make(chan struct{}, 1)}
			service := NewService(db, mt.DB, executor, time.Minute)
			err = service.TriggerAsync(TriggerInput{RequirementID: "req-1", WorkItemID: "work-1", RequirementNodeID: "node-1", ActorUserID: "user-1", SkipAutomaticAI: skip})
			if tc.stale {
				typed, ok := IsReviewError(err)
				if !ok || typed.Code != "REVIEW_ROUND_STALE" {
					mt.Fatalf("stale write error = %v", err)
				}
				select {
				case <-executor.calls:
					mt.Fatal("stale skipped round called AI")
				default:
				}
				if err := mock.ExpectationsWereMet(); err != nil {
					mt.Fatal(err)
				}
				return
			}
			if err != nil {
				mt.Fatal(err)
			}
			if skip {
				select {
				case <-executor.calls:
					mt.Fatal("whitelist called AI")
				default:
				}
				var sawFallback, sawPending bool
				for _, event := range mt.GetAllStartedEvents() {
					if event.CommandName != "update" {
						continue
					}
					updates, _ := event.Command.Lookup("updates").Array().Values()
					set := updates[0].Document().Lookup("u").Document().Lookup("$set").Document()
					if v, ok := set.Lookup("manualFallback").BooleanOK(); ok && v {
						sawFallback = true
						if set.Lookup("status").StringValue() != RoundPendingConfirm || set.Lookup("attempts.$[attempt].status").StringValue() != AttemptFailed {
							mt.Fatal("must fail attempt and await manual confirmation")
						}
					}
					if v, ok := set.Lookup("status").StringValueOK(); ok && v == InstancePendingConfirm {
						sawPending = true
					}
				}
				if !sawFallback || !sawPending {
					mt.Fatal("manual confirmation state was not persisted")
				}
				mock.ExpectQuery("(?s)SELECT wi.id, wi.requirement_id.*FROM work_items wi").WithArgs("work-1").WillReturnRows(sqlmock.NewRows([]string{"id", "status", "review_type"}).AddRow("work-1", "in_progress", TypeRequirementInfo))
				failedRound := bson.D{{Key: "roundId", Value: "round-1"}, {Key: "status", Value: RoundPendingConfirm}, {Key: "manualFallback", Value: true}, {Key: "attempts", Value: bson.A{bson.D{{Key: "status", Value: AttemptFailed}, {Key: "error", Value: bson.D{{Key: "code", Value: "AI_PROVIDER_ERROR"}, {Key: "retryable", Value: false}}}}}}}
				mt.AddMockResponses(cursor(instance), cursor(failedRound))
				current, err := service.GetCurrent(context.Background(), "work-1", true, true)
				if err != nil {
					mt.Fatal(err)
				}
				if current.TaskStatus != "in_progress" || current.ReviewStatus != InstancePendingConfirm || current.AIStatus != AttemptFailed || !current.Permissions["canConfirm"] || current.Permissions["canRetry"] {
					mt.Fatalf("unexpected manual confirmation response: %+v", current)
				}
			} else {
				select {
				case <-executor.calls:
				case <-time.After(time.Second):
					mt.Fatal("normal user did not call AI")
				}
				// Wait for the async storage operations to finish before closing the mock client.
				select {
				case <-finished:
				case <-time.After(time.Second):
					mt.Fatal("AI result was not persisted")
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

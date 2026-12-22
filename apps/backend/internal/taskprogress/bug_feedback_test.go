package taskprogress

import (
	"context"
	"errors"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func TestBugFeedbackUsesReadableObjectAndCurrentAssignees(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, scenario := range []string{"current", "former", "unreadable", "clear", "task"} {
		mt.Run(scenario, func(mt *mtest.T) {
			db, mock := bugTestDB(mt.T)
			s := NewService(db, mt.DB)
			objectType, originType := "bug", "bug_progress"
			if scenario == "task" {
				objectType, originType = "task", "task_progress_daily"
			}
			mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch, bson.D{{Key: "object_type", Value: objectType}, {Key: "object_id", Value: "object-1"}, {Key: "origin", Value: bson.D{{Key: "type", Value: originType}}}}))
			called := false
			authorize := func(id string) error {
				called = true
				if id != "object-1" {
					t.Fatalf("object=%s", id)
				}
				if scenario == "unreadable" {
					return ErrForbidden
				}
				return nil
			}
			count := 1
			if scenario == "former" {
				count = 0
			}
			if scenario != "unreadable" {
				query := "SELECT COUNT\\(\\*\\) FROM bug_work_items"
				if scenario == "task" {
					query = "SELECT COUNT\\(\\*\\) FROM work_items"
				}
				mock.ExpectQuery(query).WithArgs("object-1", "user-1").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(count))
			}
			value := "AGREE"
			req := FeedbackRequest{Value: &value}
			if scenario == "clear" {
				req.Value = nil
			}
			if scenario == "current" || scenario == "task" {
				mock.ExpectExec("INSERT INTO task_progress_feedback").WithArgs("comment-1", "user-1", "AGREE").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			if scenario == "clear" {
				mock.ExpectExec("DELETE FROM task_progress_feedback").WithArgs("comment-1", "user-1").WillReturnResult(sqlmock.NewResult(0, 1))
			}
			err := s.PutFeedback(context.Background(), "comment-1", "user-1", req, authorize)
			if scenario == "former" || scenario == "unreadable" {
				if !errors.Is(err, ErrForbidden) {
					t.Fatalf("err=%v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if called != (scenario != "task") {
				t.Fatal("wrong object access dispatch")
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			filter := mt.GetStartedEvent().Command.Lookup("filter").Document()
			if filter.Lookup("deleted_at").Type == 0 || filter.Lookup("$or").Type == 0 {
				t.Fatalf("missing origin/object/deletion guard: %s", filter)
			}
		})
	}
}

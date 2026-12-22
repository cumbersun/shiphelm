package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func TestNotificationListOverlapsIndependentAssignmentReads(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("list", func(mt *mtest.T) {
		db, mock := inboxTestDB(mt.T)
		mock.MatchExpectationsInOrder(false)
		// Each dependency fits the request budget, but serial execution cannot.
		mock.ExpectQuery(`SELECT id::text FROM "work_items"`).WillDelayFor(300 * time.Millisecond).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WillDelayFor(300 * time.Millisecond).WillReturnRows(sqlmock.NewRows([]string{"id"}))
		mt.AddMockResponses(bson.D{{Key: "ok", Value: 1}, {Key: "values", Value: bson.A{}}}, mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch))
		ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		groups, err := NewActivityLogic(ctx, &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB}).NotificationGroups("me", nil)
		if err != nil || len(groups) != 0 {
			mt.Fatalf("independent reads exceeded budget: %v", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			mt.Fatal(err)
		}
	})
}

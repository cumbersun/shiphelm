package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"sort"
	"testing"
)

func TestNotificationSummaryHTTPStateAndFailure(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, fail := range []bool{false, true} {
		mt.Run(map[bool]string{false: "states and revoked permission", true: "state storage unavailable"}[fail], func(mt *mtest.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer db.Close()
			mock.MatchExpectationsInOrder(false)
			pg, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			mock.ExpectQuery(`SELECT u.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery(`SELECT c.id::text`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery(`SELECT id::text FROM "work_items"`).WithArgs("me").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery(`SELECT id::text FROM "bugs"`).WithArgs("me").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			reqs := &batchRequirementsModel{rows: map[string]*model.Requirements{}}
			now := notificationFixtureTime(100, 0)
			rows := []bson.D{}
			states := []bson.D{}
			expected := []notifications.Group{}
			for i, id := range []string{"unread", "archived", "manual", "read", "revoked"} {
				seq := int64(i + 1)
				g := notifications.Group{ID: notifications.Key("collaboration", "requirement", id, id), ObjectID: id, Version: notifications.Version(now, seq, id)}
				unread := any(bson.M{"at": now, "sequence": seq, "id": id})
				if id == "manual" {
					unread = nil
				}
				rows = append(rows, bson.D{{Key: "latest", Value: bson.M{"id": id, "object_type": "requirement", "object_id": id, "item_type": "comment", "occurred_at": now, "sequence": seq}}, {Key: "count", Value: 1}, {Key: "unread", Value: unread}})
				if id == "revoked" {
					continue
				}
				reqs.rows[id] = &model.Requirements{Id: id, BusinessId: sql.NullString{String: "biz", Valid: true}}
				expected = append(expected, g)
				state := bson.D{{Key: "groupId", Value: g.ID}, {Key: "userId", Value: "me"}}
				if id == "archived" {
					state = append(state, bson.E{Key: "archiveThrough", Value: g.Version})
				}
				if id == "read" {
					state = append(state, bson.E{Key: "readThrough", Value: g.Version})
				}
				if id == "manual" {
					state = append(state, bson.E{Key: "manualUnread", Value: true})
				}
				states = append(states, state)
			}
			mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "values", Value: bson.A{}}), mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch, rows...))
			if fail {
				mt.AddMockResponses(mtest.CreateCommandErrorResponse(mtest.CommandError{Code: 2, Message: "unavailable"}))
			} else {
				mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".notification_states", mtest.FirstBatch, states...))
			}
			s := &svc.ServiceContext{MongoDB: mt.DB, DefaultDB: pg, ModelStores: svc.ModelStores{RequirementsModel: reqs}}
			r := httptest.NewRequest(http.MethodGet, "/api/notifications/summary", nil)
			ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
			ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
			w := httptest.NewRecorder()
			ListNotificationsHandler(s)(w, r.WithContext(ctx))
			if fail {
				if w.Code != 500 {
					mt.Fatalf("status %d body %s", w.Code, w.Body.String())
				}
			} else {
				if w.Code != 200 {
					mt.Fatalf("status %d body %s", w.Code, w.Body.String())
				}
				var response struct {
					Data map[string]any `json:"data"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					mt.Fatal(err)
				}
				sort.Slice(expected, func(i, j int) bool { return expected[i].Version > expected[j].Version })
				if len(response.Data) != 3 || response.Data["hasRecentUnread"] != true || response.Data["unreadCount"] != float64(2) || response.Data["revision"] != notificationRevision(expected) {
					mt.Fatal(w.Body.String())
				}
			}
			if reqs.findByIDsCalls != 1 {
				mt.Fatal("summary fetched display data")
			}
			for _, event := range mt.GetAllStartedEvents() {
				if event.CommandName == "insert" {
					mt.Fatal("summary wrote snapshot")
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/announcements"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestNotificationAnnouncementIndicator(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, tc := range []struct {
		name, status, state string
		age                 time.Duration
		want, queryError    bool
	}{
		{name: "unread published", status: "published", want: true},
		{name: "read", status: "published", state: "read"},
		{name: "manual unread", status: "published", state: "manual", want: true},
		{name: "archived", status: "published", state: "archived"},
		{name: "withdrawn", status: "withdrawn"},
		{name: "old", status: "published", age: 16 * 24 * time.Hour},
		{name: "old manual unread", status: "published", state: "manual", age: 16 * 24 * time.Hour},
		{name: "at fifteen day boundary", status: "published", age: notifications.IndicatorRetention, want: true},
		{name: "before fifteen day boundary", status: "published", age: notifications.IndicatorRetention + time.Millisecond},
		{name: "unavailable", queryError: true},
	} {
		mt.Run(tc.name, func(mt *mtest.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer raw.Close()
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			ctx := notifications.WithWindowStart(context.Background(), now.Add(-notifications.Retention))
			// The HTTP entry point narrows the context before dispatching to sources.
			ctx = notifications.WithWindowStart(ctx, notifications.IndicatorWindowStart(ctx))
			ctx = context.WithValue(ctx, includeAnnouncementsKey{}, true)
			article := announcements.Article{ID: "00000000-0000-0000-0000-000000000001", Status: tc.status, PublishedAt: now.Add(-tc.age)}
			group := article.Group()
			query := mock.ExpectQuery(`SELECT .* FROM console_announcements a JOIN console_announcement_recipients r ON r.announcement_id=a.id AND r.user_id=\$1 JOIN users u ON u.id=r.user_id`).WithArgs("me", notifications.WindowStart(ctx))
			if tc.queryError {
				query.WillReturnError(errors.New("unavailable"))
			} else {
				query.WillReturnRows(sqlmock.NewRows([]string{"id", "status", "published_at"}).AddRow(article.ID, article.Status, article.PublishedAt))
				state := bson.D{{Key: "groupId", Value: group.ID}}
				switch tc.state {
				case "read":
					state = append(state, bson.E{Key: "readThrough", Value: group.Version})
				case "manual":
					state = append(state, bson.E{Key: "readThrough", Value: group.Version}, bson.E{Key: "manualUnread", Value: true})
				case "archived":
					state = append(state, bson.E{Key: "archiveThrough", Value: group.Version})
				}
				mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+"."+notifications.StatesCollection, mtest.FirstBatch, state))
			}
			got, err := notificationHasUnreadAnnouncements(ctx, &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB}, "me")
			if (err != nil) != tc.queryError || got != tc.want {
				mt.Fatalf("got (%v, %v), want (%v, error=%v)", got, err, tc.want, tc.queryError)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
	t.Run("legacy clients do not query announcements", func(t *testing.T) {
		got, err := notificationHasUnreadAnnouncements(context.Background(), &svc.ServiceContext{}, "me")
		if got || err != nil {
			t.Fatalf("got (%v, %v)", got, err)
		}
	})
}

// Exercise the actual HTTP composition: no collaboration/urge candidates,
// receipt-authorized announcement candidates, then personal Mongo state.
func TestNotificationAnnouncementIndicatorHTTP(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, tc := range []struct {
		name, state string
		want        bool
	}{
		{"unread", "", true}, {"read", "read", false}, {"manual unread", "manual", true}, {"archived", "archived", false},
	} {
		mt.Run(tc.name, func(mt *mtest.T) {
			raw, mock, err := sqlmock.New()
			if err != nil {
				mt.Fatal(err)
			}
			defer raw.Close()
			mock.MatchExpectationsInOrder(false)
			db, err := gorm.Open(postgres.New(postgres.Config{Conn: raw}), &gorm.Config{DisableAutomaticPing: true})
			if err != nil {
				mt.Fatal(err)
			}
			for _, query := range []string{`SELECT c.id::text`, `SELECT id::text FROM "work_items"`, `SELECT id::text FROM "bugs"`, `SELECT u.id::text`} {
				mock.ExpectQuery(query).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			}
			article := announcements.Article{ID: "00000000-0000-0000-0000-000000000001", Status: "published", PublishedAt: time.Now().UTC()}
			group := article.Group()
			mock.ExpectQuery(`SELECT .* FROM console_announcements a`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "published_at"}).AddRow(article.ID, article.Status, article.PublishedAt))
			state := bson.D{{Key: "groupId", Value: group.ID}}
			if tc.state == "read" || tc.state == "manual" {
				state = append(state, bson.E{Key: "readThrough", Value: group.Version})
			}
			if tc.state == "manual" {
				state = append(state, bson.E{Key: "manualUnread", Value: true})
			}
			if tc.state == "archived" {
				state = append(state, bson.E{Key: "archiveThrough", Value: group.Version})
			}
			mt.AddMockResponses(
				mtest.CreateSuccessResponse(bson.E{Key: "values", Value: bson.A{}}),
				mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch),
				mtest.CreateCursorResponse(0, mt.DB.Name()+"."+notifications.StatesCollection, mtest.FirstBatch, state),
			)
			r := httptest.NewRequest(http.MethodGet, "/api/notifications/unread-indicator?includeAnnouncements=true", nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "me"))
			w := httptest.NewRecorder()
			NotificationUnreadIndicatorHandler(&svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB})(w, r)
			var response struct {
				Data struct {
					HasUnread bool `json:"hasUnread"`
				}
			}
			if err = json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				mt.Fatal(err)
			}
			if w.Code != http.StatusOK || response.Data.HasUnread != tc.want {
				mt.Fatalf("HTTP %d %s; want hasUnread=%v", w.Code, w.Body.String(), tc.want)
			}
			if err = mock.ExpectationsWereMet(); err != nil {
				mt.Fatal(err)
			}
		})
	}
}

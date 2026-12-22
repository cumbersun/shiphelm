package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/notifications"
	"gateai_aicp/apps/backend/internal/storage"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/bson"
)

type relatedAttachments struct{ model.ActivityAttachmentsModel }

func (*relatedAttachments) FindByID(_ context.Context, id string) (*model.ActivityAttachment, error) {
	item := "message-0"
	if id == "foreign" {
		item = "message-1"
	}
	return &model.ActivityAttachment{ID: id, ItemID: item, ItemType: "comment", FileURL: "https://example.test/file", FileName: "test.txt"}, nil
}
func (*relatedAttachments) FindByItems(context.Context, string, []string) ([]*model.ActivityAttachment, error) {
	return nil, nil
}

type relatedStorage struct{ storage.Client }
type relatedRequirements struct{ *targetRequirements }

func (m *relatedRequirements) GetSpaceIDByRequirementID(context.Context, string) (string, error) {
	return "", nil
}
func (m *relatedRequirements) FindOne(_ context.Context, id string) (*model.Requirements, error) {
	return m.rows[id], nil
}

func relatedTargetServer(t *testing.T, f *notificationTargetFixture) {
	f.s.ActivityAttachmentsModel = &relatedAttachments{}
	f.s.StorageClient = &relatedStorage{}
	f.s.RequirementsModel = &relatedRequirements{f.rows}
	f.server.Close()
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, "me")
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"authorized_business_ids": []string{"biz"}})
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/notifications/"), "/")
		vars := map[string]string{"id": parts[0]}
		if len(parts) > 2 {
			vars["attachmentId"] = parts[2]
		}
		r = pathvar.WithVars(r.WithContext(ctx), vars)
		switch parts[1] {
		case "reports":
			NotificationReportsHandler(f.s)(w, r)
		case "attachments":
			NotificationAttachmentHandler(f.s)(w, r)
		case "replies":
			ReplyNotificationHandler(f.s)(w, r)
		}
	}))
	t.Cleanup(f.server.Close)
}

// Full HTTP handlers + real isolated Mongo. PostgreSQL and file storage remain
// dependency fakes; no user messages or external notifications are created.
func TestNotificationRelatedTargetHTTP(t *testing.T) {
	for _, endpoint := range []string{"reports", "attachments/file", "replies"} {
		t.Run(endpoint, func(t *testing.T) {
			f := newNotificationTargetFixture(t, 12)
			relatedTargetServer(t, f)
			target := fixtureTarget(0)
			if endpoint == "reports" {
				_, err := f.db.Collection("activity_comments").UpdateOne(context.Background(), bson.M{"id": "message-0"}, bson.M{"$set": bson.M{"author": bson.M{"id": "abee", "type": "system", "name": "Abee"}, "origin": bson.M{"type": "task_progress_comment"}}})
				if err != nil {
					t.Fatal(err)
				}
				target.ID = notifications.Key("abee", "requirement", "requirement-0", "")
				for i := 0; i < 25; i++ {
					_, err := f.db.Collection("activity_comments").InsertOne(context.Background(), bson.M{"id": fmt.Sprintf("history-%d", i), "object_type": "requirement", "object_id": "requirement-0", "item_type": "comment", "author": bson.M{"id": "abee", "type": "system"}, "origin": bson.M{"type": "task_progress_comment"}, "mentions": bson.A{bson.M{"user_id": "me"}}, "occurred_at": notificationFixtureTime(int64(i+1), 0), "sequence": int64(i + 1), "content": bson.M{"format": "markdown", "raw": "history"}})
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			method := "GET"
			var payload any
			if endpoint == "replies" {
				method = "POST"
				payload = map[string]any{"targetId": "message-0", "targetType": "comment", "content": "isolated test reply", "contentFormat": "markdown", "clientRequestId": "related-http-idempotency"}
			}
			path := "/api/notifications/" + target.ID + "/" + endpoint
			f.expectSQL(true)
			status, old, _ := f.request(t, method, path, payload)
			if status < 200 || status >= 300 {
				t.Fatal(status, old)
			}
			f.rows.requested = nil
			f.expectSQL(false)
			status, fast, _ := f.request(t, method, path+"?sourceVersion="+url.QueryEscape(target.Version), payload)
			if status < 200 || status >= 300 || !reflect.DeepEqual(old, fast) {
				t.Fatal("compatibility", status, old, fast)
			}
			if !reflect.DeepEqual(f.rows.requested, []string{"requirement-0"}) {
				t.Fatal("unrelated reads", f.rows.requested)
			}
			if endpoint == "reports" {
				first := old["data"].(map[string]any)
				if first["hasMore"] != true || len(first["items"].([]any)) != 20 {
					t.Fatal(first)
				}
				page := path + "?cursor=" + url.QueryEscape(first["nextCursor"].(string))
				f.expectSQL(true)
				status, oldPage, _ := f.request(t, "GET", page, nil)
				if status != 200 {
					t.Fatal(status, oldPage)
				}
				f.expectSQL(false)
				status, newPage, _ := f.request(t, "GET", page+"&sourceVersion="+url.QueryEscape(target.Version), nil)
				if status != 200 || !reflect.DeepEqual(oldPage, newPage) || len(newPage["data"].(map[string]any)["items"].([]any)) != 5 {
					t.Fatal(status, oldPage, newPage)
				}
			}
			// Forged hints must not bypass the original eligibility checks.
			f.expectSQL(true)
			status, bad, _ := f.request(t, method, path+"?sourceVersion="+url.QueryEscape(fixtureTarget(1).Version), payload)
			if status < 200 || status >= 300 || !reflect.DeepEqual(old, bad) {
				t.Fatal("hint fallback", status, bad)
			}
			if endpoint == "attachments/file" || endpoint == "replies" {
				attack := path
				attackPayload := payload
				if endpoint == "attachments/file" {
					attack = strings.TrimSuffix(path, "file") + "foreign"
				} else {
					attackPayload = map[string]any{"targetId": "message-1", "targetType": "comment", "content": "forbidden", "contentFormat": "markdown"}
				}
				f.expectSQL(false)
				status, body, _ := f.request(t, method, attack+"?sourceVersion="+url.QueryEscape(target.Version), attackPayload)
				if status < 400 {
					t.Fatal("cross-object access", status, body)
				}
			}
			delete(f.rows.rows, "requirement-0")
			f.expectSQL(false)
			status, body, _ := f.request(t, method, path+"?sourceVersion="+url.QueryEscape(target.Version), payload)
			if status < 400 {
				t.Fatal("deleted object exposed", status, body)
			}
			if err := f.mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestNotificationRelatedTargetHTTPPerformance(t *testing.T) {
	if os.Getenv("NOTIFICATIONS_RELATED_PERF") == "" {
		t.Skip("opt-in isolated HTTP benchmark")
	}
	f := newNotificationTargetFixture(t, 1200)
	relatedTargetServer(t, f)
	target := fixtureTarget(0)
	baseline := os.Getenv("NOTIFICATIONS_TARGET_BASELINE") != ""
	for _, endpoint := range []string{"attachments/file", "replies"} {
		for i := 0; i < 6; i++ {
			method := "GET"
			var payload any
			if endpoint == "replies" {
				method = "POST"
				payload = map[string]any{"targetId": "message-0", "targetType": "comment", "content": "isolated benchmark", "contentFormat": "markdown", "clientRequestId": fmt.Sprintf("related-perf-%d", i)}
			}
			f.expectSQL(baseline)
			status, body, d := f.request(t, method, "/api/notifications/"+target.ID+"/"+endpoint+"?sourceVersion="+url.QueryEscape(target.Version), payload)
			if status < 200 || status >= 300 {
				t.Fatal(status, body)
			}
			t.Logf("PERF %s sample=%d ms=%.3f", endpoint, i, float64(d)/float64(time.Millisecond))
		}
	}
	if err := f.mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

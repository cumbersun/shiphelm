package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

// Exercise the existing HTTP entrypoints and actual Mongo command serialization.
// Only the database transport and feedback repository boundary are faked.
func TestFeedbackActivityHTTPUsesCommonTimelineAndComment(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, operation := range []string{"timeline", "comment", "comment-with-sync"} {
		for _, tc := range []struct {
			name, user, scope string
			status            int
		}{
			{"authorized", "reader", "space-a", http.StatusOK},
			{"anonymous", "", "space-a", http.StatusUnauthorized},
			{"foreign-space", "reader", "space-b", http.StatusForbidden},
		} {
			mt.Run(operation+"/"+tc.name, func(mt *mtest.T) {
				service := &svc.ServiceContext{MongoDB: mt.DB, FeedbackRepo: &feedbackDetailStore{ticket: &repo.FeedbackTicketRecord{ID: "feedback-a", SpaceID: "space-a", BusinessID: stringPtr("business-a")}}}
				service.Config.LarkChat.CommentSyncEnabled = true
				r := httptest.NewRequest(http.MethodGet, "/api/activity/timeline?objectType=feedback&objectId=feedback-a&itemTypes=system_event&includeCollabSyncTargets=true", nil)
				handler := ListActivityTimelineHandler(service)
				want := tc.status
				if operation != "timeline" {
					body := `{"objectType":"feedback","objectId":"feedback-a","content":"继续处理","contentFormat":"markdown"}`
					if operation == "comment-with-sync" {
						body = `{"objectType":"feedback","objectId":"feedback-a","content":"继续处理","contentFormat":"markdown","clientRequestId":"http-publish-key","collabSync":{"targetChatIds":["oc_a"]}}`
					}
					r = httptest.NewRequest(http.MethodPost, "/api/activity/comments", strings.NewReader(body))
					handler = CreateActivityCommentHandler(service)
					if want == http.StatusOK {
						want = http.StatusCreated
						if operation == "comment-with-sync" {
							mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_comments", mtest.FirstBatch))
						}
						mt.AddMockResponses(
							mtest.CreateSuccessResponse(bson.E{Key: "value", Value: bson.M{"value": int64(1)}}),
							mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}),
						)
						if operation == "comment-with-sync" {
							mt.AddMockResponses(mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}))
						}
					}
				} else if want == http.StatusOK {
					mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+".activity_events", mtest.FirstBatch))
				}
				ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, tc.user)
				ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{tc.scope}, "owner_authorized_business_ids": []string{"business-a"}})
				w := httptest.NewRecorder()
				handler(w, r.WithContext(ctx))
				if w.Code != want {
					mt.Fatalf("status=%d want=%d body=%s", w.Code, want, w.Body.String())
				}
				if want >= 400 {
					if mt.GetStartedEvent() != nil {
						mt.Fatal("denied request reached Mongo")
					}
					return
				}
				var response struct {
					Data struct {
						ObjectType        string                           `json:"objectType"`
						SpaceID           string                           `json:"spaceId"`
						CollabSyncTargets *types.ActivityCollabSyncTargets `json:"collabSyncTargets"`
						Item              struct {
							ObjectType string                          `json:"objectType"`
							ObjectID   string                          `json:"objectId"`
							CollabSync *types.ActivityCollabSyncStatus `json:"collabSync"`
						} `json:"item"`
					} `json:"data"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
					mt.Fatal(err)
				}
				if operation == "timeline" {
					if response.Data.ObjectType != "feedback" || response.Data.SpaceID != "space-a" {
						mt.Fatal(w.Body.String())
					}
					targets := response.Data.CollabSyncTargets
					if targets == nil || targets.State != "unavailable" || targets.Groups == nil || len(targets.Groups) != 0 {
						mt.Fatalf("expected unavailable targets with an empty group list, got %+v", targets)
					}
					filter := mt.GetStartedEvent().Command.Lookup("filter").Document()
					if filter.Lookup("object_type").StringValue() != "feedback" || filter.Lookup("object_id").StringValue() != "feedback-a" {
						mt.Fatalf("filter=%s", filter)
					}
				} else {
					item := response.Data.Item
					if item.ObjectType != "feedback" || item.ObjectID != "feedback-a" {
						mt.Fatal(w.Body.String())
					}
					if operation == "comment-with-sync" {
						if item.CollabSync == nil || item.CollabSync.Failure != "unavailable" {
							mt.Fatalf("expected published item with separate sync failure, got %+v", item)
						}
						var inserted, updated bson.Raw
						for _, event := range mt.GetAllStartedEvents() {
							switch event.CommandName {
							case "insert":
								inserted = event.Command.Lookup("documents").Array().Index(0).Value().Document()
							case "update":
								updated = event.Command.Lookup("updates").Array().Index(0).Value().Document()
							}
						}
						if inserted.Lookup("_id").StringValue() == "" || !inserted.Lookup("publish_ready").Boolean() {
							mt.Fatal("expected ready comment with stable identity")
						}
						if failure, ok := updated.Lookup("u", "$set", "publish_collab.failure").StringValueOK(); !ok || failure != "unavailable" {
							mt.Fatal("expected sync failure to be persisted")
						}
					}
				}
			})
		}
	}
}

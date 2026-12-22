package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/pkg/mongox"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestFeedbackActivityMongoHTTPCRUDAndScope(t *testing.T) {
	dsn, uri := os.Getenv("FEEDBACK_TEST_DSN"), os.Getenv("FEEDBACK_TEST_MONGO_URI")
	if dsn == "" || uri == "" {
		t.Skip("requires disposable REQ-4364 PostgreSQL and MongoDB")
	}
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != "mongodb" || (parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "localhost") {
		t.Fatal("refusing non-local MongoDB test endpoint")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT current_database()").Scan(&database); err != nil || database != "req4364_tests" {
		t.Fatal("refusing non-test PostgreSQL database")
	}
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client, err := mongo.Connect(ctx, options.Client().ApplyURI(uri).SetServerSelectionTimeout(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Disconnect(context.Background())
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatal(err)
	}
	mongoDB := client.Database("req4364_activity_" + strings.ReplaceAll(uuid.NewString(), "-", ""))
	defer mongoDB.Drop(context.Background())
	if err := mongox.EnsureIndexes(ctx, mongoDB); err != nil {
		t.Fatal(err)
	}
	service := &svc.ServiceContext{DefaultDB: gdb, FeedbackRepo: repo.NewFeedbackRepository(gdb), MongoDB: mongoDB}
	const owner = "00000000-0000-0000-0000-000000000001"
	const reader = "00000000-0000-0000-0000-000000000008"
	const space = "00000000-0000-0000-0000-000000000002"
	for _, kind := range []string{"suggestion", "issue"} {
		t.Run(kind, func(t *testing.T) {
			id := uuid.NewString()
			if err := gdb.Transaction(func(tx *gorm.DB) error {
				return repo.NewFeedbackRepository(tx).Create(ctx, &repo.FeedbackTicketRecord{ID: id, SpaceID: space, FeedbackType: kind, Title: "真实动态接口", CreatedBy: owner, UpdatedBy: owner})
			}); err != nil {
				t.Fatal(err)
			}
			call := func(handler http.HandlerFunc, method, route string, body any, user, scope string, vars map[string]string, status int, result any) {
				t.Helper()
				encoded, err := json.Marshal(body)
				if err != nil {
					t.Fatal(err)
				}
				r := httptest.NewRequest(method, route, bytes.NewReader(encoded))
				r.Header.Set("Content-Type", "application/json")
				r = r.WithContext(ctx)
				r = pathvar.WithVars(r, vars)
				rctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
				rctx = context.WithValue(rctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
				w := httptest.NewRecorder()
				handler(w, r.WithContext(rctx))
				if w.Code != status {
					t.Fatalf("%s %s status=%d want=%d body=%s", method, route, w.Code, status, w.Body.String())
				}
				if result != nil {
					var envelope struct {
						Data json.RawMessage `json:"data"`
					}
					if err := json.Unmarshal(w.Body.Bytes(), &envelope); err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal(envelope.Data, result); err != nil {
						t.Fatal(err)
					}
				}
			}
			for _, itemType := range []string{"comment", "topic"} {
				create := CreateActivityCommentHandler(service)
				patch := PatchActivityCommentHandler(service)
				remove := DeleteActivityCommentHandler(service)
				pathKey, deleteStatus := "commentId", http.StatusOK
				if itemType == "topic" {
					create, patch, remove = CreateActivityTopicHandler(service), PatchActivityTopicHandler(service), DeleteActivityTopicHandler(service)
					pathKey, deleteStatus = "topicId", http.StatusNoContent
				}
				route := "/api/activity/" + itemType + "s"
				body := map[string]any{"objectType": "feedback", "objectId": id, "content": "保留原始讨论", "contentFormat": "markdown"}
				if itemType == "topic" {
					body["title"] = "处理进度"
				}
				call(create, http.MethodPost, route, body, "", space, nil, http.StatusUnauthorized, nil)
				call(create, http.MethodPost, route, body, owner, "foreign-space", nil, http.StatusForbidden, nil)
				var created types.CreateActivityCommentResponse
				call(create, http.MethodPost, route, body, owner, space, nil, http.StatusCreated, &created)
				item := created.Item
				if item.ID == "" || item.ObjectID != id || item.ObjectType != "feedback" || item.ItemType != itemType {
					t.Fatalf("wrong comment binding: %+v", item)
				}
				itemPath := route + "/" + item.ID
				vars := map[string]string{pathKey: item.ID}
				replyVars := map[string]string{"parentItemType": itemType, "itemId": item.ID}
				replyRoute := "/api/activity/items/" + itemType + "/" + item.ID + "/replies"
				replyBody := map[string]any{"content": "继续排查", "contentFormat": "markdown"}
				call(CreateActivityReplyHandler(service), http.MethodPost, replyRoute, replyBody, reader, "foreign-space", replyVars, http.StatusForbidden, nil)
				var reply types.CreateActivityReplyResponse
				call(CreateActivityReplyHandler(service), http.MethodPost, replyRoute, replyBody, reader, space, replyVars, http.StatusCreated, &reply)
				if reply.Reply.ObjectID != id || reply.Reply.ObjectType != "feedback" || reply.Reply.Author.ID != reader {
					t.Fatalf("wrong reply binding: %+v", reply)
				}
				for _, scope := range []string{"foreign-space", space} {
					status := http.StatusForbidden
					if scope == space {
						status = http.StatusOK
					}
					var replies types.ActivityRepliesResponse
					var result any
					if status == http.StatusOK {
						result = &replies
					}
					call(ListActivityRepliesHandler(service), http.MethodGet, replyRoute, nil, owner, scope, replyVars, status, result)
					if result != nil && (len(replies.Replies) != 1 || replies.Replies[0].ID != reply.Reply.ID) {
						t.Fatalf("reply not persisted: %+v", replies)
					}
				}
				patchBody := map[string]any{"content": "修改后的讨论", "contentFormat": "markdown"}
				call(patch, http.MethodPatch, itemPath, patchBody, reader, space, vars, http.StatusForbidden, nil)
				call(patch, http.MethodPatch, itemPath, patchBody, owner, "foreign-space", vars, http.StatusForbidden, nil)
				call(remove, http.MethodDelete, itemPath, nil, reader, space, vars, http.StatusForbidden, nil)
				call(remove, http.MethodDelete, itemPath, nil, owner, "foreign-space", vars, http.StatusForbidden, nil)
				var updated types.CreateActivityCommentResponse
				call(patch, http.MethodPatch, itemPath, patchBody, owner, space, vars, http.StatusOK, &updated)
				if !updated.Item.Edited || updated.Item.Content.Raw != "修改后的讨论" {
					t.Fatalf("edit not persisted: %+v", updated)
				}
				var timeline types.ActivityTimelineResponse
				timelineURL := "/api/activity/timeline?objectType=feedback&objectId=" + id + "&itemTypes=" + itemType + "&includeReplyPreview=true"
				call(ListActivityTimelineHandler(service), http.MethodGet, timelineURL, nil, owner, "foreign-space", nil, http.StatusForbidden, nil)
				call(ListActivityTimelineHandler(service), http.MethodGet, timelineURL, nil, owner, space, nil, http.StatusOK, &timeline)
				if timeline.SpaceID != space || len(timeline.Items) != 1 || timeline.Items[0].ID != item.ID || timeline.Items[0].Content.Raw != "修改后的讨论" || len(timeline.Items[0].ReplyPreview) != 1 {
					t.Fatalf("timeline roundtrip mismatch: %+v", timeline)
				}
				replyPath := "/api/activity/replies/" + reply.Reply.ID
				patchReplyVars := map[string]string{"replyId": reply.Reply.ID}
				call(PatchActivityReplyHandler(service), http.MethodPatch, replyPath, patchBody, reader, "foreign-space", patchReplyVars, http.StatusForbidden, nil)
				call(DeleteActivityReplyHandler(service), http.MethodDelete, replyPath, nil, reader, "foreign-space", patchReplyVars, http.StatusForbidden, nil)
				var updatedReply types.CreateActivityReplyResponse
				call(PatchActivityReplyHandler(service), http.MethodPatch, replyPath, patchBody, reader, space, patchReplyVars, http.StatusOK, &updatedReply)
				if !updatedReply.Reply.Edited || updatedReply.Reply.Content.Raw != "修改后的讨论" {
					t.Fatalf("reply edit mismatch: %+v", updatedReply)
				}
				call(DeleteActivityReplyHandler(service), http.MethodDelete, replyPath, nil, reader, space, patchReplyVars, http.StatusOK, nil)
				call(remove, http.MethodDelete, itemPath, nil, owner, space, vars, deleteStatus, nil)
				count, err := mongoDB.Collection("activity_comments").CountDocuments(ctx, bson.M{"id": bson.M{"$in": []string{item.ID, reply.Reply.ID}}, "deleted_at": bson.M{"$exists": true}})
				if err != nil || count != 2 {
					t.Fatalf("soft deletion lost history: count=%d err=%v", count, err)
				}
			}
			// Deleted entries remain as tombstones in the shared cursor timeline.
			firstURL := "/api/activity/timeline?objectType=feedback&objectId=" + id + "&itemTypes=comment,topic&pageSize=1"
			var first, second types.ActivityTimelineResponse
			call(ListActivityTimelineHandler(service), http.MethodGet, firstURL, nil, owner, space, nil, http.StatusOK, &first)
			if len(first.Items) != 1 || !first.HasMore || first.NextCursor == "" || first.Items[0].DeletedAt == nil {
				t.Fatalf("first cursor page mismatch: %+v", first)
			}
			call(ListActivityTimelineHandler(service), http.MethodGet, firstURL+"&cursor="+url.QueryEscape(first.NextCursor), nil, owner, space, nil, http.StatusOK, &second)
			if len(second.Items) != 1 || second.HasMore || first.Items[0].ID == second.Items[0].ID || second.Items[0].DeletedAt == nil {
				t.Fatalf("second cursor page mismatch: %+v", second)
			}
		})
	}
}

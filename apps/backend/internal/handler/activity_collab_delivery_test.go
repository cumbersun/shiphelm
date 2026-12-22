package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
)

func TestActivityCollabHTTPRejectsAnonymousAndDisabledRequests(t *testing.T) {
	server := SyncActivityCollabCommentHandler(&svc.ServiceContext{})
	for _, tc := range []struct {
		name, user, itemType string
		want                 int
	}{
		{"anonymous", "", "comment", http.StatusUnauthorized},
		{"disabled", "user-a", "comment", http.StatusNotFound},
		{"topic", "user-a", "topic", http.StatusBadRequest},
		{"reply", "user-a", "reply", http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/activity/items/"+tc.itemType+"/comment-id/collab-sync",
				strings.NewReader(`{"targetChatIds":["oc_a"]}`))
			req.Header.Set("Content-Type", "application/json")
			req = pathvar.WithVars(req, map[string]string{"parentItemType": tc.itemType, "itemId": "comment-id"})
			if tc.user != "" {
				req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, tc.user))
			}
			w := httptest.NewRecorder()
			server(w, req)
			if w.Code != tc.want {
				t.Fatalf("status=%d want=%d body=%s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

func TestActivityCollabHTTPRejectsSyncOnReplyPublish(t *testing.T) {
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	for _, parent := range []string{"comment", "topic", "reply"} {
		mt.Run(parent, func(mt *mtest.T) {
			service := &svc.ServiceContext{MongoDB: mt.DB}
			service.Config.LarkChat.CommentSyncEnabled = true
			req := httptest.NewRequest(http.MethodPost, "/api/activity/items/"+parent+"/parent-id/replies",
				strings.NewReader(`{"content":"回复正文","contentFormat":"markdown","clientRequestId":"reply-http-key","collabSync":{"targetChatIds":["oc_a"]}}`))
			req.Header.Set("Content-Type", "application/json")
			req = pathvar.WithVars(req, map[string]string{"parentItemType": parent, "itemId": "parent-id"})
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-a"))
			w := httptest.NewRecorder()
			CreateActivityReplyHandler(service)(w, req)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "top-level comments") || mt.GetStartedEvent() != nil {
				mt.Fatalf("status=%d body=%s", w.Code, w.Body.String())
			}
		})
	}
}

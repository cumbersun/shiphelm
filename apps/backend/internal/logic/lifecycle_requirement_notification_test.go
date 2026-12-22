package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type requirementNotificationUsers struct {
	model.UsersModel
}

func (requirementNotificationUsers) FindByIDs(ctx context.Context, ids []string) ([]*model.Users, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	users := make([]*model.Users, 0, len(ids))
	for _, id := range ids {
		users = append(users, &model.Users{Id: id, UserKey: id})
	}
	return users, nil
}

func TestRequirementCreatedNotificationAfterRequestCancellation(t *testing.T) {
	recipients := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
		case "/open-apis/im/v1/messages":
			var payload map[string]string
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode message: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_fixture"}}`)
			if payload["msg_type"] != "interactive" || !strings.Contains(payload["content"], "需求创建成功") {
				t.Errorf("unexpected creation card: %v", payload)
			}
			recipients <- payload["receive_id"]
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), ctxkey.UserIDKey, "pd"))
	logic := NewLifecycleAPILogic(ctx, &svc.ServiceContext{
		Config:            config.Config{LarkNotify: config.LarkNotifyConf{Enabled: true}},
		ModelStores:       svc.ModelStores{UsersModel: requirementNotificationUsers{}},
		LarkOpenAPIClient: larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "test", AppSecret: "test"}),
	})
	req := types.LifecycleRequirement{ID: "requirement-id", RequirementNo: "REQ-1", Title: "通知测试", CreatorID: "pd", Members: []types.LifecycleProjectRoleGroup{
		{RoleKey: "PMO", Users: []types.LifecycleProjectRoleUser{{UserID: "pmo", Username: "PMO"}}},
		{RoleKey: "QC", Users: []types.LifecycleProjectRoleUser{{UserID: "qc", Username: "QC"}}},
		{MemberType: "WATCHER", Users: []types.LifecycleProjectRoleUser{{UserID: "pmo", Username: "PMO"}}},
	}}
	cancel() // The HTTP request has ended before the post-commit callback runs.
	logic.sendRequirementCreatedNotification(req)

	pending := map[string]bool{"pd": true, "pmo": true, "qc": true}
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	for len(pending) > 0 {
		select {
		case id := <-recipients:
			if !pending[id] {
				t.Fatalf("unexpected or duplicate recipient %q", id)
			}
			delete(pending, id)
		case <-timeout.C:
			t.Fatalf("missing notifications after request cancellation: %v", pending)
		}
	}
}

package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"

	"github.com/google/uuid"
)

type requirementNotificationLookupAfterResponse struct {
	model.UsersModel
	requestEnded <-chan struct{}
	testContext  context.Context
}

func (m requirementNotificationLookupAfterResponse) FindByIDs(ctx context.Context, ids []string) ([]*model.Users, error) {
	// The post-commit callback uses the base model. Hold its query until
	// net/http has ended the original request, then use the real user store.
	select {
	case <-m.requestEnded:
		return m.UsersModel.FindByIDs(ctx, ids)
	case <-m.testContext.Done():
		return nil, m.testContext.Err()
	}
}

func TestCreateLifecycleRequirementPostgresNotifiesAfterHTTPResponse(t *testing.T) {
	db, service, _, space, project, template, _ := newLifecycleRequirementCreatePostgresFixture(t)
	pd, pmo, qc, watcher := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	roles := []struct{ key, user, receiveID string }{
		{"PD", pd, "test-pd"},
		{"PMO", pmo, "test-pmo"},
		{"QC", qc, "test-qc"},
		{"PD", watcher, "test-watcher"},
	}
	for _, role := range roles {
		if _, err := db.Exec(`INSERT INTO roles(id,role_key,name,category,status)
			SELECT $1,$2,$2,$2,'ACTIVE' WHERE NOT EXISTS (SELECT 1 FROM roles WHERE role_key=$2 AND deleted_at IS NULL)`, uuid.NewString(), role.key); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO users(id,username,user_key,status) VALUES($1,$2,$2,'active')`, role.user, role.receiveID); err != nil {
			t.Fatal(err)
		}
	}

	requestEnded := make(chan struct{})
	notifications := make(chan map[string]string, 4)
	lark := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			fmt.Fprint(w, `{"code":0,"tenant_access_token":"test","expire":7200}`)
		case "/webhook":
			fmt.Fprint(w, `{"code":0}`)
		case "/open-apis/im/v1/messages":
			select {
			case <-requestEnded:
			default:
				t.Error("Lark received a private message before the creation request ended")
			}
			var message map[string]string
			if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
				t.Errorf("decode Lark message: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			fmt.Fprint(w, `{"code":0,"data":{"message_id":"om_fixture"}}`)
			notifications <- message
		default:
			http.NotFound(w, r)
		}
	}))
	defer lark.Close()
	service.Config.LarkNotify.Enabled = true
	service.Config.LarkNotify.BoardBaseURL = "https://example.test"
	service.Config.LarkNotify.WebHooks = map[string]string{larknotify.SceneRequirementLifecycle: lark.URL + "/webhook"}
	service.LarkOpenAPIClient = larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: lark.URL, AppID: "test", AppSecret: "test"})
	lookupCtx, stopLookup := context.WithCancel(t.Context())
	service.UsersModel = requirementNotificationLookupAfterResponse{
		UsersModel: service.UsersModel, requestEnded: requestEnded, testContext: lookupCtx,
	}

	mux := http.NewServeMux()
	create := CreateLifecycleRequirementHandler(service)
	serverRequestContext := make(chan context.Context, 1)
	mux.HandleFunc("POST /api/requirements", func(w http.ResponseWriter, r *http.Request) {
		serverRequestContext <- r.Context()
		ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, pd)
		ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"is_system_admin": true})
		ctx = context.WithValue(ctx, ctxkey.ActivityOperationIDKey, uuid.NewString())
		create(w, r.WithContext(ctx))
	})
	api := httptest.NewServer(mux)
	defer func() {
		stopLookup()
		api.Close()
	}()
	client := api.Client()
	client.Timeout = 5 * time.Second

	title := "创建后通知-" + uuid.NewString()
	body := fmt.Sprintf(`{"spaceId":%q,"projectId":%q,"templateId":%q,"title":%q,
		"members":[{"roleKey":"PD","users":[%q]},{"roleKey":"PMO","users":[%q]},{"roleKey":"QC","users":[%q]},{"memberType":"WATCHER","users":[%q,%q]}]}`,
		space, project, template, title, pd, pmo, qc, pmo, watcher)
	response, err := client.Post(api.URL+"/api/requirements", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusCreated {
		t.Fatalf("create requirement: status=%d body=%s err=%v", response.StatusCode, data, err)
	}
	var created struct {
		Data struct{ ID, Title string }
	}
	if err := json.Unmarshal(data, &created); err != nil || created.Data.ID == "" || created.Data.Title != title {
		t.Fatalf("invalid creation response: %s, err=%v", data, err)
	}
	requestContext := <-serverRequestContext
	select {
	case <-requestContext.Done():
	case <-time.After(time.Second):
		t.Fatal("original HTTP request did not end")
	}
	close(requestEnded)

	pending := map[string]bool{"test-pd": true, "test-pmo": true, "test-qc": true, "test-watcher": true}
	timeout := time.NewTimer(4 * time.Second)
	defer timeout.Stop()
	for len(pending) > 0 {
		select {
		case message := <-notifications:
			id := message["receive_id"]
			if !pending[id] {
				t.Fatalf("unexpected or duplicate Lark recipient: %q", id)
			}
			if content := message["content"]; !strings.Contains(content, title) || !strings.Contains(content, "需求创建成功") || !strings.Contains(content, created.Data.ID) {
				t.Fatalf("unexpected creation notification for %s: %s", id, content)
			}
			delete(pending, id)
		case <-timeout.C:
			t.Fatalf("missing creation notifications after HTTP request ended: %v", pending)
		}
	}
}

package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestCardNotifyLabelUsesActualNodeTitle(t *testing.T) {
	for _, tc := range []struct {
		name, code, title, want string
	}{
		{"template node", "research_1", "需求方案设计", "需求方案设计"},
		{"customized template node", "research_1", "市场方案复核", "市场方案复核"},
		{"trim display title", "scheduling_1", "  评估排期  ", "评估排期"},
		{"renamed legacy node", "P1", "业务调研", "业务调研"},
		{"legacy card alias", "P1", "需求方案设计", "需求方案设计"},
		{"blank legacy title", "P1", " \t", "需求调研（P1）"},
		{"unknown blank title", "custom_123", "", "custom_123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			node := &model.RequirementNodes{NodeCode: "research_1", Title: tc.title}
			if got := cardNotifyLabel(tc.code, node); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	if got := cardNotifyLabel("P1", nil); got != "需求调研（P1）" {
		t.Fatalf("nil node lost legacy compatibility: %q", got)
	}
	if got := cardNotifyLabel("P1"); got != "需求调研（P1）" {
		t.Fatalf("code-only caller changed: %q", got)
	}
}

type notifyTitleNodes struct {
	model.RequirementNodesModel
	node *model.RequirementNodes
}

func (m notifyTitleNodes) FindByPhase(context.Context, string) ([]*model.RequirementNodes, error) {
	return []*model.RequirementNodes{m.node}, nil
}

func TestNodeStatusNotificationRendersTemplateTitle(t *testing.T) {
	messages := make(chan completionNotifyMessage, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			io.WriteString(w, `{"code":0,"tenant_access_token":"fixture","expire":7200}`)
		case "/open-apis/im/v1/messages":
			var m completionNotifyMessage
			if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
				t.Error(err)
			}
			messages <- m
			io.WriteString(w, `{"code":0,"data":{"message_id":"om_fixture"}}`)
		default:
			t.Errorf("unexpected Lark path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	sc := &svc.ServiceContext{}
	sc.Config.LarkNotify.Enabled = true
	disabled := false
	sc.Config.LarkNotify.WebhookEnabled = &disabled
	sc.LarkOpenAPIClient = larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "fixture", AppSecret: "fixture"})
	sc.UsersModel = completionNotifyUsers{}
	sc.RequirementPhasesModel = &requirementContextPhasesModel{rows: []*model.RequirementPhases{{Id: "phase"}}}
	sc.RequirementNodesModel = notifyTitleNodes{node: &model.RequirementNodes{NodeCode: "research_1", Title: "需求方案设计（自定义）", AssigneeUserId: sql.NullString{String: "actor", Valid: true}}}
	logic := NewLifecycleAPILogic(context.WithValue(context.Background(), ctxkey.UserIDKey, "actor"), sc)
	row := &model.Requirements{Id: "req", RequirementNo: "REQ-fixture", Title: "状态通知名称回归", UpdatedAt: time.Now()}
	if err := logic.sendRequirementStatusNotification(row, lifecycleRequirementExtra{}, "research_1", types.LifecycleCardState{Status: types.LifecycleCardStatusPending}, types.LifecycleCardState{Status: types.LifecycleCardStatusActive}); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-messages:
		if m.ReceiveID != "tester" || !strings.Contains(m.Content, "需求方案设计（自定义）") || strings.Contains(m.Content, "research_1") {
			t.Fatalf("incorrect status card: %+v", m)
		}
	case <-time.After(time.Second):
		t.Fatal("status notification was not delivered")
	}
}

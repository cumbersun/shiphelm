package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"github.com/DATA-DOG/go-sqlmock"
)

type completionNotifyRequirements struct {
	model.RequirementsModel
	row *model.Requirements
}

func (m *completionNotifyRequirements) FindOne(context.Context, string) (*model.Requirements, error) {
	return m.row, nil
}
func (m *completionNotifyRequirements) Update(context.Context, *model.Requirements) error { return nil }

type completionNotifyUsers struct{ model.UsersModel }

func (completionNotifyUsers) FindByIDs(context.Context, []string) ([]*model.Users, error) {
	return []*model.Users{{Id: "actor", UserKey: "tester", Username: "测试本人"}}, nil
}
func (completionNotifyUsers) FindOne(context.Context, string) (*model.Users, error) {
	return &model.Users{Id: "actor", UserKey: "tester", Username: "测试本人"}, nil
}

type completionNotifyMessage struct {
	ReceiveID string `json:"receive_id"`
	MsgType   string `json:"msg_type"`
	Content   string `json:"content"`
}

// Exercises real aggregation and card delivery; only DB and Lark are isolated.
func TestWorkItemCompletionSendsNodeCardAfterCommit(t *testing.T) {
	for _, tc := range []struct {
		name, status                  string
		incomplete, changed           int64
		rollback, commitFailure, want bool
		code, title, label            string
		completionOnly                bool
	}{
		{name: "transition winner", status: "active", changed: 1, want: true},
		{name: "pending node completed", status: "pending", changed: 1, want: true},
		{name: "template research node", status: "active", changed: 1, want: true, code: "research_1", title: "需求方案设计", label: "需求方案设计"},
		{name: "customized node title", status: "active", changed: 1, want: true, code: "research_1", title: "市场方案复核", label: "市场方案复核"},
		{name: "legacy node renamed", status: "active", changed: 1, want: true, code: "P1", title: "自定义调研节点", label: "自定义调研节点"},
		{name: "legacy blank title", status: "active", changed: 1, want: true, code: "P1", title: " ", label: "需求调研（P1）"},
		{name: "concurrent loser", status: "active"},
		{name: "already done", status: "done"},
		{name: "skipped", status: "skipped"},
		{name: "terminated", status: "terminated"},
		{name: "other task pending", status: "active", incomplete: 1},
		{name: "transaction rollback", status: "active", changed: 1, rollback: true},
		{name: "commit failed", status: "active", changed: 1, commitFailure: true},
		{name: "type switch completion", status: "active", changed: 1, want: true, completionOnly: true},
		{name: "type switch rollback", status: "active", changed: 1, rollback: true, completionOnly: true},
		{name: "type switch commit failed", status: "active", changed: 1, commitFailure: true, completionOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.code == "" {
				tc.code, tc.title, tc.label = "scheduling_1", "评估排期", "评估排期"
			}
			messages := make(chan completionNotifyMessage, 8)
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
					if r.URL.Query().Get("receive_id_type") != "user_id" {
						t.Error("wrong identity type")
					}
					messages <- m
					io.WriteString(w, `{"code":0,"data":{"message_id":"om_fixture"}}`)
				default:
					t.Errorf("unexpected Lark path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			logic, mock, cleanup := newTaskLinkageQualityReviewTestLogic(t)
			defer cleanup()
			logic.afterCommit = nil
			logic.ctx = context.WithValue(logic.ctx, ctxkey.UserIDKey, "actor")
			logic.svcCtx.Config.LarkNotify.Enabled = true
			disabled := false
			logic.svcCtx.Config.LarkNotify.WebhookEnabled = &disabled
			logic.svcCtx.LarkOpenAPIClient = larkopenapi.NewClient(larkopenapi.Config{Enabled: true, BaseURL: server.URL, AppID: "fixture", AppSecret: "fixture"})
			node := &model.RequirementNodes{Id: "node-dev", RequirementId: "req-1", NodeCode: tc.code, Title: tc.title, Status: tc.status, AssigneeUserId: sql.NullString{String: "actor", Valid: true}}
			req := &model.Requirements{Id: "req-1", RequirementNo: "REQ-fixture", Title: "节点完成通知回归", Status: "ACTIVE", Extra: fmt.Sprintf(`{"lifecycle":{"members":[{"roleKey":"PD","users":["actor"]}],"enabledRoleKeys":["PD"],"cards":{%q:{"status":"active"},"next":{"status":"pending"}}}}`, tc.code)}
			mock.ExpectBegin()
			if tc.changed == 1 {
				mock.ExpectExec(`UPDATE requirement_nodes SET status =`).WillReturnResult(sqlmock.NewResult(0, 1))
				if tc.completionOnly {
					mock.ExpectQuery(`SELECT id, status,.*FROM work_items`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "review_type", "blocks_next"}))
				}
				mock.ExpectQuery(`SELECT rn.node_code, rn.role_id, rn.default_task_rules, rn.skip_task_generation, rn.status`).WillReturnRows(sqlmock.NewRows([]string{"node_code", "role_id", "skip_task_generation", "status"}).AddRow("next", nil, true, "pending"))
				mock.ExpectQuery(`SELECT extra, current_visible_node_id FROM requirements`).WillReturnRows(sqlmock.NewRows([]string{"extra", "current_visible_node_id"}).AddRow(req.Extra, "next"))
				mock.ExpectQuery(`SELECT rn.id as node_id`).WillReturnRows(sqlmock.NewRows([]string{"node_id", "node_code", "status", "role_key", "phase_order", "sort_order"}).AddRow("next", "next", "pending", "PD", 1, 2))
				mock.ExpectQuery(`SELECT DISTINCT wi.requirement_node_id`).WillReturnRows(sqlmock.NewRows([]string{"requirement_node_id"}))
				mock.ExpectExec(`UPDATE requirements SET current_visible_node_id`).WillReturnResult(sqlmock.NewResult(0, 1))
				if !tc.completionOnly {
					mock.ExpectQuery(`SELECT id, status,.*FROM work_items`).WillReturnRows(sqlmock.NewRows([]string{"id", "status", "review_type", "blocks_next"}))
				}
				mock.ExpectQuery(`SELECT COALESCE.*FROM requirement_nodes n`).WillReturnRows(sqlmock.NewRows([]string{"status_text"}).AddRow("排期中"))
				mock.ExpectQuery(`SELECT r.id,.*AS status_text, rn_visible.title AS node_title FROM requirements r`).WithArgs(req.Id).WillReturnRows(sqlmock.NewRows([]string{"id", "status_text", "node_title"}))
			} else if tc.status == "active" && tc.incomplete == 0 {
				mock.ExpectExec(`UPDATE requirement_nodes SET status =`).WillReturnResult(sqlmock.NewResult(0, 0))
			}
			fail := errors.New("fixture rollback")
			if tc.rollback {
				mock.ExpectRollback()
			} else if tc.commitFailure {
				mock.ExpectCommit().WillReturnError(fail)
			} else {
				mock.ExpectCommit()
			}
			err := logic.withAtomicModelTransaction(func(tx *LifecycleAPILogic) error {
				tx.svcCtx.WorkItemsModel = &memberTaskNodeSyncWorkItems{total: 2, incomplete: tc.incomplete, running: tc.incomplete}
				tx.svcCtx.RequirementNodesModel = &fakeRequirementNodesModel{store: map[string]*model.RequirementNodes{"node-dev": node}}
				tx.svcCtx.RequirementsModel = &completionNotifyRequirements{row: req}
				tx.svcCtx.UsersModel = completionNotifyUsers{}
				service := NewWorkItemService(tx.ctx, tx.svcCtx)
				service.afterCommit = tx.afterCommit
				service.completionOnly = tc.completionOnly
				if err := service.syncNodeStatusFromWorkItems(&model.WorkItems{Id: "wi-1", RequirementId: "req-1", RequirementNodeId: "node-dev", WorkItemType: "requirement", Status: "completed"}); err != nil {
					return err
				}
				select {
				case <-messages:
					t.Fatal("notification sent before commit")
				default:
				}
				if tc.rollback {
					return fail
				}
				return nil
			})
			if tc.rollback || tc.commitFailure {
				if !errors.Is(err, fail) {
					t.Fatalf("rollback result %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			if tc.want {
				select {
				case m := <-messages:
					if m.ReceiveID != "tester" || m.MsgType != "interactive" {
						t.Fatalf("wrong recipient/card: %+v", m)
					}
					for _, v := range []string{"卡片已完成", "REQ-fixture", "测试本人", "卡片「" + tc.label + "」", "已完成"} {
						if !strings.Contains(m.Content, v) {
							t.Fatalf("card missing %q: %s", v, m.Content)
						}
					}
				case <-time.After(time.Second):
					t.Fatal("node completed but no Lark card delivered")
				}
			}
			select {
			case m := <-messages:
				t.Fatalf("unexpected or duplicate message: %+v", m)
			case <-time.After(35 * time.Millisecond):
			}
		})
	}
}

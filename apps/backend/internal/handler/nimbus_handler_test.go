package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/rest"
)

func TestNimbusRoutesDoNotRegisterHTTPStatusCallback(t *testing.T) {
	inner, err := rest.NewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	RegisterNimbusRoutes(inner, &svc.ServiceContext{Config: config.Config{
		NimbusIntegration: config.NimbusIntegrationConf{
			Enabled: true,
			Inbound: config.NimbusInboundConf{Token: "nimbus-inbound"},
		},
	}})
	if route := findRoute(inner.Routes(), http.MethodPost, "/internal/v1/integrations/nimbus/v1/release-orders/status"); route != nil {
		t.Fatal("HTTP status callback must not be registered")
	}
}

func TestNimbusQueryRoutesRequireInboundBearerAndUserKey(t *testing.T) {
	inner, err := rest.NewServer(rest.RestConf{Host: "127.0.0.1", Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	RegisterNimbusRoutes(inner, &svc.ServiceContext{Config: config.Config{
		NimbusIntegration: config.NimbusIntegrationConf{
			Enabled: true,
			Inbound: config.NimbusInboundConf{Token: "nimbus-inbound"},
		},
	}})
	for _, path := range []string{
		"/internal/v1/integrations/nimbus/v1/requirements",
		"/internal/v1/integrations/nimbus/v1/bugs",
	} {
		route := findRoute(inner.Routes(), http.MethodGet, path)
		if route == nil {
			t.Fatalf("missing %s", path)
		}

		request := httptest.NewRequest(http.MethodGet, path, nil)
		response := httptest.NewRecorder()
		route.Handler(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s without bearer status=%d", path, response.Code)
		}

		request = httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Authorization", "Bearer nimbus-inbound")
		response = httptest.NewRecorder()
		route.Handler(response, request)
		if response.Code != http.StatusUnauthorized {
			t.Fatalf("%s without X-User-Key status=%d", path, response.Code)
		}
	}
}

func TestWriteNimbusErrorMapsContractCodes(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code int
	}{
		{name: "invalid", err: logic.ErrNimbusInvalidRequest, code: http.StatusUnprocessableEntity},
		{name: "association", err: logic.ErrNimbusAssociationConflict, code: http.StatusConflict},
		{name: "status", err: logic.ErrNimbusStatusConflict, code: http.StatusConflict},
		{name: "missing", err: logic.ErrNimbusObjectNotFound, code: http.StatusNotFound},
		{name: "internal", err: errors.New("temporary"), code: http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodPost, "/internal/v1/integrations/nimbus/v1/release-orders/status", nil)
			writeNimbusError(recorder, request, tt.err)
			if recorder.Code != tt.code {
				t.Fatalf("status=%d, want %d", recorder.Code, tt.code)
			}
		})
	}
}

func TestNimbusBugsHandlerRejectsInvalidPage(t *testing.T) {
	handler := NimbusBugsHandler(&svc.ServiceContext{})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/bugs?page=0", nil)
	handler(recorder, request)
	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status=%d, want 400", recorder.Code)
	}
}

func TestNimbusReleaseTasksHandlerReadsRequirementIDFromQuery(t *testing.T) {
	handler := NimbusReleaseTasksHandler(&svc.ServiceContext{})
	t.Run("missing", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements/release-tasks", nil)
		handler(recorder, request)
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("status=%d, want 400", recorder.Code)
		}
	})
	t.Run("present", func(t *testing.T) {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements/release-tasks?requirement_id=req-1", nil)
		handler(recorder, request)
		if recorder.Code == http.StatusBadRequest && strings.Contains(recorder.Body.String(), "requirement_id is required") {
			t.Fatalf("query requirement_id was treated as missing: %s", recorder.Body.String())
		}
	})
}

type nimbusVisibleRequirement struct{ model.RequirementsModel }

func (nimbusVisibleRequirement) FindList(context.Context, model.RequirementsFilter, int, int) ([]*model.Requirements, error) {
	return []*model.Requirements{{Id: "req-1"}}, nil
}

type nimbusReleaseNodes struct{ model.RequirementNodesModel }

func (nimbusReleaseNodes) FindByRequirement(context.Context, string) ([]*model.RequirementNodes, error) {
	return []*model.RequirementNodes{{Id: "release", Title: "需求发布"}}, nil
}

type nimbusReleaseWorkItems struct{ model.WorkItemsModel }

func (nimbusReleaseWorkItems) FindList(context.Context, model.WorkItemsFilter, int, int) ([]*model.WorkItems, error) {
	assigned := func(id string) sql.NullString { return sql.NullString{String: id, Valid: true} }
	return []*model.WorkItems{
		{Id: "1", RequirementNodeId: "release", Title: "灰度发布", AssigneeUserId: assigned("zhang")},
		{Id: "2", RequirementNodeId: "release", Title: "灰度发布", AssigneeUserId: assigned("li")},
		{Id: "3", RequirementNodeId: "release", Title: "正式发布", AssigneeUserId: assigned("zhang")},
		{Id: "4", RequirementNodeId: "release", Title: "待认领"},
		{Id: "5", RequirementNodeId: "release", Title: "历史任务", AssigneeUserId: assigned("missing")},
		{Id: "6", RequirementNodeId: "release", Title: "发布检查", AssigneeUserId: assigned("blank")},
		{Id: "7", RequirementNodeId: "other", Title: "开发", AssigneeUserId: assigned("other")},
	}, nil
}

type nimbusReleaseUsers struct {
	model.UsersModel
	ids   []string
	calls int
	err   error
}

func (m *nimbusReleaseUsers) FindByIDs(_ context.Context, ids []string) ([]*model.Users, error) {
	m.ids = ids
	m.calls++
	return []*model.Users{{Id: "li", Username: "李四"}, {Id: "zhang", Username: " 张三 "}, {Id: "blank", Username: " "}}, m.err
}

func TestNimbusReleaseTasksHandlerAssigneeTitles(t *testing.T) {
	users := &nimbusReleaseUsers{}
	handler := NimbusReleaseTasksHandler(&svc.ServiceContext{ModelStores: svc.ModelStores{
		RequirementsModel: nimbusVisibleRequirement{}, RequirementNodesModel: nimbusReleaseNodes{},
		WorkItemsModel: nimbusReleaseWorkItems{}, UsersModel: users,
	}})
	req := httptest.NewRequest(http.MethodGet, "/internal/v1/integrations/nimbus/v1/requirements/release-tasks?requirement_id=req-1", nil)
	req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "reader"))
	rec := httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data types.NimbusReleaseTaskListResponse
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, item := range body.Data.Items {
		titles = append(titles, item.Title)
	}
	want := []string{"灰度发布-张三", "灰度发布-李四", "正式发布-张三", "待认领", "历史任务", "发布检查"}
	if !slices.Equal(titles, want) {
		t.Fatalf("titles=%q, want %q", titles, want)
	}
	slices.Sort(users.ids)
	if users.calls != 1 || !slices.Equal(users.ids, []string{"blank", "li", "missing", "zhang"}) {
		t.Fatalf("assignee lookups=%d ids=%v", users.calls, users.ids)
	}

	users.err = errors.New("user lookup failed")
	rec = httptest.NewRecorder()
	handler(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("lookup failure status=%d, want 500", rec.Code)
	}
}

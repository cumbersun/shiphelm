package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/lib/pq"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type lifecycleFormHTTPRequirementsModel struct {
	model.RequirementsModel
	row     model.Requirements
	updates int
}

func (m *lifecycleFormHTTPRequirementsModel) FindOne(context.Context, string) (*model.Requirements, error) {
	row := m.row
	row.InfoReviewClientTypes = append(pq.StringArray(nil), m.row.InfoReviewClientTypes...)
	return &row, nil
}

func (m *lifecycleFormHTTPRequirementsModel) Update(_ context.Context, row *model.Requirements) error {
	m.row = *row
	m.row.InfoReviewClientTypes = append(pq.StringArray(nil), row.InfoReviewClientTypes...)
	m.updates++
	return nil
}

func TestLifecycleRequirementBasicFormHTTPContract(t *testing.T) {
	store := &lifecycleFormHTTPRequirementsModel{row: model.Requirements{
		Id: "11111111-1111-4111-8111-111111111111", Title: "原需求", Description: "原需求描述", Status: "ACTIVE", Priority: "P1",
		RequirementType: "PRODUCT", CreatedAt: time.Now(), UpdatedAt: time.Now(), Extra: `{"lifecycle":{"members":[],"cards":{}}}`,
		InfoReviewClientTypes: pq.StringArray{"web"}, InfoReviewComplexity: sql.NullString{String: "L1", Valid: true},
		InfoReviewRequirementType: sql.NullString{String: "其它", Valid: true},
	}}
	service := &svc.ServiceContext{}
	service.RequirementsModel = store
	request := func(method, body string) *http.Request {
		r := httptest.NewRequest(method, "/api/requirements/"+store.row.Id, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true}))
		return pathvar.WithVars(r, map[string]string{"id": store.row.Id})
	}
	want := map[string]any{"functionalModule": "需求工作台", "clientTypes": []any{"web", "BE"}, "complexity": "L2", "requirementType": "其它"}
	assertFields := func(method string, recorder *httptest.ResponseRecorder) {
		t.Helper()
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s", method, recorder.Code, recorder.Body.String())
		}
		var response struct {
			Data map[string]any `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		for field, value := range want {
			if !reflect.DeepEqual(response.Data[field], value) {
				t.Errorf("%s response %s=%v, want %v", method, field, response.Data[field], value)
			}
		}
	}

	patch := httptest.NewRecorder()
	PatchLifecycleRequirementHandler(service)(patch, request(http.MethodPatch, `{"functionalModule":"需求工作台","clientTypes":["web","BE"],"complexity":"L2","requirementType":"其它"}`))
	assertFields("PATCH", patch)
	if store.updates != 1 || store.row.Status != "ACTIVE" || store.row.RequirementType != "PRODUCT" {
		t.Fatalf("ordinary form save did not persist independently of lifecycle: %+v", store.row)
	}
	get := httptest.NewRecorder()
	GetLifecycleRequirementHandler(service)(get, request(http.MethodGet, ""))
	assertFields("GET", get)

	invalid := httptest.NewRecorder()
	PatchLifecycleRequirementHandler(service)(invalid, request(http.MethodPatch, `{"clientTypes":["invalid"]}`))
	if invalid.Code != http.StatusBadRequest || store.updates != 1 {
		t.Errorf("invalid enum reached persistence or returned wrong status: status=%d updates=%d", invalid.Code, store.updates)
	}
}

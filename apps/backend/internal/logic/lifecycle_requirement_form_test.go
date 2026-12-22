package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/lib/pq"
)

type lifecycleFormRequirementsModel struct {
	model.RequirementsModel
	row     model.Requirements
	updates int
}

func (m *lifecycleFormRequirementsModel) FindOne(context.Context, string) (*model.Requirements, error) {
	row := m.row
	row.InfoReviewClientTypes = append(pq.StringArray(nil), m.row.InfoReviewClientTypes...)
	return &row, nil
}

func (m *lifecycleFormRequirementsModel) Update(_ context.Context, row *model.Requirements) error {
	m.row = *row
	m.row.InfoReviewClientTypes = append(pq.StringArray(nil), row.InfoReviewClientTypes...)
	m.updates++
	return nil
}

func lifecycleFormTestLogic() (*LifecycleAPILogic, *lifecycleFormRequirementsModel) {
	store := &lifecycleFormRequirementsModel{row: model.Requirements{
		Id: "requirement-1", Title: "原需求", Description: "原需求描述", Priority: "P1", Status: "ACTIVE",
		RequirementType: "PRODUCT", CreatedAt: time.Now(), UpdatedAt: time.Now(),
		InfoReviewClientTypes: pq.StringArray{"web"}, InfoReviewComplexity: sql.NullString{String: "L1", Valid: true},
		InfoReviewRequirementType: sql.NullString{String: "其它", Valid: true},
		Extra:                     `{"other":{"keep":true},"lifecycle":{"actualProposer":"业务方张三","members":[],"cards":{}}}`,
	}}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	service := &svc.ServiceContext{}
	service.RequirementsModel = store
	return NewLifecycleAPILogic(ctx, service), store
}

func lifecycleFormRequest(t *testing.T, body string) *types.LifecyclePatchRequirementRequest {
	t.Helper()
	var request types.LifecyclePatchRequirementRequest
	if err := json.Unmarshal([]byte(body), &request); err != nil {
		t.Fatal(err)
	}
	return &request
}

func lifecycleFormJSON(t *testing.T, response *types.LifecycleRequirement) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	return fields
}

func TestLifecycleRequirementBasicFormPatchPersistsAndReads(t *testing.T) {
	logic, store := lifecycleFormTestLogic()
	request := lifecycleFormRequest(t, `{"functionalModule":"  需求工作台  ","clientTypes":["web"," APP "],"complexity":" L3 ","requirementType":" AI/网关/成本中心/内部工具 "}`)
	response, err := logic.PatchRequirement(store.row.Id, request)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual([]string(store.row.InfoReviewClientTypes), []string{"web", "APP"}) || store.row.InfoReviewComplexity.String != "L3" || store.row.InfoReviewRequirementType.String != "AI/网关/成本中心/内部工具" {
		t.Fatalf("classification was not saved to existing columns: clients=%v complexity=%v type=%v", store.row.InfoReviewClientTypes, store.row.InfoReviewComplexity, store.row.InfoReviewRequirementType)
	}
	if store.row.RequirementType != "PRODUCT" || store.row.Status != "ACTIVE" || store.row.CompletedAt.Valid || store.row.TerminatedAt.Valid {
		t.Fatalf("ordinary save changed requirement lifecycle or original type: %+v", store.row)
	}
	var extra map[string]map[string]any
	if err := json.Unmarshal([]byte(store.row.Extra), &extra); err != nil {
		t.Fatal(err)
	}
	if extra["lifecycle"]["functionalModule"] != "需求工作台" || extra["other"]["keep"] != true || extra["lifecycle"]["actualProposer"] != "业务方张三" {
		t.Fatalf("existing extra bucket was not preserved: %s", store.row.Extra)
	}
	want := map[string]any{"functionalModule": "需求工作台", "clientTypes": []any{"web", "APP"}, "complexity": "L3", "requirementType": "AI/网关/成本中心/内部工具"}
	assertResponse := func(name string, item *types.LifecycleRequirement) {
		t.Helper()
		fields := lifecycleFormJSON(t, item)
		for key, value := range want {
			if !reflect.DeepEqual(fields[key], value) {
				t.Errorf("%s %s=%v, want %v", name, key, fields[key], value)
			}
		}
	}
	assertResponse("PATCH", response)
	detail, err := logic.buildRequirementDetailFromID(store.row.Id)
	if err != nil {
		t.Fatal(err)
	}
	assertResponse("GET detail", detail)
	batch, err := logic.loadRequirementBatchData([]*model.Requirements{&store.row})
	if err != nil {
		t.Fatal(err)
	}
	listItem, err := logic.buildRequirementListItem(&store.row, batch)
	if err != nil {
		t.Fatal(err)
	}
	assertResponse("GET list", listItem)
	legacy, err := requirementToLifecycle(&store.row)
	if err != nil {
		t.Fatal(err)
	}
	assertResponse("legacy mapper", legacy)
}

func TestLifecycleRequirementBasicFormPatchRejectsInvalidValuesBeforePersistence(t *testing.T) {
	for _, test := range []struct{ body, field string }{
		{`{"functionalModule":"  "}`, "functionalModule"},
		{`{"clientTypes":[]}`, "clientTypes"},
		{`{"clientTypes":["web","web"]}`, "clientTypes"},
		{`{"clientTypes":["web","服务端"]}`, "clientTypes"},
		{`{"complexity":"L9"}`, "complexity"},
		{`{"complexity":""}`, "complexity"},
		{`{"requirementType":"PRODUCT"}`, "requirementType"},
		{`{"requirementType":""}`, "requirementType"},
	} {
		t.Run(test.body, func(t *testing.T) {
			logic, store := lifecycleFormTestLogic()
			before := store.row
			_, err := logic.PatchRequirement(store.row.Id, lifecycleFormRequest(t, test.body))
			if err == nil || !strings.Contains(err.Error(), test.field) {
				t.Errorf("invalid field %s accepted: %v", test.field, err)
			}
			if store.updates != 0 || !reflect.DeepEqual(store.row, before) {
				t.Error("invalid patch reached persistence")
			}
		})
	}
}

func TestLifecycleRequirementBasicFormPartialPatchKeepsExistingClassification(t *testing.T) {
	logic, store := lifecycleFormTestLogic()
	before := store.row
	if _, err := logic.PatchRequirement(store.row.Id, lifecycleFormRequest(t, `{"title":"新需求标题"}`)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(store.row.InfoReviewClientTypes, before.InfoReviewClientTypes) || store.row.InfoReviewComplexity != before.InfoReviewComplexity || store.row.InfoReviewRequirementType != before.InfoReviewRequirementType {
		t.Error("unsubmitted classification fields were overwritten")
	}
	for _, status := range []string{"DONE", "TERMINATED"} {
		logic, store := lifecycleFormTestLogic()
		store.row.Status = status
		if _, err := logic.PatchRequirement(store.row.Id, lifecycleFormRequest(t, `{"complexity":"L2"}`)); err == nil || store.updates != 0 {
			t.Errorf("terminal requirement %s allowed an ordinary form update", status)
		}
	}
}

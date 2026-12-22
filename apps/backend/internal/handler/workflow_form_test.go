package handler

import (
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/types"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestWorkflowBoundFormContract(t *testing.T) {
	valid := `{"id":"a","outputType":"FORM","outputSchema":{"title":"核对需求","mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","aiSuggestions":true,"fields":[{"key":"title","targetField":"title","label":"需求标题","type":"TEXT","required":true}]}}`
	var node workflowNodeDTO
	if err := json.Unmarshal([]byte(valid), &node); err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(node)
	var result map[string]interface{}
	json.Unmarshal(encoded, &result)
	schema := result["outputSchema"].(map[string]interface{})
	if schema["targetType"] != "REQUIREMENT" || schema["aiSuggestions"] != true {
		t.Fatalf("bound form contract lost: %s", encoded)
	}
	if err := validateWorkflowOutputContract(node, true); err != nil {
		t.Fatal(err)
	}
	for _, patch := range []string{
		`{"mode":"ENTITY_FIELDS","targetType":"UNKNOWN","submitMode":"USER_CONFIRM"}`,
		`{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"AUTO"}`,
		`{"mode":"ENTITY_FIELDS","targetType":"REQUIREMENT","submitMode":"USER_CONFIRM","fields":[{"key":"unknown","label":"x","type":"TEXT"}]}`,
	} {
		var candidate workflowNodeDTO
		json.Unmarshal([]byte(valid), &candidate)
		json.Unmarshal([]byte(patch), candidate.OutputSchema)
		if err := validateWorkflowOutputContract(candidate, false); err == nil {
			t.Errorf("invalid draft accepted: %s", patch)
		}
	}
}

// TestWorkflowFormCatalogHTTP 验证真实 HTTP 序列化与鉴权，无数据库或模型依赖。
func TestWorkflowFormCatalogHTTP(t *testing.T) {
	for _, authorized := range []bool{false, true} {
		req := httptest.NewRequest(http.MethodGet, "/api/workflows/form-fields", nil)
		if authorized {
			req = req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
		}
		recorder := httptest.NewRecorder()
		WorkflowFormFieldsHandler()(recorder, req)
		if !authorized {
			if recorder.Code != http.StatusUnauthorized {
				t.Fatalf("status=%d", recorder.Code)
			}
			continue
		}
		if recorder.Code != http.StatusOK {
			t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
		}
		var body struct {
			Data struct {
				List []workflowFormTarget `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Data.List) != 4 {
			t.Fatalf("unexpected catalog: %s", recorder.Body.String())
		}
		for _, target := range body.Data.List {
			node := workflowNodeDTO{ID: "a", OutputType: "FORM", OutputSchema: &workflowOutputSchemaDTO{Title: "检查", Mode: "ENTITY_FIELDS", TargetType: target.Value, SubmitMode: "USER_CONFIRM", Fields: target.Fields}}
			if err := validateWorkflowOutputContract(node, true); err != nil {
				t.Fatalf("catalog rejected: %v", err)
			}
		}
	}
}

// TestWorkflowCatalogMatchesBusinessPatchFields 防止前端名称与真实业务更新契约漂移。
func TestWorkflowCatalogMatchesBusinessPatchFields(t *testing.T) {
	payloads := map[string]interface{}{
		"REQUIREMENT": types.LifecyclePatchRequirementRequest{},
		"BUG":         types.UpdateBugReq{},
		"WORK_ITEM":   types.PatchWorkItemRequest{},
		"MISSION":     types.PatchMissionRequest{},
	}
	for _, target := range workflowFormTargets() {
		typ := reflect.TypeOf(payloads[target.Value])
		allowed := map[string]bool{}
		for i := 0; i < typ.NumField(); i++ {
			allowed[strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]] = true
		}
		for _, field := range target.Fields {
			// Followers use the existing WATCHER-only domain writer, not Members PATCH.
			if target.Value == "REQUIREMENT" && field.Key == "follower_user_ids" && field.TargetField == "followerUserIds" {
				continue
			}
			if !allowed[field.TargetField] {
				t.Errorf("%s.%s does not exist in business patch contract", target.Value, field.TargetField)
			}
		}
	}
}

func TestWorkflowFormStorageUsesReferences(t *testing.T) {
	node := workflowNodeDTO{ID: "a", OutputType: "FORM", OutputSchema: &workflowOutputSchemaDTO{Title: "检查", Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []workflowFormFieldDTO{{Key: "priority", Label: "伪造名称", Type: "TEXT", TargetField: "status", Options: []string{"INVALID"}}}}}
	if err := validateWorkflowBoundForm(node); err != nil {
		t.Fatal(err)
	}
	if node.OutputSchema.Fields[0].TargetField != "priority" || node.OutputSchema.Fields[0].Type != "SINGLE_SELECT" {
		t.Fatalf("untrusted metadata survived: %+v", node)
	}
	raw, err := marshalWorkflowGraphForStorage(workflowGraphDTO{Nodes: []workflowNodeDTO{node}, Edges: []workflowEdgeDTO{}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "伪造") || strings.Contains(string(raw), `"label"`) || strings.Contains(string(raw), `"options"`) {
		t.Fatalf("stored duplicated definitions: %s", raw)
	}
	response, err := workflowRowResponse(workflowRow{Graph: raw})
	if err != nil {
		t.Fatal(err)
	}
	if response.Graph.Nodes[0].OutputSchema.Fields[0].Label != "优先级" {
		t.Fatal("reference was not hydrated")
	}
}

func TestWorkflowReviewMetadataCannotOverrideRequiredRules(t *testing.T) {
	node := workflowNodeDTO{ID: "review", OutputType: "FORM", OutputSchema: &workflowOutputSchemaDTO{Title: "核对", Mode: "ENTITY_FIELDS", TargetType: "REQUIREMENT", SubmitMode: "USER_CONFIRM", Fields: []workflowFormFieldDTO{{Key: "project_id", Required: false, OptionsSource: "arbitrary"}, {Key: "iteration_id", Required: true}, {Key: "info_review_sites"}, {Key: "follower_user_ids"}}}}
	if err := validateWorkflowOutputContract(node, true); err != nil {
		t.Fatal(err)
	}
	fields := node.OutputSchema.Fields
	if !fields[0].Required || fields[0].OptionsSource != "PROJECTS" || fields[1].Required || fields[2].ExclusiveOption != "NONE" || fields[3].OptionsSource != "USERS" {
		t.Fatalf("untrusted metadata: %+v", fields)
	}
	raw, err := json.Marshal(node.OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var restored workflowOutputSchemaDTO
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if len(restored.Fields) != 4 || restored.Fields[0].TargetField != "projectId" {
		t.Fatal("form contract lost metadata")
	}
}

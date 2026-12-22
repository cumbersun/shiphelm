package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type manualTypeNodeStore struct {
	model.RequirementNodesModel
	node *model.RequirementNodes
}

func (s manualTypeNodeStore) FindOne(context.Context, string) (*model.RequirementNodes, error) {
	return s.node, nil
}

type manualTypeWorkItemStore struct {
	model.WorkItemsModel
	inserted *model.WorkItems
	err      error
}

func (s *manualTypeWorkItemStore) Insert(_ context.Context, wi *model.WorkItems) (sql.Result, error) {
	s.inserted = wi
	return nil, s.err
}

func TestManualWorkItemCreatePersistsTypeAndReviewResult(t *testing.T) {
	for _, subtype := range []string{"review", "release", "default"} {
		store := &manualTypeWorkItemStore{err: errors.New("stop after observing insert")}
		node := &model.RequirementNodes{Title: "自定义节点", DefaultTaskRules: sql.NullString{Valid: true, String: `[{"ruleKey":"one","title":"任务","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"operation","taskSubType":"` + subtype + `"}]`}}
		service := NewWorkItemService(context.Background(), &svc.ServiceContext{ModelStores: svc.ModelStores{RequirementNodesModel: manualTypeNodeStore{node: node}, WorkItemsModel: store}})
		body := `{"requirement_id":"req","requirement_node_id":"node","work_item_type":"requirement","title":"任意标题"`
		if subtype == "review" {
			body += `,"review_result":"passed"`
		}
		if subtype == "release" {
			body += `,"release_tag":"APP","planned_end_at":"2026-09-25"`
		}
		var req types.CreateWorkItemRequest
		if err := json.Unmarshal([]byte(body+`}`), &req); err != nil {
			t.Fatal(err)
		}
		_, _, err := service.createRow(&req, false)
		if err == nil || store.inserted == nil {
			t.Fatalf("did not reach persistence boundary: %v", err)
		}
		wi := store.inserted
		if wi.TaskKind.String != "operation" || wi.TaskSubType.String != subtype {
			t.Fatalf("incorrect persisted type: %+v", wi)
		}
		if subtype == "review" && wi.ReviewResult.String != "passed" {
			t.Fatal("review result lost")
		}
		if subtype == "release" && (wi.ReleaseTag.String != "APP" || !wi.PlannedEndAt.Valid) {
			t.Fatal("release fields lost for custom node")
		}
	}
}

func TestManualWorkItemInheritsNodeType(t *testing.T) {
	for _, sub := range []string{"default", "review", "release", ""} {
		kind := "operation"
		if sub == "" {
			kind = "delivery"
		}
		raw := `[{"ruleKey":"one","title":"自定义名称","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"` + kind + `","taskSubType":"` + sub + `"}]`
		node := &model.RequirementNodes{Title: "自定义节点", DefaultTaskRules: sql.NullString{String: raw, Valid: true}}
		wi := &model.WorkItems{WorkItemType: "requirement"}
		if err := applyManualWorkItemType(wi, node); err != nil {
			t.Fatal(err)
		}
		if wi.TaskKind.String != kind || wi.TaskSubType.String != sub {
			t.Fatalf("wrong type: %+v", wi)
		}
	}
}

func TestManualWorkItemUsesFirstRule(t *testing.T) {
	node := &model.RequirementNodes{Title: "需求发布", DefaultTaskRules: sql.NullString{Valid: true, String: `[{"ruleKey":"a","title":"开发","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"delivery"},{"ruleKey":"b","title":"发布","roleId":"11111111-1111-4111-8111-111111111111","taskKind":"operation","taskSubType":"release"}]`}}
	wi := &model.WorkItems{WorkItemType: "requirement"}
	if err := applyManualWorkItemType(wi, node); err != nil {
		t.Fatal(err)
	}
	if wi.TaskKind.String != "delivery" || wi.TaskSubType.Valid {
		t.Fatalf("did not use first rule: %+v", wi)
	}
	node.DefaultTaskRules = sql.NullString{}
	if err := applyManualWorkItemType(wi, node); err != nil {
		t.Fatal(err)
	}
	if wi.TaskKind.String != "operation" || wi.TaskSubType.String != "release" {
		t.Fatal("legacy release node not inherited")
	}
}

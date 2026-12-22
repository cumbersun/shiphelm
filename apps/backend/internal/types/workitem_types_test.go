package types

import (
	"encoding/json"
	"strings"
	"testing"
)

// T39：工作项详情/列表响应必须暴露 priority 字段（agent 创建的工作项优先级写在 extra.agent_fields），
// 历史无 priority 的工作项不得输出该键（omitempty），语义为"未设置"。
func TestWorkItemResponseExposesPriority(t *testing.T) {
	resp := WorkItemResponse{Id: "w1", Priority: "P2"}
	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"priority":"P2"`) {
		t.Fatalf("WorkItemResponse missing priority: %s", raw)
	}

	item := WorkItemListItem{Id: "w1", Priority: "P0"}
	rawItem, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawItem), `"priority":"P0"`) {
		t.Fatalf("WorkItemListItem missing priority: %s", rawItem)
	}

	legacy := WorkItemResponse{Id: "w2"}
	rawLegacy, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawLegacy), "priority") {
		t.Fatalf("legacy work item must omit priority: %s", rawLegacy)
	}
}

func TestWorkItemResponseExposesTaskSubtype(t *testing.T) {
	resp := WorkItemResponse{Id: "w1", TaskSubType: ptr("review")}
	raw, err := json.Marshal(resp)
	if err != nil || !strings.Contains(string(raw), `"taskSubType":"review"`) {
		t.Fatalf("task subtype missing: %s, %v", raw, err)
	}
}

func TestWorkItemResponsesExposeReviewResult(t *testing.T) {
	for _, payload := range []any{
		WorkItemResponse{Id: "w1", ReviewResult: ptr("passed")},
		WorkItemListItem{Id: "w1", ReviewResult: ptr("failed")},
	} {
		raw, err := json.Marshal(payload)
		if err != nil || !strings.Contains(string(raw), `"reviewResult":`) {
			t.Fatalf("review result missing: %s, %v", raw, err)
		}
	}
}

func ptr(value string) *string { return &value }

// estimate_days 三态语义：省略字段保留原估时、显式 null 清空、数值更新（含 0）。
func TestPatchWorkItemRequestEstimateDaysNullable(t *testing.T) {
	var omitted PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"title":"t"}`), &omitted); err != nil {
		t.Fatal(err)
	}
	if omitted.EstimateDays.Set {
		t.Fatal("omitted estimate_days must not be Set")
	}

	var cleared PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"estimate_days":null}`), &cleared); err != nil {
		t.Fatal(err)
	}
	if !cleared.EstimateDays.Set || !cleared.EstimateDays.Null {
		t.Fatalf("explicit null must be Set+Null: %+v", cleared.EstimateDays)
	}

	var zero PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"estimate_days":0}`), &zero); err != nil {
		t.Fatal(err)
	}
	if !zero.EstimateDays.Set || zero.EstimateDays.Null || zero.EstimateDays.Value != 0 {
		t.Fatalf("zero must be Set with value 0: %+v", zero.EstimateDays)
	}

	var value PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"estimate_days":1.5}`), &value); err != nil {
		t.Fatal(err)
	}
	if !value.EstimateDays.Set || value.EstimateDays.Value != 1.5 {
		t.Fatalf("value must be Set with 1.5: %+v", value.EstimateDays)
	}
}

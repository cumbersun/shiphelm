package logic

import (
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

// T31 + T69.2（PD 拍板）：PD/PMO 恒等于发起人。旧版 agent-mcp 可能仍在请求体里带
// pd_user_ids / actual_proposer / owner_user_id，服务端必须能收下这样的请求
// （decodeAgentArguments 开了 DisallowUnknownFields，收不下就是整批失败），但**一律不读**这三个值。
func TestDecodeAgentRequirementBatchCreateAcceptsRetiredFieldsWithoutUsingThem(t *testing.T) {
	arguments, err := decodeAgentRequirementBatchCreateArguments(json.RawMessage(`{
		"import_batch_id": "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071",
		"batch_defaults": {"project_id": "proj-1", "template_id": "tpl-1", "business_id": "biz-1"},
		"rows": [{"title": "批量导入-支付超时重试", "pd_user_ids": ["user-pd-1"], "actual_proposer": "孙倩", "owner_user_id": "owner-1"}]
	}`))
	if err != nil {
		t.Fatalf("decode should tolerate retired fields from an older agent-mcp: %v", err)
	}

	merged := mergedAgentRequirementBatchRow(arguments.Rows[0], arguments.BatchDefaults, "P1")
	if problems := validateAgentRequirementBatchRows([]types.AgentRequirementBatchCreateRow{merged}); len(problems) != 0 {
		t.Fatalf("retired fields must not produce row problems: %+v", problems)
	}
	// 合并结果里不该出现任何由 pd_user_ids 派生的行为：PD 在写入处直接取 actorID，
	// 这里只要确认合并逻辑没有把它当作数据源（详见 BatchCreateRequirements 的 members 构造）。
	if merged.Title != "批量导入-支付超时重试" || merged.Description != merged.Title {
		t.Fatalf("merged=%+v", merged)
	}
}

// PD 不再参与行合并：无论行内带不带 pd_user_ids，合并结果都不受影响。
func TestMergedAgentRequirementBatchRowIgnoresRetiredPDFields(t *testing.T) {
	defaults := types.AgentRequirementBatchCreateDefaults{Priority: "P1"}
	withPD := types.AgentRequirementBatchCreateRow{Title: "t", PDUserIDs: []string{"user-pd-1"}, ActualProposer: "孙倩"}
	withoutPD := types.AgentRequirementBatchCreateRow{Title: "t"}

	a := mergedAgentRequirementBatchRow(withPD, defaults, "P1")
	b := mergedAgentRequirementBatchRow(withoutPD, defaults, "P1")

	if a.Title != b.Title || a.Description != b.Description || a.Priority != b.Priority || a.OwnerUserID != b.OwnerUserID {
		t.Fatalf("retired PD fields changed the merge outcome: with=%+v without=%+v", a, b)
	}
	if a.Priority != "P1" {
		t.Fatalf("priority should fall back to batch default: %+v", a)
	}
}

// T69.2（2026-08-25 拍板，撤销 T55.2 的"owner_user_id 逐行可指定"）：批量场景不再接受调用方
// 指定归属人，PD 和 PMO 两个角色组恒为发起人本人。PMO 角色组本身仍然要生成——需求列表/详情页的
// "PM" 列（查询引擎按 requirement_participants 的 role_key ∈ {PMO, PM} 解析，见
// queryengine/sources/requirement/fields.go）拿不到值就会显示"-"，这是 T55.2 就定位过的根因，
// T69.2 只是把"取哪个值"从"入参 owner_user_id"改成"恒为 actorID"，PMO 组本身不能消失。
func TestBuildAgentRequirementBatchMembersPDAndPMOAlwaysActor(t *testing.T) {
	members := buildAgentRequirementBatchMembers("actor-1")
	if len(members) != 2 {
		t.Fatalf("expected PD + PMO role groups, got %+v", members)
	}
	if members[0].RoleKey != "PD" || len(members[0].Users) != 1 || members[0].Users[0] != "actor-1" {
		t.Fatalf("PD group must always be the actor: %+v", members[0])
	}
	if members[1].RoleKey != "PMO" || len(members[1].Users) != 1 || members[1].Users[0] != "actor-1" {
		t.Fatalf("PMO group must always be the actor too (owner_user_id no longer accepted): %+v", members[1])
	}
}

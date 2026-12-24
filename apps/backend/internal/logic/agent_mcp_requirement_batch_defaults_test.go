package logic

import (
	"context"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

// T30（PD 拍板）：批量建需求不再追问项目/业务线/模板，留空由服务端补缺省。
// 这组测试盯的是"补什么、什么时候不补、没配置时报什么"。

func batchDefaultsLogic(defaults config.RequirementBatchDefaultsConf, templates *agentResolveTemplateRepo) *AgentMCPLogic {
	return NewAgentMCPLogic(context.Background(), &svc.ServiceContext{
		Config:      config.Config{RequirementBatchDefaults: defaults},
		ModelStores: svc.ModelStores{RequirementTemplateRepo: templates},
	})
}

// T64（PD 2026-08-24 改口径）：批量路径不再单独解析模板，TemplateID 留空就应该保持留空——
// 交给 createRequirementInTx 按 is_default 回落，与手动创建同一条路径。这里用
// project_id/business_id 都给全的场景（跳过占位解析、不需要 DB），只盯 TemplateID 是否被
// 悄悄补上了值。
func TestApplyAgentRequirementBatchDefaultsLeavesTemplateIDEmpty(t *testing.T) {
	t.Parallel()

	logicSvc := batchDefaultsLogic(config.RequirementBatchDefaultsConf{}, nil)
	defaults := &types.AgentRequirementBatchCreateDefaults{ProjectID: "project-1", BusinessID: "biz-1"}

	if err := logicSvc.applyAgentRequirementBatchDefaults(defaults); err != nil {
		t.Fatalf("must not error when project/business are both given, got %v", err)
	}
	if defaults.TemplateID != "" {
		t.Fatalf("TemplateID must stay empty (resolved downstream by createRequirementInTx), got %q", defaults.TemplateID)
	}
}

// REQ-9756：缺省优先级 P2，配置中心的显式值仍能覆盖。
func TestRequirementBatchDefaultPriority(t *testing.T) {
	t.Parallel()

	plain := batchDefaultsLogic(config.RequirementBatchDefaultsConf{}, nil)
	if got := plain.requirementBatchDefaultPriority(); got != "P2" {
		t.Fatalf("want P2 by REQ-9756, got %q", got)
	}

	overridden := batchDefaultsLogic(config.RequirementBatchDefaultsConf{Priority: " P0 "}, nil)
	if got := overridden.requirementBatchDefaultPriority(); got != "P0" {
		t.Fatalf("config center must win, got %q", got)
	}
}

// 行内优先级 > 批级 priority > 服务端缺省，三档顺序不能乱。
func TestMergedAgentRequirementBatchRowPriorityPrecedence(t *testing.T) {
	t.Parallel()

	batch := types.AgentRequirementBatchCreateDefaults{Priority: "P3"}
	if got := mergedAgentRequirementBatchRow(types.AgentRequirementBatchCreateRow{Title: "t", Priority: "P0"}, batch, "P1").Priority; got != "P0" {
		t.Fatalf("row priority must win, got %q", got)
	}
	if got := mergedAgentRequirementBatchRow(types.AgentRequirementBatchCreateRow{Title: "t"}, batch, "P1").Priority; got != "P3" {
		t.Fatalf("batch priority must win over server default, got %q", got)
	}
	if got := mergedAgentRequirementBatchRow(types.AgentRequirementBatchCreateRow{Title: "t"}, types.AgentRequirementBatchCreateDefaults{}, "P1").Priority; got != "P1" {
		t.Fatalf("server default must apply, got %q", got)
	}
}

// 验收标准 4 的回归证据：工作项的缺省优先级仍是 P2，没被 T30 顺手改掉。
// T99（BUG-1980）：批量建需求不再往描述正文追加"导入批次：<uuid>"标记——那段文本是纯噪音，
// 用户可见但从不参与 GetRequirementBatch 按批次号召回（数据源是审计快照）。
func TestBuildAgentRequirementBatchCreateReqDoesNotAppendBatchTag(t *testing.T) {
	arguments := types.AgentRequirementBatchCreateArguments{
		ImportBatchID: "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071",
		BatchDefaults: types.AgentRequirementBatchCreateDefaults{
			ProjectID: "proj-1", BusinessID: "biz-1",
		},
	}
	row := types.AgentRequirementBatchCreateRow{
		Title:       "标题",
		Description: "用户自己写的描述",
		Priority:    "P1",
	}

	req := buildAgentRequirementBatchCreateReq(row, arguments, "actor-1")

	if req.Description != "用户自己写的描述" {
		t.Fatalf("Description 不应被追加任何内容，got %q", req.Description)
	}
	if strings.Contains(req.Description, "导入批次") {
		t.Fatalf("Description 残留了批次标记：%q", req.Description)
	}
}

// 空描述同样不应该凭空生出一段"导入批次"标记来。
func TestBuildAgentRequirementBatchCreateReqKeepsEmptyDescriptionEmpty(t *testing.T) {
	arguments := types.AgentRequirementBatchCreateArguments{
		ImportBatchID: "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071",
		BatchDefaults: types.AgentRequirementBatchCreateDefaults{ProjectID: "proj-1", BusinessID: "biz-1"},
	}
	row := types.AgentRequirementBatchCreateRow{Title: "标题", Description: "", Priority: "P1"}

	req := buildAgentRequirementBatchCreateReq(row, arguments, "actor-1")

	if req.Description != "" {
		t.Fatalf("空描述不应被填入内容，got %q", req.Description)
	}
}

func TestWorkItemDefaultPriorityUnchangedByT30(t *testing.T) {
	t.Parallel()

	if agentDefaultWorkItemPriority != "P2" {
		t.Fatalf("work item default must stay P2, got %q", agentDefaultWorkItemPriority)
	}
	// REQ-9756 aligned requirement batch default with requirementDefaultPriority ("P2"),
	// while keeping RequirementBatchDefaults override independent of work-item default priority.
	if agentRequirementBatchDefaultPriority != requirementDefaultPriority {
		t.Fatalf("batch-requirement default = %q, want requirementDefaultPriority %q", agentRequirementBatchDefaultPriority, requirementDefaultPriority)
	}
	overridden := batchDefaultsLogic(config.RequirementBatchDefaultsConf{Priority: "P0"}, nil)
	if got := overridden.requirementBatchDefaultPriority(); got != "P0" {
		t.Fatalf("batch-requirement override = %q, want P0", got)
	}
	workItemArgs, err := decodeAgentWorkItemCreateArguments([]byte(`{"requirement_id":"req-1","node_id":"node-1","title":"task"}`))
	if err != nil {
		t.Fatalf("decodeAgentWorkItemCreateArguments() error = %v", err)
	}
	if workItemArgs.Priority != agentDefaultWorkItemPriority {
		t.Fatalf("work item default priority = %q, want %q independent of requirement batch config", workItemArgs.Priority, agentDefaultWorkItemPriority)
	}
}

package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

// error_message 只在按 task 查单条时给：列表里给报错正文，
// 一屏几十条失败任务就能把上下文吃光，而那时候模型要的只是"哪几条失败了"。
func TestAgentTaskSummaryOnlyCarriesErrorForSingleLookup(t *testing.T) {
	t.Parallel()
	message := "connection reset by peer"
	summary := "生成完成"
	started := time.Date(2026, 9, 10, 1, 0, 0, 0, time.UTC)
	row := &agentTaskRow{
		ID: "task-1", TaskNo: "TASK-1", WorkItemID: "wi-1",
		TaskType: "generate", Status: "failed",
		ResultSummary: &summary, ErrorMessage: &message, StartedAt: &started,
	}

	inList := shapeAgentTaskWithNo(row, false, "WI-9")
	if inList.ErrorMessage != "" {
		t.Fatalf("列表里不该带报错正文：%+v", inList)
	}
	if inList.ResultSummary != "生成完成" || inList.StatusLabel == "" {
		t.Fatalf("列表里该给的没给：%+v", inList)
	}
	// REQ-3774 A：工作项引用要同时带 uuid 与可读编号。
	if inList.WorkItem == nil || inList.WorkItem.ID != "wi-1" || inList.WorkItem.No != "WI-9" {
		t.Fatalf("工作项引用要同时给 id 与编号：%+v", inList.WorkItem)
	}

	single := shapeAgentTaskWithNo(row, true, "WI-9")
	if single.ErrorMessage != message {
		t.Fatalf("单条查询必须带报错正文：%+v", single)
	}
}

// 这张表里最大的三个字段（prompt / 输入载荷 / 生成产物）根本不 select——
// 不查出来就不可能漏出去，比查出来再记得删安全。
func TestAgentTaskColumnsNeverSelectHeavyFields(t *testing.T) {
	t.Parallel()
	for _, forbidden := range []string{"prompt", "input_payload", "generated_material"} {
		if strings.Contains(agentTaskColumns, forbidden) {
			t.Fatalf("任务查询不该 select %q：%s", forbidden, agentTaskColumns)
		}
	}
}

// extended 是"要显式点名才给"的分段：它不能进默认全选集合，
// 否则每一次不带 include_sections 的调用都要多付一份上下文。
func TestExtendedSectionIsOptInOnly(t *testing.T) {
	t.Parallel()
	selected, err := normalizeAgentRequirementContextSections(nil)
	if err != nil {
		t.Fatal(err)
	}
	if selected[agentRequirementContextSectionExtended] {
		t.Fatal("留空 include_sections 时不该选中 extended——默认段的大小是产品承诺的一部分")
	}
	// 但显式点名必须被接受。
	selected, err = normalizeAgentRequirementContextSections([]string{agentRequirementContextSectionExtended})
	if err != nil || !selected[agentRequirementContextSectionExtended] {
		t.Fatalf("显式点名 extended 应当被接受：%v %v", selected, err)
	}
	// 不认识的分段仍然被拒。
	if _, err := normalizeAgentRequirementContextSections([]string{"bogus"}); err == nil {
		t.Fatal("未知分段应当报错")
	}
}

// extended 的每个 id 都要配名字：光给一串 uuid，模型没法向用户复述在说哪条业务线。
func TestAgentRequirementExtendedPairsEveryIdWithAName(t *testing.T) {
	t.Parallel()
	proposer := "张三"
	reason := "需求重复"
	parent := "req-parent"
	iteration := "iter-1"
	proposedAt := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC).Unix()
	extended := shapeAgentRequirementExtended(&types.LifecycleRequirement{
		BusinessID: "biz-1", BusinessName: "Codrive平台",
		ProjectID: "prj-1", ProjectName: "GateCodrive",
		TemplateID: "tpl-1", TemplateName: "标准需求模板",
		IterationID: &iteration, ActualProposer: &proposer,
		TerminateReason: &reason, ParentRequirementId: &parent,
		ProposedAt: &proposedAt, RequiresTranslation: true,
		Tags:                []types.Tag{{Code: "perf", Name: "性能", Kind: "requirement"}},
		RelatedRequirements: []types.RelatedRequirementItem{{ID: "req-2", RequirementNo: "REQ-2", Title: "关联需求"}},
	})

	if extended.Business == nil || extended.Business.Name != "Codrive平台" {
		t.Fatalf("业务线要配名字：%+v", extended.Business)
	}
	if extended.Project == nil || extended.Project.Name != "GateCodrive" {
		t.Fatalf("项目要配名字：%+v", extended.Project)
	}
	if len(extended.Tags) != 1 || extended.Tags[0].Code != "perf" {
		t.Fatalf("标签错：%+v", extended.Tags)
	}
	if len(extended.RelatedRequirements) != 1 || extended.RelatedRequirements[0].No != "REQ-2" {
		t.Fatalf("关联需求要带编号：%+v", extended.RelatedRequirements)
	}
	if !extended.RequiresTranslation || extended.TerminateReason != "需求重复" || extended.ActualProposer != "张三" {
		t.Fatalf("档案面字段丢失：%+v", extended)
	}
	// 数组字段给空数组而不是 null。
	empty := shapeAgentRequirementExtended(&types.LifecycleRequirement{})
	encoded, _ := json.Marshal(empty)
	if strings.Contains(string(encoded), `"tags":null`) || strings.Contains(string(encoded), `"related_requirements":null`) {
		t.Fatalf("数组字段不能是 null：%s", encoded)
	}
}

// 三个 scope 各自的必填参数在服务端也要拦一道——
// 工具层的 discriminated union 只挡得住经过工具的调用。
func TestAgentScheduleScopeValidation(t *testing.T) {
	t.Parallel()
	logic := &AgentMCPLogic{}
	for _, testCase := range []struct {
		name    string
		request *types.AgentScheduleQueryRequest
	}{
		{name: "缺 scope", request: &types.AgentScheduleQueryRequest{}},
		{name: "未知 scope", request: &types.AgentScheduleQueryRequest{Scope: "everything"}},
		{name: "requirement_nodes 缺 requirement", request: &types.AgentScheduleQueryRequest{Scope: "requirement_nodes"}},
		{name: "user_busy 缺 user", request: &types.AgentScheduleQueryRequest{Scope: "user_busy"}},
	} {
		if _, err := logic.QueryAgentSchedules(testCase.request); err == nil {
			t.Fatalf("%s 应当报错", testCase.name)
		}
	}
}

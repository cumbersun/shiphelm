package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

// 2026-09-11 G 读能力全量实测的四处修复（R8 统计摘要 / extended 补名 / 视图角色列 / user_busy 缺省窗口）。

func TestAgentCountBucketsKeepZeroBucketsInOrderAndAppendUnknown(t *testing.T) {
	t.Parallel()
	buckets := agentCountBuckets(map[string]int{"completed": 2, "weird": 1}, agentRequirementSummaryStatusOrder, agentRequirementStatusLabel)
	keys := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		keys = append(keys, bucket.Key)
	}
	if strings.Join(keys, ",") != "in_progress,completed,terminated,weird" {
		t.Fatalf("顺序错：%v", keys)
	}
	if buckets[0].Count != 0 || buckets[1].Count != 2 || buckets[3].Count != 1 {
		t.Fatalf("计数错：%+v", buckets)
	}
	if buckets[1].Label == "" {
		t.Fatalf("已知状态要配标签：%+v", buckets[1])
	}
}

func TestAgentRequirementListSummaryMapsDbStatusToLifecycle(t *testing.T) {
	t.Parallel()
	summary := agentRequirementListSummary([]agentStatusPriorityCount{
		{Status: "ACTIVE", Priority: "P1", Count: 3},
		{Status: "PENDING", Priority: "P0", Count: 1},
		{Status: "DONE", Priority: "P1", Count: 2},
		{Status: "TERMINATED", Priority: "p2", Count: 1},
	})
	if summary.Total != 7 {
		t.Fatalf("total=%d", summary.Total)
	}
	got := map[string]int{}
	for _, bucket := range summary.ByStatus {
		got[bucket.Key] = bucket.Count
	}
	if got["in_progress"] != 4 || got["completed"] != 2 || got["terminated"] != 1 {
		t.Fatalf("状态分布错：%+v", summary.ByStatus)
	}
	priorities := map[string]int{}
	for _, bucket := range summary.ByPriority {
		priorities[bucket.Key] = bucket.Count
	}
	if priorities["P0"] != 1 || priorities["P1"] != 5 || priorities["P2"] != 1 || priorities["P3"] != 0 {
		t.Fatalf("优先级分布错：%+v", summary.ByPriority)
	}
}

func TestAgentBugListSummaryCountsOpenAndSeverity(t *testing.T) {
	t.Parallel()
	summary := agentBugListSummary([]agentBugStatusSeverityCount{
		{Status: types.BugStatusNew, Severity: types.BugSeverityMajor, Count: 2},
		{Status: types.BugStatusClosed, Severity: types.BugSeverityMinor, Count: 1},
		{Status: types.BugStatusResolved, Severity: types.BugSeverityMajor, Count: 1},
	})
	if summary.Total != 4 || summary.OpenCount == nil || *summary.OpenCount != 3 {
		t.Fatalf("total/open 错：%+v", summary)
	}
	if len(summary.BySeverity) != len(agentBugSummarySeverityOrder) {
		t.Fatalf("五个严重级别都要占一行：%+v", summary.BySeverity)
	}
	for _, bucket := range summary.BySeverity {
		if bucket.Key == types.BugSeverityMajor && bucket.Count != 3 {
			t.Fatalf("major 应为 3：%+v", bucket)
		}
	}
	encoded, _ := json.Marshal(summary)
	if !strings.Contains(string(encoded), `"by_severity"`) || strings.Contains(string(encoded), `"by_priority"`) {
		t.Fatalf("bug 摘要只有 by_severity 没有 by_priority：%s", encoded)
	}
}

func TestAgentWorkItemListSummaryUsesWorkItemLabels(t *testing.T) {
	t.Parallel()
	summary := agentWorkItemListSummary([]agentStatusPriorityCount{
		{Status: "pending", Priority: "P2", Count: 5},
		{Status: "in_progress", Priority: "", Count: 1},
	})
	if summary.Total != 6 || summary.ByStatus[0].Key != "pending" || summary.ByStatus[0].Label != "待开始" {
		t.Fatalf("工作项摘要错：%+v", summary)
	}
}

func TestApplyAgentRequirementExtendedNamesFillsMissingNamesOnly(t *testing.T) {
	t.Parallel()
	iteration := "iter-1"
	parent := "req-parent"
	extended := shapeAgentRequirementExtended(&types.LifecycleRequirement{
		BusinessID: "biz-init", BusinessName: "发起线",
		LeadBusinessID: "biz-lead", ParentBusinessName: "父线（旧名）",
		IterationID: &iteration, ParentRequirementId: &parent,
	})
	if extended.LeadBusiness == nil || extended.LeadBusiness.Name != "" || extended.Iteration.Name != "" {
		t.Fatalf("前置：shape 阶段只有 id：%+v", extended)
	}
	applyAgentRequirementExtendedNames(extended, agentRequirementExtendedNames{
		LeadBusinessName:   "主导线",
		ParentBusinessID:   "biz-parent",
		ParentBusinessName: "父线",
		IterationName:      "Week37",
		ParentRequirement:  agentTitledRef("req-parent", "REQ-1", "父需求"),
	})
	if extended.LeadBusiness.Name != "主导线" || extended.LeadBusiness.ID != "biz-lead" {
		t.Fatalf("主导业务线要配名：%+v", extended.LeadBusiness)
	}
	if extended.Business.Name != "发起线" {
		t.Fatalf("发起业务线原名不得被覆盖：%+v", extended.Business)
	}
	if extended.ParentBusiness == nil || extended.ParentBusiness.ID != "biz-parent" || extended.ParentBusiness.Name != "父线" {
		t.Fatalf("父业务线要 id 配名：%+v", extended.ParentBusiness)
	}
	if extended.Iteration.Name != "Week37" {
		t.Fatalf("迭代要配名：%+v", extended.Iteration)
	}
	if extended.ParentRequirement == nil || extended.ParentRequirement.No != "REQ-1" || extended.ParentRequirement.Title != "父需求" {
		t.Fatalf("父需求要带编号与标题：%+v", extended.ParentRequirement)
	}
	// 查不到名字时保持只有 id，不编造。
	bare := shapeAgentRequirementExtended(&types.LifecycleRequirement{LeadBusinessID: "biz-lead"})
	applyAgentRequirementExtendedNames(bare, agentRequirementExtendedNames{})
	if bare.LeadBusiness == nil || bare.LeadBusiness.ID != "biz-lead" || bare.LeadBusiness.Name != "" {
		t.Fatalf("查不到名字时应保持原样：%+v", bare.LeadBusiness)
	}
}

func TestAgentViewRowComputesRoleColumnsFromMembers(t *testing.T) {
	t.Parallel()
	item := map[string]any{
		"id":    "req-1",
		"title": "需求",
		"members": []any{
			map[string]any{"roleKey": "PMO", "users": []any{
				map[string]any{"userId": "u1", "username": "张三"},
				map[string]any{"userId": "u1", "username": "张三"},
			}},
			map[string]any{"roleKey": "PD", "users": []any{map[string]any{"userId": "u2", "username": "李四"}}},
			map[string]any{"roleKey": "DEV", "users": []any{}},
		},
	}
	row := shapeAgentViewRow(item, []string{"title", "PM", "PD", "DEV", "QC"}, nil)
	if names, _ := row["PM"].([]string); len(names) != 1 || names[0] != "张三" {
		t.Fatalf("PM 列要从 PMO/PM 角色算出并去重：%+v", row["PM"])
	}
	if names, _ := row["PD"].([]string); len(names) != 1 || names[0] != "李四" {
		t.Fatalf("PD 列错：%+v", row["PD"])
	}
	for _, column := range []string{"DEV", "QC"} {
		names, ok := row[column].([]string)
		if !ok || len(names) != 0 {
			t.Fatalf("声明了的角色列没人也要出现且为空数组：%s=%v", column, row[column])
		}
	}
	if row["title"] != "需求" {
		t.Fatalf("普通列照旧：%+v", row)
	}
	// 不是角色的未知列仍然不出现——不替视图编造列。
	row = shapeAgentViewRow(item, []string{"nonexistent"}, nil)
	if _, ok := row["nonexistent"]; ok {
		t.Fatalf("未知列不该出现：%+v", row)
	}
}

func TestAgentUserBusyDateRangeDefaultsAndValidates(t *testing.T) {
	t.Parallel()
	logic := &AgentMCPLogic{now: func() time.Time { return time.Date(2026, 9, 11, 10, 0, 0, 0, time.UTC) }}
	from, to, err := logic.agentUserBusyDateRange("", "")
	if err != nil || from != "2026-09-11" || to != "2026-09-25" {
		t.Fatalf("缺省窗口应为今天起 14 天：%s %s %v", from, to, err)
	}
	from, to, err = logic.agentUserBusyDateRange("2026-10-01", "")
	if err != nil || from != "2026-10-01" || to != "2026-10-15" {
		t.Fatalf("只给 from 时 to 顺延 14 天：%s %s %v", from, to, err)
	}
	if _, _, err := logic.agentUserBusyDateRange("2026/10/01", ""); err == nil || !strings.Contains(err.Error(), "YYYY-MM-DD") {
		t.Fatalf("格式错应报参数错误：%v", err)
	}
	if _, _, err := logic.agentUserBusyDateRange("2026-10-02", "2026-10-01"); err == nil {
		t.Fatal("to 早于 from 应报错")
	}
}

// 工作项的四个状态都要有中文标签：统计摘要里已知枚举值计 0 也占一行，
// 缺标签的那一行只有码（2026-09-11 test 实测 skipped 就是这样漏出来的）。
func TestAgentWorkItemStatusLabelCoversEveryKnownStatus(t *testing.T) {
	t.Parallel()
	for status := range agentWorkItemStatuses {
		if agentWorkItemStatusLabel(status) == "" {
			t.Fatalf("%s 缺中文标签", status)
		}
	}
	if agentWorkItemStatusLabel("skipped") != "已跳过" {
		t.Fatalf("skipped=%q", agentWorkItemStatusLabel("skipped"))
	}
	// 统计摘要里也要能看到这个标签。
	summary := agentWorkItemListSummary([]agentStatusPriorityCount{{Status: "pending", Priority: "P1", Count: 1}})
	for _, bucket := range summary.ByStatus {
		if bucket.Label == "" {
			t.Fatalf("状态桶缺标签：%+v", bucket)
		}
	}
}

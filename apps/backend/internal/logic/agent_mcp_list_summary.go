package logic

import (
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// REQ-3774 G-2 R8：列表类读工具的聚合统计。
//
// 2026-09-11 test 实测："本空间需求各状态多少条""Bug 按严重级别分布"这类问题，
// 模型只能按枚举值逐个调用再自己数——bug.search 不分页，命中量大的维度一次就要
// 拉回几千行只为数个数。summary_only 把这件事收成一次调用、返回体只有几十个字节。
//
// 三条规则：
//   1. 过滤条件与列表模式完全一致——同一组参数，summary 的 total 必须等于列表的 total；
//   2. 分组键给码也给标签（沿用 status + status_label 的双返回惯例）；
//   3. 已知枚举值即使为 0 也占一行——"各状态多少条"的答案里缺一个状态，模型会以为那个状态不存在。

// agentCountBuckets 按给定顺序输出分组计数：已知值按顺序、计 0 也保留；
// 未登记的值按码排序追加在后面，不丢数据。
func agentCountBuckets(counts map[string]int, ordered []string, label func(string) string) []types.AgentCountBucket {
	buckets := make([]types.AgentCountBucket, 0, len(ordered)+len(counts))
	seen := make(map[string]struct{}, len(ordered))
	for _, key := range ordered {
		seen[key] = struct{}{}
		buckets = append(buckets, types.AgentCountBucket{Key: key, Label: label(key), Count: counts[key]})
	}
	extra := make([]string, 0)
	for key := range counts {
		if _, ok := seen[key]; ok || strings.TrimSpace(key) == "" {
			continue
		}
		extra = append(extra, key)
	}
	sort.Strings(extra)
	for _, key := range extra {
		buckets = append(buckets, types.AgentCountBucket{Key: key, Label: label(key), Count: counts[key]})
	}
	return buckets
}

var agentRequirementSummaryStatusOrder = []string{"in_progress", "completed", "terminated"}
var agentPrioritySummaryOrder = []string{"P0", "P1", "P2", "P3"}
var agentWorkItemSummaryStatusOrder = []string{"pending", "in_progress", "completed", "skipped"}
var agentBugSummaryStatusOrder = []string{
	types.BugStatusNew, types.BugStatusHandling, types.BugStatusResolved,
	types.BugStatusClosed, types.BugStatusReopened, types.BugStatusSuspended,
}
var agentBugSummarySeverityOrder = []string{
	types.BugSeverityBlocker, types.BugSeverityCritical, types.BugSeverityMajor,
	types.BugSeverityMinor, types.BugSeverityTrivial,
}

func agentPriorityLabel(value string) string {
	return strings.ToUpper(strings.TrimSpace(value))
}

// agentStatusPriorityCount 是"状态 × 优先级 → 条数"的一格，需求与工作项共用。
type agentStatusPriorityCount struct {
	Status   string
	Priority string
	Count    int
}

func agentRequirementListSummary(cells []agentStatusPriorityCount) *types.AgentListSummary {
	byStatus := map[string]int{}
	byPriority := map[string]int{}
	total := 0
	for _, cell := range cells {
		status := string(requirementStatusToLifecycle(strings.TrimSpace(cell.Status)))
		byStatus[status] += cell.Count
		byPriority[agentPriorityLabel(cell.Priority)] += cell.Count
		total += cell.Count
	}
	return &types.AgentListSummary{
		Total:      total,
		ByStatus:   agentCountBuckets(byStatus, agentRequirementSummaryStatusOrder, agentRequirementStatusLabel),
		ByPriority: agentCountBuckets(byPriority, agentPrioritySummaryOrder, agentPriorityLabel),
	}
}

func agentWorkItemListSummary(cells []agentStatusPriorityCount) *types.AgentListSummary {
	byStatus := map[string]int{}
	byPriority := map[string]int{}
	total := 0
	for _, cell := range cells {
		byStatus[strings.ToLower(strings.TrimSpace(cell.Status))] += cell.Count
		byPriority[agentPriorityLabel(cell.Priority)] += cell.Count
		total += cell.Count
	}
	return &types.AgentListSummary{
		Total:      total,
		ByStatus:   agentCountBuckets(byStatus, agentWorkItemSummaryStatusOrder, agentWorkItemStatusLabel),
		ByPriority: agentCountBuckets(byPriority, agentPrioritySummaryOrder, agentPriorityLabel),
	}
}

// agentBugStatusSeverityCount 是"状态 × 严重级别 → 条数"的一格。
type agentBugStatusSeverityCount struct {
	Status   string
	Severity string
	Count    int
}

func agentBugListSummary(cells []agentBugStatusSeverityCount) *types.AgentListSummary {
	byStatus := map[string]int{}
	bySeverity := map[string]int{}
	total, open := 0, 0
	for _, cell := range cells {
		status := strings.ToLower(strings.TrimSpace(cell.Status))
		byStatus[status] += cell.Count
		bySeverity[strings.ToLower(strings.TrimSpace(cell.Severity))] += cell.Count
		total += cell.Count
		if status != types.BugStatusClosed {
			open += cell.Count
		}
	}
	return &types.AgentListSummary{
		Total:      total,
		ByStatus:   agentCountBuckets(byStatus, agentBugSummaryStatusOrder, agentBugStatusLabel),
		BySeverity: agentCountBuckets(bySeverity, agentBugSummarySeverityOrder, agentBugSeverityLabel),
		OpenCount:  &open,
	}
}

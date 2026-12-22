package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/model"
)

// F28：批次汇总通知的清单是从审计里回捞的，回捞的过滤规则错一条，
// 用户收到的汇总就会漏条、串味或把重发算成双倍。这里逐条钉死。
func auditRow(context string) *model.AuditLogs {
	return &model.AuditLogs{Context: context}
}

func TestParseAgentBatchCreatedRows_只认同一意图的新建(t *testing.T) {
	rows := parseAgentBatchCreatedRows([]*model.AuditLogs{
		auditRow(`{"intent":"bug.create","result":{"id":"b1","bug_no":"BUG-1","title":"甲"}}`),
		// 同一张批次票下混进别的写动作，不能串进汇总清单。
		auditRow(`{"intent":"bug.update","result":{"id":"b9","bug_no":"BUG-9","title":"改的"}}`),
		auditRow(`{"intent":"requirement.create","result":{"id":"r1","requirement_no":"REQ-1","title":"需求"}}`),
		auditRow(`{"intent":"bug.create","result":{"id":"b2","bug_no":"BUG-2","title":"乙"}}`),
	}, "bug.create")

	if len(rows) != 2 {
		t.Fatalf("期望只留下 2 条 bug.create，实际 %d 条：%+v", len(rows), rows)
	}
	if rows[0].ID != "b1" || rows[0].No != "BUG-1" || rows[0].Title != "甲" {
		t.Fatalf("首条还原错了：%+v", rows[0])
	}
	if rows[1].ID != "b2" {
		t.Fatalf("次条还原错了：%+v", rows[1])
	}
}

func TestParseAgentBatchCreatedRows_跳过幂等重放(t *testing.T) {
	rows := parseAgentBatchCreatedRows([]*model.AuditLogs{
		auditRow(`{"intent":"bug.create","result":{"id":"b1","bug_no":"BUG-1","title":"甲"}}`),
		// F27 的幂等命中不是新建；算进来会把重发的批次报成双倍。
		auditRow(`{"intent":"bug.create","idempotentReplay":true,"result":{"id":"b1","bug_no":"BUG-1","title":"甲"}}`),
	}, "bug.create")

	if len(rows) != 1 {
		t.Fatalf("幂等重放应被跳过，实际留下 %d 条：%+v", len(rows), rows)
	}
}

func TestParseAgentBatchCreatedRows_按资源ID去重且丢弃脏行(t *testing.T) {
	rows := parseAgentBatchCreatedRows([]*model.AuditLogs{
		auditRow(`{"intent":"bug.create","result":{"id":"b1","bug_no":"BUG-1","title":"甲"}}`),
		auditRow(`{"intent":"bug.create","result":{"id":"b1","bug_no":"BUG-1","title":"甲"}}`),
		auditRow(`{"intent":"bug.create","result":{"id":"","bug_no":"","title":"没落库"}}`),
		auditRow(`不是 JSON`),
		nil,
	}, "bug.create")

	if len(rows) != 1 || rows[0].ID != "b1" {
		t.Fatalf("期望去重后只剩 b1，实际：%+v", rows)
	}
}

func TestParseAgentBatchCreatedRows_需求侧取需求单号(t *testing.T) {
	rows := parseAgentBatchCreatedRows([]*model.AuditLogs{
		auditRow(`{"intent":"requirement.create","result":{"id":"r1","requirement_no":"REQ-7","title":"需求甲"}}`),
	}, "requirement.create")

	if len(rows) != 1 || rows[0].No != "REQ-7" {
		t.Fatalf("需求单号应回落到 requirement_no，实际：%+v", rows)
	}
}

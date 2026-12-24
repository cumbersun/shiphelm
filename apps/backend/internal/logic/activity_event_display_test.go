package logic

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
)

func TestHistoricalNewRequirementActivityStatus(t *testing.T) {
	for _, old := range []string{"需求提出", "需求新建"} {
		if got := normalizeActivityRequirementStatus(old); got != "新建" {
			t.Fatalf("activity status %q => %q", old, got)
		}
	}
}

func TestEnrichActivityEventDetailBuildsPrioritySnapshots(t *testing.T) {
	detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_priority_changed", &ActivityEventDetailInput{
		Changes: []ActivityFieldChange{{Field: "priority", Label: "优先级", OldValue: "P2", NewValue: "P1"}},
	})
	if detail.Sentence == nil || detail.Sentence.Verb != "将优先级从" || detail.Sentence.Connector != "变更为" {
		t.Fatalf("sentence = %#v", detail.Sentence)
	}
	if detail.Changes[0].OldDisplay == nil || detail.Changes[0].OldDisplay.Display != "中 P2" {
		t.Fatalf("old display = %#v", detail.Changes[0].OldDisplay)
	}
	if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Display != "高 P1" || detail.Changes[0].NewDisplay.ColorToken != "--tag-priority-p1-fg" {
		t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
	}
	if got := renderActivitySummaryFromDetail("requirement", "requirement_priority_changed", detail); got != "将优先级从「中 P2」变更为「高 P1」" {
		t.Fatalf("summary = %q", got)
	}
}

func TestEnrichActivityEventDetailSnapshotsUsers(t *testing.T) {
	users := activityEventTestUsers{user: &model.Users{
		Id: "255a28d4-39ed-4f60-8abb-90ba3ff42552", Username: "Steve-Tools-FE-RDJ",
		AvatarURL: sql.NullString{String: "https://avatar", Valid: true},
	}}
	detail := enrichActivityEventDetail(context.Background(), users, "requirement", "requirement_owner_changed", &ActivityEventDetailInput{
		Changes: []ActivityFieldChange{{Field: "owner", Label: "创建人", OldValue: "255a28d4-39ed-4f60-8abb-90ba3ff42552", NewValue: "255a28d4-39ed-4f60-8abb-90ba3ff42552"}},
	})
	if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Type != ActivityDisplayTypeUser {
		t.Fatalf("user display = %#v", detail.Changes[0].NewDisplay)
	}
	if detail.Changes[0].NewDisplay.User == nil || detail.Changes[0].NewDisplay.User.Name != "Steve-Tools-FE-RDJ" {
		t.Fatalf("user snapshot = %#v", detail.Changes[0].NewDisplay.User)
	}
}

func TestEnrichActivityEventDetailSnapshotsCreatorLikeOwner(t *testing.T) {
	oldUser := &model.Users{Id: "11111111-1111-4111-8111-111111111111", Username: "Alen-QC"}
	newUser := &model.Users{Id: "22222222-2222-4222-8222-222222222222", Username: "Cassy-QC"}
	users := activityEventTestUsers{users: map[string]*model.Users{oldUser.Id: oldUser, newUser.Id: newUser}}
	detail := enrichActivityEventDetail(context.Background(), users, "requirement", "requirement_creator_changed", &ActivityEventDetailInput{
		Changes: []ActivityFieldChange{{Field: "creator", Label: "创建人", OldValue: oldUser.Id, NewValue: newUser.Id}},
	})
	if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceFromTo || detail.Sentence.Verb != "将创建人从" || detail.Sentence.Connector != "变更为" {
		t.Fatalf("sentence = %#v", detail.Sentence)
	}
	if detail.Changes[0].OldDisplay == nil || detail.Changes[0].OldDisplay.Type != ActivityDisplayTypeUser || detail.Changes[0].OldDisplay.User == nil || detail.Changes[0].OldDisplay.User.Name != "Alen-QC" {
		t.Fatalf("old display = %#v", detail.Changes[0].OldDisplay)
	}
	if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Type != ActivityDisplayTypeUser || detail.Changes[0].NewDisplay.User == nil || detail.Changes[0].NewDisplay.User.Name != "Cassy-QC" {
		t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
	}
	if got := renderActivitySummaryFromDetail("requirement", "requirement_creator_changed", detail); got != "将创建人从「Alen-QC」变更为「Cassy-QC」" {
		t.Fatalf("summary = %q", got)
	}
}

func TestEnrichActivityEventDetailPreservesIterationSnapshots(t *testing.T) {
	oldSnapshot := &ActivityDisplaySnapshot{Type: ActivityDisplayTypeIteration, Raw: "285ae23c-dc96-4789-bd04-76f17311e78f", Display: "2026Week41（3.30～4.3）", Icon: "iteration", StartAt: "2026-03-30", EndAt: "2026-04-03"}
	newSnapshot := &ActivityDisplaySnapshot{Type: ActivityDisplayTypeIteration, Raw: "eb17f92c-57ca-4a1c-95e4-f797309caa4a", Display: "2026Week222（8.12～8.14）", Icon: "iteration", StartAt: "2026-08-12", EndAt: "2026-08-14"}
	detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_iteration_changed", &ActivityEventDetailInput{
		Changes: []ActivityFieldChange{{
			Field: "iteration", Label: "所属迭代",
			OldValue: oldSnapshot.Raw, NewValue: newSnapshot.Raw,
			OldDisplay: oldSnapshot, NewDisplay: newSnapshot,
		}},
	})
	change := detail.Changes[0]
	if change.OldDisplay != oldSnapshot || change.NewDisplay != newSnapshot {
		t.Fatalf("iteration snapshots = %#v", change)
	}
	if got := renderActivitySummaryFromDetail("requirement", "requirement_iteration_changed", detail); got != "将所属迭代从「2026Week41（3.30～4.3）」调整为「2026Week222（8.12～8.14）」" {
		t.Fatalf("summary = %q", got)
	}
}

func TestEnrichRequirementAndTaskSystemLogTokens(t *testing.T) {
	t.Run("requirement status colors", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_status_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "需求设计", NewValue: "已完成"}},
		})
		if detail.Sentence == nil || detail.Sentence.Verb != "将需求状态从" || detail.Sentence.Connector != "变更为" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].OldDisplay == nil || detail.Changes[0].OldDisplay.Display != "设计中" || detail.Changes[0].OldDisplay.ColorToken != "--tag-status-success-fg" {
			t.Fatalf("old status = %#v", detail.Changes[0].OldDisplay)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Display != "已完成" || detail.Changes[0].NewDisplay.ColorToken != "--tag-status-muted-fg" {
			t.Fatalf("new status = %#v", detail.Changes[0].NewDisplay)
		}
	})
	t.Run("schedule verbs", func(t *testing.T) {
		start := enrichActivityEventDetail(context.Background(), nil, "task", "task_schedule_start_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "planned_start_at", Label: "计划开始时间", OldValue: "2026-07-20", NewValue: "2026-07-21"}},
		})
		if start.Sentence == nil || start.Sentence.Verb != "将计划时间从" || start.Sentence.Connector != "调整为" {
			t.Fatalf("start sentence = %#v", start.Sentence)
		}
		cleared := enrichActivityEventDetail(context.Background(), nil, "task", "task_schedule_start_cleared", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "planned_start_at", Label: "计划开始时间", OldValue: "2026-07-20", NewValue: nil}},
		})
		if cleared.Sentence == nil || cleared.Sentence.Verb != "清空了排期，原排期为" {
			t.Fatalf("clear sentence = %#v", cleared.Sentence)
		}
		if cleared.Changes[0].OldDisplay == nil || cleared.Changes[0].OldDisplay.Display != "2026/07/20" || cleared.Changes[0].OldDisplay.Icon != "calendar" {
			t.Fatalf("clear display = %#v", cleared.Changes[0].OldDisplay)
		}
		end := enrichActivityEventDetail(context.Background(), nil, "task", "task_schedule_end_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "planned_end_at", Label: "计划完成时间", OldValue: "2026-07-20", NewValue: "2026-07-21"}},
		})
		if end.Sentence == nil || end.Sentence.Verb != "将排期从" || end.Sentence.Connector != "调整为" {
			t.Fatalf("end sentence = %#v", end.Sentence)
		}
	})
	t.Run("first task schedule range set", func(t *testing.T) {
		detail := &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{
				{Field: "planned_start_at", Label: "计划开始时间", OldValue: nil, NewValue: "2026-08-20"},
				{Field: "planned_end_at", Label: "计划完成时间", OldValue: nil, NewValue: "2026-08-22"},
			},
		}
		enriched := enrichActivityEventDetail(context.Background(), nil, "task", "task_schedule_range_changed", detail)
		if enriched.Sentence == nil || enriched.Sentence.Template != ActivitySentenceSet || enriched.Sentence.Verb != "将任务排期设置为" {
			t.Fatalf("sentence = %#v", enriched.Sentence)
		}
		if got := renderActivitySummaryFromDetail("task", "task_schedule_range_changed", detail); got != "将任务排期设置为「2026/08/20 - 2026/08/22」" {
			t.Fatalf("summary = %q", got)
		}
	})
	t.Run("task status", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "task", "task_status_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "pending", NewValue: "in_progress"}},
		})
		if detail.Sentence == nil || detail.Sentence.Verb != "将任务状态从" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].OldDisplay == nil || detail.Changes[0].OldDisplay.Display != "待开始" || detail.Changes[0].OldDisplay.ColorToken != "--tag-status-warning-fg" {
			t.Fatalf("old status = %#v", detail.Changes[0].OldDisplay)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Display != "进行中" || detail.Changes[0].NewDisplay.ColorToken != "--tag-status-success-fg" {
			t.Fatalf("new status = %#v", detail.Changes[0].NewDisplay)
		}
	})
	t.Run("node completed uses node names in the requirement status from-to copy", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_node_completed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "技术方案", NewValue: "开发实现"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceFromTo || detail.Sentence.Verb != "将需求状态从" || detail.Sentence.Connector != "变更为" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].OldDisplay == nil || detail.Changes[0].OldDisplay.Type != ActivityDisplayTypeText || detail.Changes[0].OldDisplay.Display != "技术方案" {
			t.Fatalf("old display = %#v", detail.Changes[0].OldDisplay)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Display != "开发实现" {
			t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
		}
		if got := renderActivitySummaryFromDetail("requirement", "requirement_node_completed", detail); got != "将需求状态从「技术方案」变更为「开发实现」" {
			t.Fatalf("summary = %q", got)
		}
	})
	t.Run("node reopened uses from-to node titles", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_node_reopened", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "开发实现", NewValue: "技术方案"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceFromTo || detail.Sentence.Verb != "从" || detail.Sentence.Connector != "回滚到" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].OldDisplay == nil || detail.Changes[0].OldDisplay.Type != ActivityDisplayTypeText || detail.Changes[0].OldDisplay.Display != "开发实现" {
			t.Fatalf("old display = %#v", detail.Changes[0].OldDisplay)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Display != "技术方案" {
			t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
		}
		if got := renderActivitySummaryFromDetail("requirement", "requirement_node_reopened", detail); got != "从「开发实现」回滚到「技术方案」" {
			t.Fatalf("summary = %q", got)
		}
	})
	t.Run("legacy node reopened keeps single-title copy", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_node_reopened", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "node", Label: "节点", OldValue: "done", NewValue: "技术方案"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAction || detail.Sentence.Verb != "回滚了节点「技术方案」" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if got := renderActivitySummaryFromDetail("requirement", "requirement_node_reopened", detail); got != "回滚了节点「技术方案」" {
			t.Fatalf("summary = %q", got)
		}
	})
	t.Run("owner uses owner from-to copy", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_owner_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "owner", Label: "负责人", NewValue: "22222222-2222-4222-8222-222222222222"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceFromTo || detail.Sentence.Verb != "将负责人从" || detail.Sentence.Connector != "变更为" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
	})
	t.Run("member replacement uses from-to copy", func(t *testing.T) {
		oldUser := &model.Users{Id: "11111111-1111-4111-8111-111111111111", Username: "张三"}
		newUser := &model.Users{Id: "22222222-2222-4222-8222-222222222222", Username: "李四"}
		users := activityEventTestUsers{users: map[string]*model.Users{oldUser.Id: oldUser, newUser.Id: newUser}}
		detail := enrichActivityEventDetail(context.Background(), users, "requirement", "requirement_member_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "members", Label: "DEV", OldValue: oldUser.Id, NewValue: newUser.Id}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceFromTo || detail.Sentence.Verb != "从" || detail.Sentence.Connector != "变更为" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].Label != "DEV" {
			t.Fatalf("change label = %q, want DEV", detail.Changes[0].Label)
		}
		if got := renderActivitySummaryFromDetail("requirement", "requirement_member_changed", detail); got != "从「张三」变更为「李四」" {
			t.Fatalf("summary = %q", got)
		}
		hydrated := enrichActivityEventDetail(context.Background(), users, "requirement", "requirement_member_changed", &ActivityEventDetailInput{
			Sentence: &ActivityEventSentence{Template: ActivitySentenceFromTo, Verb: "将DEV从", Connector: "变更为"},
			Changes:  []ActivityFieldChange{{Field: "members", Label: "DEV", OldValue: oldUser.Id, NewValue: newUser.Id}},
		})
		if hydrated.Sentence == nil || hydrated.Sentence.Verb != "从" || hydrated.Sentence.Connector != "变更为" {
			t.Fatalf("hydrated sentence = %#v", hydrated.Sentence)
		}
	})
	t.Run("member added", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_member_added", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "members", Label: "PMO", NewValue: "user-1"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAppend || detail.Sentence.Verb != "将" || detail.Sentence.Connector != "添加为PMO" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Type != ActivityDisplayTypeUser {
			t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
		}
	})
	t.Run("role added", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_role_added", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "role", Label: "角色", NewValue: "UI", NewDisplay: &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Display: "UI角色"}}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAppend || detail.Sentence.Verb != "新增了" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if got := renderActivitySummaryFromDetail("requirement", "requirement_role_added", detail); got != "新增了UI角色" {
			t.Fatalf("summary = %q", got)
		}
	})
	t.Run("role removed", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_role_removed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "role", Label: "角色", NewValue: "UI", NewDisplay: &ActivityDisplaySnapshot{Type: ActivityDisplayTypeText, Display: "UI角色"}}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAppend || detail.Sentence.Verb != "移除了" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if got := renderActivitySummaryFromDetail("requirement", "requirement_role_removed", detail); got != "移除了UI角色" {
			t.Fatalf("summary = %q", got)
		}
	})
	t.Run("parent relation", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_parent_linked", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "requirement", Label: "父需求", NewValue: "原需求"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAppend || detail.Sentence.Verb != "关联了父需求" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
	})
	t.Run("artifact action", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_artifact_finalized", &ActivityEventDetailInput{
			Changes:      []ActivityFieldChange{{Field: "artifact", Label: "产物", NewValue: "动态区能力升级.md"}},
			DetailTarget: map[string]any{"nodeTitle": "技术方案", "taskTitle": "补齐埋点"},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAppend || detail.Sentence.Verb != "将技术方案(补齐埋点)产物定稿为" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Display != "动态区能力升级.md" {
			t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
		}
		if got := renderActivitySummaryFromDetail("requirement", "requirement_artifact_finalized", &ActivityEventDetailInput{
			Changes:      []ActivityFieldChange{{Field: "artifact", Label: "产物", NewValue: "动态区能力升级.md"}},
			DetailTarget: map[string]any{"nodeTitle": "技术方案", "taskTitle": "补齐埋点"},
		}); got != "将技术方案(补齐埋点)产物定稿为「动态区能力升级.md」" {
			t.Fatalf("summary = %q", got)
		}
	})
	t.Run("artifact action without scope keeps generic verb", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_artifact_finalized", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "artifact", Label: "产物", NewValue: "动态区能力升级.md"}},
		})
		if detail.Sentence == nil || detail.Sentence.Verb != "将产物定稿为" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
	})
	t.Run("artifact action hydrates legacy verb", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "requirement_artifact_finalized", &ActivityEventDetailInput{
			Sentence: &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "将动态区能力升级.md"},
			Changes:  []ActivityFieldChange{{Field: "artifact", Label: "产物", NewValue: "动态区能力升级.md"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAppend || detail.Sentence.Verb != "将产物定稿为" {
			t.Fatalf("hydrated sentence = %#v", detail.Sentence)
		}
	})
}

func TestRenderClearedTaskScheduleRangeSummary(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		changes []ActivityFieldChange
		want    string
	}{
		{
			name: "start and end dates",
			changes: []ActivityFieldChange{
				{Field: "planned_start_at", Label: "计划开始时间", OldValue: "2026-10-21"},
				{Field: "planned_end_at", Label: "计划完成时间", OldValue: "2026-10-27"},
			},
			want: "清空了排期，原排期为「2026/10/21 - 2026/10/27」",
		},
		{
			name: "end date only",
			changes: []ActivityFieldChange{
				{Field: "planned_start_at", Label: "计划开始时间"},
				{Field: "planned_end_at", Label: "计划完成时间", OldValue: "2026-10-20"},
			},
			want: "清空了排期，原排期为「2026/10/20」",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			detail := &ActivityEventDetailInput{Changes: testCase.changes}
			if got := renderActivitySummaryFromDetail("task", "task_schedule_range_cleared", detail); got != testCase.want {
				t.Fatalf("summary = %q, want %q", got, testCase.want)
			}
		})
	}
}

func TestRenderActivitySummaryOmitsActorName(t *testing.T) {
	got := renderActivitySummaryFromDetail("requirement", "requirement_created", nil)
	if got != "创建了该需求" {
		t.Fatalf("summary = %q", got)
	}
}

func TestEnrichActivityEventDetailBuildsBugSystemLogTokens(t *testing.T) {
	t.Run("severity", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_severity_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "severity", Label: "优先级", OldValue: "blocker", NewValue: "critical"}},
		})
		if detail.Sentence == nil || detail.Sentence.Verb != "将优先级从" || detail.Sentence.Connector != "变更为" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].OldDisplay == nil || detail.Changes[0].OldDisplay.Display != "致命 P0" || detail.Changes[0].OldDisplay.ColorToken != "--tag-priority-p0-fg" {
			t.Fatalf("old display = %#v", detail.Changes[0].OldDisplay)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Display != "严重 P1" {
			t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
		}
		ladder := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_severity_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "severity", Label: "优先级", OldValue: "major", NewValue: "trivial"}},
		})
		if ladder.Changes[0].OldDisplay == nil || ladder.Changes[0].OldDisplay.Display != "主要 P2" || ladder.Changes[0].OldDisplay.ColorToken != "--tag-priority-p2-fg" {
			t.Fatalf("p2 display = %#v", ladder.Changes[0].OldDisplay)
		}
		if ladder.Changes[0].NewDisplay == nil || ladder.Changes[0].NewDisplay.Display != "轻微 P4" || ladder.Changes[0].NewDisplay.ColorToken != "--tag-priority-p3-fg" {
			t.Fatalf("p4 display = %#v", ladder.Changes[0].NewDisplay)
		}
	})
	t.Run("reproducibility", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_reproducibility_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "reproducible", Label: "是否必现", OldValue: "consistent", NewValue: "occasional"}},
		})
		if detail.Sentence == nil || detail.Sentence.Verb != "将是否必现从" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].OldDisplay == nil || detail.Changes[0].OldDisplay.Display != "必现" || detail.Changes[0].OldDisplay.Icon != "success" {
			t.Fatalf("old display = %#v", detail.Changes[0].OldDisplay)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Display != "偶现" || detail.Changes[0].NewDisplay.Icon != "subtract" {
			t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
		}
	})
	t.Run("requirement link", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_requirement_linked", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "requirement", Label: "关联需求", NewValue: "前端实现"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAppend || detail.Sentence.Verb != "关联需求" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
		if detail.Changes[0].NewDisplay == nil || detail.Changes[0].NewDisplay.Icon != "rules" || detail.Changes[0].NewDisplay.Display != "前端实现" {
			t.Fatalf("new display = %#v", detail.Changes[0].NewDisplay)
		}
	})
	t.Run("assignee", func(t *testing.T) {
		detail := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_assignee_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "assignee", Label: "经办人", OldValue: "u1", NewValue: "u2"}},
		})
		if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceSet || detail.Sentence.Verb != "将BUG指派给" {
			t.Fatalf("sentence = %#v", detail.Sentence)
		}
	})
	t.Run("status and platform", func(t *testing.T) {
		status := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_status_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "new", NewValue: "handling"}},
		})
		if status.Sentence == nil || status.Sentence.Verb != "将BUG状态从" {
			t.Fatalf("status sentence = %#v", status.Sentence)
		}
		if status.Changes[0].OldDisplay == nil || status.Changes[0].OldDisplay.Display != "新建" || status.Changes[0].OldDisplay.ColorToken != "--tag-status-warning-fg" {
			t.Fatalf("old status = %#v", status.Changes[0].OldDisplay)
		}
		if status.Changes[0].NewDisplay == nil || status.Changes[0].NewDisplay.Display != "处理中" || status.Changes[0].NewDisplay.ColorToken != "--tag-status-success-fg" {
			t.Fatalf("new status = %#v", status.Changes[0].NewDisplay)
		}
		closed := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_status_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "resolved", NewValue: "closed"}},
		})
		if closed.Changes[0].OldDisplay == nil || closed.Changes[0].OldDisplay.Display != "已解决" || closed.Changes[0].OldDisplay.ColorToken != "--tag-status-muted-fg" {
			t.Fatalf("resolved status = %#v", closed.Changes[0].OldDisplay)
		}
		if closed.Changes[0].NewDisplay == nil || closed.Changes[0].NewDisplay.Display != "已关闭" || closed.Changes[0].NewDisplay.ColorToken != "--tag-status-muted-fg" {
			t.Fatalf("closed status = %#v", closed.Changes[0].NewDisplay)
		}
		reopened := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_status_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "closed", NewValue: "reopened"}},
		})
		if reopened.Changes[0].NewDisplay == nil || reopened.Changes[0].NewDisplay.Display != "重新打开" || reopened.Changes[0].NewDisplay.ColorToken != "--tag-status-warning-fg" {
			t.Fatalf("reopened status = %#v", reopened.Changes[0].NewDisplay)
		}
		suspended := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_status_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "status", Label: "状态", OldValue: "handling", NewValue: "suspended"}},
		})
		if suspended.Changes[0].NewDisplay == nil || suspended.Changes[0].NewDisplay.Display != "已挂起" || suspended.Changes[0].NewDisplay.ColorToken != "--tag-status-warning-fg" {
			t.Fatalf("suspended status = %#v", suspended.Changes[0].NewDisplay)
		}
		platform := enrichActivityEventDetail(context.Background(), nil, "bug", "bug_platform_changed", &ActivityEventDetailInput{
			Changes: []ActivityFieldChange{{Field: "client_type", Label: "所属端", OldValue: "flutter", NewValue: "ios"}},
		})
		if platform.Sentence == nil || platform.Sentence.Verb != "将所属端从" {
			t.Fatalf("platform sentence = %#v", platform.Sentence)
		}
		if platform.Changes[0].OldDisplay == nil || platform.Changes[0].OldDisplay.Display != "Flutter" || platform.Changes[0].OldDisplay.Icon != "phone" {
			t.Fatalf("old platform = %#v", platform.Changes[0].OldDisplay)
		}
	})
}

func TestNimbusReleaseActivitySentenceUsesDesignedCopy(t *testing.T) {
	target := map[string]any{
		"ticketNo":      "40154",
		"workItemTitle": "灰度发布-待回调",
	}
	tests := []struct {
		eventType string
		status    string
		wantVerb  string
	}{
		{eventType: "nimbus_release_submitted", status: "SUBMITTED", wantVerb: "创建了云枢发布单「40154」并提交审批，关联发布任务「灰度发布-待回调」开始执行"},
		{eventType: "nimbus_release_approved", status: "APPROVED", wantVerb: "云枢发布单「40154」审批通过，等待发布执行"},
		{eventType: "nimbus_release_published", status: "PUBLISHED", wantVerb: "云枢发布单「40154」发布成功，关联发布任务「灰度发布-待回调」已完成"},
		{eventType: "nimbus_release_failed", status: "FAILED", wantVerb: "云枢发布单「40154」发布失败，关联发布任务「灰度发布-待回调」未完成"},
		{eventType: "nimbus_release_cancelled", status: "CANCELLED", wantVerb: "云枢发布单「40154」已取消"},
	}
	for _, tt := range tests {
		t.Run(tt.eventType, func(t *testing.T) {
			detail := enrichActivityEventDetail(context.Background(), nil, "requirement", tt.eventType, &ActivityEventDetailInput{
				Changes:      []ActivityFieldChange{{Field: "nimbus_release_status", Label: "云枢发布状态", NewValue: tt.status}},
				DetailTarget: target,
			})
			if detail.Sentence == nil || detail.Sentence.Template != ActivitySentenceAction || detail.Sentence.Verb != tt.wantVerb {
				t.Fatalf("sentence = %#v", detail.Sentence)
			}
		})
	}
}

func TestNimbusReleaseActivitySentenceLinksUseNacosBase(t *testing.T) {
	target := map[string]any{
		"ticketNo":      "40154",
		"workItemTitle": "灰度发布-待回调",
		"appName":       "gate-aicp",
		"appId":         int64(13155),
	}
	const base = "https://nimbus.fulltrust.link/"
	orderLink := "[40154](https://nimbus.fulltrust.link/approvals/deploy/40154)"
	appLink := "[gate-aicp](https://nimbus.fulltrust.link/applications/13155)"
	tests := []struct {
		eventType string
		wantVerb  string
	}{
		{eventType: "nimbus_release_submitted", wantVerb: "创建了云枢发布单「" + orderLink + "」并提交审批，关联发布任务「灰度发布-待回调」开始执行"},
		{eventType: "nimbus_release_approved", wantVerb: "云枢发布单「40154」审批通过，请前往应用「" + appLink + "」部署"},
		{eventType: "nimbus_release_published", wantVerb: "云枢发布单「40154」在应用「" + appLink + "」发布成功，关联发布任务「灰度发布-待回调」已完成"},
		{eventType: "nimbus_release_failed", wantVerb: "云枢发布单「40154」在应用「" + appLink + "」发布失败，关联发布任务「灰度发布-待回调」未完成"},
		{eventType: "nimbus_release_cancelled", wantVerb: "云枢发布单「40154」在应用「" + appLink + "」已取消"},
	}
	for _, tt := range tests {
		t.Run(tt.eventType, func(t *testing.T) {
			got := nimbusReleaseActivityVerb(tt.eventType, &ActivityEventDetailInput{DetailTarget: target}, base)
			if got != tt.wantVerb {
				t.Fatalf("verb = %q", got)
			}
			summary := renderActivitySummaryFromDetail("requirement", tt.eventType, &ActivityEventDetailInput{
				Sentence:     &ActivityEventSentence{Template: ActivitySentenceAction, Verb: got},
				DetailTarget: target,
			})
			if strings.Contains(summary, "](") || !strings.Contains(summary, "40154") {
				t.Fatalf("summary = %q", summary)
			}
		})
	}
}

func TestActivityTimelineKeepsNimbusReleaseLinksAfterViewerFilter(t *testing.T) {
	target := map[string]any{"ticketNo": "1339", "workItemTitle": "gg", "appName": "go-cicd-process-demo", "appId": int64(20303)}
	logic := &ActivityLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{Config: config.Config{
		NimbusIntegration: config.NimbusIntegrationConf{BaseURL: "https://nimbus.fulltrust.link/"},
	}}}
	events := logic.filterAndHydrateEvents([]activityEventDocument{
		{
			ObjectType: "requirement", EventType: "nimbus_release_submitted",
			Detail: &ActivityEventDetailInput{
				Sentence:     &ActivityEventSentence{Template: ActivitySentenceAction, Verb: "stored"},
				DetailTarget: target,
			},
		},
		{
			ObjectType: "requirement", EventType: "nimbus_release_published",
			Detail: &ActivityEventDetailInput{DetailTarget: target},
		},
	})
	want := []string{
		"创建了云枢发布单「[1339](https://nimbus.fulltrust.link/approvals/deploy/1339)」并提交审批，关联发布任务「gg」开始执行",
		"云枢发布单「1339」在应用「[go-cicd-process-demo](https://nimbus.fulltrust.link/applications/20303)」发布成功，关联发布任务「gg」已完成",
	}
	if len(events) != len(want) {
		t.Fatalf("events = %d", len(events))
	}
	for i, event := range events {
		if event.Detail == nil || event.Detail.Sentence == nil || event.Detail.Sentence.Verb != want[i] {
			t.Fatalf("event %d sentence = %#v", i, event.Detail)
		}
		if strings.Contains(event.Summary, "](") {
			t.Fatalf("event %d summary = %q", i, event.Summary)
		}
	}
}

func TestNimbusReleaseActivityKeepsTaskStatusErrorWithoutCompletingTask(t *testing.T) {
	target := map[string]any{
		"ticketNo":        "1357",
		"workItemTitle":   "PD验收",
		"appName":         "go-cicd-process-demo",
		"appId":           int64(20303),
		"taskStatusError": "当前验收节点缺失验收报告",
	}
	got := nimbusReleaseActivityVerb("nimbus_release_published", &ActivityEventDetailInput{DetailTarget: target}, "https://nimbus.fulltrust.link/")
	want := "云枢发布单「1357」在应用「[go-cicd-process-demo](https://nimbus.fulltrust.link/applications/20303)」发布成功，关联发布任务「PD验收」未更新：当前验收节点缺失验收报告"
	if got != want {
		t.Fatalf("verb = %q", got)
	}
	if strings.Contains(got, "已完成") {
		t.Fatal("task must stay unchanged when the acceptance report is missing")
	}
}

func TestNimbusReleaseActivitySentenceOmitsApplicationLinkWithoutAppID(t *testing.T) {
	got := nimbusReleaseActivityVerb("nimbus_release_published", &ActivityEventDetailInput{
		DetailTarget: map[string]any{"ticketNo": "40154", "appName": "gate-aicp"},
	}, "https://nimbus.fulltrust.link/")
	want := "云枢发布单「40154」发布成功"
	if got != want {
		t.Fatalf("verb = %q", got)
	}
}

func TestNimbusReleaseActivitySentenceFallsBackToReleaseOrderID(t *testing.T) {
	detail := enrichActivityEventDetail(context.Background(), nil, "requirement", "nimbus_release_submitted", &ActivityEventDetailInput{
		DetailTarget: map[string]any{"ticketNo": "40154"},
	})
	want := "创建了云枢发布单「40154」并提交审批"
	if detail.Sentence == nil || detail.Sentence.Verb != want {
		t.Fatalf("sentence = %#v", detail.Sentence)
	}
}

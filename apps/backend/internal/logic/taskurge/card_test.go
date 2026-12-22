package taskurge

import "testing"
import "time"
import "strings"

func TestTaskPageURLOpensTaskDetailAndFocusesNode(t *testing.T) {
	open := TaskPageURL("https://codrive.example.com/", "req/1", "space 1", "work 1", "research_1", "urge 1", "open")
	if strings.Contains(open, "requirements-v2") || strings.Contains(open, "requirements_system_mine_created") {
		t.Fatalf("list drawer url: %s", open)
	}
	if !strings.HasPrefix(open, "https://codrive.example.com/project-space/requirements/req%2F1/work-items/work%201?") {
		t.Fatalf("open url %s", open)
	}
	for _, part := range []string{"spaceId=space+1", "cardId=research_1", "urge=urge+1"} {
		if !strings.Contains(open, part) {
			t.Fatalf("missing %s in %s", part, open)
		}
	}
	if strings.Contains(open, "intent=") {
		t.Fatalf("task detail should not carry intent: %s", open)
	}
	complete := TaskPageURL("https://codrive.example.com/", "req/1", "space 1", "work 1", "research_1", "urge 1", "complete")
	if !strings.HasPrefix(complete, "https://codrive.example.com/project-space/requirements/req%2F1?") || strings.Contains(complete, "/work-items/") {
		t.Fatalf("complete url %s", complete)
	}
	for _, part := range []string{"spaceId=space+1", "cardId=research_1", "workItemId=work+1", "urge=urge+1", "intent=complete"} {
		if !strings.Contains(complete, part) {
			t.Fatalf("missing %s in %s", part, complete)
		}
	}
	if TaskPageURL("https://codrive.example.com", "req", "space", "work", "research_1", "urge", "other") != "" {
		t.Fatal("unknown intent should be empty")
	}
}

func TestBuildCardOverdueAndUnscheduled(t *testing.T) {
	now := time.Date(2026, 11, 11, 2, 0, 0, 0, time.UTC)
	due := time.Date(2026, 11, 9, 16, 0, 0, 0, time.UTC)
	card, err := BuildCard(CardInput{
		OperatorName: "Ada", TaskTitle: "写方案", RequirementNo: "REQ-1", RequirementTitle: "钱包收益",
		PlannedEndAt: &due, OpenURL: "https://codrive.example.com/open", CompleteURL: "https://codrive.example.com/complete", Now: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"🔔 任务催办", "GateCodrive · #REQ-1", "Ada 催你尽快完成任务", "[写方案](https://codrive.example.com/open)", "钱包收益", "已逾期 1 天", "完成任务", "https://codrive.example.com/complete", `"template":"orange"`} {
		if !strings.Contains(card, part) {
			t.Fatalf("missing %s in %s", part, card)
		}
	}
	unscheduled, err := BuildCard(CardInput{OperatorName: "Ada", TaskTitle: "写方案", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(unscheduled, "未排期") || strings.Contains(unscheduled, `"content":"完成任务"`) {
		t.Fatalf("unscheduled card: %s", unscheduled)
	}
}

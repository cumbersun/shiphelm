package logic

import (
	"strings"
	"testing"
	"time"
)

func TestDailyPromptCarriesVerifiedGroupScope(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, time.FixedZone("UTC+08:00", 8*3600))
	for _, scope := range []string{"auto_requirement", "other_binding", "unbound"} {
		prompt, err := BuildAbeeDailySummaryPrompt(AbeeDailySummaryInput{
			Environment: "test", ChatID: "oc_group", LocalDate: "2026-10-10",
			WindowStart: start, WindowEnd: start.Add(24 * time.Hour), GroupScope: scope,
		})
		if err != nil || !strings.Contains(prompt, `"group_scope":"`+scope+`"`) {
			t.Fatalf("scope=%s err=%v prompt=%s", scope, err, prompt)
		}
	}
}

func TestDailyPromptUsesUniqueGroupRequirementAsDefaultContext(t *testing.T) {
	start := time.Date(2026, 10, 12, 11, 10, 0, 0, time.FixedZone("UTC+08:00", 8*3600))
	input := AbeeDailySummaryInput{
		Environment: "test", ChatID: "oc_group", LocalDate: "2026-10-12",
		WindowStart: start, WindowEnd: start.Add(5 * time.Minute), GroupScope: "auto_requirement",
		GroupRequirement:    &AbeeDailyGroupRequirement{ID: "req-1", No: "REQ-5237", Title: "群聊日报总结", URL: "https://gate-codriver-test.gatexsecurity.com/project-space/requirements-v2?spaceId=space-1&requirementId=req-1"},
		trustedObjectOrigin: "https://gate-codriver-test.gatexsecurity.com/",
	}
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil || !strings.Contains(prompt, `"group_requirement":{`) || !strings.Contains(prompt, `"no":"REQ-5237"`) || !strings.Contains(prompt, `"title":"群聊日报总结"`) || !strings.Contains(prompt, `requirementId=req-1`) {
		t.Fatalf("unique group requirement missing: err=%v prompt=%s", err, prompt)
	}
	input.GroupScope = "other_binding"
	if _, err := BuildAbeeDailySummaryPrompt(input); err == nil {
		t.Fatal("non-auto group must not claim a default requirement")
	}
}

func TestDailyPromptCarriesVerifiedManualRequirementWithoutCallingItAuto(t *testing.T) {
	start := time.Date(2026, 10, 30, 1, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_manual", LocalDate: "2026-10-30", WindowStart: start, WindowEnd: start.Add(10 * time.Minute), GroupScope: "manual_requirement", GroupRequirement: &AbeeDailyGroupRequirement{ID: "req-manual", Title: "手绑需求"}}
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil || !strings.Contains(prompt, `"group_scope":"manual_requirement"`) || !strings.Contains(prompt, `"title":"手绑需求"`) {
		t.Fatalf("verified manual group context unavailable: %v", err)
	}
}

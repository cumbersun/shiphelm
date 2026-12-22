package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

func TestDailyObjectTitleRequiresExactSuccessfulGet(t *testing.T) {
	good := map[string]any{"ok": true, "status": "succeeded", "error": nil, "result": map[string]any{"requirement": map[string]any{"id": "other-id", "title": "abee 对话需求方案设计001", "status": "in_progress"}}}
	for _, tc := range []struct{ name, tool, id, want string }{
		{"exact", "mcp__codriver_agent_mcp__codrive_requirement_context", "other-id", "abee 对话需求方案设计001"},
		{"wrong object", "mcp__codriver_agent_mcp__codrive_requirement_context", "group-id", ""},
		{"search is not title evidence", "mcp__codriver_agent_mcp__codrive_requirement_search", "other-id", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := abeeDailyVerifiedObjectTitle(tc.tool, good, "requirement", tc.id); got != tc.want {
				t.Fatalf("got %q want %q", got, tc.want)
			}
		})
	}
}
func TestDailyFactsCrossRequirementUsesReadableName(t *testing.T) {
	const id = "24a30f40-797b-49f3-a59f-eb4737d562fe"
	input := dailyFactsInput()
	input.Environment = "test"
	input.LocalDate = "2026-10-21"
	input.trustedObjectOrigin = "https://codrive.example"
	input.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "other-reference", URL: "https://codrive.example/project-space/requirements/" + id}}
	input.CodriveChecks = []AbeeDailyCodriveCheck{{SourceMessageID: "om_sync", Reference: "other-reference", ObjectType: "requirement", ObjectID: id, ObjectTitle: "abee 对话需求方案设计001", Status: "verified"}}
	f := dailyFact("release", "important_change", "24a30f40 不与本次发布一起。")
	f.Reference = "other-reference"
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), input, nil); err == nil {
		t.Fatal("internal object ID leaked into visible conclusion")
	}
	f.Conclusion = "对话方案设计001不与本次发布一起。"
	result, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), input, nil)
	if err != nil || !strings.Contains(result.CardBody, "对话方案设计001") || !strings.Contains(result.CardBody, "]("+input.VerifiedReferences[0].URL+")") {
		t.Fatalf("readable name or own link lost: %s %v", result.CardBody, err)
	}
	if len(result.displayFacts) != 1 || result.displayFacts[0].ObjectID != id || result.displayFacts[0].ObjectType != "requirement" {
		t.Fatal("verified typed identity not passed to publication")
	}
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil || !strings.Contains(prompt, "abee 对话需求方案设计001") || !strings.Contains(prompt, "内部 object_id") {
		t.Fatalf("readable-name contract missing: %v", err)
	}
	other := input.CodriveChecks[0]
	other.ObjectID = "11111111-1111-4111-8111-111111111111"
	input.CodriveChecks = append(input.CodriveChecks, other)
	if _, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{f}), input, nil); err == nil {
		t.Fatal("ambiguous typed objects silently selected")
	}
}

func TestDailyCrossObjectStatusRowRetainsExactTitleAndLink(t *testing.T) {
	const id = "24a30f40-797b-49f3-a59f-eb4737d562fe"
	const link = "https://codrive.example/project-space/requirements/" + id
	now := time.Date(2026, 10, 29, 11, 0, 0, 0, abeeDailyZone)
	base, err := newAbeeDailyFactsCard(repo.AbeeDailySummaryJob{LocalDate: now, WindowStart: now, WindowEnd: now.Add(10 * time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	fact := repo.AbeeDailyObjectFact{AbeeDailyObjectReference: repo.AbeeDailyObjectReference{ObjectID: id, ObjectType: "requirement", ObjectTitle: "对话方案设计001", Reference: link}, Outcome: "verified", Status: "IN_PROGRESS", CheckedAt: now}
	fact.BusinessStateChanged = true // This test exercises a standalone business transition.
	raw, err := composeAbeeDailyFactsCard(base, nil, nil, nil, []repo.AbeeDailyObjectFact{fact})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if json.Unmarshal(raw, &card) != nil {
		t.Fatal("invalid card")
	}
	body := card.Elements[0].Text.Content
	if !strings.Contains(body, "[对话方案设计001]("+link+")") || strings.Contains(body, "该需求") {
		t.Fatalf("status row lost exact object identity: %s", body)
	}
}

package logic

import (
	"context"
	"strings"
	"testing"
)

func TestDailyGenerationAndEditorDistinguishLinksFromStateChecks(t *testing.T) {
	in := dailyFactsInput()
	in.Environment = "test"
	in.LocalDate = "2026-10-21"
	in.GroupScope = "auto_requirement"
	in.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_sync", Reference: "REQ-123"}}
	for _, verified := range []bool{false, true} {
		in.CodriveChecks = nil
		if verified {
			in.CodriveChecks = []AbeeDailyCodriveCheck{{SourceMessageID: "om_sync", Reference: "REQ-123", Status: "verified", ObjectStatus: "进行中", LinkAvailable: true}}
		}
		prompt, err := BuildAbeeDailySummaryPrompt(in)
		if err != nil {
			t.Fatal(err)
		}
		draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
		if err != nil {
			t.Fatal(err)
		}
		f := &dailyEditorFake{reply: `{"verdict":"approve","issues":[]}`}
		_, err = ReviewAbeeDailySummary(context.Background(), f, in, draft)
		if err != nil {
			t.Fatal(err)
		}
		for _, actual := range []string{prompt, f.input.Prompt} {
			missing := strings.Contains(actual, "本轮未提供 Codrive 当前状态或排期核实回执")
			if missing == verified {
				t.Fatalf("link/state verification boundary missing: verified=%v", verified)
			}
			if !strings.Contains(actual, "对象链接不代表状态或排期已经核实") {
				t.Fatal("resolved link incorrectly implies current status")
			}
		}
	}
}

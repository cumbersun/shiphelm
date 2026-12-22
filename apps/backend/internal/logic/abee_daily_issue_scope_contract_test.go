package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

type dailyScopeChoosingEditor struct {
	inputs []larkabee.AskInput
}

func (f *dailyScopeChoosingEditor) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	reply, err := f.Ask(ctx, in)
	return reply, []map[string]any{{"type": "ai", "content": reply}}, err
}

func (f *dailyScopeChoosingEditor) Ask(_ context.Context, in larkabee.AskInput) (string, error) {
	f.inputs = append(f.inputs, in)
	var payload struct {
		Evidence struct {
			Scopes struct {
				Publication []string `json:"publication_source_message_ids"`
				Issues      []string `json:"issue_source_message_ids"`
			} `json:"review_source_scopes"`
		} `json:"evidence"`
	}
	_ = json.NewDecoder(strings.NewReader(strings.SplitN(in.Prompt, "EVIDENCE_AND_DRAFT=", 2)[1])).Decode(&payload)
	// The dependency chooses a source from the explicit input contract instead
	// of confusing a historical baseline ID with this window's source.
	id := "om_previous"
	if len(payload.Evidence.Scopes.Publication) > 0 {
		id = payload.Evidence.Scopes.Publication[0]
	}
	reply, _ := json.Marshal(map[string]any{"verdict": "skip", "decision": "skip", "markdown": "", "issues": []AbeeDailyReviewIssue{{Code: "duplicate_state", SourceMessageIDs: []string{id}, Reason: "本窗只是旧状态再次同步，没有新增行动。"}}})
	return dailyAuditReceiptForTest(in, string(reply)), nil
}

func TestDailyEditorExplicitSourceScopesAvoidHistoricalIDProtocolRetry(t *testing.T) {
	in := dailyEditorInput()
	in.PreviousItems = []AbeeDailySummaryItem{{Key: "old", Title: "旧状态", Summary: "历史已交接", SourceMessageIDs: []string{"om_previous"}}}
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	fake := &dailyScopeChoosingEditor{}
	got, err := ReviewAbeeDailySummary(context.Background(), fake, in, draft)
	if err != nil || got.Review == nil || got.Review.Status == "unavailable" || got.Outcome != "no_change" || len(fake.inputs) != 2 || got.Review.AuditStatus != "skip" {
		t.Fatalf("explicit source-scoped skip did not complete separate edit/audit: review=%+v outcome=%s calls=%d err=%v", got.Review, got.Outcome, len(fake.inputs), err)
	}
	for _, ask := range fake.inputs {
		var payload struct {
			Evidence struct {
				Scopes struct {
					Publication []string `json:"publication_source_message_ids"`
					Issues      []string `json:"issue_source_message_ids"`
				} `json:"review_source_scopes"`
			} `json:"evidence"`
		}
		_ = json.NewDecoder(strings.NewReader(strings.SplitN(ask.Prompt, "EVIDENCE_AND_DRAFT=", 2)[1])).Decode(&payload)
		if strings.Join(payload.Evidence.Scopes.Publication, ",") != "om_sync" || strings.Join(payload.Evidence.Scopes.Issues, ",") != "om_sync" {
			t.Fatalf("historical baseline was promoted into permitted source scope: %+v", payload.Evidence.Scopes)
		}
	}
}

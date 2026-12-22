package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

func TestAbeeDailyRetryCarriesRejectedDraftAndSourceConstraint(t *testing.T) {
	in := dailyFactsInput()
	in.Environment, in.LocalDate = "test", "2026-10-21"
	bad := dailyFact("scope", "important_change", "本期仅黄金，其他品种后续处理。")
	bad.SourceMessageIDs = append(bad.SourceMessageIDs, "om_mistyped")
	good := bad
	good.SourceMessageIDs = []string{"om_sync"}
	snapshot := func(f abeeDailyFact) []map[string]any {
		var args map[string]any
		_ = json.Unmarshal([]byte(dailyFactsReply([]abeeDailyFact{f})), &args)
		return []map[string]any{
			{"type": "ai", "tool_calls": []any{map[string]any{"id": "submit", "name": abeeDailySubmitToolName, "args": args}}},
			{"type": "tool", "tool_call_id": "submit", "content": `{"ok":true,"status":"succeeded","result":{"accepted":true},"error":null}`},
		}
	}
	for _, repair := range []bool{true, false} {
		calls := 0
		asker := dailyDeliveryAskerFunc(func(_ context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
			calls++
			if calls == 2 && repair && strings.Contains(input.Prompt, `"constraint":"source_message_ids_unavailable"`) && strings.Contains(input.Prompt, `"rejected_submission"`) && strings.Contains(input.Prompt, "om_mistyped") {
				return "", snapshot(good), nil
			}
			return "", snapshot(bad), nil
		})
		got, err := GenerateAbeeDailySummary(context.Background(), asker, in)
		if calls != 2 || (repair && (err != nil || got.Outcome != "changes")) || (!repair && err == nil) {
			t.Fatalf("repair=%t calls=%d outcome=%s err=%v", repair, calls, got.Outcome, err)
		}
	}
}

func TestAbeeDailyRetryDoesNotCarryToolMetadataOrRawError(t *testing.T) {
	const privateMarker = "private-upstream-token"
	feedback := abeeDailyRetryFeedback(`{"decision":"skip","markdown":"","authorization":"`+privateMarker+`"}`, errors.New(privateMarker))
	if strings.Contains(feedback, privateMarker) || strings.Contains(feedback, "authorization") {
		t.Fatal("retry leaked tool metadata or arbitrary upstream error")
	}
	if !strings.Contains(feedback, `"decision":"skip"`) {
		t.Fatal("retry lost the rejected business payload")
	}
}

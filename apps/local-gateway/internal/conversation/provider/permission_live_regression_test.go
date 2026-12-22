package provider

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

func TestCodexInterruptedTurnIsCancellation(t *testing.T) {
	var result RunResult
	var last, final string
	_, terminal, err := handleCodexNotification(context.Background(), &collectingSink{}, &processState{turnID: "turn"}, "turn/completed", map[string]any{"turn": map[string]any{"status": "interrupted"}}, &result, &last, &final)
	if err != nil || !terminal || !errors.Is(result.Err, context.Canceled) {
		t.Fatalf("terminal=%v result=%+v err=%v", terminal, result, err)
	}
}

func TestCodexAutoReviewPreservesDecisionAndScope(t *testing.T) {
	for _, status := range []string{"approved", "denied", "timedOut", "aborted"} {
		t.Run(status, func(t *testing.T) {
			sink := &collectingSink{}
			var result RunResult
			var last, final string
			params := map[string]any{"reviewId": "review", "targetItemId": "cmd", "review": map[string]any{"status": status, "riskLevel": "low", "rationale": "bounded test operation"}, "action": map[string]any{"type": "command", "command": "printf test", "cwd": "/fixture"}, "decisionSource": "agent"}
			known, terminal, err := handleCodexNotification(context.Background(), sink, &processState{turnID: "turn"}, "item/autoApprovalReview/completed", params, &result, &last, &final)
			if err != nil || !known || terminal || len(sink.events) != 1 {
				t.Fatalf("known=%v terminal=%v events=%v err=%v", known, terminal, sink.events, err)
			}
			var data map[string]any
			json.Unmarshal(sink.events[0].Data, &data)
			if sink.events[0].Name != "approval.auto_review.completed" || data["review"].(map[string]any)["status"] != status || data["targetItemId"] != "cmd" {
				t.Fatalf("lost decision: %s", sink.events[0].Data)
			}
		})
	}
}

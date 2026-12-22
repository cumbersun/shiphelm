package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

func TestTodoExistingTaskSupplementRequiresExactReceiptAndIndependentAudit(t *testing.T) {
	start, end := todoEvidenceWindow()
	old := todoEvidenceMessage("om_original", "我负责约一场R1103-U核对会")
	old.CreateTime = "1792375100000"
	now := todoEvidenceMessage("om_update", "刚才那场R1103-U核对会，参会人补上Jory")
	ev, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{now}, ContextMessages: []larkopenapi.ChatMessage{old}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	id := "11111111-1111-4111-8111-111111111111"
	ev.priorSubmittedActions = []repo.AbeeTodoSubmittedAction{{ItemID: id, SourceMessageID: "om_original", SourceVersion: ev.ContextSources[0].Version, AssigneeOpenID: old.Sender.ID, LocalStatus: "CREATED"}}
	update := map[string]string{"update_handle": "u1", "source_handle": "om_update", "quote": "刚才那场R1103-U核对会，参会人补上Jory", "target_item_id": id, "target_source_handle": "om_original"}
	proposal := map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_update", "status": "none"}}, "candidates": []any{}, "task_updates": []any{update}}
	raw, _ := json.Marshal(proposal)
	ex, err := ValidateAbeeTodoExtraction(ev, raw)
	if err != nil {
		t.Fatal(err)
	}
	verdict := map[string]string{"update_handle": "u1", "decision": "accept", "reason": "同一核对会且原委派人明确补充", "quote": update["quote"], "target_item_id": id, "target_source_handle": "om_original"}
	audit := map[string]any{"schema_version": "1", "coverage": []map[string]string{{"source_handle": "om_update", "status": "checked"}}, "verdicts": []any{}, "task_update_verdicts": []any{verdict}}
	raw, _ = json.Marshal(audit)
	review, err := ValidateAbeeTodoReview(ev, ex, raw)
	if err != nil {
		t.Fatal(err)
	}
	review.ResultDigest = strings.Repeat("a", 64)
	review.RecognizedAt = end.Add(time.Minute)
	if !review.Ready || len(review.Accepted) != 0 {
		t.Fatal("supplement became a new Task")
	}
	for _, variant := range []string{"missing_receipt", "stale_receipt", "unknown_author", "forwarded_source", "foreign_source", "read_only", "unavailable_target", "ungrounded_quote"} {
		t.Run(variant, func(t *testing.T) {
			clone := ev
			clone.Sources = append([]AbeeTodoEvidenceSource(nil), ev.Sources...)
			clone.priorSubmittedActions = append([]repo.AbeeTodoSubmittedAction(nil), ev.priorSubmittedActions...)
			updates := append([]AbeeTodoTaskUpdate(nil), ex.TaskUpdates...)
			switch variant {
			case "missing_receipt":
				clone.priorSubmittedActions = nil
			case "stale_receipt":
				clone.priorSubmittedActions[0].SourceVersion = "obsolete"
			case "unknown_author":
				clone.Sources[0].SenderOpenID = "ou_stranger"
			case "forwarded_source":
				clone.Sources[0].UpperMessageID = "om_forwarded"
			case "foreign_source":
				clone.Sources[0].FromOtherChat = true
			case "read_only":
				clone.ReadOnlySourceHandles = []string{"om_update"}
			case "unavailable_target":
				clone.UnavailableSources = map[string]string{"om_original": "unavailable"}
			case "ungrounded_quote":
				updates[0].Quote = "随意添加未经原文支持的参会人"
			}
			if err := validateAbeeTodoTaskUpdates(clone, updates); err == nil {
				t.Fatal("unsafe target or source accepted")
			}
		})
	}
	// A missing or different audited target must never write the guessed Task.
	verdict["target_item_id"] = "22222222-2222-4222-8222-222222222222"
	raw, _ = json.Marshal(audit)
	if _, err := ValidateAbeeTodoReview(ev, ex, raw); err == nil {
		t.Fatal("independent target disagreement accepted")
	}
}

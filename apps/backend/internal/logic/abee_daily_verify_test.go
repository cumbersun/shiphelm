package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type dailyVerifyAskerFunc func(context.Context, larkabee.AskInput) (string, error)

func (f dailyVerifyAskerFunc) Ask(ctx context.Context, input larkabee.AskInput) (string, error) {
	return f(ctx, input)
}

func (f dailyVerifyAskerFunc) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	reply, err := f(ctx, input)
	return reply, []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-5237"}}}},
		{"type": "tool", "tool_call_id": "call-1", "content": `{"id":"req-uuid"}`},
	}, err
}

type dailyVerifyResolverFunc func(context.Context, string) (larkabee.UserIdentity, error)

func (f dailyVerifyResolverFunc) Resolve(ctx context.Context, larkID string) (larkabee.UserIdentity, error) {
	return f(ctx, larkID)
}

func dailyVerifyIdentity(larkID string) (larkabee.UserIdentity, error) {
	if larkID != "ou_a" {
		return larkabee.UserIdentity{}, larkabee.ErrLarkUserNotMapped
	}
	return larkabee.UserIdentity{UserID: "user-a", UserKey: "author-a"}, nil
}

func TestVerifyAbeeDailyAuthorRefsKeepsAuthorSessionAndSources(t *testing.T) {
	input := AbeeDailyVerifyInput{
		AuthorLarkID: "ou_a",
		References:   []AbeeDailyReference{{SourceMessageID: "om_a", Reference: "REQ-5237"}},
		Messages:     []larkopenapi.ChatMessage{dailyVerifyMessage("om_a", "ou_a"), dailyVerifyMessage("om_b", "ou_b")},
	}
	called := false
	asker := dailyVerifyAskerFunc(func(_ context.Context, got larkabee.AskInput) (string, error) {
		called = true
		if got.UserID != "user-a" || got.SessionToken != "delegated-a" || got.ConversationID != "" {
			t.Fatalf("wrong Limen identity: %+v", got)
		}
		if strings.Contains(got.Prompt, "om_b") || !strings.Contains(got.Prompt, "om_a") {
			t.Fatalf("prompt crossed author boundary: %q", got.Prompt)
		}
		var payload map[string]any
		at := strings.Index(got.Prompt, "\n\n{")
		if at < 0 || json.Unmarshal([]byte(got.Prompt[at+2:]), &payload) != nil || payload["mode"] != "verify_author_refs" {
			t.Fatalf("invalid verify prompt: %q", got.Prompt)
		}
		return `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-5237","object_type":"requirement","object_id":"req-uuid","status":"verified"}]}`, nil
	})
	resolver := dailyVerifyResolverFunc(func(_ context.Context, larkID string) (larkabee.UserIdentity, error) {
		return dailyVerifyIdentity(larkID)
	})
	issuer := larkabee.SessionIssuerFunc(func(_ context.Context, identity larkabee.UserIdentity) (string, error) {
		if identity.UserID != "user-a" || identity.UserKey != "author-a" {
			t.Fatalf("wrong identity issued: %+v", identity)
		}
		return "delegated-a", nil
	})
	result, err := VerifyAbeeDailyAuthorRefs(context.Background(), asker, resolver, issuer, input)
	if err != nil || !called || len(result.Results) != 1 || result.Results[0].ObjectID != "req-uuid" {
		t.Fatalf("result=%+v called=%v err=%v", result, called, err)
	}
}

func TestVerifyAbeeDailyAuthorRefsRetriesMalformedReplyWithSameAuthor(t *testing.T) {
	input := AbeeDailyVerifyInput{AuthorLarkID: "ou_a", References: []AbeeDailyReference{{SourceMessageID: "om_a", Reference: "REQ-5237"}}, Messages: []larkopenapi.ChatMessage{dailyVerifyMessage("om_a", "ou_a")}}
	calls := 0
	asker := dailyVerifyAskerFunc(func(_ context.Context, got larkabee.AskInput) (string, error) {
		calls++
		if got.UserID != "user-a" || got.SessionToken != "delegated-a" || got.ConversationID != "" {
			t.Fatalf("retry changed author session: %+v", got)
		}
		if calls == 1 {
			return "not JSON", nil
		}
		return `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-5237","object_type":"requirement","object_id":"req-uuid","status":"verified"}]}`, nil
	})
	resolver := dailyVerifyResolverFunc(func(_ context.Context, larkID string) (larkabee.UserIdentity, error) {
		return dailyVerifyIdentity(larkID)
	})
	issuer := larkabee.SessionIssuerFunc(func(_ context.Context, _ larkabee.UserIdentity) (string, error) { return "delegated-a", nil })
	result, err := VerifyAbeeDailyAuthorRefs(context.Background(), asker, resolver, issuer, input)
	if err != nil || calls != 2 || len(result.Results) != 1 || result.Results[0].Status != "verified" {
		t.Fatalf("result=%+v calls=%d err=%v", result, calls, err)
	}
}

func TestVerifyAbeeDailyAuthorRefsRetriesEmptyAssistantReplyWithSameAuthor(t *testing.T) {
	input := AbeeDailyVerifyInput{AuthorLarkID: "ou_a", References: []AbeeDailyReference{{SourceMessageID: "om_a", Reference: "REQ-5237"}}, Messages: []larkopenapi.ChatMessage{dailyVerifyMessage("om_a", "ou_a")}}
	calls := 0
	asker := dailyVerifyAskerFunc(func(_ context.Context, got larkabee.AskInput) (string, error) {
		calls++
		if got.UserID != "user-a" || got.SessionToken != "delegated-a" {
			t.Fatalf("retry changed author session: %+v", got)
		}
		if calls == 1 {
			return "", larkabee.ErrEmptyAbeeReply
		}
		return `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-5237","object_type":"requirement","object_id":"req-uuid","status":"verified"}]}`, nil
	})
	resolver := dailyVerifyResolverFunc(func(_ context.Context, larkID string) (larkabee.UserIdentity, error) {
		return dailyVerifyIdentity(larkID)
	})
	issuer := larkabee.SessionIssuerFunc(func(_ context.Context, _ larkabee.UserIdentity) (string, error) { return "delegated-a", nil })
	result, err := VerifyAbeeDailyAuthorRefs(context.Background(), asker, resolver, issuer, input)
	if err != nil || calls != 2 || len(result.Results) != 1 || result.Results[0].Status != "verified" {
		t.Fatalf("result=%+v calls=%d err=%v", result, calls, err)
	}
}

func TestVerifyAbeeDailyAuthorRefsRejectsMissingOrCrossAuthorIdentity(t *testing.T) {
	asker := dailyVerifyAskerFunc(func(_ context.Context, _ larkabee.AskInput) (string, error) {
		t.Fatal("invalid input reached Limen")
		return "", nil
	})
	base := AbeeDailyVerifyInput{AuthorLarkID: "ou_a", References: []AbeeDailyReference{{SourceMessageID: "om_b", Reference: "REQ-5237"}}, Messages: []larkopenapi.ChatMessage{dailyVerifyMessage("om_b", "ou_b")}}
	resolver := dailyVerifyResolverFunc(func(_ context.Context, larkID string) (larkabee.UserIdentity, error) {
		return dailyVerifyIdentity(larkID)
	})
	issuer := larkabee.SessionIssuerFunc(func(_ context.Context, _ larkabee.UserIdentity) (string, error) { return "delegated-a", nil })
	if _, err := VerifyAbeeDailyAuthorRefs(context.Background(), asker, resolver, issuer, base); err == nil {
		t.Fatal("cross-author source accepted")
	}
	base.Messages[0].Sender.ID = "ou_a"
	if _, err := VerifyAbeeDailyAuthorRefs(context.Background(), asker, resolver, nil, base); err == nil {
		t.Fatal("missing session issuer accepted")
	}
	if _, err := VerifyAbeeDailyAuthorRefs(context.Background(), asker, resolver, larkabee.SessionIssuerFunc(func(_ context.Context, _ larkabee.UserIdentity) (string, error) { return "", nil }), base); err == nil {
		t.Fatal("empty author session accepted")
	}
}

func TestParseAbeeDailyVerifyRejectsUnrequestedOrExtraFields(t *testing.T) {
	input := AbeeDailyVerifyInput{References: []AbeeDailyReference{{SourceMessageID: "om_a", Reference: "REQ-5237"}}}
	for _, raw := range []string{
		`{"schema_version":"1","results":[{"source_message_id":"om_b","reference":"REQ-5237","object_type":"requirement","object_id":"req-uuid","status":"verified"}]}`,
		`{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-5237","object_type":"requirement","object_id":"req-uuid","status":"verified","title":"private"}]}`,
		`{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-5237","object_type":"requirement","object_id":"","status":"verified"}]}`,
	} {
		if _, err := ParseAbeeDailyVerify(raw, input); err == nil {
			t.Fatalf("invalid result accepted: %s", raw)
		}
	}
}

func TestAbeeDailyVerificationRequiresMatchingSuccessfulToolEvidence(t *testing.T) {
	rows := []AbeeDailyVerification{{SourceMessageID: "om", Reference: "REQ-5237", ObjectType: "requirement", ObjectID: "req-uuid", Status: "verified"}}
	for _, snapshot := range [][]map[string]any{
		nil,
		{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-5237"}}}}},
		{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call-1", "content": `{"id":"other-id"}`}},
		{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call-1", "is_error": true, "content": `{"id":"req-uuid"}`}},
		{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call-1", "content": `{"error":"permission denied","id":"req-uuid"}`}},
		{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_requirement_save", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call-1", "content": `{"id":"req-uuid"}`}},
		{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_lark_document_blocks", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call-1", "content": `{"id":"req-uuid"}`}},
	} {
		got := reconcileAbeeDailyToolEvidence(rows, snapshot)
		if got[0].Status != "tool_error" || got[0].ObjectID != "" {
			t.Fatalf("model claim accepted without matching tool result: %+v", got)
		}
	}
	good := []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call-1", "content": `{"id":"req-uuid"}`}}
	if got := reconcileAbeeDailyToolEvidence(rows, good); got[0].Status != "verified" {
		t.Fatalf("matching tool result downgraded: %+v", got)
	}
	search := []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-2", "name": "mcp__codriver_agent_mcp__codrive_context_search", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call-2", "content": `{"results":[{"object_id":"req-uuid"}]}`}}
	if got := reconcileAbeeDailyToolEvidence(rows, search); got[0].Status != "verified" {
		t.Fatalf("matching Codrive semantic search result downgraded: %+v", got)
	}
}

func TestAbeeDailyFuzzyReferenceNeedsUniqueResolutionEvidence(t *testing.T) {
	rows := []AbeeDailyVerification{{SourceMessageID: "om", Reference: "入金流程交互体验优化", ObjectType: "requirement", ObjectID: "req-uuid", Status: "verified"}}
	search := []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_context_search", "args": map[string]any{"query": "入金流程交互体验优化"}}}}, {"type": "tool", "tool_call_id": "call-1", "content": `{"results":[{"object_id":"req-uuid"},{"object_id":"other-req"}]}`}}
	if got := reconcileAbeeDailyToolEvidence(rows, search); got[0].Status != "tool_error" {
		t.Fatalf("fuzzy search without unique resolution accepted: %+v", got)
	}
	unique := []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-2", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "入金流程交互体验优化"}}}}, {"type": "tool", "tool_call_id": "call-2", "content": `{"result":{"resolution":"resolved","entity":{"id":"req-uuid"}}}`}}
	if got := reconcileAbeeDailyToolEvidence(rows, unique); got[0].Status != "verified" {
		t.Fatalf("unique entity resolve was downgraded: %+v", got)
	}
}

func TestAbeeDailyReferenceContainingVerifiedCodeUsesSameResolveEvidence(t *testing.T) {
	rows := []AbeeDailyVerification{{SourceMessageID: "om", Reference: "测试文档预览（REQ-2265）", ObjectType: "requirement", ObjectID: "9480e9e8-6865-4602-96e7-d64484812050", Status: "verified"}}
	resolve := []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-2265"}}}},
		{"type": "tool", "tool_call_id": "call-1", "content": `{"ok":true,"status":"succeeded","result":{"resolution":"resolved","entity":{"entity_type":"requirement","id":"9480e9e8-6865-4602-96e7-d64484812050"}},"error":null}`},
	}
	if got := reconcileAbeeDailyToolEvidence(rows, resolve); got[0].Status != "verified" {
		t.Fatalf("same requirement code and resolved object were downgraded: %+v", got)
	}
	for name, reference := range map[string]string{
		"other code":     "测试文档预览（REQ-9999）",
		"multiple codes": "测试文档预览（REQ-2265、REQ-9999）",
		"other type":     "测试文档预览（BUG-2265）",
	} {
		candidate := append([]AbeeDailyVerification(nil), rows...)
		candidate[0].Reference = reference
		if got := reconcileAbeeDailyToolEvidence(candidate, resolve); got[0].Status != "tool_error" {
			t.Fatalf("%s accepted unrelated evidence: %+v", name, got)
		}
	}
	withoutResolution := append([]map[string]any(nil), resolve...)
	withoutResolution[1] = map[string]any{"type": "tool", "tool_call_id": "call-1", "content": `{"result":{"entity":{"entity_type":"requirement","id":"9480e9e8-6865-4602-96e7-d64484812050"}}}`}
	if got := reconcileAbeeDailyToolEvidence(rows, withoutResolution); got[0].Status != "tool_error" {
		t.Fatalf("unresolved object accepted: %+v", got)
	}
	wrongType := append([]map[string]any(nil), resolve...)
	wrongType[1] = map[string]any{"type": "tool", "tool_call_id": "call-1", "content": `{"result":{"resolution":"resolved","entity":{"entity_type":"bug","id":"9480e9e8-6865-4602-96e7-d64484812050"}}}`}
	if got := reconcileAbeeDailyToolEvidence(rows, wrongType); got[0].Status != "tool_error" {
		t.Fatalf("mismatched entity type accepted: %+v", got)
	}
	failedEnvelope := append([]map[string]any(nil), resolve...)
	failedEnvelope[1] = map[string]any{"type": "tool", "tool_call_id": "call-1", "content": `{"ok":false,"status":"failed","result":{"resolution":"resolved","entity":{"entity_type":"requirement","id":"9480e9e8-6865-4602-96e7-d64484812050"}},"error":null}`}
	if got := reconcileAbeeDailyToolEvidence(rows, failedEnvelope); got[0].Status != "tool_error" {
		t.Fatalf("failed tool envelope accepted: %+v", got)
	}
}

func TestAbeeDailyReferenceContainingVerifiedCodeUsesTypedGetEvidence(t *testing.T) {
	cases := []struct {
		name, reference, objectType, objectID, code, toolName, argName string
	}{
		{"bug", "BUG-2587「移动端弹窗内容无法滚动」", "bug", "8d33641f-0401-4478-ac60-e310c91d69ca", "BUG-2587", "mcp__codriver_agent_mcp__codrive_bug_get", "bug"},
		{"work item", "测试空间的 UI 设计子任务 WI-11126", "work_item", "b44742d3-6ed4-48dc-9a4d-b0de863efe75", "WI-11126", "mcp__codriver_agent_mcp__codrive_work_item_get", "work_item"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := AbeeDailyVerification{SourceMessageID: "om", Reference: tc.reference, ObjectType: tc.objectType, ObjectID: tc.objectID, Status: "verified"}
			call := map[string]any{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": tc.toolName, "args": map[string]any{tc.argName: tc.code}}}}
			result := map[string]any{"type": "tool", "tool_call_id": "call-1", "content": `{"ok":true,"status":"succeeded","result":{"id":"` + tc.objectID + `"},"error":null}`}
			if got := reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, []map[string]any{call, result}); got[0].Status != "verified" {
				t.Fatalf("typed get evidence rejected: %+v", got)
			}
			for name, change := range map[string]func(){
				"wrong code": func() {
					call["tool_calls"].([]any)[0].(map[string]any)["args"] = map[string]any{tc.argName: "BUG-9999"}
				},
				"failed result": func() {
					result["content"] = `{"ok":false,"status":"failed","result":{"id":"` + tc.objectID + `"},"error":null}`
				},
			} {
				freshCall := map[string]any{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": tc.toolName, "args": map[string]any{tc.argName: tc.code}}}}
				freshResult := map[string]any{"type": "tool", "tool_call_id": "call-1", "content": `{"ok":true,"status":"succeeded","result":{"id":"` + tc.objectID + `"},"error":null}`}
				call, result = freshCall, freshResult
				change()
				if got := reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, []map[string]any{call, result}); got[0].Status != "tool_error" {
					t.Fatalf("%s accepted: %+v", name, got)
				}
			}
		})
	}
}

func TestAbeeDailyVerifiedFormalStatusRequiresExactTypedRead(t *testing.T) {
	cases := []struct {
		name, tool, code, objectType, id, result, want string
	}{
		{"requirement", "mcp__codriver_agent_mcp__codrive_requirement_context", "REQ-5237", "requirement", "11111111-1111-4111-8111-111111111111", `{"requirement":{"id":"11111111-1111-4111-8111-111111111111","status":"in_progress"}}`, "in_progress"},
		{"work item", "mcp__codriver_agent_mcp__codrive_work_item_get", "WI-11126", "work_item", "22222222-2222-4222-8222-222222222222", `{"work_item_id":"22222222-2222-4222-8222-222222222222","status":"done"}`, "done"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			row := AbeeDailyVerification{SourceMessageID: "om", Reference: tc.code, ObjectType: tc.objectType, ObjectID: tc.id, Status: "verified"}
			snapshot := []map[string]any{
				{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": tc.tool, "args": map[string]any{"id": tc.code}}}},
				{"type": "tool", "tool_call_id": "call-1", "content": `{"ok":true,"status":"succeeded","result":` + tc.result + `,"error":null}`},
			}
			got := reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, snapshot)
			if got[0].Status != "verified" || got[0].ObjectStatus != tc.want {
				t.Fatalf("exact typed status not captured: %+v", got)
			}
			snapshot[1]["content"] = strings.Replace(snapshot[1]["content"].(string), tc.id, "33333333-3333-4333-8333-333333333333", 1)
			got = reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, snapshot)
			if got[0].ObjectStatus != "" || got[0].Status != "tool_error" {
				t.Fatalf("another object's workflow state leaked: %+v", got)
			}
			snapshot[1]["content"] = `{"ok":true,"status":"succeeded","result":` + tc.result + `,"error":null}`
			// A resolution can establish identity but cannot supply today's workflow state.
			snapshot[0]["tool_calls"] = []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": tc.code}}}
			got = reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, snapshot)
			if got[0].ObjectStatus != "" {
				t.Fatalf("non-typed lookup supplied status: %+v", got)
			}
		})
	}
}

func TestAbeeDailyConflictingTypedStatesStayUnverified(t *testing.T) {
	id := "22222222-2222-4222-8222-222222222222"
	row := AbeeDailyVerification{SourceMessageID: "om", Reference: "WI-11126", ObjectType: "work_item", ObjectID: id, Status: "verified"}
	snapshot := []map[string]any{
		{"type": "ai", "tool_calls": []any{
			map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_work_item_get", "args": map[string]any{"work_item": "WI-11126"}},
			map[string]any{"id": "call-2", "name": "mcp__codriver_agent_mcp__codrive_work_item_get", "args": map[string]any{"work_item": "WI-11126"}},
		}},
		{"type": "tool", "tool_call_id": "call-1", "content": `{"ok":true,"status":"succeeded","result":{"id":"` + id + `","status":"done"},"error":null}`},
		{"type": "tool", "tool_call_id": "call-2", "content": `{"ok":true,"status":"succeeded","result":{"id":"` + id + `","status":"in_progress"},"error":null}`},
	}
	got := reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, snapshot)
	if got[0].Status != "verified" || got[0].ObjectStatus != "" {
		t.Fatalf("conflicting GETs became a definitive state: %+v", got)
	}
}

func TestAbeeDailyModelCannotClaimFormalStatus(t *testing.T) {
	input := AbeeDailyVerifyInput{AuthorLarkID: "ou_a", References: []AbeeDailyReference{{SourceMessageID: "om_a", Reference: "REQ-5237"}}, Messages: []larkopenapi.ChatMessage{dailyVerifyMessage("om_a", "ou_a")}}
	raw := `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-5237","object_type":"requirement","object_id":"11111111-1111-4111-8111-111111111111","status":"verified","object_status":"done"}]}`
	if _, err := ParseAbeeDailyVerify(raw, input); err == nil {
		t.Fatal("model-authored workflow status bypassed exact tool evidence")
	}
}

func dailyVerifyMessage(id, sender string) larkopenapi.ChatMessage {
	message := larkopenapi.ChatMessage{MessageID: id}
	message.Sender.ID = sender
	message.Sender.SenderType = "user"
	return message
}

func TestAbeeDailyBugStateComesOnlyFromSuccessfulMatchingGet(t *testing.T) {
	row := AbeeDailyVerification{SourceMessageID: "om", Reference: "BUG-1", ObjectType: "bug", ObjectID: "bug-uuid-123", Status: "verified"}
	for _, tc := range []struct{ name, body, want string }{
		{"resolved", `{"ok":true,"status":"succeeded","result":{"id":"bug-uuid-123","status":"resolved"}}`, "resolved"},
		{"reopened", `{"ok":true,"status":"succeeded","result":{"id":"bug-uuid-123","status":"reopened"}}`, "reopened"},
		{"wrong object", `{"ok":true,"status":"succeeded","result":{"id":"other","status":"closed"}}`, ""},
		{"failed", `{"ok":false,"status":"failed","result":{"id":"bug-uuid-123","status":"closed"}}`, ""},
		{"missing", `{"ok":true,"status":"succeeded","result":{"id":"bug-uuid-123"}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot := []map[string]any{
				{"type": "ai", "tool_calls": []any{map[string]any{"id": "get", "name": "mcp__codriver_agent_mcp__codrive_bug_get", "args": map[string]any{"bug": "BUG-1"}}}},
				{"type": "tool", "tool_call_id": "get", "content": tc.body},
			}
			got := reconcileAbeeDailyToolEvidence([]AbeeDailyVerification{row}, snapshot)[0]
			if got.BugStatus != tc.want {
				t.Fatalf("state=%q want=%q", got.BugStatus, tc.want)
			}
		})
	}
}

func TestAbeeDailyFormalStatusUsesActualWorkItemGetContract(t *testing.T) {
	payload := `{"ok":true,"status":"succeeded","result":{"work_item_id":"a5af661d-e3a0-487e-b2af-901c8cd28bb3","status":"DONE"}}`
	if got := abeeDailyVerifiedFormalStatus("mcp__codriver_agent_mcp__codrive_work_item_get", payload, "work_item", "a5af661d-e3a0-487e-b2af-901c8cd28bb3"); got != "DONE" {
		t.Fatalf("actual WI contract lost state: %q", got)
	}
}

func TestDailyVerifyPromptKeepsOnlyReferencedAuthorClaims(t *testing.T) {
	a := dailyVerifyMessage("om_a", "ou_a")
	a.Body.Content = `{"text":"REQ-123 提测改周五，平台排期待对齐。"}`
	b := dailyVerifyMessage("om_b", "ou_b")
	b.Body.Content = `{"text":"其他作者的私有计划"}`
	unused := dailyVerifyMessage("om_unused", "ou_a")
	unused.Body.Content = `{"text":"无关消息不交给核实专家"}`
	input := AbeeDailyVerifyInput{AuthorLarkID: "ou_a", References: []AbeeDailyReference{{SourceMessageID: "om_a", Reference: "REQ-123"}}, Messages: []larkopenapi.ChatMessage{a, b, unused}}
	prompt, err := BuildAbeeDailyVerifyPrompt(input)
	if err != nil || !strings.Contains(prompt, "提测改周五") || strings.Contains(prompt, "其他作者的私有计划") || strings.Contains(prompt, "无关消息不交给核实专家") {
		t.Fatalf("claim scope: %s %v", prompt, err)
	}
}

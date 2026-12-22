package logic

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type dailyDraftVerifier struct {
	calls    []string
	turns    []larkabee.TurnContext
	reply    string
	snapshot []map[string]any
}

func (f *dailyDraftVerifier) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	f.calls = append(f.calls, input.UserID+":"+input.SessionToken)
	f.turns = append(f.turns, larkabee.TurnContextFrom(ctx))
	if input.UserID == "user-b" {
		return "", nil, errors.New("author permission unavailable")
	}
	reply := f.reply
	if reply == "" {
		reply = `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-5237","object_type":"requirement","object_id":"56f97377-7f3e-4cdd-a746-38f28ec86927","status":"verified"}]}`
	}
	if f.snapshot != nil {
		return reply, f.snapshot, nil
	}
	return reply, []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call-1", "content": `{"id":"56f97377-7f3e-4cdd-a746-38f28ec86927"}`}}, nil
}

func TestGenerateAbeeDailyDraftPassesNotFoundReferenceToSummary(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	message := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-99999999 通知中心筛选条件仍有问题"}`)
	message.ChatID, message.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	verifier := &dailyDraftVerifier{
		reply:    `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-99999999","object_type":"requirement","object_id":"","status":"not_found"}]}`,
		snapshot: []map[string]any{},
	}
	resolver := dailyVerifyResolverFunc(func(_ context.Context, larkID string) (larkabee.UserIdentity, error) {
		return larkabee.UserIdentity{UserID: "user-a", UserKey: larkID}, nil
	})
	issuer := larkabee.SessionIssuerFunc(func(_ context.Context, _ larkabee.UserIdentity) (string, error) { return "delegated-a", nil })
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	summary := &dailySummaryAskerFake{reply: dailyPublishReply("**通知中心筛选条件**：仍有问题；当前可查询的 Codrive 空间里没找到对应记录。")}
	result, err := GenerateAbeeDailyDraft(context.Background(), verifier, summary, resolver, issuer, input)
	if !strings.Contains(summary.input.Prompt, `"status":"not_found"`) {
		t.Fatalf("verified status did not reach summary prompt: %s", summary.input.Prompt)
	}
	if err != nil || result.Outcome != "changes" {
		t.Fatalf("disclosed not-found result should pass: result=%+v err=%v", result, err)
	}
}

func TestGenerateAbeeDailyDraftDisclosesVerifierToolErrorsAsUnverified(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	message := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-5237 今天推进"}`)
	message.ChatID, message.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	verifier := &dailyDraftVerifier{reply: `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-5237","object_type":"requirement","object_id":"","status":"tool_error"}]}`}
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	_, err := GenerateAbeeDailyDraft(context.Background(), verifier, summary,
		dailyVerifyResolverFunc(func(_ context.Context, larkID string) (larkabee.UserIdentity, error) {
			return larkabee.UserIdentity{UserID: "user-a", UserKey: larkID}, nil
		}), larkabee.SessionIssuerFunc(func(_ context.Context, _ larkabee.UserIdentity) (string, error) {
			return "delegated-a", nil
		}), input)
	if err != nil || !strings.Contains(summary.input.Prompt, `"reference":"REQ-5237","object_type":"requirement","status":"unverified"`) || strings.Contains(summary.input.Prompt, `"status":"tool_error"`) {
		t.Fatalf("tool failure must reach the summary as a safe unverified status: err=%v prompt=%s", err, summary.input.Prompt)
	}
}

func TestGenerateAbeeDailyDraftIsolatesAuthorsAndSummaryIdentity(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	a := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-5237 今天推进"}`)
	b := dailyRefMessage("om_b", "ou_b", `{"text":"BUG-3036 仍阻塞"}`)
	for _, m := range []*larkopenapi.ChatMessage{&a, &b} {
		m.ChatID, m.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	}
	verifier := &dailyDraftVerifier{}
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{a, b}}
	var diagnostics AbeeDailyVerifyDiagnostics
	_, err := generateAbeeDailyDraft(context.Background(), verifier, summary,
		dailyVerifyResolverFunc(func(_ context.Context, larkID string) (larkabee.UserIdentity, error) {
			return larkabee.UserIdentity{UserID: strings.Replace(larkID, "ou_", "user-", 1), UserKey: larkID}, nil
		}),
		larkabee.SessionIssuerFunc(func(_ context.Context, id larkabee.UserIdentity) (string, error) {
			return "delegated-" + id.UserID, nil
		}), input, nil, func(got AbeeDailyVerifyDiagnostics) { diagnostics = got })
	if err != nil || len(verifier.calls) != 2 || verifier.calls[0] != "user-a:delegated-user-a" || verifier.calls[1] != "user-b:delegated-user-b" {
		t.Fatalf("author calls=%v err=%v", verifier.calls, err)
	}
	if len(verifier.turns) != 2 || verifier.turns[0].TurnID == "" || verifier.turns[0].TurnID == verifier.turns[1].TurnID || verifier.turns[0].ChatID != "oc_group" || verifier.turns[0].MessageID != "om_a" || verifier.turns[1].MessageID != "om_b" {
		t.Fatalf("author verification traces must be unique and source-scoped: %+v", verifier.turns)
	}
	if summary.input.UserID != "" || summary.input.SessionToken != "" || summary.input.ConversationID != "" {
		t.Fatalf("summary inherited author identity: %+v", summary.input)
	}
	if !strings.Contains(summary.input.Prompt, `"verified_references":[{"source_message_id":"om_a","reference":"REQ-5237"}]`) || !strings.Contains(summary.input.Prompt, `"reference":"BUG-3036","object_type":"","status":"unverified"`) {
		t.Fatalf("unsafe verified references: %s", summary.input.Prompt)
	}
	if diagnostics.Authors != 2 || diagnostics.References != 2 || diagnostics.Verified != 1 || diagnostics.LimenErrors != 1 {
		t.Fatalf("verification diagnostics lost failure stage: %+v", diagnostics)
	}
}

func TestGenerateAbeeDailyDraftPassesOnlyVerifiedObjectLinks(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	message := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-5237 今天推进"}`)
	message.ChatID, message.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	input.verifiedObjectURL = func(_ context.Context, row AbeeDailyVerification) string {
		if row.ObjectType != "requirement" || row.ObjectID != "56f97377-7f3e-4cdd-a746-38f28ec86927" {
			t.Fatal("unverified object reached link resolver")
		}
		return "https://codrive.example.com/project-space/requirements-v2?spaceId=space-1&previewRequirementId=56f97377-7f3e-4cdd-a746-38f28ec86927"
	}
	input.trustedObjectOrigin = "https://codrive.example.com"
	_, err := GenerateAbeeDailyDraft(context.Background(), &dailyDraftVerifier{}, summary,
		dailyVerifyResolverFunc(func(_ context.Context, _ string) (larkabee.UserIdentity, error) {
			return larkabee.UserIdentity{UserID: "user-a", UserKey: "ou_a"}, nil
		}), larkabee.SessionIssuerFunc(func(_ context.Context, _ larkabee.UserIdentity) (string, error) {
			return "delegated-a", nil
		}), input)
	if err != nil || !strings.Contains(summary.input.Prompt, `"url":"https://codrive.example.com/project-space/requirements-v2?spaceId=space-1`) || !strings.Contains(summary.input.Prompt, "previewRequirementId=56f97377-7f3e-4cdd-a746-38f28ec86927") {
		t.Fatalf("verified object link missing from summary input: err=%v prompt=%s", err, summary.input.Prompt)
	}
}

func TestGenerateAbeeDailyDraftSkipsModelForQuietDay(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	result, err := GenerateAbeeDailyDraft(context.Background(), nil, nil, nil, nil, AbeeDailySummaryInput{Environment: "test", ChatID: "oc", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour)})
	if err != nil || result.Outcome != "no_change" {
		t.Fatalf("quiet day=%+v err=%v", result, err)
	}
	result, err = GenerateAbeeDailyDraft(context.Background(), nil, nil, nil, nil, AbeeDailySummaryInput{Environment: "test", ChatID: "oc", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), InputWarnings: []string{"history incomplete"}})
	if err != nil || result.Outcome != "incomplete" {
		t.Fatalf("incomplete empty input misclassified as quiet day: %+v err=%v", result, err)
	}
}

func TestGenerateAbeeDailyDraftKeepsReferencesUnverifiedWhenIdentitySetupMissing(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	message := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-5237 今天推进"}`)
	message.ChatID, message.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	result, err := GenerateAbeeDailyDraft(context.Background(), nil, summary, nil, nil, input)
	if err != nil || result.Outcome != "no_change" {
		t.Fatalf("missing Codrive identity setup must not block group summary: result=%+v err=%v", result, err)
	}
	if strings.Contains(summary.input.Prompt, `"verified_references":[{"source_message_id":"om_a"`) || summary.input.SessionToken != "" || summary.input.UserID != "" {
		t.Fatalf("unverified reference or identity leaked into group summary: input=%+v", summary.input)
	}
	if !strings.Contains(summary.input.Prompt, `"reference":"REQ-5237","object_type":"","status":"unverified"`) {
		t.Fatalf("missing verification setup must be disclosed to the summary model: %s", summary.input.Prompt)
	}
}

func TestGenerateAbeeDailyDraftPassesAttachmentLimitationsToAgent(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	message := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-5237"}`)
	message.ChatID, message.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	summary := &dailySummaryAskerFake{reply: dailyPublishReply("资料暂未读到，群里确认今天先继续回归。")}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}, InputWarnings: []string{"attachment unavailable"}}
	result, err := GenerateAbeeDailyDraft(context.Background(), nil, summary, nil, nil, input)
	if err != nil || !strings.Contains(summary.input.Prompt, "attachment unavailable") {
		t.Fatalf("partial evidence reached model or became publishable: result=%+v input=%+v err=%v", result, summary.input, err)
	}
}

func TestGenerateAbeeDailyDraftPassesVerifiedBugStatusWithoutPrivateBody(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	message := dailyRefMessage("om_a", "ou_a", `{"text":"BUG-123 还有问题吗"}`)
	message.ChatID, message.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	verifier := &dailyDraftVerifier{
		reply: `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"BUG-123","object_type":"bug","object_id":"bug-uuid-123","status":"verified"}]}`,
		snapshot: []map[string]any{
			{"type": "ai", "tool_calls": []any{map[string]any{"id": "get", "name": "mcp__codriver_agent_mcp__codrive_bug_get", "args": map[string]any{"bug": "BUG-123"}}}},
			{"type": "tool", "tool_call_id": "get", "content": `{"ok":true,"status":"succeeded","result":{"id":"bug-uuid-123","status":"resolved","description":"private-bug-body"}}`},
		},
	}
	resolver := dailyVerifyResolverFunc(func(_ context.Context, id string) (larkabee.UserIdentity, error) {
		return larkabee.UserIdentity{UserID: "user-a", UserKey: id}, nil
	})
	issuer := larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "delegated-a", nil })
	summary := &dailySummaryAskerFake{reply: dailyPublishReply("其他独立事项有进展")}
	_, err := GenerateAbeeDailyDraft(context.Background(), verifier, summary, resolver, issuer, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(summary.input.Prompt, `"bug_status":"resolved"`) || strings.Contains(summary.input.Prompt, "private-bug-body") {
		t.Fatalf("missing state or private body leaked: %s", summary.input.Prompt)
	}
}

func TestGenerateAbeeDailyDraftPreservesExactFormalWorkflowStatus(t *testing.T) {
	start := time.Date(2026, 9, 29, 0, 0, 0, 0, abeeDailyZone)
	m := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-5237 今天推进"}`)
	m.ChatID, m.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Hour).UnixMilli(), 10)
	v := &dailyDraftVerifier{snapshot: []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "c1", "name": "mcp__codriver_agent_mcp__codrive_requirement_context", "args": map[string]any{"requirement_id": "REQ-5237"}}}},
		{"type": "tool", "tool_call_id": "c1", "content": `{"ok":true,"status":"succeeded","result":{"requirement":{"id":"56f97377-7f3e-4cdd-a746-38f28ec86927","title":"对话方案设计001","status":"IN_PROGRESS"}}}`},
	}}
	summary := &dailySummaryAskerFake{reply: dailySkipReply}
	result, err := GenerateAbeeDailyDraft(context.Background(), v, summary, dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
		return larkabee.UserIdentity{UserID: "user-a", UserKey: "a"}, nil
	}), larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }), AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-09-29", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{m}})
	if err != nil || (!strings.Contains(summary.input.Prompt, `"object_status":"IN_PROGRESS"`) || !strings.Contains(summary.input.Prompt, `"object_title":"对话方案设计001"`)) {
		t.Fatalf("formal state lost: err=%v prompt=%s", err, summary.input.Prompt)
	}
	if len(result.objectReferences) != 1 || result.objectReferences[0].ObjectTitle != "对话方案设计001" {
		t.Fatalf("verified title not persisted: %+v", result.objectReferences)
	}
}

func TestDailyMalformedObjectCoordinateCannotPoisonIndependentFacts(t *testing.T) {
	in := dailyEditorInput()
	in.Environment, in.LocalDate = "test", "2026-10-21"
	in.Messages[0].Sender.ID = "ou_a"
	in.Messages[0].Body.Content = `{"text":"REQ-5237 仅iOS仍需验收。"}`
	v := &dailyDraftVerifier{
		reply:    `{"schema_version":"1","results":[{"source_message_id":"om_sync","reference":"REQ-5237","object_type":"requirement","object_id":"invalid-coordinate","status":"verified"}]}`,
		snapshot: []map[string]any{{"type": "ai", "tool_calls": []any{map[string]any{"id": "call", "name": "mcp__codriver_agent_mcp__codrive_entity_resolve", "args": map[string]any{"query": "REQ-5237"}}}}, {"type": "tool", "tool_call_id": "call", "content": `{"id":"invalid-coordinate"}`}},
	}
	expert := &dailySourceAuditCapture{}
	in.reviewer = expert
	got, err := GenerateAbeeDailyDraft(context.Background(), v, nil,
		dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
			return larkabee.UserIdentity{UserID: "user-a", UserKey: "ou_a"}, nil
		}),
		larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "fixture", nil }), in)
	if err != nil || len(v.calls) != 1 || len(got.objectReferences) != 0 || len(expert.inputs) != 2 || got.Review.AuditStatus != "approve" {
		t.Fatalf("malformed coordinate contaminated draft: refs=%d err=%v", len(got.objectReferences), err)
	}
	for _, call := range expert.inputs {
		if !strings.Contains(call.Prompt, `"status":"unverified"`) || strings.Contains(call.Prompt, "invalid-coordinate") {
			t.Fatal("unverified object reached editor")
		}
	}
}

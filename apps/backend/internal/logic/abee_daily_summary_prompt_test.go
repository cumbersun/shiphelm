package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type dailySummaryAskerFake struct {
	input          larkabee.AskInput
	inputs         []larkabee.AskInput
	turn           larkabee.TurnContext
	reply          string
	selectionReply string
	replies        []string
	errs           []error
	snapshot       []map[string]any
	uploaded       []larkabee.UploadFile
	calls          int
	discoveryCalls int
}

func (f *dailySummaryAskerFake) AskWithSnapshot(ctx context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	f.input = input
	f.inputs = append(f.inputs, input)
	f.turn = larkabee.TurnContextFrom(ctx)
	if strings.Contains(input.Prompt, `"mode":"discover_codrive_references"`) {
		f.discoveryCalls++
		return `{"schema_version":"1","references":[]}`, nil, nil
	}
	if strings.Contains(input.Prompt, `"mode":"select_previous_items"`) {
		return f.selectionReply, nil, nil
	}
	if len(f.replies) > 0 {
		index := f.calls - 1
		if index >= len(f.replies) {
			index = len(f.replies) - 1
		}
		if index < len(f.errs) && f.errs[index] != nil {
			return "", nil, f.errs[index]
		}
		return f.replies[index], f.summarySnapshot(f.replies[index]), nil
	}
	return f.reply, f.summarySnapshot(f.reply), nil
}

func (f *dailySummaryAskerFake) summarySnapshot(reply string) []map[string]any {
	var args map[string]any
	if json.Unmarshal([]byte(reply), &args) != nil || args["decision"] == nil {
		return f.snapshot
	}
	delivery := []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "summary-submit", "name": abeeDailySubmitToolName, "args": args}}},
		{"type": "tool", "tool_call_id": "summary-submit", "content": `{"ok":true,"status":"succeeded","result":{"accepted":true},"error":null}`},
	}
	return append(append([]map[string]any(nil), f.snapshot...), delivery...)
}

func TestGenerateAbeeDailySummaryRejectsPlainProseWithoutDecision(t *testing.T) {
	start := time.Date(2026, 9, 30, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{reply: "回归尚未完成，今天先不发布。"}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-30", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err == nil || result.Outcome == "changes" || fake.calls != 2 {
		t.Fatalf("result=%+v calls=%d err=%v", result, fake.calls, err)
	}
}

func TestGenerateAbeeDailySummaryAcceptsOnlyToolDelivery(t *testing.T) {
	start := time.Date(2026, 9, 30, 0, 0, 0, 0, abeeDailyZone)
	valid := dailySkipReply
	fake := &dailySummaryAskerFake{replies: []string{"å¯¹本群的总结如下：" + valid, valid}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-30", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err != nil || result.Outcome != "no_change" || fake.calls != 2 {
		t.Fatalf("result=%+v calls=%d err=%v", result, fake.calls, err)
	}
	withPreamble := "窗口里只有致谢，没有新进展。\n\n" + valid
	if got, err := GenerateAbeeDailySummary(context.Background(), &dailySummaryAskerFake{reply: withPreamble}, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-30", WindowStart: start, WindowEnd: start.Add(time.Hour)}); err == nil || got.Outcome == "no_change" {
		t.Fatalf("assistant prose without tool delivery must be rejected: result=%+v err=%v", got, err)
	}
	if _, err := GenerateAbeeDailySummary(context.Background(), &dailySummaryAskerFake{reply: valid + "\n额外说明"}, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-30", WindowStart: start, WindowEnd: start.Add(time.Hour)}); err == nil || !strings.Contains(err.Error(), "no accepted submission") {
		t.Fatalf("trailing prose without delivery must remain invalid, err=%v", err)
	}
}

func TestDailyDecisionPreambleCannotAuthorizeAmbiguousOrInvalidOutput(t *testing.T) {
	start := time.Date(2026, 9, 30, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-30", WindowStart: start, WindowEnd: start.Add(time.Hour)}
	for _, raw := range []string{
		"窗口有进展，但我不确定是否该发送。",
		"先解释。\n\n" + dailySkipReply + "\n额外说明",
		"先解释。\n\n" + dailySkipReply + "\n" + dailyPublishReply("- **进展**：已完成。"),
		"先解释。\n\n" + `{"decision":"publish"}`,
	} {
		if got, err := parseAbeeDailyMarkdown(raw, input, nil); err == nil || got.Outcome == "changes" {
			t.Fatalf("ambiguous/invalid reply must not publish: result=%+v err=%v", got, err)
		}
	}
}

func TestDailyDecisionRejectsUnstructuredTracePreamble(t *testing.T) {
	start := time.Date(2026, 10, 11, 2, 5, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-11", WindowStart: start, WindowEnd: start.Add(5 * time.Minute)}
	raw := "窗口里先误记成已完成，随后确认仍在设计中。这次纠偏值得发布。\n\n" + dailyPublishReply("**REQ-3981 仍在设计中**：先别按完成发布。")
	result, err := parseAbeeDailyMarkdown(raw, input, nil)
	if err == nil || result.Outcome == "changes" {
		t.Fatalf("trace-shaped assistant prose must not bypass the tool delivery: result=%+v err=%v", result, err)
	}
}

func TestGenerateAbeeDailySummaryRetriesControlMarkerInPublishBody(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_bug", CreateTime: "1790553600000"}
	duplicate := dailyPublishReply("- 🐛 **BUG-3147**：系统通知显示已创建。\n- 🏷 **BUG-3147**：同一通知显示已创建。NO_SUMMARY")
	valid := dailyPublishReply("- 🐛 **BUG-3147**：系统通知显示已创建，状态为新建；当前还看不出归属或影响。")
	fake := &dailySummaryAskerFake{replies: []string{duplicate, valid}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}})
	if err != nil || result.Outcome != "changes" || fake.calls != 2 {
		t.Fatalf("result=%+v calls=%d err=%v", result, fake.calls, err)
	}
	if !strings.Contains(fake.inputs[1].Prompt, "decision、markdown") {
		t.Fatalf("retry must restate the minimal decision contract: %s", fake.inputs[1].Prompt)
	}
}

func TestGenerateAbeeDailySummaryRetriesMissingMarkdownField(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	first := larkopenapi.ChatMessage{MessageID: "om_1", CreateTime: fmt.Sprint(start.UnixMilli())}
	second := larkopenapi.ChatMessage{MessageID: "om_2", CreateTime: fmt.Sprint(start.Add(time.Minute).UnixMilli())}
	bad := `{"decision":"publish"}`
	good := dailyPublishReply("- **第一项**：已确认。\n- **第二项**：待确认。")
	fake := &dailySummaryAskerFake{replies: []string{bad, good}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(time.Hour), Messages: []larkopenapi.ChatMessage{first, second}})
	if err != nil || result.Outcome != "changes" || fake.calls != 2 {
		t.Fatalf("result=%+v calls=%d err=%v", result, fake.calls, err)
	}
	if !strings.Contains(fake.inputs[1].Prompt, "decision、markdown") {
		t.Fatalf("retry should explain missing decision fields: %s", fake.inputs[1].Prompt)
	}
}

func TestGenerateAbeeDailySummaryRetriesEmptyAssistantReply(t *testing.T) {
	start := time.Date(2026, 9, 30, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{replies: []string{"", dailySkipReply}, errs: []error{larkabee.ErrEmptyAbeeReply}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-30", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err != nil || result.Outcome != "no_change" || fake.calls != 2 {
		t.Fatalf("result=%+v calls=%d err=%v", result, fake.calls, err)
	}
}

func (f *dailySummaryAskerFake) UploadFiles(_ context.Context, _ larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	f.uploaded = append([]larkabee.UploadFile(nil), files...)
	return []map[string]any{{"file_id": "limen-file-1", "name": files[0].Name}}, nil
}

func TestGenerateAbeeDailySummaryPassesCallerSessionOutsidePrompt(t *testing.T) {
	start := time.Date(2026, 9, 30, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{reply: dailySkipReply}
	_, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{
		Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-30", WindowStart: start, WindowEnd: start.Add(time.Hour),
		CallerUserID: "creator-id", CallerSessionToken: "delegated-creator-session",
	})
	if err != nil {
		t.Fatal(err)
	}
	if fake.input.UserID != "creator-id" || fake.input.SessionToken != "delegated-creator-session" || strings.Contains(fake.input.Prompt, "delegated-creator-session") {
		t.Fatal("summary caller must be in request headers only, outside the model prompt")
	}
}

func TestBuildAbeeDailySummaryPromptUsesOnlyCurrentWindowAndPriorItemState(t *testing.T) {
	var message larkopenapi.ChatMessage
	message.MessageID, message.ChatID, message.CreateTime = "om_1", "oc_1", "1790630400000"
	message.Sender.ID = "ou_sender"
	message.Body.Content = `{"text":"周五提测"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: time.UnixMilli(1790630400000), WindowEnd: time.UnixMilli(1790716800000), Messages: []larkopenapi.ChatMessage{message}, PreviousItems: []AbeeDailySummaryItem{{Key: "release", Title: "提测", Summary: "周四"}}}
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"abee-daily-summary", "om_1", "ou_sender", "周五提测", "周四"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt misses %q", want)
		}
	}

	if strings.Contains(prompt, "昨天的群聊历史完整保留") {
		t.Fatal("prompt must not imply raw history reuse")
	}
}

func TestBuildAbeeDailySummaryPromptUsesGroupLocalTimeForEvidence(t *testing.T) {
	// Isolate TZ in a child process: changing time.Local races with timers
	// left by asynchronous processor tests, even without t.Parallel.
	if os.Getenv("ABEE_DAILY_TIMEZONE_TEST_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestBuildAbeeDailySummaryPromptUsesGroupLocalTimeForEvidence$", "-test.count=1")
		cmd.Env = append(os.Environ(), "TZ=UTC", "ABEE_DAILY_TIMEZONE_TEST_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("UTC subprocess: %v\n%s", err, out)
		}
		return
	}
	if _, offset := time.Now().Zone(); offset != 0 {
		t.Fatal("test subprocess must use UTC")
	}
	created := time.Date(2026, 10, 12, 0, 32, 0, 0, abeeDailyZone)
	updated := created.Add(time.Minute)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: fmt.Sprint(created.UnixMilli()), UpdateTime: fmt.Sprint(updated.UnixMilli())}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-12", WindowStart: created.Add(-2 * time.Minute), WindowEnd: created.Add(3 * time.Minute), Messages: []larkopenapi.ChatMessage{message}}
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Messages []abeeDailyPromptEvidence `json:"messages"`
	}
	if err := json.Unmarshal([]byte(prompt[strings.IndexByte(prompt, '{'):]), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Messages) != 1 || payload.Messages[0].CreatedAt != "2026-10-12T00:32:00+08:00" || payload.Messages[0].UpdatedAt != "2026-10-12T00:33:00+08:00" {
		t.Fatalf("group-local evidence timestamps: %+v", payload.Messages)
	}
}

func TestGenerateAbeeDailySummaryRequiresSuccessfulLarkResourceReads(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_doc", ChatID: "oc_1", CreateTime: "1790553600000"}
	message.Body.Content = `{"text":"设计见 https://example.larksuite.com/docx/doc-token-123456"}`
	fake := &dailySummaryAskerFake{reply: dailySkipReply}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "incomplete" || len(result.InputWarnings) != 1 {
		t.Fatalf("unread resource should fail closed: result=%+v err=%v", result, err)
	}
	fake.snapshot = successfulDocumentReadSnapshot("doc-token-123456")
	result, err = GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "no_change" {
		t.Fatalf("successfully read resource rejected: result=%+v err=%v", result, err)
	}
	fake.snapshot[1]["structuredContent"] = map[string]any{"ok": false, "status": "failed", "result": nil, "error": map[string]any{"code": "PERMISSION_DENIED"}}
	result, err = GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "incomplete" {
		t.Fatalf("failed Lark tool call must keep summary incomplete: result=%+v err=%v", result, err)
	}
	fake.snapshot[1]["structuredContent"] = map[string]any{"ok": true, "status": "succeeded", "result": map[string]any{}, "error": nil}
	fake.snapshot[0]["tool_calls"] = []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_requirement_context", "args": map[string]any{"document_id": "doc-token-123456"}}}
	result, err = GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "incomplete" {
		t.Fatalf("non-Lark/read-only tool must not count as document read: result=%+v err=%v", result, err)
	}
}

func TestAbeeDailyResourceReadRequiresEveryDocumentPage(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_doc", ChatID: "oc_1", CreateTime: "1790553600000"}
	message.Body.Content = `{"text":"设计见 https://example.larksuite.com/docx/doc-token-123456"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	fake := &dailySummaryAskerFake{reply: dailySkipReply}
	fake.snapshot = successfulDocumentReadSnapshot("doc-token-123456")
	fake.snapshot[1]["structuredContent"] = map[string]any{"ok": true, "status": "succeeded", "result": map[string]any{"has_more": true, "page_token": "next-page"}, "error": nil}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "incomplete" {
		t.Fatalf("partial document read must remain incomplete: result=%+v err=%v", result, err)
	}
	fake.snapshot = append(fake.snapshot,
		map[string]any{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-2", "name": "mcp__codriver_agent_mcp__codrive_lark_document_blocks", "args": map[string]any{"document_id": "doc-token-123456", "page_token": "next-page"}}}},
		map[string]any{"type": "tool", "tool_call_id": "call-2", "structuredContent": map[string]any{"ok": true, "status": "succeeded", "result": map[string]any{"has_more": false}, "error": nil}},
	)
	result, err = GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "no_change" {
		t.Fatalf("fully paginated document read rejected: result=%+v err=%v", result, err)
	}
}

func TestAbeeDailyResourceEvidenceScopesToLarkHosts(t *testing.T) {
	message := larkopenapi.ChatMessage{MessageID: "om_links"}
	message.Body.Content = `{"text":"REQ-5237 https://git.fulltrust.link/group/project/issues/42 https://docs.example.com/docx/12345"}`
	if got := reconcileAbeeDailyLarkResourceEvidence([]larkopenapi.ChatMessage{message}, nil); len(got) != 0 {
		t.Fatalf("non-Lark links should be handled by their own evidence path, not Lark MCP: %v", got)
	}
	message.Body.Content = `{"text":"https://example.larksuite.com/drive/folder/fldcn123"}`
	if got := reconcileAbeeDailyLarkResourceEvidence([]larkopenapi.ChatMessage{message}, nil); len(got) == 0 {
		t.Fatal("unhandled Lark resource type must remain incomplete")
	}
}

func successfulDocumentReadSnapshot(documentID string) []map[string]any {
	return []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "call-1", "name": "mcp__codriver_agent_mcp__codrive_lark_document_blocks", "args": map[string]any{"document_id": documentID}}}},
		{"type": "tool", "tool_call_id": "call-1", "structuredContent": map[string]any{"ok": true, "status": "succeeded", "result": map[string]any{"has_more": false, "items": []any{}}, "error": nil}},
	}
}

func TestParseAbeeDailySummaryRejectsUnknownSourcesAndMalformedOutcomes(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{{MessageID: "om_1"}}}
	valid := `{"schema_version":"2","outcome":"changes","card_body":"**方案进展**：整体推进正常，下一步完成方案确认。","items":[{"key":"k","title":"title","change":"new","kind":"decision","summary":"决定","owner_lark_id":"","source_message_ids":["om_1"],"source_times":["2026-09-28T01:00:00+08:00"],"codrive_verification":"not_applicable","ambiguity":""}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(valid, input); err != nil {
		t.Fatalf("valid result rejected: %v", err)
	}
	for _, wrapped := range []string{"JSON\n" + valid, "JSON:\n" + valid, "```json\n" + valid + "\n```"} {
		if _, err := ParseAbeeDailySummary(wrapped, input); err != nil {
			t.Fatalf("known JSON envelope rejected: %v", err)
		}
	}
	unknown := strings.Replace(valid, `"om_1"`, `"om_fabricated"`, 1)
	if _, err := ParseAbeeDailySummary(unknown, input); err == nil {
		t.Fatal("unknown source must be rejected")
	}
	if _, err := ParseAbeeDailySummary("not json", input); err == nil {
		t.Fatal("malformed JSON must be rejected")
	}
}

func TestParseAbeeDailySummaryRequiresCardBodyForChanges(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{{MessageID: "om_1", CreateTime: "1790553600000"}}}
	valid := `{"schema_version":"2","outcome":"changes","card_body":"**接口方案**：已定，当前待完成回归。","items":[{"key":"k","title":"title","change":"new","kind":"plan","summary":"接口方案确认，待回归","source_message_ids":["om_1"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"not_applicable"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(valid, input); err != nil {
		t.Fatalf("valid synthesis rejected: %v", err)
	}
	for _, bad := range []string{
		strings.Replace(valid, "**接口方案**：已定，当前待完成回归。", "本轮无逐作者只读核实结果。", 1),
	} {
		if _, err := ParseAbeeDailySummary(bad, input); err == nil {
			t.Fatal("internal process jargon must not reach a group card")
		}
	}
	metadataJargon := strings.Replace(valid, "接口方案确认，待回归", "未附需求编号或链接，Backend 无法核实。", 1)
	if _, err := ParseAbeeDailySummary(metadataJargon, input); err != nil {
		t.Fatalf("non-public state metadata must not be treated as card prose: %v", err)
	}
	missing := strings.Replace(valid, `"card_body":"**接口方案**：已定，当前待完成回归。",`, "", 1)
	if _, err := ParseAbeeDailySummary(missing, input); err == nil {
		t.Fatal("changes without card body must be rejected")
	}
	empty := strings.Replace(valid, "**接口方案**：已定，当前待完成回归。", "   ", 1)
	if _, err := ParseAbeeDailySummary(empty, input); err == nil {
		t.Fatal("empty card body must be rejected")
	}
}

func TestParseAbeeDailySummaryRejectsSameCodriveObjectInMultipleItems(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{{MessageID: "om_bug", CreateTime: "1790553600000"}}}
	duplicate := `{"schema_version":"2","outcome":"changes","card_body":"- 🐛 **新增 Bug BUG-3147〔新增〕**：系统通知显示 BUG-3147 已创建，当前状态新建。{{source:om_bug}}\n- 🏷 **新增 Bug BUG-3147〔新增〕**：同一通知显示 BUG-3147 已创建，状态新建。{{source:om_bug}}","items":[{"key":"bug-a","title":"BUG-3147","change":"new","kind":"blocker","summary":"BUG-3147 已创建，状态新建","source_message_ids":["om_bug"],"source_times":["2026-09-28T00:00:00+08:00"],"codrive_verification":"not_found"},{"key":"bug-b","title":"新增 Bug BUG-3147","change":"new","kind":"blocker","summary":"BUG-3147 已创建，状态新建","source_message_ids":["om_bug"],"source_times":["2026-09-28T00:00:00+08:00"],"codrive_verification":"not_found"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(duplicate, input); err == nil {
		t.Fatal("same Codrive object must not be split into repeated daily items")
	}
}

func TestValidateAbeeDailyObjectDeduplicationChecksRenderedSegments(t *testing.T) {
	items := []AbeeDailySummaryItem{{Key: "first", Title: "Bug 更新", Summary: "通知已创建"}, {Key: "second", Title: "另一个写法", Summary: "状态新建"}}
	body := "{{item:first}}🐛 BUG-3147〔新增〕{{item:second}}🏷 Bug BUG-3147〔新增〕"
	if err := validateAbeeDailyObjectDeduplication(items, body); err == nil {
		t.Fatal("duplicate object in rendered text must be rejected even when structured titles omit its ID")
	}
}

func TestValidateAbeeDailyCardPresentationRequiresTopicNotOnlyChangeLabel(t *testing.T) {
	item := AbeeDailySummaryItem{Key: "refund", Title: "退款金额沿用旧订单", Change: "new"}
	bad := "{{item:refund}}- ✅ **〔新增〕**：退款申请切换订单后仍沿用上一笔金额。"
	if err := validateAbeeDailyCardPresentation([]AbeeDailySummaryItem{item}, bad); err == nil {
		t.Fatal("a bold change label without a readable topic must be rejected")
	}
	good := "{{item:refund}}- ✅ **退款金额沿用旧订单**〔新增〕：切换订单后仍沿用上一笔金额。"
	if err := validateAbeeDailyCardPresentation([]AbeeDailySummaryItem{item}, good); err != nil {
		t.Fatalf("a concise bold topic should pass without requiring a fixed template: %v", err)
	}
}

func TestValidateAbeeDailyCardPresentationRejectsAnonymousActorsAndMentionTokens(t *testing.T) {
	item := AbeeDailySummaryItem{Key: "item", Title: "测试任务删除", Change: "new"}
	for _, body := range []string{
		"{{item:item}}**测试任务删除**：成员反馈日报太长。",
		"{{item:item}}**测试任务删除**：有人请 @_user_1 删除。",
		"{{item:item}}**测试任务删除**：发言人要求删除。",
	} {
		if err := validateAbeeDailyCardPresentation([]AbeeDailySummaryItem{item}, body); err == nil {
			t.Errorf("card must not use anonymous attribution: %s", body)
		}
	}
}

func TestValidateAbeeDailyActorAttributionRequiresNamedOperatorForStatusNotice(t *testing.T) {
	message := larkopenapi.ChatMessage{MessageID: "om_notice"}
	message.Body.Content = `{"text":"工作项状态变更，操作账号 @_user_1"}`
	message.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_jory","name":"Jory-AI-Codrive（乔瑞）"}`)}
	input := AbeeDailySummaryInput{Messages: []larkopenapi.ChatMessage{message}}
	item := AbeeDailySummaryItem{Key: "work", SourceMessageIDs: []string{"om_notice"}}
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, "{{item:work}}**开发联调〔有更新〕**：状态待开始 → 进行中。群内讨论"); err == nil {
		t.Fatal("status notice with an explicit operator must attribute the named operator")
	}
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, "{{item:work}}**开发联调〔有更新〕**：@Jory-AI-Codrive（乔瑞）将状态从待开始改为进行中。群内讨论"); err != nil {
		t.Fatalf("explicit operator name should satisfy attribution: %v", err)
	}
}

func TestValidateAbeeDailyActorAttributionAcceptsExplicitResolvedNameInNaturalLanguage(t *testing.T) {
	message := larkopenapi.ChatMessage{MessageID: "om_notice"}
	message.Sender.ID = "ou_jory"
	message.Body.Content = `{"text":"Jory-AI-Codrive（乔瑞）今天把状态从待开始改为进行中，修复尚未完成。"}`
	input := AbeeDailySummaryInput{
		Messages:         []larkopenapi.ChatMessage{message},
		UserDisplayNames: map[string]string{"ou_jory": "Jory-AI-Codrive（乔瑞）"},
	}
	item := AbeeDailySummaryItem{Key: "work", SourceMessageIDs: []string{"om_notice"}}
	body := "{{item:work}}**移动端弹窗回归〔有更新〕**：@Jory-AI-Codrive（乔瑞）将状态从待开始改为进行中。"
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, body); err != nil {
		t.Fatalf("an explicitly named and resolved operator in natural language should pass: %v", err)
	}
}

func TestValidateAbeeDailyActorAttributionReplaysShortDisplayNameFromTrace(t *testing.T) {
	message := larkopenapi.ChatMessage{MessageID: "om_x100b63ba789894a0ee877fcb7cc3086"}
	message.Sender.ID = "ou_e3729d059a5dac94c631a9e2853cd27f"
	message.Body.Content = `{"text":"【日报E2E测试·仅测试空间模拟】工作项「移动端弹窗回归」：Jory-AI-Codrive（乔瑞）今天把状态从“待开始”改为“进行中”；他补充已定位原因，修复尚未完成，QA 明早复测“首次进入”和“返回后重进”两条路径，通过前先不发布。仅用于日报 E2E，不对应真实需求或生产问题。E2E·Jory-AI-Codrive“”“”QA “”“” E2E"}`
	input := AbeeDailySummaryInput{
		Messages:         []larkopenapi.ChatMessage{message},
		UserDisplayNames: map[string]string{message.Sender.ID: "Jory-AI-Codrive"},
	}
	item := AbeeDailySummaryItem{Key: "codrive_work_item_20261009", SourceMessageIDs: []string{message.MessageID}}
	body := `- **移动端弹窗回归工作项〔有更新〕** {{item:codrive_work_item_20261009}}
  @Jory-AI-Codrive 将该工作项状态从“待开始”改为“进行中”。他补充已定位原因、修复尚未完成，QA 明早复测“首次进入”和“返回后重进”两条路径，通过前先不发布；当前可查询的 Codrive 空间里没找到对应记录。群内讨论 {{source:om_x100b63ba789894a0ee877fcb7cc3086}}`
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, body); err != nil {
		t.Fatalf("trace operator and model card must pass attribution: %v", err)
	}
}

func TestValidateAbeeDailyActorAttributionDoesNotInferOperatorFromSenderAlone(t *testing.T) {
	message := larkopenapi.ChatMessage{MessageID: "om_notice"}
	message.Sender.ID = "ou_jory"
	message.Body.Content = `{"text":"今天工作项状态从待开始改为进行中，Jory-AI-Codrive（乔瑞）说修复尚未完成。"}`
	input := AbeeDailySummaryInput{
		Messages:         []larkopenapi.ChatMessage{message},
		UserDisplayNames: map[string]string{"ou_jory": "Jory-AI-Codrive（乔瑞）"},
	}
	item := AbeeDailySummaryItem{Key: "work", SourceMessageIDs: []string{"om_notice"}}
	body := "{{item:work}}**移动端弹窗回归〔有更新〕**：操作人暂无法确认，Jory 表示修复尚未完成。"
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, body); err != nil {
		t.Fatalf("a sender merely mentioned as reporter must not be required as the operator: %v", err)
	}
	misattributed := "{{item:work}}**移动端弹窗回归〔有更新〕**：@Jory-AI-Codrive（乔瑞）将状态从待开始改为进行中。"
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, misattributed); err == nil {
		t.Fatal("the sender must not be attributed as operator when the source does not link them to the status change")
	}
}

func TestValidateAbeeDailyActorAttributionDisclosesUnknownOperator(t *testing.T) {
	message := larkopenapi.ChatMessage{MessageID: "om_notice"}
	message.Body.Content = `{"text":"工作项状态变更，操作账号 @_user_1"}`
	message.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_unknown"}`)}
	input := AbeeDailySummaryInput{Messages: []larkopenapi.ChatMessage{message}}
	item := AbeeDailySummaryItem{Key: "work", SourceMessageIDs: []string{"om_notice"}}
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, "{{item:work}}**开发联调〔有更新〕**：状态已更新。群内讨论"); err == nil {
		t.Fatal("an unresolved status-change operator must not be silently omitted")
	}
	body := "{{item:work}}**开发联调〔有更新〕**：状态已更新，操作人暂无法确认。群内讨论"
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, body); err != nil {
		t.Fatalf("explicitly disclosing an unresolved operator should pass: %v", err)
	}
}

func TestValidateAbeeDailyActorAttributionRequiresUnknownWhenStatusChangesWithoutActor(t *testing.T) {
	message := larkopenapi.ChatMessage{MessageID: "om_notice"}
	message.Body.Content = `{"text":"工作项状态：待开始 → 进行中"}`
	input := AbeeDailySummaryInput{Messages: []larkopenapi.ChatMessage{message}}
	item := AbeeDailySummaryItem{Key: "work", SourceMessageIDs: []string{"om_notice"}}
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, "{{item:work}}**开发联调〔有更新〕**：状态从待开始改为进行中。群内讨论"); err == nil {
		t.Fatal("a status transition without an identified operator must disclose the unknown operator")
	}
	body := "{{item:work}}**开发联调〔有更新〕**：状态从待开始改为进行中，操作人暂无法确认。群内讨论"
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, body); err != nil {
		t.Fatalf("an explicitly unknown operator should pass: %v", err)
	}
}

func TestValidateAbeeDailyActorAttributionDoesNotConfuseAssigneeWithOperator(t *testing.T) {
	message := larkopenapi.ChatMessage{MessageID: "om_notice"}
	message.Body.Content = `{"text":"工作项状态变更，操作账号 @_user_1，负责人 @_user_2"}`
	message.Mentions = []json.RawMessage{
		json.RawMessage(`{"key":"@_user_1","id":"ou_jory","name":"Jory-AI-Codrive（乔瑞）"}`),
		json.RawMessage(`{"key":"@_user_2","id":"ou_owner","name":"Rock-Codrive-BE-WEB3"}`),
	}
	input := AbeeDailySummaryInput{Messages: []larkopenapi.ChatMessage{message}}
	item := AbeeDailySummaryItem{Key: "work", SourceMessageIDs: []string{"om_notice"}}
	body := "{{item:work}}**开发联调**：@Jory-AI-Codrive（乔瑞）将状态从待开始改为进行中。"
	if err := validateAbeeDailyActorAttribution(input, []AbeeDailySummaryItem{item}, body); err != nil {
		t.Fatalf("the named operator should satisfy attribution without requiring the assignee: %v", err)
	}
}

func TestValidateAbeeDailyObjectDeduplicationAllowsSeparateWorkItemsUnderOneRequirement(t *testing.T) {
	items := []AbeeDailySummaryItem{{Key: "first", Title: "WI-11126", Summary: "REQ-1723 下的设计任务"}, {Key: "second", Title: "WI-11127", Summary: "REQ-1723 下的联调任务"}}
	body := "{{item:first}}WI-11126〔有更新〕（REQ-1723）{{item:second}}WI-11127〔新增〕（REQ-1723）"
	if err := validateAbeeDailyObjectDeduplication(items, body); err != nil {
		t.Fatalf("distinct work items under a shared requirement must remain separate: %v", err)
	}
}

func TestParseAbeeDailySummaryAllowsOnlySourceEvidenceLinks(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", CreateTime: "1790553600000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"需求说明 https://docs.example.com/plan"}`
	input := AbeeDailySummaryInput{WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	base := `{"schema_version":"2","outcome":"changes","card_body":"- [需求说明](https://docs.example.com/plan) {{item:k}}**需求推进〔新增〕**：接口方案已定。群内讨论 {{source:om_1}}","items":[{"key":"k","title":"需求推进","change":"new","kind":"decision","summary":"接口方案确认","source_message_ids":["om_1"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"not_applicable"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(base, input); err != nil {
		t.Fatalf("source-evidenced link rejected: %v", err)
	}
	unlinkedSource := strings.Replace(base, "- [需求说明](https://docs.example.com/plan) {{item:k}}**需求推进〔新增〕**", "- {{item:k}}**需求推进〔新增〕**", 1)
	if _, err := ParseAbeeDailySummary(unlinkedSource, input); err != nil {
		t.Fatalf("generic document links should not be forced into the summary: %v", err)
	}
	invented := strings.Replace(base, "https://docs.example.com/plan", "https://docs.example.com/other", 1)
	if _, err := ParseAbeeDailySummary(invented, input); err == nil {
		t.Fatal("link absent from source evidence must be rejected")
	}
}

func TestParseAbeeDailySummaryPreservesOriginalCodriveObjectLink(t *testing.T) {
	start := time.Date(2026, 10, 9, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_project", ChatID: "oc_1", CreateTime: "1791504000000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"【需求更新】REQ-5237 方案调整 https://gate-codriver-test.gatexsecurity.com/project-space/requirements/5237"}`
	link := "https://gate-codriver-test.gatexsecurity.com/project-space/requirements/5237"
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-09", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}, CodriveChecks: []AbeeDailyCodriveCheck{{SourceMessageID: "om_project", Reference: "REQ-5237", ObjectType: "requirement", Status: "not_found"}, {SourceMessageID: "om_project", Reference: link, ObjectType: "requirement", Status: "not_found"}}}
	base := `{"schema_version":"2","outcome":"changes","card_body":"{{item:project}}**需求更新（REQ-5237）**：方案调整；当前可查询的 Codrive 空间里没找到对应记录。群内讨论 {{source:om_project}}","items":[{"key":"project","title":"REQ-5237 需求更新","change":"updated","kind":"result","summary":"REQ-5237 方案调整","source_message_ids":["om_project"],"source_times":["2026-10-09T00:00:00+08:00"],"codrive_verification":"not_found"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(base, input); err == nil || !strings.Contains(err.Error(), "original Codrive object link") {
		t.Fatalf("summary must preserve an object link already present in its source message, err=%v", err)
	}
	linked := strings.Replace(base, "需求更新（REQ-5237）", "[需求更新（REQ-5237）]("+link+")", 1)
	if _, err := ParseAbeeDailySummary(linked, input); err != nil {
		t.Fatalf("summary with the original object link should pass: %v", err)
	}
}

func TestParseAbeeDailySummaryAcceptsVerifiedReplacementForOriginalObjectLink(t *testing.T) {
	start := time.Date(2026, 10, 9, 0, 0, 0, 0, abeeDailyZone)
	original := "https://codrive.example.com/project-space/requirements-v2?spaceId=space-1&requirementId=req-uuid"
	canonical := "https://codrive.example.com/project-space/requirements-v2?spaceId=space-1&viewId=created&previewRequirementId=req-uuid"
	other := "https://codrive.example.com/project-space/requirements-v2?spaceId=space-1&previewRequirementId=other-uuid"
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: "1791504000000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"REQ-5237 更新 ` + original + `"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-09", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}, VerifiedReferences: []AbeeDailyReference{{SourceMessageID: "om_1", Reference: original, URL: canonical}, {SourceMessageID: "om_1", Reference: "REQ-5237", URL: canonical}}}
	input.trustedObjectOrigin = "https://codrive.example.com"
	raw := `{"schema_version":"2","outcome":"changes","card_body":"{{item:k}}**[REQ-5237](` + canonical + `)〔新增〕**：需求更新。群内讨论 {{source:om_1}}","items":[{"key":"k","title":"REQ-5237","change":"new","kind":"result","summary":"REQ-5237 更新","source_message_ids":["om_1"],"source_times":["2026-10-09T00:00:00+08:00"],"codrive_verification":"verified"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(raw, input); err != nil {
		t.Fatalf("verified canonical link for the same source object should pass: %v", err)
	}
	input.VerifiedReferences[0].Reference = other
	var result AbeeDailySummaryResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	if err := validateAbeeDailyOriginalObjectLinks(result, input); err == nil || !strings.Contains(err.Error(), "original Codrive object link") {
		t.Fatalf("a canonical link verified for another object must not replace the original link: %v", err)
	}
}

func TestParseAbeeDailySummaryAllowsOnlyVerifiedObjectLinks(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: "1790553600000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"REQ-5237 今天推进"}`
	link := "https://codrive.example.com/project-space/requirements-v2?spaceId=space-1&previewRequirementId=req-uuid"
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}, VerifiedReferences: []AbeeDailyReference{{SourceMessageID: "om_1", Reference: "REQ-5237", URL: link}}}
	input.trustedObjectOrigin = "https://codrive.example.com"
	raw := `{"schema_version":"2","outcome":"changes","card_body":"{{item:k}}**[REQ-5237](` + link + `)〔新增〕**：接口方案已定。群内讨论 {{source:om_1}}","items":[{"key":"k","title":"REQ-5237","change":"new","kind":"decision","summary":"REQ-5237 接口方案确认","source_message_ids":["om_1"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"verified"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(raw, input); err != nil {
		t.Fatalf("verified Backend object link rejected: %v", err)
	}
	withoutLink := strings.Replace(raw, "[REQ-5237]("+link+")", "REQ-5237", 1)
	if _, err := ParseAbeeDailySummary(withoutLink, input); err == nil {
		t.Fatal("verified item omitted its available Codrive link")
	}
	input.VerifiedReferences[0].URL = ""
	if _, err := ParseAbeeDailySummary(raw, input); err == nil {
		t.Fatal("model-supplied Codrive URL must not pass without Backend link")
	}
	input.VerifiedReferences[0].URL = strings.Replace(link, "codrive.example.com", "outside.example.com", 1)
	if _, err := BuildAbeeDailySummaryPrompt(input); err == nil {
		t.Fatal("verified object URL outside configured Codrive origin must be rejected")
	}
}

func TestParseAbeeDailySummaryRequiresPlainLanguageDisclosureForCodriveOutcomes(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: "1790553600000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"REQ-5237 今天讨论"}`
	base := `{"schema_version":"2","outcome":"changes","card_body":"{{item:k}}**REQ-5237**〔新增〕：今天讨论了方案。` + `{{source:om_1}}","items":[{"key":"k","title":"REQ-5237","change":"new","kind":"decision","summary":"方案有进展","source_message_ids":["om_1"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"not_found"}],"input_warnings":[]}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}, CodriveChecks: []AbeeDailyCodriveCheck{{SourceMessageID: "om_1", Reference: "REQ-5237", ObjectType: "requirement", Status: "not_found"}}}
	if _, err := ParseAbeeDailySummary(base, input); err == nil {
		t.Fatal("not-found check must be disclosed in the public card")
	}
	input.CodriveChecks[0].Status = "unverified"
	if _, err := ParseAbeeDailySummary(base, input); err == nil {
		t.Fatal("tool or identity failures must not be described as not found")
	}
	input.CodriveChecks[0].Status = "not_found"
	withDisclosure := strings.Replace(base, "今天讨论了方案。", "今天讨论了方案；当前可查询的 Codrive 空间里没找到对应记录。", 1)
	if _, err := ParseAbeeDailySummary(withDisclosure, input); err != nil {
		t.Fatalf("clear not-found disclosure should pass: %v", err)
	}
	input.CodriveChecks[0].Status = "permission_denied"
	if _, err := ParseAbeeDailySummary(withDisclosure, input); err == nil {
		t.Fatal("permission failure must not be described as not found")
	}
}

func TestParseAbeeDailySummaryRejectsCodriveItemWhenVerificationWasDropped(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: "1790553600000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"REQ-99999999 通知中心筛选条件仍有问题"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	raw := `{"schema_version":"2","outcome":"changes","card_body":"{{item:k}}**通知中心筛选条件〔新增〕**：切换项目后仍沿用旧筛选条件。群内讨论 {{source:om_1}}","items":[{"key":"k","title":"通知中心筛选条件","change":"new","kind":"blocker","summary":"REQ-99999999 在切换项目后仍沿用旧筛选条件","source_message_ids":["om_1"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"unverified"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(raw, input); err == nil || !strings.Contains(err.Error(), "without a verification result") {
		t.Fatalf("summary item must fail closed when its Codrive verification was dropped, err=%v", err)
	}
	input.CodriveChecks = []AbeeDailyCodriveCheck{{SourceMessageID: "om_1", Reference: "REQ-99999999", ObjectType: "requirement", Status: "not_found"}}
	if _, err := ParseAbeeDailySummary(raw, input); err == nil || !strings.Contains(err.Error(), "omits the disclosure") {
		t.Fatalf("not-found result must require plain-language disclosure, err=%v", err)
	}
	raw = strings.Replace(raw, "切换项目后仍沿用旧筛选条件。", "切换项目后仍沿用旧筛选条件；当前可查询的 Codrive 空间里没找到对应记录。", 1)
	if _, err := ParseAbeeDailySummary(raw, input); err != nil {
		t.Fatalf("covered and disclosed not-found reference should pass: %v", err)
	}
}

func TestBuildAbeeDailySummaryPromptRejectsCodriveCheckWithoutSource(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(time.Hour), CodriveChecks: []AbeeDailyCodriveCheck{{SourceMessageID: "om_missing", Reference: "REQ-5237", Status: "not_found"}}}
	if _, err := BuildAbeeDailySummaryPrompt(input); err == nil {
		t.Fatal("Codrive check without a source message must be rejected")
	}
}

func TestBuildAbeeDailySummaryPromptSurfacesCodriveCheckAtEnd(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: "1790553600000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"REQ-99999999 接口联调状态有变化"}`
	input := AbeeDailySummaryInput{
		Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start,
		WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message},
		CodriveChecks: []AbeeDailyCodriveCheck{{SourceMessageID: "om_1", Reference: "REQ-99999999", Status: "not_found"}},
	}
	prompt, err := BuildAbeeDailySummaryPrompt(input)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"codrive_checks"`, `"not_found"`} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("missing check evidence: %s", want)
		}
	}
}

func TestAbeeDailyCodriveDisclosureForPrompt(t *testing.T) {
	tests := []struct {
		status string
		link   bool
		want   string
	}{
		{"not_found", false, "当前可查询的 Codrive 空间里没找到对应记录"},
		{"permission_denied", false, "当前发言人的权限无法核实"},
		{"ambiguous", false, "有多个可能记录，暂时无法确定对应哪一个"},
		{"unverified", false, "本轮未能核实"},
		{"verified", false, "已在 Codrive 找到对应记录，但暂时无法提供链接"},
		{"verified", true, "已找到记录；必须使用 verified_references 的可用链接"},
	}
	for _, test := range tests {
		if got := abeeDailyCodriveDisclosureForPrompt(test.status, test.link); got != test.want {
			t.Errorf("status=%s link=%t got %q, want %q", test.status, test.link, got, test.want)
		}
	}
}

func TestParseAbeeDailySummaryRejectsObjectLinkOnAnotherItem(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	first := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: "1790553600000"}
	first.Body.Content = `{"text":"REQ-5237 方案确认"}`
	second := larkopenapi.ChatMessage{MessageID: "om_2", ChatID: "oc_1", CreateTime: "1790557200000"}
	second.Body.Content = `{"text":"独立的客服排班"}`
	link := "https://codrive.example.com/project-space/requirements-v2?spaceId=space-1&previewRequirementId=req-uuid"
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{first, second}, VerifiedReferences: []AbeeDailyReference{{SourceMessageID: "om_1", Reference: "REQ-5237", URL: link}}}
	input.trustedObjectOrigin = "https://codrive.example.com"
	raw := `{"schema_version":"2","outcome":"changes","card_body":"- {{item:a}}**REQ-5237〔新增〕**：方案确认。群内讨论 {{source:om_1}}\n- {{item:b}}**[客服排班](` + link + `)〔新增〕**：已排定。群内讨论 {{source:om_2}}","items":[{"key":"a","title":"REQ-5237","change":"new","kind":"decision","summary":"REQ-5237 方案确认","source_message_ids":["om_1"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"verified"},{"key":"b","title":"客服排班","change":"new","kind":"plan","summary":"客服排班已排定","source_message_ids":["om_2"],"source_times":["2026-09-28T09:00:00+08:00"],"codrive_verification":"not_applicable"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(raw, input); err == nil {
		t.Fatal("verified object link placed under a different source item must be rejected")
	}
}

func TestGenerateAbeeDailySummaryRetriesLegacyOutput(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{replies: []string{
		`{"schema_version":"2","outcome":"no_change","items":[]}`,
		dailyPublishReply("**方案已确认**：周五安排回归。"),
	}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err != nil || fake.calls != 2 || result.Outcome != "changes" || !strings.Contains(fake.inputs[1].Prompt, "decision、markdown") {
		t.Fatalf("legacy output must be rejected and retried under the new contract: result=%+v calls=%d err=%v", result, fake.calls, err)
	}
}

func TestGenerateAbeeDailySummaryPreservesVerifiedLink(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: "1790553600000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"REQ-5237 接口方案确认"}`
	link := "https://codrive.example.com/project-space/requirements-v2?spaceId=space-1&previewRequirementId=req-uuid"
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}, VerifiedReferences: []AbeeDailyReference{{SourceMessageID: "om_1", Reference: "REQ-5237", URL: link}}}
	input.trustedObjectOrigin = "https://codrive.example.com"
	fake := &dailySummaryAskerFake{reply: dailyPublishReply("**[REQ-5237](" + link + ")**：接口方案已确认。")}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || fake.calls != 1 || !strings.Contains(result.CardBody, "]("+link+")") {
		t.Fatalf("verified source link must remain clickable: result=%+v calls=%d err=%v", result, fake.calls, err)
	}
}

func TestGenerateAbeeDailySummaryPassesCodriveCheckToAgent(t *testing.T) {
	start := time.Date(2026, 10, 9, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_not_found", ChatID: "oc_1", CreateTime: fmt.Sprint(start.Add(time.Hour).UnixMilli())}
	message.Sender.ID, message.Sender.SenderType = "ou_jory", "user"
	message.Body.Content = `{"text":"工作项‘状态归属验证’状态从待开始改为进行中，操作账号 @_user_1"}`
	message.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_jory","name":"Jory-AI-Codrive（乔瑞）"}`)}
	input := AbeeDailySummaryInput{
		Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-09", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message},
		CodriveChecks: []AbeeDailyCodriveCheck{{SourceMessageID: "om_not_found", Reference: "状态归属验证", ObjectType: "work_item", Status: "not_found"}},
	}
	fake := &dailySummaryAskerFake{reply: dailyPublishReply("**状态归属验证**：@Jory-AI-Codrive（乔瑞）将状态从待开始改为进行中；当前可查询的 Codrive 空间里没找到对应记录。")}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "changes" || fake.calls != 1 {
		t.Fatalf("result=%+v calls=%d err=%v", result, fake.calls, err)
	}
	if !strings.Contains(fake.input.Prompt, `"status":"not_found"`) || !strings.Contains(result.CardBody, "当前可查询的 Codrive 空间里没找到对应记录") {
		t.Fatalf("Codrive check lost from prompt or final body: prompt=%s result=%+v", fake.input.Prompt, result)
	}
}

func TestGenerateAbeeDailySummaryAcceptsOnlySearchResultLinks(t *testing.T) {
	start := time.Date(2026, 10, 8, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_research", ChatID: "oc_1", CreateTime: "1791417600000"}
	message.Body.Content = `{"text":"请 Abee 查查 Codex 最近更新，比较我们是否值得借鉴"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-08", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	answer := dailyPublishReply("**Codex 能力调研**：已找到 [官方更新说明](https://openai.com/index/codex-update/)；是否借鉴仍待产品评估。")
	fake := &dailySummaryAskerFake{reply: answer, snapshot: []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "web-1", "name": "web_search", "args": map[string]any{"query": "Codex updates"}}}},
		{"type": "tool", "tool_call_id": "web-1", "content": `{"type":"result","data":[{"title":"Official update","url":"https://openai.com/index/codex-update/"}]}`},
	}}
	if result, err := GenerateAbeeDailySummary(context.Background(), fake, input); err != nil || !strings.Contains(result.CardBody, "](https://openai.com/index/codex-update/)") {
		t.Fatalf("link from successful web_search result rejected: result=%+v err=%v", result, err)
	}
	fake.snapshot[1]["content"] = `{"type":"error","error_msg":"search failed"}`
	if result, err := GenerateAbeeDailySummary(context.Background(), fake, input); err != nil || strings.Contains(result.CardBody, "](https://openai.com/index/codex-update/)") {
		t.Fatalf("failed web search must remove unverified link: result=%+v err=%v", result, err)
	}
	fake.snapshot[1]["content"] = `{"type":"result","data":[{"url":"http://127.0.0.1/private"}]}`
	fake.reply = dailyPublishReply("**调研**：[内网地址](http://127.0.0.1/private) 不应可点。")
	if result, err := GenerateAbeeDailySummary(context.Background(), fake, input); err != nil || strings.Contains(result.CardBody, "](http://127.0.0.1/private)") {
		t.Fatalf("local URL in search output must not become a public card link: result=%+v err=%v", result, err)
	}
}

func TestParseAbeeDailySummaryRejectsNoChangeWithWarnings(t *testing.T) {
	input := AbeeDailySummaryInput{}
	_, err := ParseAbeeDailySummary(`{"schema_version":"2","outcome":"no_change","items":[],"input_warnings":["attachment failed"]}`, input)
	if err == nil {
		t.Fatal("incomplete evidence cannot be reported as quiet day")
	}
}

func TestAbeeDailySummaryVerifiedClaimRequiresTrustedReference(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_1", ChatID: "oc_1", CreateTime: "1790553600000"}
	message.Sender.ID, message.Sender.SenderType = "ou_1", "user"
	message.Body.Content = `{"text":"REQ-5237 已完成"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	raw := `{"schema_version":"2","outcome":"changes","card_body":"**REQ-5237 完成情况**：整体进展已更新，当前重点是完成下一步跟进。","items":[{"key":"REQ-5237","title":"REQ-5237","change":"completed","kind":"result","summary":"REQ-5237 已完成","owner_lark_id":"","source_message_ids":["om_1"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"verified","ambiguity":""}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(raw, input); err == nil {
		t.Fatal("model-only verified claim accepted")
	}
	input.VerifiedReferences = []AbeeDailyReference{{SourceMessageID: "om_1", Reference: "REQ-5237"}}
	if _, err := BuildAbeeDailySummaryPrompt(input); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseAbeeDailySummary(raw, input); err != nil {
		t.Fatalf("verified source rejected: %v", err)
	}
	input.VerifiedReferences[0].SourceMessageID = "om_other"
	if _, err := BuildAbeeDailySummaryPrompt(input); err == nil {
		t.Fatal("verified reference from another source accepted")
	}
}

func TestAbeeDailyNextStateMergesChangesAndDropsTerminalItems(t *testing.T) {
	previous := []AbeeDailySummaryItem{
		{Key: "keep", Title: "保持中的事项", Change: "updated", Summary: "旧摘要"},
		{Key: "done", Title: "已完成事项", Change: "new", Summary: "旧摘要"},
		{Key: "withdrawn", Title: "被撤回事项", Change: "new", Summary: "旧摘要"},
		{Key: "resolved", Title: "已解决阻塞", Change: "new", Summary: "旧摘要"},
	}
	result := AbeeDailySummaryResult{Outcome: "changes", Items: []AbeeDailySummaryItem{
		{Key: "keep", Title: "保持中的事项", Change: "updated", Summary: "新摘要"},
		{Key: "done", Title: "已完成事项", Change: "completed", Summary: "负责人已完成"},
		{Key: "withdrawn", Title: "被撤回事项", Change: "withdrawn", Summary: "原结论已撤回"},
		{Key: "resolved", Title: "已解决阻塞", Change: "resolved", Summary: "阻塞已解除"},
		{Key: "new", Title: "新事项", Change: "new", Summary: "新摘要"},
	}}
	state, publish, err := BuildAbeeDailyNextState(previous, result)
	if err != nil {
		t.Fatal(err)
	}
	if len(publish) != 4 {
		t.Fatalf("published delta should omit the internal resolved transition; got %d", len(publish))
	}
	want := map[string]string{"keep": "updated", "new": "new", "done": "completed", "withdrawn": "withdrawn", "resolved": "resolved"}
	if len(state) != len(want) {
		t.Fatalf("next item state = %#v, want updated/new items and terminal markers", state)
	}
	for _, item := range state {
		if change, ok := want[item.Key]; !ok || item.Change != change {
			t.Fatalf("unexpected state item: %#v", item)
		}
	}
}

func TestAbeeDailyNextStateRejectsDuplicateAndUnknownTransitions(t *testing.T) {
	_, _, err := BuildAbeeDailyNextState(nil, AbeeDailySummaryResult{Outcome: "changes", Items: []AbeeDailySummaryItem{
		{Key: "duplicate", Change: "new"}, {Key: "duplicate", Change: "new"},
	}})
	if err == nil {
		t.Fatal("duplicate item keys must be rejected")
	}
	_, _, err = BuildAbeeDailyNextState(nil, AbeeDailySummaryResult{Outcome: "changes", Items: []AbeeDailySummaryItem{{Key: "missing", Change: "updated"}}})
	if err == nil {
		t.Fatal("updated item with no previous state must be rejected")
	}
}

func TestAbeeDailyNextStateReopenUsesExistingTerminalKey(t *testing.T) {
	previous := []AbeeDailySummaryItem{{Key: "follow-up", Title: "补样例", Change: "completed", Summary: "负责人已完成"}}
	result := AbeeDailySummaryResult{Outcome: "changes", Items: []AbeeDailySummaryItem{{Key: "follow-up", Title: "补样例", Change: "updated", Summary: "重新打开待补一组样例"}}}
	state, card, err := BuildAbeeDailyNextState(previous, result)
	if err != nil {
		t.Fatal(err)
	}
	if len(state) != 1 || state[0].Key != "follow-up" || state[0].Change != "updated" || len(card) != 1 {
		t.Fatalf("reopened item did not retain its stable identity: state=%+v card=%+v", state, card)
	}
}

func TestAbeeDailySummarySourceTimesMustMatchEachMessage(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	m1 := larkopenapi.ChatMessage{MessageID: "om_1", CreateTime: "1790553600000"}
	m2 := larkopenapi.ChatMessage{MessageID: "om_2", CreateTime: "1790557200000"}
	input := AbeeDailySummaryInput{WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{m1, m2}}
	raw := `{"schema_version":"2","outcome":"changes","card_body":"**事项进展**：整体推进正常，下一步完成方案确认。","items":[{"key":"k","title":"title","change":"new","kind":"decision","summary":"决定","source_message_ids":["om_1","om_2"],"source_times":["2026-09-28T08:00:00+08:00","2026-09-28T09:00:00+08:00"],"codrive_verification":"not_applicable"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(raw, input); err != nil {
		t.Fatalf("correct source-time pairs rejected: %v", err)
	}
	wrong := strings.Replace(raw, `"2026-09-28T09:00:00+08:00"`, `"2026-09-28T10:00:00+08:00"`, 1)
	corrected, err := ParseAbeeDailySummary(wrong, input)
	if err != nil || corrected.Items[0].SourceTimes[1] != "2026-09-28T09:00:00+08:00" {
		t.Fatalf("source time was not restored from trusted message evidence: result=%+v err=%v", corrected, err)
	}
	swapped := strings.Replace(raw, `["2026-09-28T08:00:00+08:00","2026-09-28T09:00:00+08:00"]`, `["2026-09-28T09:00:00+08:00","2026-09-28T08:00:00+08:00"]`, 1)
	corrected, err = ParseAbeeDailySummary(swapped, input)
	if err != nil || corrected.Items[0].SourceTimes[0] != "2026-09-28T08:00:00+08:00" || corrected.Items[0].SourceTimes[1] != "2026-09-28T09:00:00+08:00" {
		t.Fatalf("swapped source times were not restored from IDs: result=%+v err=%v", corrected, err)
	}
}

func TestAbeeDailySummaryAcceptsOldMessageEditedInFrozenWindow(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_old", ChatID: "oc_1", CreateTime: "1790467200000", UpdateTime: "1790553600000"}
	message.Body.Content = `{"text":"原结论已更正"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	if _, err := BuildAbeeDailySummaryPrompt(input); err != nil {
		t.Fatalf("old thread edit in window was rejected: %v", err)
	}
	raw := `{"schema_version":"2","outcome":"changes","card_body":"**结论更正**：原结论已更正。","items":[{"key":"k","title":"更正","change":"updated","kind":"correction","summary":"原结论已更正","source_message_ids":["om_old"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"not_applicable"}],"input_warnings":[]}`
	if _, err := ParseAbeeDailySummary(raw, input); err != nil {
		t.Fatalf("old message edit time was rejected: %v", err)
	}
	message.UpdateTime = ""
	input.Messages = []larkopenapi.ChatMessage{message}
	if _, err := BuildAbeeDailySummaryPrompt(input); err == nil {
		t.Fatal("old untouched message was accepted")
	}
}

func TestAbeeDailySummaryEditedContentMustCiteUpdateTime(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_edit", CreateTime: "1790553600000", UpdateTime: "1790557200000", Updated: true}
	input := AbeeDailySummaryInput{WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}}
	raw := `{"schema_version":"2","outcome":"changes","card_body":"**内容更正**：编辑后的正文。","items":[{"key":"k","title":"更正","change":"updated","kind":"correction","summary":"编辑后的正文","source_message_ids":["om_edit"],"source_times":["2026-09-28T08:00:00+08:00"],"codrive_verification":"not_applicable"}],"input_warnings":[]}`
	result, err := ParseAbeeDailySummary(raw, input)
	if err != nil || result.Items[0].SourceTimes[0] != "2026-09-28T09:00:00+08:00" {
		t.Fatalf("edited content time was not restored from Lark evidence: result=%+v err=%v", result, err)
	}
}

func TestGenerateAbeeDailySummaryUsesOneShotLimenRequest(t *testing.T) {
	fake := &dailySummaryAskerFake{reply: dailySkipReply}
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	got, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour)})
	if err != nil || got.Outcome != "no_change" {
		t.Fatalf("result=%+v err=%v", got, err)
	}
	if fake.input.ConversationID != "" || !strings.Contains(fake.input.Prompt, "abee-daily-summary") {
		t.Fatalf("unexpected Limen input: %+v", fake.input)
	}
}

func TestGenerateAbeeDailySummaryUploadsOnlySourceBoundAttachments(t *testing.T) {
	start := time.Date(2026, 9, 28, 0, 0, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_file", ChatID: "oc_1", CreateTime: "1790553600000", MsgType: "file"}
	fake := &dailySummaryAskerFake{reply: dailySkipReply}
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-09-28", WindowStart: start, WindowEnd: start.Add(24 * time.Hour), Messages: []larkopenapi.ChatMessage{message}, Attachments: []AbeeDailyAttachment{{SourceMessageID: "om_file", File: larkabee.UploadFile{Name: "om_file_plan.pdf", Data: []byte("pdf")}}}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, input)
	if err != nil || result.Outcome != "no_change" || len(fake.uploaded) != 1 || len(fake.input.Files) != 1 {
		t.Fatalf("result=%+v uploaded=%+v files=%+v err=%v", result, fake.uploaded, fake.input.Files, err)
	}
	if !strings.Contains(fake.input.Prompt, `"source_message_id":"om_file","name":"om_file_plan.pdf"`) {
		t.Fatalf("attachment source association missing from prompt: %s", fake.input.Prompt)
	}
}

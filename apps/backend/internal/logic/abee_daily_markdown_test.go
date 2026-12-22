package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strings"
	"testing"
	"time"
)

func dailyPublishReply(markdown string) string {
	encoded, _ := json.Marshal(struct {
		Decision string `json:"decision"`
		Markdown string `json:"markdown"`
	}{"publish", markdown})
	return string(encoded)
}

const dailySkipReply = `{"decision":"skip","markdown":""}`

func TestDailyMarkdownPublishesWithoutModelBookkeeping(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone)
	body := "**回归延期**\n数据周一才到，提测顺延；QA 尚未开始验收。"
	fake := &dailySummaryAskerFake{reply: dailyPublishReply(body)}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-10", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	publication, err := PrepareAbeeDailyPublication("2026-10-10", "oc_1", []byte("[]"), result)
	if err != nil || publication.Outcome != "changes" || !strings.Contains(string(publication.CardContent), "回归延期") {
		t.Fatalf("publication=%+v err=%v", publication, err)
	}
	if fake.calls != 1 {
		t.Fatalf("unnecessary regeneration: %d", fake.calls)
	}
	if !strings.Contains(fake.inputs[0].Prompt, "codrive.abee.daily.submit") {
		t.Fatal("summary must require the final-delivery tool")
	}
}

func TestDailyMarkdownEmptyIsFailureNotSilence(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone)
	_, err := GenerateAbeeDailySummary(context.Background(), &dailySummaryAskerFake{}, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-10", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err == nil {
		t.Fatal("empty model result must not masquerade as no change")
	}
}

func TestDailyMarkdownDoesNotPublishLimenBusyInterruption(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{reply: `Your task was interrupted — the system is busy. Reply "Continue" to resume from where it stopped.`}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{
		Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-10", WindowStart: start, WindowEnd: start.Add(time.Hour),
	})
	if err == nil || result.Outcome == "changes" || fake.calls != 1 {
		t.Fatalf("upstream interruption must fail before publication, without prompting a rewrite: result=%+v calls=%d err=%v", result, fake.calls, err)
	}
}

func TestDailyMarkdownRewritesAgentProcessPrefaceBeforePublication(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{replies: []string{
		dailyPublishReply("已核对历史记录：上一张卡已发出。下面直接交付总结正文。\n\n**验收仍待确认**：回归尚未通过。"),
		dailyPublishReply("**验收仍待确认**：回归尚未通过，QA 明日复测。"),
	}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-10", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err != nil || fake.calls != 2 || strings.Contains(result.CardBody, "已核对历史记录") || !strings.Contains(result.CardBody, "QA 明日复测") {
		t.Fatalf("result=%+v calls=%d err=%v", result, fake.calls, err)
	}
	if !strings.Contains(fake.inputs[1].Prompt, "不要在正文写判断过程") {
		t.Fatalf("retry did not explain the failure: %s", fake.inputs[1].Prompt)
	}
}

func TestDailyMarkdownRewritesHistoryCheckPrefaceWithoutBodyKeyword(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{replies: []string{
		dailyPublishReply("已核对历史记录：21:50 那张卡是本次缺陷的表现。\n\n**待复测**：QA 明天检查人员和需求链接。"),
		dailyPublishReply("**待复测**：QA 明天检查人员和需求链接。"),
	}}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-10", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err != nil || fake.calls != 2 || strings.Contains(result.CardBody, "已核对历史记录") {
		t.Fatalf("result=%+v calls=%d err=%v", result, fake.calls, err)
	}
}

func TestDailyMarkdownDoesNotPublishRepeatedProcessPreface(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{reply: dailyPublishReply("已核对历史记录。下面交付总结正文。\n\n**验收仍待确认**：QA 尚未复测。")}
	_, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-10", WindowStart: start, WindowEnd: start.Add(time.Hour)})
	if err == nil || fake.calls != 2 {
		t.Fatalf("process preface must not be published after retry: calls=%d err=%v", fake.calls, err)
	}
}

func TestDailyMarkdownUnknownLinksDegradeWithoutLosingSummary(t *testing.T) {
	input := AbeeDailySummaryInput{VerifiedReferences: []AbeeDailyReference{{URL: "https://test.example/req/1"}}}
	result, err := parseAbeeDailyMarkdown(dailyPublishReply("**进展**：[需求](https://test.example/req/1) 待验收；[未知](https://fake.example/2)"), input, nil)
	if err != nil || !strings.Contains(result.CardBody, "[需求](https://test.example/req/1)") || strings.Contains(result.CardBody, "fake.example") || !strings.Contains(result.CardBody, "未知") {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestDailyMarkdownKeepsTrustedBoundRequirementLink(t *testing.T) {
	link := "https://gate-codriver-test.gatexsecurity.com/project-space/requirements-v2?spaceId=space-1&requirementId=req-1"
	input := AbeeDailySummaryInput{
		GroupScope:          "auto_requirement",
		GroupRequirement:    &AbeeDailyGroupRequirement{ID: "req-1", Title: "群聊日报总结", URL: link},
		trustedObjectOrigin: "https://gate-codriver-test.gatexsecurity.com/",
	}
	result, err := parseAbeeDailyMarkdown(dailyPublishReply("**需求讨论**：[群聊日报总结]("+link+") 的变更尚未执行。"), input, nil)
	if err != nil || !strings.Contains(result.CardBody, "]("+link+")") {
		t.Fatalf("trusted group requirement link was removed: result=%+v err=%v", result, err)
	}
	input.GroupRequirement.URL = "https://outside.example.com/project-space/requirements-v2?requirementId=req-1"
	result, err = parseAbeeDailyMarkdown(dailyPublishReply("**需求讨论**：[群聊日报总结]("+input.GroupRequirement.URL+") 的变更尚未执行。"), input, nil)
	if err != nil || strings.Contains(result.CardBody, "outside.example.com") {
		t.Fatalf("untrusted group requirement link was retained: result=%+v err=%v", result, err)
	}
}

func TestDailyMarkdownSilencePreservesPublishedContext(t *testing.T) {
	result, err := parseAbeeDailyMarkdown(dailySkipReply, AbeeDailySummaryInput{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	previous := []byte(`[{"key":"published_summary","title":"已发布讨论总结","change":"updated","summary":"回归待完成"}]`)
	p, err := PrepareAbeeDailyPublication("2026-10-10", "oc_1", previous, result)
	if err != nil || p.Outcome != "no_change" || len(p.CardContent) != 0 || string(p.StateSnapshot) != string(previous) {
		t.Fatalf("publication=%+v err=%v", p, err)
	}
}

func TestDailyDecisionContractControlsPublication(t *testing.T) {
	for _, tc := range []struct {
		name, reply, outcome string
		wantErr              bool
	}{
		{"skip greeting", `{"decision":"skip","markdown":""}`, "no_change", false},
		{"publish progress", `{"decision":"publish","markdown":"**回归待完成**：QA 明日复测。"}`, "changes", false},
		{"publish with unused description", `{"decision":"publish","markdown":"**回归待完成**：QA 明日复测。","description":"已核对上下文"}`, "changes", false},
		{"skip with unused description", `{"decision":"skip","markdown":"","description":"本轮无新增"}`, "no_change", false},
		{"missing decision", `{"markdown":"**回归待完成**"}`, "", true},
		{"missing markdown", `{"decision":"publish"}`, "", true},
		{"skip with prose", `{"decision":"skip","markdown":"只是致谢，不值得发布。NO_SUMMARY"}`, "", true},
		{"publish marker leak", `{"decision":"publish","markdown":"只是致谢，不值得发布。NO_SUMMARY"}`, "", true},
		{"plain marker", "NO_SUMMARY", "", true},
		{"plain prose", "只是致谢，不值得发布。NO_SUMMARY", "", true},
		{"trailing prose", `{"decision":"skip","markdown":""} 不发布`, "", true},
		{"legacy without decision", `{"schema_version":"2","outcome":"no_change","items":[]}`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := parseAbeeDailyMarkdown(tc.reply, AbeeDailySummaryInput{}, nil)
			if (err != nil) != tc.wantErr || (!tc.wantErr && result.Outcome != tc.outcome) {
				t.Fatalf("outcome=%q err=%v", result.Outcome, err)
			}
		})
	}
}

func TestDailyInvalidDecisionRetriesThenFailsClosed(t *testing.T) {
	start := time.Date(2026, 10, 11, 0, 0, 0, 0, abeeDailyZone)
	fake := &dailySummaryAskerFake{reply: "只是致谢，不值得发布。NO_SUMMARY"}
	result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-11", WindowStart: start, WindowEnd: start.Add(5 * time.Minute)})
	if err == nil || result.Outcome == "changes" || fake.calls != 2 {
		t.Fatalf("invalid decision must not publish: result=%+v calls=%d err=%v", result, fake.calls, err)
	}
}

func TestDailyMarkdownCanCiteReadHistoryLinks(t *testing.T) {
	snapshot := []map[string]any{
		{"type": "ai", "tool_calls": []any{map[string]any{"id": "history", "name": "mcp__codriver_agent_mcp__codrive_abee_daily_summaries"}}},
		{"type": "tool", "tool_call_id": "history", "content": `{"ok":true,"status":"succeeded","result":{"items":[{"text":"[需求](https://test.example/req/1) 尚未验收"}]}}`},
	}
	result, err := parseAbeeDailyMarkdown(dailyPublishReply("**验收有更新**：[需求](https://test.example/req/1) 今天仍未通过。"), AbeeDailySummaryInput{}, abeeDailyHistoryResultURLs(snapshot))
	if err != nil || !strings.Contains(result.CardBody, "](https://test.example/req/1)") {
		t.Fatalf("history link lost: %+v %v", result, err)
	}
	snapshot[1]["content"] = `{"ok":false,"status":"failed","result":{"items":[{"text":"[需求](https://test.example/req/1)"}]}}`
	if len(abeeDailyHistoryResultURLs(snapshot)) != 0 {
		t.Fatal("failed history must not establish link evidence")
	}
}

func TestDailyMarkdownCannotInjectMentionIdentity(t *testing.T) {
	result, err := parseAbeeDailyMarkdown(dailyPublishReply(`**进展**：<at id="all"/> <at id="ou_wrong">乔瑞</at> 确认方案。`), AbeeDailySummaryInput{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareAbeeDailyPublication("2026-10-10", "group", []byte("[]"), result, map[string]string{"ou_real": "乔瑞"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(p.CardContent)
	if strings.Contains(text, `id=\"all\"`) || strings.Contains(text, `id=\"ou_wrong\"`) || !strings.Contains(text, `ou_real`) {
		t.Fatalf("untrusted mention published: %s", text)
	}
}

func TestDailyMarkdownRendersBareVerifiedSenderAsClickableMention(t *testing.T) {
	result, err := parseAbeeDailyMarkdown(dailyPublishReply("**回归待完成**：Jory-AI-Codrive 确认明早复测。"), AbeeDailySummaryInput{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareAbeeDailyPublication("2026-10-10", "oc_test", []byte("[]"), result, map[string]string{"ou_jory": "Jory-AI-Codrive（乔瑞）"})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(p.CardContent, &card); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(card.Elements[0].Text.Content, `<at id="ou_jory">Jory-AI-Codrive（乔瑞）</at>`) {
		t.Fatalf("bare sender name is not clickable: %s", card.Elements[0].Text.Content)
	}
}

type dailyUploadFailureAsker struct{ dailySummaryAskerFake }

func (f *dailyUploadFailureAsker) UploadFiles(context.Context, larkabee.AskInput, []larkabee.UploadFile) ([]map[string]any, error) {
	return nil, fmt.Errorf("upload unavailable")
}
func TestDailyMarkdownAttachmentFailureDoesNotEraseKnownFactsOrClaimSilence(t *testing.T) {
	start := time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone)
	for _, tc := range []struct{ body, want string }{{dailyPublishReply("**回归延期**：联调数据周五才到；附件尚未读取。"), "changes"}, {dailySkipReply, "incomplete"}} {
		fake := &dailyUploadFailureAsker{dailySummaryAskerFake{reply: tc.body}}
		result, err := GenerateAbeeDailySummary(context.Background(), fake, AbeeDailySummaryInput{Environment: "test", ChatID: "oc_1", LocalDate: "2026-10-10", WindowStart: start, WindowEnd: start.Add(time.Hour), Messages: []larkopenapi.ChatMessage{{MessageID: "om_attachment", CreateTime: fmt.Sprint(start.Add(time.Minute).UnixMilli())}}, Attachments: []AbeeDailyAttachment{{SourceMessageID: "om_attachment", File: larkabee.UploadFile{Name: "notes.txt", Data: []byte("data")}}}})
		if err != nil || result.Outcome != tc.want || len(result.InputWarnings) == 0 {
			t.Fatalf("outcome=%s warnings=%v err=%v", result.Outcome, result.InputWarnings, err)
		}
	}
}

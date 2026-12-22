package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type dailyAttributionResolver map[string]larkabee.UserIdentity

func (r dailyAttributionResolver) Resolve(_ context.Context, larkID string) (larkabee.UserIdentity, error) {
	return r[larkID], nil
}

func TestResolveAndRenderAbeeDailyAttributionUsesLarkNames(t *testing.T) {
	var message larkopenapi.ChatMessage
	message.MessageID, message.ChatID, message.CreateTime = "om_1", "oc_test", "1791504000000"
	message.Sender.ID, message.Sender.SenderType = "ou_sender", "user"
	message.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_mentioned","name":"@_user_1"}`)}
	message.Body.Content = `{"text":"有人请 @_user_1 删除这些测试任务"}`
	names := ResolveAbeeDailyDisplayNames(context.Background(), []larkopenapi.ChatMessage{message}, dailyAttributionResolver{
		"ou_sender":    {UserName: "Jory-AI-Codrive（乔瑞）"},
		"ou_mentioned": {UserName: "Rock-Codrive-BE-WEB3"},
	})
	if names["ou_sender"] != "Jory-AI-Codrive（乔瑞）" || names["ou_mentioned"] != "Rock-Codrive-BE-WEB3" {
		t.Fatalf("names should come from the shared Abee identity resolver: %+v", names)
	}
	content, mentions := readableAbeeDailyMessageContent(message, names)
	if strings.Contains(content, "@_user_1") || !strings.Contains(content, "@Rock-Codrive-BE-WEB3") || len(mentions) != 1 || mentions[0].Name != "Rock-Codrive-BE-WEB3" {
		t.Fatalf("history mention token should be replaced with its resolved name: content=%s mentions=%+v", content, mentions)
	}
	start := time.UnixMilli(1791504000000)
	prompt, err := BuildAbeeDailySummaryPrompt(AbeeDailySummaryInput{
		Environment: "test", ChatID: "oc_test", LocalDate: "2026-10-09", WindowStart: start, WindowEnd: start.Add(time.Hour),
		Messages: []larkopenapi.ChatMessage{message}, UserDisplayNames: names,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(prompt, `"sender_name":"Jory-AI-Codrive（乔瑞）"`) || strings.Contains(prompt, "@_user_1") {
		t.Fatalf("prompt must carry readable actor names and attribution guidance: %s", prompt)
	}
	result := AbeeDailySummaryResult{Outcome: "changes", CardBody: "{{item:task}}**测试任务〔新增〕**：@Jory-AI-Codrive 请 @Rock-Codrive-BE-WEB3 删除。群内讨论 {{source:om_1}}", Items: []AbeeDailySummaryItem{{Key: "task", Title: "测试任务", Change: "new", Summary: "待删除", SourceMessageIDs: []string{"om_1"}, SourceTimes: []string{"2026-10-09T23:37:00+08:00"}}}}
	prepared, err := PrepareAbeeDailyPublication("2026-10-09", "oc_test", nil, result, names)
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(prepared.CardContent, &card); err != nil {
		t.Fatal(err)
	}
	cardBody := card.Elements[0].Text.Content
	if !strings.Contains(cardBody, `<at id="ou_sender">Jory-AI-Codrive（乔瑞）</at>`) || !strings.Contains(cardBody, `<at id="ou_mentioned">Rock-Codrive-BE-WEB3</at>`) {
		t.Fatalf("resolved Lark IDs must render as clickable card mentions: %s", cardBody)
	}
}

func TestReadableAbeeDailyMessageContentDoesNotGuessMissingNames(t *testing.T) {
	var message larkopenapi.ChatMessage
	message.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_unknown","name":""}`)}
	message.Body.Content = `{"text":"@_user_1 请删除任务"}`
	content, mentions := readableAbeeDailyMessageContent(message, nil)
	if !strings.Contains(content, "@_user_1") || len(mentions) != 0 {
		t.Fatalf("unmapped identities should remain unknown rather than guessed: %s %+v", content, mentions)
	}
}

func TestResolveAbeeDailyDisplayNamesIncludesOrdinaryLarkMentions(t *testing.T) {
	message := larkopenapi.ChatMessage{}
	message.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_rock","name":"Rock"}`)}
	names := ResolveAbeeDailyDisplayNames(context.Background(), []larkopenapi.ChatMessage{message}, dailyAttributionResolver{"ou_rock": {UserName: "Rock-Codrive-BE-WEB3"}})
	if names["ou_rock"] != "Rock" {
		t.Fatalf("ordinary Lark mentions must retain the history API display name: %+v", names)
	}
	message.Body.Content = `{"text":"@_user_1 请复测"}`
	content, _ := readableAbeeDailyMessageContent(message, names)
	if !strings.Contains(content, "@Rock") {
		t.Fatalf("the summary prompt must use the same canonical name as the clickable card mention: %s", content)
	}
}

func TestResolveAbeeDailyDisplayNamesRetainsHistoryMentionIdentity(t *testing.T) {
	var m larkopenapi.ChatMessage
	m.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_theta","name":"Theta-RC-PRCM"}`)}
	for _, resolver := range []larkabee.UserIdentityResolver{nil, dailyAttributionResolver{"ou_theta": {UserName: "Theta"}}} {
		got := ResolveAbeeDailyDisplayNames(context.Background(), []larkopenapi.ChatMessage{m}, resolver)
		if got["ou_theta"] != "Theta-RC-PRCM" {
			t.Fatalf("history display name/identity lost: %v", got)
		}
	}
}

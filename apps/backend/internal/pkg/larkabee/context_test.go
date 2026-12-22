package larkabee

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/larksuite/oapi-sdk-go/v3/channel/normalize"
	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

func TestServicePromptInjectsLarkContextMentionsAndQuote(t *testing.T) {
	asker := &stubAsker{reply: "ok"}
	service := NewService(asker, ServiceConfig{})

	_, err := service.ReplyFor(context.Background(), Message{
		ChatType:       "group",
		Content:        "@_user_1 他的任务比 @_user_2 的少多少条？",
		UserID:         "user-jory",
		UserName:       "Jory",
		SessionToken:   "delegated-token",
		BotMentionKeys: []string{"@_user_1"},
		Mentions:       []MentionedUser{{Key: "@_user_2", Name: "Rock-Codrive-BE-WEB3", OpenID: "ou_rock", UserID: "user-rock"}},
		Quoted:         &QuotedMessage{SenderName: "Rock-Codrive-BE-WEB3", SenderUserID: "user-rock", Text: "你当前名下共 19 条工作项"},
	})
	if err != nil {
		t.Fatalf("ReplyFor() error = %v", err)
	}
	prompt := asker.input.Prompt
	if asker.input.SessionToken != "delegated-token" {
		t.Fatalf("session token not forwarded: %q", asker.input.SessionToken)
	}
	if !strings.HasPrefix(prompt, "<page_context>{") {
		t.Fatalf("page_context must stay first: %q", prompt)
	}
	if !strings.Contains(prompt, "<lark_context>{") || !strings.Contains(prompt, `"channel":"lark"`) || !strings.Contains(prompt, `"chat_type":"group"`) {
		t.Fatalf("prompt lacks lark_context: %q", prompt)
	}
	if !strings.Contains(prompt, "没有卡片和按钮") {
		t.Fatalf("prompt lacks the Lark entry note: %q", prompt)
	}
	// 与悬浮窗 limenMentions.ts 同一个块名与字段，Abee 的系统提示按它来读。
	if !strings.Contains(prompt, `<mentions>[{"id":"user-rock","user_key":"","label":"Rock-Codrive-BE-WEB3"}]</mentions>`) {
		t.Fatalf("prompt lacks resolved mentions: %q", prompt)
	}
	if !strings.Contains(prompt, `"quoted_message":{"sender":"Rock-Codrive-BE-WEB3","sender_codrive_user_id":"user-rock","text":"你当前名下共 19 条工作项"}`) {
		t.Fatalf("prompt lacks quoted message: %q", prompt)
	}
	// 正文在上下文块之后、<mentions> 块之前——与悬浮窗的拼装顺序一致。
	if !strings.Contains(prompt, "\n他的任务比 @Rock-Codrive-BE-WEB3 的少多少条？\n<mentions>") {
		t.Fatalf("user text must drop the bot placeholder and name the mentioned user: %q", prompt)
	}
	if strings.Contains(prompt, "@_user_") {
		t.Fatalf("placeholders leaked into prompt: %q", prompt)
	}
}

func TestServicePromptCarriesVerifiedGroupScope(t *testing.T) {
	asker := &stubAsker{reply: "ok"}
	service := NewService(asker, ServiceConfig{})
	_, err := service.ReplyFor(context.Background(), Message{ChatType: "group", Content: "总结昨天", GroupScope: "unbound"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asker.input.Prompt, `"group_scope":"unbound"`) {
		t.Fatalf("group scope missing: %s", asker.input.Prompt)
	}
}

func TestServicePromptCarriesUniqueBoundRequirement(t *testing.T) {
	asker := &stubAsker{reply: "ok"}
	service := NewService(asker, ServiceConfig{})
	_, err := service.ReplyFor(context.Background(), Message{
		ChatType: "group", Content: "本群需求进度如何", GroupScope: "auto_requirement",
		GroupRequirement: &GroupRequirement{ID: "req-5865-id", No: "REQ-5865", Title: "Footer Icon跳转地址更新"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asker.input.Prompt, `"group_requirement":{"id":"req-5865-id","no":"REQ-5865","title":"Footer Icon跳转地址更新"}`) {
		t.Fatalf("bound requirement missing: %s", asker.input.Prompt)
	}
}

func TestServiceTreatsBotOnlyMentionAsEmpty(t *testing.T) {
	asker := &stubAsker{reply: "unused"}
	service := NewService(asker, ServiceConfig{})
	_, err := service.ReplyFor(context.Background(), Message{Content: "@_user_1", BotMentionKeys: []string{"@_user_1"}})
	if !errors.Is(err, ErrEmptyMessage) {
		t.Fatalf("ReplyFor() error = %v, want ErrEmptyMessage", err)
	}
}

func TestServiceQuoteFromBotIsLabelled(t *testing.T) {
	asker := &stubAsker{reply: "ok"}
	service := NewService(asker, ServiceConfig{})
	_, err := service.ReplyFor(context.Background(), Message{
		Content: "@_user_1 展开说说", BotMentionKeys: []string{"@_user_1"},
		Quoted: &QuotedMessage{FromBot: true, Text: "你名下共 382 条工作项"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asker.input.Prompt, `"sender":"Abee（你自己之前的回复）"`) {
		t.Fatalf("bot quote not labelled: %q", asker.input.Prompt)
	}
}

func TestServiceQuoteFromOtherBotIsNotLabelledAsSelf(t *testing.T) {
	asker := &stubAsker{reply: "ok"}
	service := NewService(asker, ServiceConfig{})
	_, err := service.ReplyFor(context.Background(), Message{
		Content: "@_user_1 这条卡片里的 Bug 什么状态", BotMentionKeys: []string{"@_user_1"},
		Quoted: &QuotedMessage{FromBot: true, OtherBot: true, Text: "【Bug 已创建】BUG-3036"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(asker.input.Prompt, "你自己之前的回复") {
		t.Fatalf("other bot's card must not be presented as Abee's own reply: %q", asker.input.Prompt)
	}
	if !strings.Contains(asker.input.Prompt, `"sender":"群里其他机器人发的消息（不是你自己说的）"`) {
		t.Fatalf("other bot quote not labelled: %q", asker.input.Prompt)
	}
}

// 只有「Lark 明确给出 app_id 形态的发送方」+「我们知道自己的 app_id」+「两者不同」三条同时成立
// 才判定成别的机器人；缺任何一条都退回旧标注，免得把 Abee 自己的回复误标成别人的。
func TestQuotedIsOtherBotOnlyWhenPositivelyIdentified(t *testing.T) {
	const self = "cli_self"
	cases := []struct {
		name string
		self string
		raw  LarkMessage
		want bool
	}{
		{"另一个机器人", self, LarkMessage{SenderType: "app", SenderIDType: "app_id", SenderID: "cli_other"}, true},
		{"自己（大小写不敏感）", self, LarkMessage{SenderType: "app", SenderIDType: "app_id", SenderID: "CLI_SELF"}, false},
		{"不知道自己的 app_id", "", LarkMessage{SenderType: "app", SenderIDType: "app_id", SenderID: "cli_other"}, false},
		{"发送方不是 app_id 形态", self, LarkMessage{SenderType: "app", SenderIDType: "open_id", SenderID: "ou_other"}, false},
		{"发送方为空", self, LarkMessage{SenderType: "app", SenderIDType: "app_id"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := &Worker{}
			w.WithSelfAppID(tc.self)
			if got := w.quotedIsOtherBot(tc.raw); got != tc.want {
				t.Fatalf("quotedIsOtherBot(%+v) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

type fakeMessageLookup struct {
	messages map[string]LarkMessage
	err      error
}

func (f *fakeMessageLookup) GetMessage(_ context.Context, id string) (LarkMessage, error) {
	if f.err != nil {
		return LarkMessage{}, f.err
	}
	m, ok := f.messages[id]
	if !ok {
		return LarkMessage{}, errors.New("not found")
	}
	return m, nil
}

type mappingResolver struct {
	byOpenID map[string]UserIdentity
}

func (r *mappingResolver) Resolve(_ context.Context, openID string) (UserIdentity, error) {
	if id, ok := r.byOpenID[openID]; ok {
		return id, nil
	}
	return UserIdentity{}, ErrLarkUserNotMapped
}

func receiveEventWithParent(parentID string) *larkim.P2MessageReceiveV1 {
	msg := larkim.NewEventMessageBuilder().MessageId("om_child").ChatId("oc_1").ChatType("group").ParentId(parentID).Build()
	return &larkim.P2MessageReceiveV1{Event: &larkim.P2MessageReceiveV1Data{Message: msg}}
}

func TestWorkerResolvesMentionsQuoteAndDelegatedSession(t *testing.T) {
	var captured Message
	service := NewService(askFunc(func(_ context.Context, in AskInput) (string, error) {
		return "ok", nil
	}), ServiceConfig{})
	// 用一个只记录入参的 Asker：走 ReplyForStream 前 service 会把 Message 变成 AskInput，
	// 这里直接从 worker 构造的 Message 断言更直观，所以包一层。
	worker := NewWorker(newFakeChannel(), service, &mappingResolver{byOpenID: map[string]UserIdentity{
		"ou_jory": {UserID: "user-jory", UserName: "Jory", UserKey: "jory-ai"},
		"ou_rock": {UserID: "user-rock", UserName: "Rock", UserKey: "rock"},
	}})
	worker.WithMessageLookup(&fakeMessageLookup{messages: map[string]LarkMessage{
		"om_parent": {SenderID: "ou_rock", SenderType: "user", MsgType: "text", Content: `{"text":"@_user_1 我当前有哪些任务"}`},
	}})
	issued := 0
	worker.WithSessionIssuer(SessionIssuerFunc(func(_ context.Context, identity UserIdentity) (string, error) {
		issued++
		if identity.UserKey != "jory-ai" {
			t.Fatalf("session issued for wrong user: %+v", identity)
		}
		return "delegated-jory", nil
	}))
	worker.service = NewService(askFunc(func(_ context.Context, in AskInput) (string, error) {
		captured = Message{SessionToken: in.SessionToken, Content: in.Prompt, UserID: in.UserID}
		return "ok", nil
	}), ServiceConfig{})

	msg := &channeltypes.NormalizedMessage{
		MessageID: "om_child", ChatID: "oc_1", ChatType: "group", UserID: "ou_jory",
		Content: "@_user_1 他 @_user_2 的任务比我少多少？",
		Mentions: []channeltypes.Mention{
			{Key: "@_user_1", Name: "Abee", OpenID: "ou_bot", IsBot: true},
			{Key: "@_user_2", Name: "Rock-Codrive-BE-WEB3", OpenID: "ou_rock"},
		},
		RawEvent: receiveEventWithParent("om_parent"),
	}
	reply, err := worker.replyFor(context.Background(), msg, "oc_1\x00ou_jory", nil)
	if err != nil || reply != "ok" {
		t.Fatalf("replyFor() = %q, %v", reply, err)
	}
	if issued != 1 || captured.SessionToken != "delegated-jory" || captured.UserID != "user-jory" {
		t.Fatalf("delegated session not used: issued=%d msg=%+v", issued, captured)
	}
	if !strings.Contains(captured.Content, `<mentions>[{"id":"user-rock","user_key":"rock","label":"Rock-Codrive-BE-WEB3"}]</mentions>`) || !strings.Contains(captured.Content, "@Rock-Codrive-BE-WEB3 的任务") {
		t.Fatalf("mentions not resolved into prompt: %q", captured.Content)
	}
	if !strings.Contains(captured.Content, `"quoted_message":{"sender":"Rock","sender_codrive_user_id":"user-rock","text":"@_user_1 我当前有哪些任务"}`) {
		t.Fatalf("quoted message not injected: %q", captured.Content)
	}
}

func TestWorkerSessionIssueFailureIsReportedNotSilent(t *testing.T) {
	worker := NewWorker(newFakeChannel(), NewService(&stubAsker{reply: "must not run"}, ServiceConfig{}), &mappingResolver{byOpenID: map[string]UserIdentity{
		"ou_jory": {UserID: "user-jory", UserKey: "jory-ai"},
	}})
	worker.WithSessionIssuer(SessionIssuerFunc(func(context.Context, UserIdentity) (string, error) {
		return "", errors.New("redis down")
	}))
	reply, err := worker.replyFor(context.Background(), &channeltypes.NormalizedMessage{MessageID: "om_1", ChatID: "oc_1", ChatType: "group", UserID: "ou_jory", Content: "hi"}, "k", nil)
	if err != nil || !strings.Contains(reply, "无法为你签发 Codrive 会话") {
		t.Fatalf("replyFor() = %q, %v", reply, err)
	}
}

func TestCachedSessionIssuerReusesUntilNearExpiry(t *testing.T) {
	calls := 0
	inner := SessionIssuerFunc(func(_ context.Context, identity UserIdentity) (string, error) {
		calls++
		return fmt.Sprintf("tok-%d", calls), nil
	})
	issuer := NewCachedSessionIssuer(inner, 10*time.Minute).(*cachedSessionIssuer)
	now := time.Unix(1_700_000_000, 0)
	issuer.now = func() time.Time { return now }

	id := UserIdentity{UserID: "u1", UserKey: "u1"}
	first, _ := issuer.IssueSession(context.Background(), id)
	second, _ := issuer.IssueSession(context.Background(), id)
	if first != "tok-1" || second != "tok-1" || calls != 1 {
		t.Fatalf("cache not reused: %q %q calls=%d", first, second, calls)
	}
	now = now.Add(9*time.Minute + 30*time.Second) // 距过期 30s < 1 分钟余量 → 重签
	third, _ := issuer.IssueSession(context.Background(), id)
	if third != "tok-2" || calls != 2 {
		t.Fatalf("expected reissue near expiry: %q calls=%d", third, calls)
	}
	if _, err := issuer.IssueSession(context.Background(), UserIdentity{}); err == nil {
		t.Fatal("empty user id must be rejected")
	}
}

func TestServerClientPrefersDelegatedSessionOverFixedToken(t *testing.T) {
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Header.Get("X-Limen-Codrive-Token"))
		if r.URL.Path == "/limen/api/v1/threads" {
			writeJSON(t, w, map[string]any{"thread_id": "thread-1"})
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: values\ndata: {\"messages\":[{\"type\":\"ai\",\"content\":\"ok\"}]}\n\n")
	}))
	defer server.Close()
	client, err := NewServerClient(ServerClientConfig{BaseURL: server.URL, AssistantID: "a", AccessToken: "fixed"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Ask(context.Background(), AskInput{Prompt: "q", UserID: "u", SessionToken: " delegated "}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Ask(context.Background(), AskInput{Prompt: "q", UserID: "u"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"delegated", "delegated", "fixed", "fixed"}
	if strings.Join(seen, ",") != strings.Join(want, ",") {
		t.Fatalf("tokens seen = %v, want %v", seen, want)
	}
}

// 2026-09-19：Lark 侧一度把被 @ 的人塞进 lark_context 里自造的字段，模型只能靠猜。
// Abee 的系统提示明确按 <mentions>[{"id","user_key","label"}] 读（system_prompt.md:58），
// 与悬浮窗 limenMentions.ts 同构；这条测试把契约钉死。
func TestMentionsBlockMatchesWebContract(t *testing.T) {
	got := mentionsBlock([]MentionedUser{
		{Key: "@_user_2", Name: "Rock-WEB3", UserID: "u-rock", UserKey: "rock"},
		{Key: "@_user_3", Name: "查无此人"}, // 没匹配到 Codrive 用户，不进块
	})
	if got != "\n<mentions>[{\"id\":\"u-rock\",\"user_key\":\"rock\",\"label\":\"Rock-WEB3\"}]</mentions>" {
		t.Fatalf("mentionsBlock() = %q", got)
	}
	if mentionsBlock(nil) != "" || mentionsBlock([]MentionedUser{{Name: "只有名字"}}) != "" {
		t.Fatal("没有可用 id 时不应产出空块")
	}
	// 没匹配上的人要在 lark_context 里如实说明，而不是静默消失。
	block, err := larkContextBlock(Message{ChatType: "group", Mentions: []MentionedUser{{Name: "查无此人"}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(block, `"unmatched_mentions":["查无此人"]`) {
		t.Fatalf("lark_context 未说明未匹配的 @：%s", block)
	}
}

// 群里但凡 @ 过人的消息都是 post。2026-09-19 Jory 引用这样一条消息实测，Abee 收到的
// 是 normalize.ParseContent 吐的 "[rich text message]" 占位符，只好回「我这边读不到具体的
// 文字内容」——引用这条路对最常见的场景全盲。正文必须走我们自己的 post 解析。
func TestQuotedPostMessageGivesRealTextNotPlaceholder(t *testing.T) {
	// im/v1 messages.get 回来的 body.content 是**不带语言层的裸形状**（实测），
	// 正是 SDK 认不出的那一种。
	const apiShapePost = `{"title":"","content":[[{"tag":"at","user_id":"ou_bot","user_name":"Abee"},{"tag":"text","text":" 把 BUG-2891 的标题改成「Lark 取消分支验证」"}]]}`
	if got := firstOf(quotedContent("post", apiShapePost)); got != "@Abee 把 BUG-2891 的标题改成「Lark 取消分支验证」" {
		t.Fatalf("post 引用没解析出正文：%q", got)
	}
	if got := firstOf(quotedContent("post", apiShapePost)); strings.Contains(got, "[rich text message]") {
		t.Fatalf("占位符漏进正文了：%q", got)
	}
	// 这就是不能直接用 SDK 的理由，钉在这里：同一份输入它只给占位符。
	// 哪天 SDK 修好了这条会变红——那时可以考虑撤掉我们这层绕行。
	if sdk, _ := normalize.ParseContent("post", apiShapePost); sdk != "[rich text message]" {
		t.Fatalf("SDK 对 post 的行为变了（现在给 %q）：重新评估 quotedText 还要不要自己解析", sdk)
	}
}

func TestQuotedInteractiveDailyCardIncludesVisibleBody(t *testing.T) {
	const card = `{"header":{"title":{"tag":"plain_text","content":"昨日讨论总结 · 10-09"}},"elements":[{"tag":"div","text":{"tag":"lark_md","content":"- **移动端弹窗**： [BUG-2587](https://example.test/bug) 待复测"}},{"tag":"div","text":{"tag":"plain_text","content":"以上内容由 Abee 自动总结"}}]}`
	got := firstOf(quotedContent("interactive", card))
	if !strings.Contains(got, "昨日讨论总结 · 10-09") || !strings.Contains(got, "移动端弹窗") || !strings.Contains(got, "https://example.test/bug") {
		t.Fatalf("引用卡片应交给 Abee 可见标题、正文和链接：%q", got)
	}
	if got := firstOf(quotedContent("interactive", `{"config":{"secret":"hidden"},"elements":[{"tag":"action","text":{"content":"invisible"}}]}`)); got != "" {
		t.Fatalf("不可见卡片字段不应进入引用：%q", got)
	}
	if got := firstOf(quotedContent("interactive", `{broken`)); got != "" {
		t.Fatalf("无效卡片应安全退化：%q", got)
	}
	// im/v1 messages.get 会把已发送的 interactive 卡转成 title + elements[][]，
	// 富文本链接变成独立 a/href/text 节点；这是 test 群实取回的形状。
	const readBack = `{"title":"昨日讨论总结 · 10-09","elements":[[{"tag":"text","text":"内容发现下一轮验收范围〔新增〕："},{"tag":"a","href":"https://example.test/project","text":"项目 772"},{"tag":"text","text":" 明早列出验收范围"}],[{"tag":"text","text":"以上内容由 Abee 自动总结"}]]}`
	got = firstOf(quotedContent("interactive", readBack))
	if !strings.Contains(got, "内容发现下一轮验收范围") || !strings.Contains(got, "[项目 772](https://example.test/project)") {
		t.Fatalf("Lark 读回卡片应还原可见正文与链接：%q", got)
	}
	if got = firstOf(quotedContent("card", readBack)); !strings.Contains(got, "内容发现下一轮验收范围") {
		t.Fatalf("Lark transport-specific card type should still parse its visible body: %q", got)
	}
}

func TestQuotedCardBodyAndLinkReachLimenPrompt(t *testing.T) {
	const card = `{"title":"昨日讨论总结 · 10-09","elements":[[{"tag":"text","text":"内容发现下一轮验收范围："},{"tag":"a","href":"https://example.test/project/REQ-5237","text":"项目 772"}]]}`
	asker := &stubAsker{reply: "ok"}
	worker := NewWorker(newFakeChannel(), NewService(asker, ServiceConfig{}), nil)
	worker.WithMessageLookup(&fakeMessageLookup{messages: map[string]LarkMessage{
		"om_card": {SenderType: "app", MsgType: "card", Content: card},
	}})

	_, err := worker.replyFor(context.Background(), &channeltypes.NormalizedMessage{
		MessageID: "om_question", ChatID: "oc_test", ChatType: "group", UserID: "ou_jory",
		Content:  "请复述我引用的卡片结论，并附上项目链接。",
		RawEvent: receiveEventWithParent("om_card"),
	}, "oc_test\x00ou_jory", nil)
	if err != nil {
		t.Fatalf("replyFor() error = %v", err)
	}
	if !strings.Contains(asker.input.Prompt, `"quoted_message"`) ||
		!strings.Contains(asker.input.Prompt, "内容发现下一轮验收范围") ||
		!strings.Contains(asker.input.Prompt, "[项目 772](https://example.test/project/REQ-5237)") {
		t.Fatalf("quoted card body and link did not reach Limen: %s", asker.input.Prompt)
	}
}

// 引用一张图问「这个怎么回事」是真实用法：读不到文字不等于用户没引用东西，
// 给一句说得清引的是什么的描述，好过让模型以为没有引用。
func TestQuotedAttachmentIsDescribedNotDropped(t *testing.T) {
	if got := firstOf(quotedContent("image", `{"image_key":"img_v3_abc"}`)); got != "[图片]" {
		t.Fatalf("引用图片应给出描述：%q", got)
	}
	if got := firstOf(quotedContent("file", `{"file_key":"file_v3_x","file_name":"缺陷清单.csv"}`)); got != "[文件：缺陷清单.csv]" {
		t.Fatalf("引用文件应带上文件名：%q", got)
	}
	// 富文本里只有一张图、没有文字时，同样不能当"读不到"丢掉。
	const imageOnlyPost = `{"title":"","content":[[{"tag":"img","image_key":"img_v3_zzz"}]]}`
	if got := firstOf(quotedContent("post", imageOnlyPost)); got != "[图片]" {
		t.Fatalf("纯图片富文本被丢掉了：%q", got)
	}
}

// firstOf 只取 quotedContent 的正文，附件另有专门的用例覆盖。
func firstOf(text string, _ []LarkAttachment) string { return text }

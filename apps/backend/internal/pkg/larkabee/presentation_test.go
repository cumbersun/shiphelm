package larkabee

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	channeltypes "github.com/larksuite/oapi-sdk-go/v3/channel/types"
)

const taskTable = "**未完成**\n\n| 任务 | 所属需求 | 优先级 |\n|---|---|---|\n| [需求设计](https://example.test/req) | 技能成长 H5 | P2 |\n| 质量审查 | APP 调整 | P3 |\n\n**已完成**\n\n| 任务 | 完成时间 |\n|---|---|\n| 需求审查 | 09-02 |\n\n需要进一步筛选吗？"

func TestReplyCardRendersMarkdownTablesAsNativeTables(t *testing.T) {
	var card map[string]any
	if err := json.Unmarshal([]byte(replyCard(taskTable)), &card); err != nil {
		t.Fatal(err)
	}
	if card["schema"] != "2.0" {
		t.Fatalf("missing Card 2.0 schema: %v", card["schema"])
	}
	body := card["body"].(map[string]any)
	elements := body["elements"].([]any)
	var tables []map[string]any
	for _, element := range elements {
		e := element.(map[string]any)
		if e["tag"] == "table" {
			tables = append(tables, e)
		} else if strings.Contains(e["content"].(string), "|---|") {
			t.Fatal("raw table separators leaked into markdown")
		}
	}
	if len(tables) != 2 {
		t.Fatalf("want two grouped tables, got %d", len(tables))
	}
	columns := tables[0]["columns"].([]any)
	if len(columns) != 3 || columns[1].(map[string]any)["display_name"] != "所属需求" {
		t.Fatalf("wrong columns: %v", columns)
	}
	rows := tables[0]["rows"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["c0"] != "[需求设计](https://example.test/req)" {
		t.Fatalf("lost rows/links: %v", rows)
	}
}

func TestTableFallbackPreservesFencesLinksAndEscapedPipes(t *testing.T) {
	for _, tt := range []struct{ name, input, want string }{
		{"fenced", "```md\n| A | B |\n|---|---|\n| 1 | 2 |\n```", "```md\n| A | B |\n|---|---|\n| 1 | 2 |\n```"},
		{"plain", "**标题**\n\n- [链接](https://example.test)\n\n`a|b`", "**标题**\n\n- [链接](https://example.test)\n\n`a|b`"},
		{"escaped", "A | B\n:--- | ---:\nx\\|y | `a|b`", "- **A**：x|y\n  **B**：`a|b`"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := fallbackMarkdown(tt.input); got != tt.want {
				t.Fatalf("got %q want %q", got, tt.want)
			}
		})
	}
	if got := fallbackMarkdown(taskTable); strings.Contains(got, "|---|") || !strings.Contains(got, "https://example.test/req") || !strings.Contains(got, "**优先级**：P2") {
		t.Fatalf("invalid table fallback: %s", got)
	}
}

func TestFinalReplyAppendsOnlyGroupSenderWithoutExtraMessage(t *testing.T) {
	for _, chatType := range []string{"group", "p2p"} {
		t.Run(chatType, func(t *testing.T) {
			ch := newFakeChannel()
			w := NewWorker(ch, NewService(&stubAsker{}, ServiceConfig{}), nil)
			stream := &fakeCardStream{updates: make(chan string, 4)}
			msg := &channeltypes.NormalizedMessage{ChatID: "chat", MessageID: "source", UserID: "ou_questioner", ChatType: chatType}
			w.finishReply(msg, stream, "answer")
			if len(stream.updates) != 1 || len(ch.sent) != 0 {
				t.Fatalf("card/notification count: %d/%d", len(stream.updates), len(ch.sent))
			}
			var card map[string]any
			if err := json.Unmarshal([]byte(<-stream.updates), &card); err != nil {
				t.Fatal(err)
			}
			elements := card["body"].(map[string]any)["elements"].([]any)
			last := elements[len(elements)-1].(map[string]any)["content"].(string)
			if chatType == "group" && last != `<at id="ou_questioner"></at>` {
				t.Fatalf("wrong footer: %s", last)
			}
			if strings.Contains(last, "回复已结束") {
				t.Fatal("unwanted completion text")
			}
			if chatType == "p2p" && last != "answer" {
				t.Fatal("unnecessary P2P mention")
			}
		})
	}
}

func TestFallbackDoesNotAnnounceCompletionBeforeAnswerIsDelivered(t *testing.T) {
	for _, sendFails := range []bool{false, true} {
		ch := newFakeChannel()
		if sendFails {
			ch.sendErr = errors.New("network down")
		}
		w := NewWorker(ch, NewService(&stubAsker{}, ServiceConfig{}), nil)
		w.finishReply(&channeltypes.NormalizedMessage{ChatID: "chat", MessageID: "source", UserID: "ou_questioner", ChatType: "group"}, nil, taskTable)
		want := 1
		if len(ch.sent) != want {
			t.Fatalf("sends=%d want=%d", len(ch.sent), want)
		}
		var post struct {
			ZhCN struct {
				Content [][]map[string]string `json:"content"`
			} `json:"zh_cn"`
		}
		if err := json.Unmarshal([]byte(ch.sent[0].Post), &post); err != nil {
			t.Fatal(err)
		}
		if len(post.ZhCN.Content) != 2 || post.ZhCN.Content[1][0]["tag"] != "at" || post.ZhCN.Content[1][0]["user_id"] != "ou_questioner" {
			t.Fatalf("wrong fallback footer: %+v", post)
		}
		if strings.Contains(post.ZhCN.Content[0][0]["text"], "|---|") {
			t.Fatal("fallback still shows broken table")
		}
	}
}

func TestCompletionMentionIsNotDerivedFromAgentOutput(t *testing.T) {
	ch := newFakeChannel()
	w := NewWorker(ch, NewService(&stubAsker{}, ServiceConfig{}), nil)
	stream := &fakeCardStream{updates: make(chan string, 4)}
	w.finishReply(&channeltypes.NormalizedMessage{ChatID: "chat", MessageID: "source", UserID: "ou_sender", ChatType: "group"}, stream, "reply for ou_other\n```unclosed")
	var card map[string]any
	if err := json.Unmarshal([]byte(<-stream.updates), &card); err != nil {
		t.Fatal(err)
	}
	elements := card["body"].(map[string]any)["elements"].([]any)
	if len(ch.sent) != 0 || elements[len(elements)-1].(map[string]any)["content"] != `<at id="ou_sender"></at>` {
		t.Fatal("footer missing or mention taken from model output")
	}
}

func TestFinalReplyOmitsMentionForP2POrMissingGroupSender(t *testing.T) {
	for _, message := range []*channeltypes.NormalizedMessage{
		{ChatType: "p2p", UserID: "ou_sender"},
		{ChatType: "group"},
		{ChatType: "group", UserID: "all"},
	} {
		ch := newFakeChannel()
		w := NewWorker(ch, NewService(&stubAsker{}, ServiceConfig{}), nil)
		w.finishReply(message, nil, "answer")
		if len(ch.sent) != 1 || ch.sent[0].Markdown != "answer" || ch.sent[0].Post != "" || ch.sent[0].Text != "" {
			t.Fatalf("unexpected fallback mention or extra message: %+v", ch.sent)
		}
	}
}

func TestNativeTableLimitsFallBackWithoutDroppingRows(t *testing.T) {
	input := strings.Repeat("| A | B |\n|---|---|\n| x | y |\n\n", 6)
	var card map[string]any
	if err := json.Unmarshal([]byte(replyCard(input)), &card); err != nil {
		t.Fatal(err)
	}
	count := 0
	fallback := false
	for _, value := range card["body"].(map[string]any)["elements"].([]any) {
		element := value.(map[string]any)
		if element["tag"] == "table" {
			count++
		} else if strings.Contains(element["content"].(string), "**A**：x") {
			fallback = true
		}
	}
	if count != 5 || !fallback {
		t.Fatalf("table budget lost rows: tables=%d fallback=%v", count, fallback)
	}
}

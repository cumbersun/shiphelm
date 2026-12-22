package logic

import (
	"encoding/json"
	"strings"
	"testing"
)

func noticeContent(t *testing.T, raw string) string {
	t.Helper()
	var card struct {
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
		Elements []struct {
			Text struct {
				Content string `json:"content"`
			} `json:"text"`
		} `json:"elements"`
	}
	if err := json.Unmarshal([]byte(raw), &card); err != nil {
		t.Fatalf("invalid card json: %v", err)
	}
	if len(card.Elements) == 0 {
		t.Fatal("card has no elements")
	}
	return card.Header.Title.Content + "\n" + card.Elements[0].Text.Content
}

func TestLarkChatNoticeCardBind(t *testing.T) {
	got := noticeContent(t, larkChatNoticeCard(larkChatObjectRequirement, larkChatObject{
		Title: "测试自动建群需求",
		Code:  "REQ-3031",
	}, "https://codrive.test/project-space/requirements/abc", true))

	for _, want := range []string{
		"同步群绑定提醒",
		"Codriver · 需求 · REQ-3031",
		"[测试自动建群需求](https://codrive.test/project-space/requirements/abc) 已与此群绑定",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("card missing %q:\n%s", want, got)
		}
	}
}

func TestLarkChatNoticeCardUnbind(t *testing.T) {
	got := noticeContent(t, larkChatNoticeCard(larkChatObjectRequirement, larkChatObject{
		Title: "测试自动建群需求",
		Code:  "REQ-3031",
	}, "https://codrive.test/x", false))

	for _, want := range []string{
		"同步群解绑提醒",
		"Codriver · 需求 · REQ-3031",
		"[测试自动建群需求](https://codrive.test/x) 已与此群解绑",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("unbind card missing %q:\n%s", want, got)
		}
	}
}

func TestLarkChatNoticeCardWithoutURLKeepsPlainTitle(t *testing.T) {
	got := noticeContent(t, larkChatNoticeCard(larkChatObjectProject, larkChatObject{
		Title: "GateCodrive", Code: "codrive",
	}, "", true))

	if strings.Contains(got, "](") {
		t.Fatalf("no base url configured, title must stay plain:\n%s", got)
	}
	// 空间名缺失时那一段跳过，不留下多余的分隔符
	if !strings.Contains(got, "Codriver · 项目 · codrive") || strings.Contains(got, " ·  · ") {
		t.Fatalf("unexpected meta line:\n%s", got)
	}
}

func TestLarkChatNoticeCardFallsBackToObjectLabel(t *testing.T) {
	got := noticeContent(t, larkChatNoticeCard(larkChatObjectRequirement, larkChatObject{
		Code: "REQ-1",
	}, "https://codrive.test/x", true))

	if !strings.Contains(got, "[需求](https://codrive.test/x) 已与此群绑定") {
		t.Fatalf("empty title should fall back to the object label:\n%s", got)
	}
}

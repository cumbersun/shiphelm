package larkabee

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type stubAsker struct {
	input AskInput
	reply string
	err   error
}

func (s *stubAsker) Ask(_ context.Context, input AskInput) (string, error) {
	s.input = input
	return s.reply, s.err
}

func TestServiceReplyForAddsLarkPageAndSpaceContext(t *testing.T) {
	asker := &stubAsker{reply: "找到 3 条需求"}
	service := NewService(asker, ServiceConfig{
		SpaceID:   "space-1",
		SpaceName: "本地空间",
	})

	reply, err := service.ReplyFor(context.Background(), Message{
		MessageID: "om_1",
		ChatID:    "oc_1",
		ChatType:  "group",
		Content:   "查询最近 3 条需求，只返回编号和标题",
		UserID:    "user-1",
		UserName:  "本地用户",
	})
	if err != nil {
		t.Fatalf("ReplyFor() error = %v", err)
	}
	if reply != "找到 3 条需求" {
		t.Fatalf("ReplyFor() reply = %q", reply)
	}
	if asker.input.UserID != "user-1" {
		t.Fatalf("Ask() user ID = %q", asker.input.UserID)
	}
	if !strings.HasPrefix(asker.input.Prompt, `<page_context>{`) || !strings.Contains(asker.input.Prompt, `"v":1`) {
		t.Fatalf("prompt lacks page_context: %q", asker.input.Prompt)
	}
	if !strings.Contains(asker.input.Prompt, `"space":{"id":"space-1","name":"本地空间"}`) {
		t.Fatalf("prompt lacks space context: %q", asker.input.Prompt)
	}
	if !strings.Contains(asker.input.Prompt, `"user":{"id":"user-1","name":"本地用户"}`) {
		t.Fatalf("prompt lacks user context: %q", asker.input.Prompt)
	}
	if !strings.Contains(asker.input.Prompt, `"route":"/workbench"`) ||
		!strings.Contains(asker.input.Prompt, `"title":"工作台"`) {
		t.Fatalf("prompt does not match the Web workbench context: %q", asker.input.Prompt)
	}
	if !strings.HasSuffix(asker.input.Prompt, "\n查询最近 3 条需求，只返回编号和标题") {
		t.Fatalf("prompt lacks user text: %q", asker.input.Prompt)
	}
}

func TestServiceReplyForInjectsConfiguredBoardURL(t *testing.T) {
	asker := &stubAsker{reply: "ok"}
	service := NewService(asker, ServiceConfig{BoardBaseURL: "https://codrive-pre.example.com/"})
	_, err := service.ReplyFor(context.Background(), Message{Content: "需求以链接展示", UserID: "user-1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asker.input.Prompt, "https://codrive-pre.example.com") || !strings.Contains(asker.input.Prompt, "链接") {
		t.Fatalf("Limen prompt lacks configured link origin: %q", asker.input.Prompt)
	}
}

func TestServiceReplyForRejectsEmptyMessage(t *testing.T) {
	asker := &stubAsker{reply: "unused"}
	service := NewService(asker, ServiceConfig{})

	_, err := service.ReplyFor(context.Background(), Message{Content: " \n\t "})
	if !errors.Is(err, ErrEmptyMessage) {
		t.Fatalf("ReplyFor() error = %v, want ErrEmptyMessage", err)
	}
	if asker.input.Prompt != "" {
		t.Fatal("empty message called Abee")
	}
}

func TestServiceReplyForPreservesAbeeError(t *testing.T) {
	want := errors.New("abee unavailable")
	asker := &stubAsker{err: want}
	service := NewService(asker, ServiceConfig{})

	_, err := service.ReplyFor(context.Background(), Message{Content: "query"})
	if !errors.Is(err, want) {
		t.Fatalf("ReplyFor() error = %v, want %v", err, want)
	}
}

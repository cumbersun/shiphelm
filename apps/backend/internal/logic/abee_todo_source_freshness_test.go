package logic

import (
	"context"
	"errors"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type abeeTodoSourceReaderFake struct {
	items map[string][]larkopenapi.ChatMessage
	err   error
}

func (f abeeTodoSourceReaderFake) GetMessageContents(_ context.Context, id string) ([]larkopenapi.ChatMessage, error) {
	return f.items[id], f.err
}

func TestAbeeTodoSourceFreshnessRequiresExactCurrentVersion(t *testing.T) {
	start, end := todoEvidenceWindow()
	message := todoEvidenceMessage("om_one", "请整理登录问题")
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{message}})
	if err != nil {
		t.Fatal(err)
	}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {message}}}
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, evidence); err != nil {
		t.Fatal(err)
	}
	changed := message
	changed.Body.Content = `{"text":"不要整理登录问题"}`
	reader.items["om_one"] = []larkopenapi.ChatMessage{changed}
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, evidence); err == nil {
		t.Fatal("edited source kept old expert review valid")
	}
	changed = message
	changed.Deleted = true
	reader.items["om_one"] = []larkopenapi.ChatMessage{changed}
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, evidence); err == nil {
		t.Fatal("recalled source kept old expert review valid")
	}
	reader.items["om_one"] = nil
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, evidence); err == nil {
		t.Fatal("missing source was treated as unchanged")
	}
	reader.err = errors.New("Lark unavailable")
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, evidence); err == nil {
		t.Fatal("failed source read was treated as unchanged")
	}
}

func TestAbeeTodoSourceFreshnessRechecksOldAndForwardedContext(t *testing.T) {
	start, end := todoEvidenceWindow()
	root := todoEvidenceMessage("om_root", "登录问题")
	root.CreateTime = "1792292400000"
	reply := todoEvidenceMessage("om_reply", "这个我来")
	reply.ThreadID = "omt_old"
	root.ThreadID = "omt_old"
	forward := todoEvidenceMessage("om_forward", "转发旧要求")
	forward.MsgType = "merge_forward"
	child := todoEvidenceMessage("om_child", "旧任务")
	child.ChatID = "oc_other"
	child.CreateTime = root.CreateTime
	child.UpperMessageID = forward.MessageID
	evidence, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end,
		Complete: true, Messages: []larkopenapi.ChatMessage{reply, forward}, ContextMessages: []larkopenapi.ChatMessage{root, child}})
	if err != nil {
		t.Fatal(err)
	}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{
		"om_reply": {reply}, "om_forward": {forward, child}, "om_root": {root},
	}}
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, evidence); err != nil {
		t.Fatal(err)
	}
	changed := child
	changed.Body.Content = `{"text":"改过的旧任务"}`
	reader.items["om_forward"] = []larkopenapi.ChatMessage{forward, changed}
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, evidence); err == nil {
		t.Fatal("edited forwarded context kept prior review valid")
	}
	reader.items["om_forward"] = []larkopenapi.ChatMessage{forward, child}
	root.Body.Content = `{"text":"改过的登录问题"}`
	reader.items["om_root"] = []larkopenapi.ChatMessage{root}
	if err := RequireAbeeTodoSourceFreshness(context.Background(), reader, evidence); err == nil {
		t.Fatal("edited old thread context kept prior review valid")
	}
}

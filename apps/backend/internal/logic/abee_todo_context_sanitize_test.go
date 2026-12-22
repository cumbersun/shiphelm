package logic

import (
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

// 复现 2026-12-02 生产两个群的 todo 永久卡住：话题背景里有一条在窗口内被编辑过的原帖，
// 或一条机器人/已删除的原帖，整窗报错且进度永不推进。单条背景不合格只剔除该条，窗口照常处理。
func TestAbeeTodoGroupEvidenceDropsBadContextInsteadOfFailingWindow(t *testing.T) {
	start, end := todoEvidenceWindow()
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 1}
	reply := todoEvidenceMessage("om_reply", "我明天把验收报告发到群里")
	reply.RootID, reply.ThreadID = "om_root_edited", "topic"

	before := start.Add(-24 * time.Hour)
	ms := millis
	editedRoot := todoEvidenceMessage("om_root_edited", "旧话题原帖")
	editedRoot.ThreadID = "topic"
	editedRoot.CreateTime = ms(before.UnixMilli())
	editedRoot.UpdateTime = ms(start.Add(10 * time.Minute).UnixMilli()) // 窗口内被编辑

	botRoot := todoEvidenceMessage("om_root_bot", "CI 告警")
	botRoot.CreateTime = ms(before.UnixMilli())
	botRoot.Sender.SenderType = "app" // 普通机器人消息，不是可引用的交互卡片

	deletedRoot := todoEvidenceMessage("om_root_deleted", "已撤回")
	deletedRoot.CreateTime = ms(before.UnixMilli())
	deletedRoot.Deleted = true

	goodRoot := todoEvidenceMessage("om_root_good", "正常的旧话题")
	goodRoot.CreateTime = ms(before.UnixMilli())

	for _, tc := range []struct {
		name string
		bad  larkopenapi.ChatMessage
	}{{"edited_in_window", editedRoot}, {"bot_root", botRoot}, {"deleted_root", deletedRoot}} {
		t.Run(tc.name, func(t *testing.T) {
			input := AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
				Messages:        []larkopenapi.ChatMessage{reply},
				ContextMessages: []larkopenapi.ChatMessage{tc.bad, goodRoot}}
			if _, err := BuildAbeeTodoEvidence(input); err == nil {
				t.Fatal("precondition: strict builder must still reject the bad context")
			}
			evidence, err := BuildAbeeTodoEvidenceForGroup(input, group)
			if err != nil {
				t.Fatalf("one bad context message failed the whole window: %v", err)
			}
			if len(evidence.Sources) != 1 || evidence.Sources[0].Handle != "om_reply" {
				t.Fatalf("actionable source lost: %+v", evidence.Sources)
			}
			if len(evidence.ContextSources) != 1 || evidence.ContextSources[0].Handle != "om_root_good" {
				t.Fatalf("expected only the good context to remain, got %+v", evidence.ContextSources)
			}
			if len(input.ContextMessages) != 2 {
				t.Fatal("sanitizer must not mutate the caller's slice")
			}
		})
	}
}

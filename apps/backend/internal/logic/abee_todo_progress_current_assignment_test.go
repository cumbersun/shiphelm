package logic

import (
	"encoding/json"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTodoProgressIncludesReviewedCurrentDeadlineAndDescription(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoEvidenceMessage("om_original", "我整理复现记录，14点交")
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}})
	if err != nil {
		t.Fatal(err)
	}
	due := end.Add(24 * time.Hour)
	item := repo.AbeeTodoItem{ID: "item", ChatID: "oc_group", SourceMessageID: m.MessageID, SourceVersion: e.Sources[0].Version, AssigneeOpenID: m.Sender.ID, Summary: "整理复现记录", Description: "补充原文：最后定16点，前面14点不用了", DueDate: due.Format(time.DateOnly), DueAt: &due}
	reply := todoEvidenceMessage("om_change", "最后定16点，前面14点不用了")
	reply.ParentID = m.MessageID
	reply.CreateTime = strconv.FormatInt(end.Add(-time.Second).UnixMilli(), 10)
	agent := &abeeTodoAgentFake{reply: `{"schema_version":"1","decision":"active","reason":"改期已体现在当前待建任务中"}`}
	if err := RequireAbeeTodoLatestProgress(t.Context(), item, e, todoProgressReader{messages: []larkopenapi.ChatMessage{reply}}, agent, func() time.Time { return end.Add(time.Minute) }); err != nil {
		t.Fatal(err)
	}
	pos := strings.Index(agent.prompt, "\n{")
	if pos < 0 {
		t.Fatal("missing input")
	}
	var input struct {
		Description string     `json:"description"`
		DueDate     string     `json:"due_date"`
		DueAt       *time.Time `json:"due_at"`
	}
	if err := json.Unmarshal([]byte(agent.prompt[pos+1:]), &input); err != nil {
		t.Fatal(err)
	}
	if input.Description != item.Description || input.DueDate != item.DueDate || input.DueAt == nil || !input.DueAt.Equal(due) {
		t.Fatalf("current approved assignment omitted: %+v", input)
	}
}

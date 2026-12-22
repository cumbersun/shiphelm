package logic

import (
	"context"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestSelectAbeeDailyPreviousItemsKeepsOnlyRelatedState(t *testing.T) {
	start := time.Date(2026, 10, 8, 23, 10, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_new", ChatID: "oc_group", CreateTime: "1791472380000"}
	message.Body.Content = `{"text":"文档预览的失败提示待 QA 回归"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-10-08", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Messages: []larkopenapi.ChatMessage{message}, PreviousItems: []AbeeDailySummaryItem{
		{Key: "doc-preview", Title: "文档预览失败提示", Summary: "待 QA 回归"},
		{Key: "old-finance", Title: "历史财务事项", Summary: "旧事项详情不得进入选择请求"},
	}}
	asker := &dailySummaryAskerFake{selectionReply: `{"schema_version":"1","related_keys":["doc-preview"]}`}
	selected, err := SelectAbeeDailyPreviousItems(context.Background(), asker, input)
	if err != nil || len(selected) != 1 || selected[0].Key != "doc-preview" {
		t.Fatalf("selected=%+v err=%v", selected, err)
	}
	if !strings.Contains(asker.input.Prompt, `"mode":"select_previous_items"`) || !strings.Contains(asker.input.Prompt, "old-finance") || strings.Contains(asker.input.Prompt, "旧事项详情不得进入选择请求") {
		t.Fatal("selection must use a compact full index without old summaries")
	}
}

func TestSelectAbeeDailyPreviousItemsRetainsEditedOrRecalledSources(t *testing.T) {
	start := time.Date(2026, 10, 8, 23, 10, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_edited", ParentID: "om_parent", ChatID: "oc_group", CreateTime: "1791472380000"}
	message.Body.Content = `{"text":"原消息已更正"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-10-08", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Messages: []larkopenapi.ChatMessage{message}, RecalledMessageIDs: []string{"om_recalled"}, PreviousItems: []AbeeDailySummaryItem{
		{Key: "edited", Title: "编辑前事项", SourceMessageIDs: []string{"om_edited"}},
		{Key: "recalled", Title: "撤回事项", SourceMessageIDs: []string{"om_recalled"}},
		{Key: "replied", Title: "被回复事项", SourceMessageIDs: []string{"om_parent"}},
		{Key: "unrelated", Title: "其他事项"},
	}}
	asker := &dailySummaryAskerFake{selectionReply: `{"schema_version":"1","related_keys":[]}`}
	selected, err := SelectAbeeDailyPreviousItems(context.Background(), asker, input)
	if err != nil || len(selected) != 3 || selected[0].Key != "edited" || selected[1].Key != "recalled" || selected[2].Key != "replied" {
		t.Fatalf("selected=%+v err=%v", selected, err)
	}
}

func TestSelectAbeeDailyPreviousItemsRejectsUnknownKeys(t *testing.T) {
	start := time.Date(2026, 10, 8, 23, 10, 0, 0, abeeDailyZone)
	message := larkopenapi.ChatMessage{MessageID: "om_new", ChatID: "oc_group", CreateTime: "1791472380000"}
	message.Body.Content = `{"text":"已知事项更新"}`
	input := AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-10-08", WindowStart: start, WindowEnd: start.Add(5 * time.Minute), Messages: []larkopenapi.ChatMessage{message}, PreviousItems: []AbeeDailySummaryItem{{Key: "known", Title: "已知事项"}}}
	asker := &dailySummaryAskerFake{selectionReply: `{"schema_version":"1","related_keys":["invented"]}`}
	if _, err := SelectAbeeDailyPreviousItems(context.Background(), asker, input); err == nil {
		t.Fatal("unknown model key must not silently discard previous state")
	}
}

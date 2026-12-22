package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestAbeeDailyTodoStatusCardUsesVerifiedStateAndSafeSource(t *testing.T) {
	now := time.Date(2026, 10, 20, 8, 30, 0, 0, abeeDailyZone)
	facts := []AbeeTodoStatusFact{{ItemID: "item-1", Summary: "修复 [伪造](https://evil.example)\n登录流程", Status: "done",
		SourceURL: "https://applink.feishu.cn/client/chat/open?openChatId=oc_group&message_position=1", CheckedAt: now}}
	raw, err := appendAbeeDailyTodoStatusCard(nil, now, "oc_group", facts)
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(raw, &card); err != nil || len(card.Elements) != 2 {
		t.Fatalf("status-only card=%s err=%v", raw, err)
	}
	body := card.Elements[0].Text.Content
	if !strings.Contains(body, "已完成（Lark 已核实）") || !strings.Contains(body, "[原消息](https://applink.feishu.cn/") ||
		strings.Contains(body, "[伪造](https://evil.example)") {
		t.Fatalf("status card escaped evidence incorrectly: %s", body)
	}
	base, err := json.Marshal(abeeDailyCard{Elements: []abeeDailyCardElement{{}, {}}})
	if err != nil {
		t.Fatal(err)
	}
	withSummary, err := appendAbeeDailyTodoStatusCard(base, now, "oc_group", facts)
	if err := json.Unmarshal(withSummary, &card); err != nil || len(card.Elements) != 3 {
		t.Fatalf("combined card=%s err=%v", withSummary, err)
	}
	facts[0].SourceURL = "javascript:alert(1)"
	withoutLink, err := appendAbeeDailyTodoStatusCard(nil, now, "oc_group", facts)
	if err != nil || strings.Contains(string(withoutLink), "javascript:") {
		t.Fatalf("unsafe source link published: %s err=%v", withoutLink, err)
	}
}

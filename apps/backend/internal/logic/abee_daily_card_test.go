package logic

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRenderAbeeDailySummaryCardUsesPRDLabelsTimesAndFooter(t *testing.T) {
	data, err := RenderAbeeDailySummaryCard("2026-09-29", "oc_test", "接口联调已推进，核验仍待完成。\n{{item:new}}新决定〔新增〕：确认只读。群内讨论 {{source:om_new}}\n{{item:done}}联调任务〔已完成〕：负责人确认。群内讨论 {{source:om_done}}", []AbeeDailySummaryItem{
		{Key: "new", Title: "新决定", Change: "new", Summary: "09-29 确认只读", SourceMessageIDs: []string{"om_new"}, SourceTimes: []string{"2026-09-29T08:05:00+08:00"}},
		{Key: "done", Title: "联调任务", Change: "completed", Summary: "负责人回复已完成", SourceMessageIDs: []string{"om_done"}, SourceTimes: []string{"2026-09-29T11:30:00Z"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var card struct {
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
		Elements []struct {
			Text struct {
				Tag     string `json:"tag"`
				Content string `json:"content"`
			} `json:"text"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if card.Header.Title.Content != "讨论总结 · 09-29" || len(card.Elements) != 2 {
		t.Fatalf("unexpected card header or element count: %+v", card)
	}
	joined := strings.Join([]string{card.Elements[0].Text.Content, card.Elements[1].Text.Content}, "\n")
	if !strings.HasPrefix(joined, "接口联调已推进") {
		t.Fatalf("executive summary must lead the card: %s", joined)
	}
	for _, want := range []string{"新决定〔新增〕", "联调任务〔已完成〕", "群内讨论 09-29 19:30", abeeDailyCardFooter} {
		if !strings.Contains(joined, want) {
			t.Fatalf("card misses %q: %s", want, joined)
		}
	}
	if strings.Contains(joined, "打开群聊") || card.Elements[0].Text.Tag != "lark_md" {
		t.Fatalf("card body must support Markdown and omit the redundant group link: %+v", card)
	}
	if card.Elements[1].Text.Tag != "lark_md" || card.Elements[1].Text.Content != "*"+abeeDailyCardFooter+"*" {
		t.Fatalf("the shared disclaimer must render italic Markdown: %+v", card.Elements[1])
	}
}

func TestLabelAbeeDailyWindowCardUsesExactRangeAcrossMidnight(t *testing.T) {
	data, err := RenderAbeeDailySummaryCard("2026-10-09", "oc_test", "**事项〔新增〕**：确认。群内讨论 {{source:om_1}}", []AbeeDailySummaryItem{{
		Key: "k", Title: "事项", Change: "new", Summary: "确认", SourceMessageIDs: []string{"om_1"}, SourceTimes: []string{"2026-10-09T09:00:00+08:00"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	data, err = labelAbeeDailyWindowCard(data, time.Date(2026, 10, 9, 23, 55, 0, 0, abeeDailyZone), time.Date(2026, 10, 10, 0, 0, 0, 0, abeeDailyZone))
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if got := card.Header.Title.Content; got != "讨论总结 · 10-09 23:55–10-10 00:00" {
		t.Fatalf("card must show its exact window: %q", got)
	}
	if card.Elements[1].Text.Tag != "lark_md" || card.Elements[1].Text.Content != "*"+abeeDailyCardFooter+"*" {
		t.Fatalf("debug labeling must preserve the italic footer: %+v", card.Elements[1])
	}
}

func TestRenderAbeeDailySummaryCardSingleItemDoesNotRepeatConclusion(t *testing.T) {
	data, err := RenderAbeeDailySummaryCard("2026-10-08", "oc_test", "{{item:deposit}}入金流程体验优化〔有更新〕：今天按现有排期准备回归；UI 预演范围待产品明早确认。群内讨论 {{source:om_deposit}}", []AbeeDailySummaryItem{{
		Key: "deposit", Title: "入金流程准备回归", Change: "updated", Summary: "按当前排期准备回归，UI 预演范围待产品确认。", SourceMessageIDs: []string{"om_deposit"}, SourceTimes: []string{"2026-10-08T17:34:00+08:00"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if len(card.Elements) != 2 || strings.Count(string(data), "准备回归") != 1 || strings.Contains(string(data), "来源：") {
		t.Fatalf("single-item card repeats or mislabels a timestamp as a source: %s", data)
	}
	if card.Elements[0].Text.Tag != "lark_md" || !strings.Contains(card.Elements[0].Text.Content, "群内讨论 10-08 17:34") || strings.Contains(string(data), "打开群聊") {
		t.Fatalf("single-item card must use Markdown and a readable time label, without group link: %s", data)
	}
}

func TestRenderAbeeDailySummaryCardRestoresOmittedMarkerForSingleItem(t *testing.T) {
	body := "**BUG-3147〔有更新〕**：QA 仍可复现，修复后再回归。群内讨论 {{source:om_bug}}"
	data, err := RenderAbeeDailySummaryCard("2026-10-09", "oc_test", body, []AbeeDailySummaryItem{{
		Key: "bug", Title: "BUG-3147", Change: "updated", Summary: "QA 仍可复现，修复后再回归。",
		SourceMessageIDs: []string{"om_bug"}, SourceTimes: []string{"2026-10-09T11:14:00+08:00"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if got := card.Elements[0].Text.Content; got != "**BUG-3147〔有更新〕**：QA 仍可复现，修复后再回归。群内讨论 10-09 11:14" {
		t.Fatalf("single-item body should render unchanged apart from trusted source time: %q", got)
	}
}

func TestRenderAbeeDailySummaryCardDoesNotRepeatLabelBeforeItemMarker(t *testing.T) {
	body := "- **移动端弹窗回归〔新增〕**{{item:dialog}}：@Jory-AI-Codrive（乔瑞）已更新状态。群内讨论 {{source:om_dialog}}"
	data, err := RenderAbeeDailySummaryCard("2026-10-09", "oc_test", body, []AbeeDailySummaryItem{{
		Key: "dialog", Title: "移动端弹窗回归", Change: "new", Summary: "已更新状态",
		SourceMessageIDs: []string{"om_dialog"}, SourceTimes: []string{"2026-10-09T20:51:00+08:00"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if got := card.Elements[0].Text.Content; strings.Count(got, "〔新增〕") != 1 || !strings.Contains(got, "**移动端弹窗回归〔新增〕**") {
		t.Fatalf("item marker after bold heading must not duplicate the change label: %q", got)
	}
}

func TestRenderAbeeDailySummaryCardScopesLabelsBeforeEachItemMarker(t *testing.T) {
	body := "- **邀请邮件〔新增〕**{{item:invite}}：文案确认。群内讨论 {{source:om_invite}}\n- **导出检查〔有更新〕**{{item:export}}：仍待复测。群内讨论 {{source:om_export}}"
	data, err := RenderAbeeDailySummaryCard("2026-10-09", "oc_test", body, []AbeeDailySummaryItem{
		{Key: "invite", Title: "邀请邮件", Change: "new", Summary: "文案确认", SourceMessageIDs: []string{"om_invite"}, SourceTimes: []string{"2026-10-09T20:51:00+08:00"}},
		{Key: "export", Title: "导出检查", Change: "updated", Summary: "仍待复测", SourceMessageIDs: []string{"om_export"}, SourceTimes: []string{"2026-10-09T20:52:00+08:00"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if got := card.Elements[0].Text.Content; strings.Count(got, "〔新增〕") != 1 || strings.Count(got, "〔有更新〕") != 1 {
		t.Fatalf("each item must keep exactly its own label: %q", got)
	}
}

func TestRenderAbeeDailySummaryCardAddsMissingChangeLabelFromStructuredState(t *testing.T) {
	data, err := RenderAbeeDailySummaryCard("2026-10-09", "oc_test", "{{item:bug}}- **BUG-3147**：QA 仍可复现，修复后再回归。群内讨论 {{source:om_bug}}", []AbeeDailySummaryItem{{
		Key: "bug", Title: "BUG-3147", Change: "updated", Summary: "QA 仍可复现，修复后再回归。",
		SourceMessageIDs: []string{"om_bug"}, SourceTimes: []string{"2026-10-09T11:14:00+08:00"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if got := card.Elements[0].Text.Content; !strings.Contains(got, "- 〔有更新〕 **BUG-3147**") {
		t.Fatalf("missing visible label should be filled from structured state: %q", got)
	}
}

func TestRenderAbeeDailySummaryCardStillRejectsMissingMarkersForMultipleItems(t *testing.T) {
	items := []AbeeDailySummaryItem{
		{Key: "a", Title: "事项 A", Change: "new", Summary: "新增事项 A", SourceMessageIDs: []string{"om_a"}, SourceTimes: []string{"2026-10-09T11:14:00+08:00"}},
		{Key: "b", Title: "事项 B", Change: "new", Summary: "新增事项 B", SourceMessageIDs: []string{"om_b"}, SourceTimes: []string{"2026-10-09T11:15:00+08:00"}},
	}
	if _, err := RenderAbeeDailySummaryCard("2026-10-09", "oc_test", "新增事项 A {{source:om_a}}\n新增事项 B {{source:om_b}}", items); err == nil {
		t.Fatal("multi-item summaries must retain explicit per-item markers")
	}
}

func TestRenderAbeeDailySummaryCardSupportsMarkdownAndNoGroupEntry(t *testing.T) {
	body := "⚠️ **退款金额仍需逐笔核对**\n\n- {{item:refund}}客户切换订单后退款金额仍可能沿用上一笔；修复上线前暂停批量退款。群内讨论 {{source:om_refund}}\n\n下一步：QA 覆盖两条切换路径后再恢复。"
	data, err := RenderAbeeDailySummaryCard("2026-10-08", "oc_test", body, []AbeeDailySummaryItem{{
		Key: "refund", Title: "退款金额", Change: "updated", Summary: "退款金额继续逐笔核对。", SourceMessageIDs: []string{"om_refund"}, SourceTimes: []string{"2026-10-08T20:05:00+08:00"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"⚠️ **退款金额仍需逐笔核对**", "- 〔有更新〕 客户切换订单后退款金额仍可能沿用上一笔", "\n\n下一步：QA 覆盖两条切换路径后再恢复。", "群内讨论 10-08 20:05"} {
		if !strings.Contains(card.Elements[0].Text.Content, want) {
			t.Fatalf("card body lost readable Markdown formatting %q: %s", want, card.Elements[0].Text.Content)
		}
	}
	if len(card.Elements) != 2 || card.Elements[0].Text.Tag != "lark_md" || strings.Contains(string(data), "打开群聊") {
		t.Fatalf("Markdown body must render without a redundant chat entry: %s", data)
	}
}

func TestRenderAbeeDailySummaryCardCompactsMarkdownListSpacing(t *testing.T) {
	body := "以下为测试空间模拟内容。\n\n- 🐛 {{item:bug}}**BUG-3147〔有更新〕**：QA 仍可复现。群内讨论 {{source:om_bug}}\n\n- 🏷 {{item:scope}}**演示范围待确认〔新增〕**：确认前不扩大范围。群内讨论 {{source:om_scope}}\n\n补充说明：仅用于测试。"
	data, err := RenderAbeeDailySummaryCard("2026-10-09", "oc_test", body, []AbeeDailySummaryItem{
		{Key: "bug", Title: "BUG-3147", Change: "updated", Summary: "QA 仍可复现。", SourceMessageIDs: []string{"om_bug"}, SourceTimes: []string{"2026-10-09T13:24:00+08:00"}},
		{Key: "scope", Title: "演示范围待确认", Change: "new", Summary: "确认前不扩大范围。", SourceMessageIDs: []string{"om_scope"}, SourceTimes: []string{"2026-10-09T13:25:00+08:00"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	content := card.Elements[0].Text.Content
	if strings.Contains(content, "\n\n-") || !strings.Contains(content, "\n- 🏷 **演示范围待确认〔新增〕**") {
		t.Fatalf("consecutive Markdown list items should be compact while preserving author formatting: %s", content)
	}
	if !strings.Contains(content, "\n\n补充说明：仅用于测试。") {
		t.Fatalf("paragraph spacing outside list items should be preserved: %s", content)
	}
}

func TestRenderAbeeDailySummaryCardDeduplicatesSameMinuteSourceTimesPerItem(t *testing.T) {
	body := "{{item:export}}财务后台批量导出〔新增〕：筛选条件仍有问题。群内讨论 {{source:om_first}} {{source:om_second}}"
	items := []AbeeDailySummaryItem{{
		Key: "export", Title: "批量导出筛选问题", Change: "new", Summary: "筛选币种后下载仍可能包含全部币种。",
		SourceMessageIDs: []string{"om_first", "om_second"},
		SourceTimes:      []string{"2026-10-08T19:00:05+08:00", "2026-10-08T19:00:48+08:00"},
	}}
	data, err := RenderAbeeDailySummaryCard("2026-10-08", "oc_test", body, items)
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	content := card.Elements[0].Text.Content
	if strings.Count(content, "群内讨论 10-08 19:00") != 1 || strings.Contains(content, "19:00 10-08 19:00") {
		t.Fatalf("same-minute source times should be shown once for an item: %s", content)
	}
}

func TestRenderAbeeDailySummaryCardSeparatesAdjacentSourceTimes(t *testing.T) {
	body := "{{item:import}}客户资料导入〔新增〕：去重修复待回归。群内讨论 {{source:om_first}}{{source:om_second}}"
	items := []AbeeDailySummaryItem{{
		Key: "import", Title: "客户资料导入去重", Change: "new", Summary: "重复手机号会覆盖联系人备注。",
		SourceMessageIDs: []string{"om_first", "om_second"},
		SourceTimes:      []string{"2026-10-08T20:05:00+08:00", "2026-10-08T20:06:00+08:00"},
	}}
	data, err := RenderAbeeDailySummaryCard("2026-10-08", "oc_test", body, items)
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(card.Elements[0].Text.Content, "群内讨论 10-08 20:05、10-08 20:06") {
		t.Fatalf("adjacent source times must have a readable separator: %s", card.Elements[0].Text.Content)
	}
}

func TestRenderAbeeDailySummaryCardSeparatesDifferentAdjacentSourceTimes(t *testing.T) {
	body := "{{item:export}}对账单导出〔有更新〕：修复已部署 test，等待 QA 回归。群内讨论 {{source:om_first}} {{source:om_second}}"
	items := []AbeeDailySummaryItem{{
		Key: "export", Title: "对账单导出", Change: "updated", Summary: "筛选币种后仍混入其他币种。",
		SourceMessageIDs: []string{"om_first", "om_second"},
		SourceTimes:      []string{"2026-10-08T21:01:00+08:00", "2026-10-08T21:02:00+08:00"},
	}}
	data, err := RenderAbeeDailySummaryCard("2026-10-08", "oc_test", body, items)
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(data, &card); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(card.Elements[0].Text.Content, "群内讨论 10-08 21:01、10-08 21:02") {
		t.Fatalf("different adjacent source times must have a readable separator: %s", card.Elements[0].Text.Content)
	}
}

func TestRenderAbeeDailySummaryCardRejectsMissingOrInventedBodyEvidence(t *testing.T) {
	item := AbeeDailySummaryItem{Key: "deposit", Title: "入金流程", Change: "updated", Summary: "范围待定", SourceMessageIDs: []string{"om_1"}, SourceTimes: []string{"2026-10-08T17:34:00+08:00"}}
	for _, body := range []string{
		"{{item:deposit}}入金流程〔新增〕：范围待定。群内讨论 {{source:om_1}}",
		"{{item:deposit}}入金流程〔有更新〕：范围待定。群内讨论 {{source:om_other}}",
		"{{item:deposit}}入金流程〔有更新〕：范围待定。群内讨论 {{source:om_1}}、{{source:om_1}}",
		"{{item:deposit}}入金流程〔已完成〕：范围待定。群内讨论 {{source:om_1}}",
	} {
		if data, err := RenderAbeeDailySummaryCard("2026-10-08", "oc_test", body, []AbeeDailySummaryItem{item}); err == nil {
			t.Fatalf("invalid public body accepted: %s", data)
		}
	}
}

func TestRenderAbeeDailySummaryCardRejectsResolvedOrMissingEvidence(t *testing.T) {
	if _, err := RenderAbeeDailySummaryCard("2026-09-29", "oc_test", "summary", []AbeeDailySummaryItem{{Key: "k", Title: "t", Change: "resolved", Summary: "done", SourceTimes: []string{"2026-09-29T08:00:00+08:00"}}}); err == nil {
		t.Fatal("internal resolved transition must not be rendered")
	}
	if _, err := RenderAbeeDailySummaryCard("2026-09-29", "oc_test", "summary", []AbeeDailySummaryItem{{Key: "k", Title: "t", Change: "new", Summary: "no source"}}); err == nil {
		t.Fatal("card item without source time must be rejected")
	}
}

func TestPrepareAbeeDailyPublicationStoresResolvedStateWithoutSending(t *testing.T) {
	previous := []AbeeDailySummaryItem{{Key: "blocker", Title: "外部数据未到", Change: "new", Summary: "等待数据"}}
	old, err := json.Marshal(previous)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := PrepareAbeeDailyPublication("2026-09-30", "oc_test", old, AbeeDailySummaryResult{Outcome: "changes", Items: []AbeeDailySummaryItem{{Key: "blocker", Title: "外部数据未到", Change: "resolved", Summary: "数据已到"}}})
	if err != nil {
		t.Fatal(err)
	}
	var next []AbeeDailySummaryItem
	if err := json.Unmarshal(prepared.StateSnapshot, &next); err != nil {
		t.Fatal(err)
	}
	if prepared.Outcome != "no_change" || len(prepared.CardContent) != 0 || len(next) != 1 || next[0].Change != "resolved" {
		t.Fatalf("resolved blocker must update baseline without publishing: %+v", prepared)
	}
	if _, err := PrepareAbeeDailyPublication("2026-09-30", "oc_test", []byte(`{}`), AbeeDailySummaryResult{Outcome: "no_change"}); err == nil {
		t.Fatal("malformed prior state must fail closed")
	}
}

func TestPrepareAbeeDailyPublicationCarriesSynthesisIntoCard(t *testing.T) {
	result := AbeeDailySummaryResult{
		Outcome:  "changes",
		CardBody: "{{item:api}}接口联调〔新增〕：方案已定，仍需完成权限核验后回归。群内讨论 {{source:om_1}}",
		Items: []AbeeDailySummaryItem{{
			Key: "api", Title: "接口联调", Change: "new", Summary: "接口方案已定，等待权限核验后回归。",
			SourceMessageIDs: []string{"om_1"}, SourceTimes: []string{"2026-09-30T08:00:00+08:00"},
		}},
	}
	prepared, err := PrepareAbeeDailyPublication("2026-09-30", "oc_test", nil, result)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Outcome != "changes" || !strings.Contains(string(prepared.CardContent), "接口联调〔新增〕") {
		t.Fatalf("publication did not carry synthesis into visible card: %+v", prepared)
	}
}

func TestPrepareAbeeDailyPublicationRendersNamedLarkMentions(t *testing.T) {
	result := AbeeDailySummaryResult{Outcome: "changes", CardBody: "{{item:invite}}**邀请邮件〔新增〕**：@Jory-AI-Codrive（乔瑞）说明问题；@Jory-AI-Codrive 明天复测。群内讨论 {{source:om_1}}", Items: []AbeeDailySummaryItem{{Key: "invite", Title: "邀请邮件", Change: "new", Summary: "等待复测", SourceMessageIDs: []string{"om_1"}, SourceTimes: []string{"2026-10-09T23:37:00+08:00"}}}}
	prepared, err := PrepareAbeeDailyPublication("2026-10-09", "oc_test", nil, result, map[string]string{"ou_jory": "Jory-AI-Codrive（乔瑞）"})
	if err != nil {
		t.Fatal(err)
	}
	var card abeeDailyCard
	if err := json.Unmarshal(prepared.CardContent, &card); err != nil {
		t.Fatal(err)
	}
	content := card.Elements[0].Text.Content
	if strings.Count(content, `<at id="ou_jory">Jory-AI-Codrive（乔瑞）</at>`) != 2 || strings.Contains(content, "@Jory-AI-Codrive") {
		t.Fatalf("both name variants must become the same clickable mention: %q", content)
	}
}

func TestRenderAbeeDailyMentionsRendersVerifiedBareNamesOnlyInProse(t *testing.T) {
	url := "https://example.test/Jory-AI-Codrive"
	body := "[新增] Jory-AI-Codrive 确认；@Jory-AI-Codrive（乔瑞）复测。" +
		" [Jory-AI-Codrive](" + url + ") 仍可打开；Jory-AI-Codrive-Other 未核实。"
	got := renderAbeeDailyMentions(body, map[string]string{"ou_jory": "Jory-AI-Codrive（乔瑞）"})
	mention := `<at id="ou_jory">Jory-AI-Codrive（乔瑞）</at>`
	if strings.Count(got, mention) != 2 || !strings.Contains(got, "[Jory-AI-Codrive]("+url+")") || !strings.Contains(got, "Jory-AI-Codrive-Other") {
		t.Fatalf("trusted person should be clickable only in prose: %s", got)
	}
	if strings.Contains(got, "<at id=\"ou_jory\"><at") {
		t.Fatalf("mention was rendered twice: %s", got)
	}
}

func TestRenderAbeeDailyMentionsConsumesDisplaySuffixForBaseIdentity(t *testing.T) {
	got := renderAbeeDailyMentions("Jory-AI-Codrive（乔瑞）负责复测。", map[string]string{"ou_jory": "Jory-AI-Codrive"})
	if !strings.Contains(got, `<at id="ou_jory">Jory-AI-Codrive（乔瑞）</at>`) || strings.Contains(got, "</at>（乔瑞）") {
		t.Fatalf("display suffix must not appear twice outside the clickable mention: %s", got)
	}
}

func TestRenderAbeeDailyMentionsDoesNotGuessShortOrAmbiguousBareNames(t *testing.T) {
	got := renderAbeeDailyMentions("乔瑞说已处理；Alex 确认；@Alex 复测。", map[string]string{
		"ou_jory": "乔瑞", "ou_alex1": "Alex", "ou_alex2": "Alex",
	})
	if strings.Contains(got, "<at ") {
		t.Fatalf("short or ambiguous names must remain plain text: %s", got)
	}
}

func TestDailyMentionsPreservesIdentityAcrossParenthesisStyles(t *testing.T) {
	for _, name := range []string{"Leopard-EARN-BE-RDJ(乐帕德)", "Leopard-EARN-BE-RDJ（乐帕德）"} {
		for _, spelling := range []string{"Leopard-EARN-BE-RDJ(乐帕德)", "Leopard-EARN-BE-RDJ（乐帕德）", "Leopard-EARN-BE-RDJ (乐帕德)", "Leopard-EARN-BE-RDJ （乐帕德）"} {
			got := renderAbeeDailyMentions("请 "+spelling+"复测。", map[string]string{"ou_leopard": name})
			want := `<at id="ou_leopard">` + name + `</at>`
			if !strings.Contains(got, want) || strings.Contains(got, "</at>（") || strings.Contains(got, "</at> (") {
				t.Fatalf("same verified identity must survive punctuation rewriting: name=%q spelling=%q got=%q", name, spelling, got)
			}
		}
	}
}

func TestDailyMentionsDoesNotGuessConflictingParentheticalNames(t *testing.T) {
	body := "Alex-Team（同名）复测；Alex-Team(同名)核对。"
	got := renderAbeeDailyMentions(body, map[string]string{"ou_alex1": "Alex-Team(同名)", "ou_alex2": "Alex-Team（同名）"})
	if got != body {
		t.Fatalf("punctuation-normalized collision must remain plain text: %s", got)
	}
	body = "Leopard-EARN-BE-RDJ（另一个人）复测。"
	got = renderAbeeDailyMentions(body, map[string]string{"ou_leopard": "Leopard-EARN-BE-RDJ(乐帕德)"})
	if got != body {
		t.Fatalf("unrecognized nickname must not be resolved from a base-name prefix: %s", got)
	}
}

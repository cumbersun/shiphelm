package competitormonitor

import (
	"encoding/json"
	"strings"
	"testing"
)

func cardParts(t *testing.T, payload string) (string, []map[string]any) {
	t.Helper()
	var c struct {
		Header struct {
			Title struct {
				Content string `json:"content"`
			} `json:"title"`
		} `json:"header"`
		Elements []map[string]any `json:"elements"`
	}
	if e := json.Unmarshal([]byte(payload), &c); e != nil {
		t.Fatal(e)
	}
	return c.Header.Title.Content, c.Elements
}
func visible(elements []map[string]any) string {
	parts := []string{}
	for _, el := range elements {
		if txt, ok := el["text"].(map[string]any); ok {
			if s, ok := txt["content"].(string); ok {
				parts = append(parts, s)
			}
		}
	}
	return strings.Join(parts, "\n")
}
func TestOriginalSummaryPreservesTemplateAndUsesOriginalQuotes(t *testing.T) {
	r, err := Decode(fixture(t, "release-report.json"), testMonitor())
	if err != nil {
		t.Fatal(err)
	}
	r.OriginalTitle = "原始分析报告"
	r.Items[0].Confidence = "medium"
	r.Items[0].Original = &OriginalExcerpt{Title: "Futures 滑点", Summary: "原文摘要：只证明包内存在。", Confidence: "高"}
	r.Items[0].Unknowns = []string{"当前原文条目：实际开关和灰度范围仍需要运行时证据。"}
	r.Unknowns = []string{"old_signature_check"}
	payload, err := RenderSummary(r, "job", r.Items, []Routing{{Owners: []Owner{{LarkUserID: "hankin-be"}}}})
	if err != nil {
		t.Fatal(err)
	}
	title, elements := cardParts(t, payload)
	if !strings.Contains(visible(elements), "　高") || strings.Contains(visible(elements), "medium") {
		t.Fatal("old confidence leaked", payload)
	}
	if title != "【竞品监控】【example_exchange】- 未知 -> 未知  - 未知" {
		t.Fatal(title)
	}
	if !strings.Contains(visible(elements), r.Items[0].Unknowns[0]) || strings.Contains(payload, "old_signature_check") {
		t.Fatal("stale uncertainty in summary", payload)
	}
	detail, err := RenderDetail(r, r.Items[0])
	if err != nil || !strings.Contains(detail, r.Items[0].Unknowns[0]) || strings.Contains(detail, "old_signature_check") {
		t.Fatal("detail uncertainty differs from snapshot", err, detail)
	}
	for _, want := range []string{"摘要", "差异业务及模块", "待确认内容", "交易与市场", "【合约/衍生品】", "Futures 滑点", "原文摘要：只证明包内存在。", "<at id=hankin-be></at>", r.Items[0].Source.URL} {
		if !strings.Contains(payload, strings.ReplaceAll(want, "<", "\\u003c")) && !strings.Contains(visible(elements), want) {
			t.Fatal("missing", want, payload)
		}
	}
	for _, unwanted := range []string{"derivatives.order_execution", "负责人："} {
		if strings.Contains(payload, unwanted) {
			t.Fatal("mapping leaked", unwanted)
		}
	}
	var button map[string]any
	for _, el := range elements {
		if b, ok := el["extra"].(map[string]any); ok {
			button = b
			break
		}
	}
	if button == nil {
		t.Fatal("detail button missing", payload)
	}
	if _, ok := button["url"]; ok {
		t.Fatal("detail button must not open original", payload)
	}
	if button["text"].(map[string]any)["content"] != "查看详情" {
		t.Fatal(payload)
	}
	value := button["value"].(map[string]any)
	if value["action"] != "competitor_monitor.show_detail" || value["delivery_id"] != "job" || value["item_id"] != r.Items[0].ID {
		t.Fatal("detail callback binding lost", payload)
	}
}

func TestOriginalPresentationContractRejectsPartialQuotes(t *testing.T) {
	var data map[string]any
	if err := json.Unmarshal(fixture(t, "release-report.json"), &data); err != nil {
		t.Fatal(err)
	}
	data["original_title"] = "原报告"
	item := data["items"].([]any)[0].(map[string]any)
	item["original"] = map[string]any{"title": "合约交易滑点设置", "summary": "原文结论", "confidence": "高"}
	raw, _ := json.Marshal(data)
	if _, err := Decode(raw, testMonitor()); err != nil {
		t.Fatal(err)
	}
	item["original"].(map[string]any)["confidence"] = "unsupported"
	raw, _ = json.Marshal(data)
	if _, err := Decode(raw, testMonitor()); err == nil {
		t.Fatal("invalid original confidence accepted")
	}
	delete(item, "original")
	raw, _ = json.Marshal(data)
	if _, err := Decode(raw, testMonitor()); err == nil {
		t.Fatal("partial original mode accepted")
	}
}
func TestSummaryMatchesUserTemplateAndUsesOnlySelectedItems(t *testing.T) {
	r, e := Decode(fixture(t, "release-report.json"), testMonitor())
	if e != nil {
		t.Fatal(e)
	}
	r.CompetitorName, r.PreviousVersion, r.CurrentVersion = "Gate", "8.41.5", "8.42.0"
	r.Summary = "must-not-leak-filtered-report-summary"
	r.Items[0].Unknowns = []string{"needs-runtime-check"}
	payload, e := RenderSummary(r, "job", r.Items, []Routing{{BusinessID: "b", BusinessName: "衍生品", Owners: []Owner{{Name: "Owner", LarkUserID: "owner-user-id"}}}})
	if e != nil {
		t.Fatal(e)
	}
	title, elements := cardParts(t, payload)
	if title != "【竞品监控】【Gate】- 8.41.5 -> 8.42.0  - 衍生品" {
		t.Fatal(title)
	}
	text := visible(elements)
	for _, s := range []string{"摘要", "差异业务及模块", "交易与市场", "【合约/衍生品】", "合约下单滑点信息展示", "high", "待确认内容", "needs-runtime-check"} {
		if !strings.Contains(text, s) {
			t.Fatal("missing "+s, text)
		}
	}
	if strings.Contains(payload, r.Summary) {
		t.Fatal("unfiltered root summary used")
	}
	if !(strings.Index(text, "摘要") < strings.Index(text, "差异业务及模块") && strings.Index(text, "差异业务及模块") < strings.Index(text, "待确认内容")) {
		t.Fatal(text)
	}
	found := false
	for _, el := range elements {
		if extra, ok := el["extra"].(map[string]any); ok && extra["tag"] == "button" {
			v := extra["value"].(map[string]any)
			found = v["delivery_id"] == "job" && v["item_id"] == r.Items[0].ID
		}
	}
	if !found {
		t.Fatal("inline detail button lost binding", payload)
	}
}
func TestDetailMatchesUserTemplateOrderAndActions(t *testing.T) {
	r, e := Decode(fixture(t, "release-report.json"), testMonitor())
	if e != nil {
		t.Fatal(e)
	}
	payload, e := RenderDetailForDelivery(r, r.Items[0], "summary-delivery", "https://codrive.example.com")
	if e != nil {
		t.Fatal(e)
	}
	title, elements := cardParts(t, payload)
	if title != "【功能点详情】"+r.RunID {
		t.Fatal(title)
	}
	text := visible(elements)
	previous := -1
	for _, s := range []string{"业务线：", "模块：", "功能点：", "变化：", "结论：", "判断层级：", "用户侧表现：", "功能状态：", "证据：", "证据独立性：", "待确认："} {
		n := strings.Index(text, s)
		if n <= previous {
			t.Fatal("template order: "+s, text)
		}
		previous = n
	}
	if !strings.Contains(text, "功能点 ID：derivatives.order_execution.slippage_control") {
		t.Fatal(text)
	}
	if !strings.Contains(payload, "进行调研") || !strings.Contains(payload, "创建需求单") {
		t.Fatal("missing footer actions", payload)
	}
	if !strings.Contains(payload, r.Items[0].Source.URL) {
		t.Fatal("source evidence URL lost")
	}
	actions := elements[len(elements)-1]["actions"].([]any)
	research := actions[0].(map[string]any)
	if research["url"] != "https://codrive.example.com/open/cosignal" {
		t.Fatal("research action must open the CoSignal launch page", research)
	}
}

func TestSummaryMentionsOwnerInEveryDomainAndDeduplicatesWithinGroup(t *testing.T) {
	r, e := Decode(fixture(t, "release-report.json"), testMonitor())
	if e != nil {
		t.Fatal(e)
	}
	second := r.Items[0]
	second.ID = "copy-candidate"
	var f Feature
	json.Unmarshal(second.Detail, &f)
	f.Domain = "copy_and_automation"
	f.Module = "跟单"
	second.Detail, _ = json.Marshal(f)
	owner := Owner{Name: "Hankin", LarkUserID: "hankin-be"}
	route := Routing{BusinessID: "b", BusinessName: "Codrive", Owners: []Owner{owner, owner}}
	payload, e := RenderSummary(r, "job", []Item{r.Items[0], second}, []Routing{route, route})
	if e != nil {
		t.Fatal(e)
	}
	_, elements := cardParts(t, payload)
	text := visible(elements)
	if strings.Count(text, "<at id=hankin-be>") != 2 {
		t.Fatal("each group needs one real mention", text)
	}
	if !strings.Contains(text, "**跟单与自动化**　<at id=hankin-be>") {
		t.Fatal("owner label missing on second domain", text)
	}
}

func TestSummaryUsesReadableFeatureNamesAndKeepsStableIDInDetail(t *testing.T) {
	r, e := Decode(fixture(t, "release-report.json"), testMonitor())
	if e != nil {
		t.Fatal(e)
	}
	original := string(r.Items[0].Detail)
	summary, e := RenderSummary(r, "job", r.Items, []Routing{{}})
	if e != nil {
		t.Fatal(e)
	}
	_, elements := cardParts(t, summary)
	text := visible(elements)
	var feature Feature
	json.Unmarshal(r.Items[0].Detail, &feature)
	if !strings.Contains(text, "["+feature.Function+"](") {
		t.Fatal("readable feature name missing", text)
	}
	if strings.Contains(text, *feature.FunctionID) {
		t.Fatal("technical ID dominates summary", text)
	}
	detail, e := RenderDetail(r, r.Items[0])
	if e != nil {
		t.Fatal(e)
	}
	_, elements = cardParts(t, detail)
	text = visible(elements)
	if !strings.Contains(text, "功能点："+feature.Function) || !strings.Contains(text, "功能点 ID："+*feature.FunctionID) {
		t.Fatal("detail must retain name and stable ID", text)
	}
	if string(r.Items[0].Detail) != original {
		t.Fatal("rendering changed source data")
	}
}
func TestUnmappedFeatureKeepsConcreteCandidateName(t *testing.T) {
	r, e := Decode(fixture(t, "release-report.json"), testMonitor())
	if e != nil {
		t.Fatal(e)
	}
	var feature Feature
	json.Unmarshal(r.Items[0].Detail, &feature)
	feature.FunctionID = nil
	feature.Function = "未知（未映射）"
	r.Items[0].Detail, _ = json.Marshal(feature)
	r.Items[0].Summary = "带单交易员等级展示候选；未验证运行。"
	summary, e := RenderSummary(r, "job", r.Items, []Routing{{}})
	if e != nil {
		t.Fatal(e)
	}
	_, elements := cardParts(t, summary)
	text := visible(elements)
	if !strings.Contains(text, "带单交易员等级展示候选") || !strings.Contains(text, "功能点待归类") || strings.Contains(text, "[未归类](") {
		t.Fatal("unmapped ID must not hide candidate", text)
	}
	detail, e := RenderDetail(r, r.Items[0])
	if e != nil {
		t.Fatal(e)
	}
	_, elements = cardParts(t, detail)
	text = visible(elements)
	if !strings.Contains(text, "功能点：带单交易员等级展示候选") || !strings.Contains(text, "功能点 ID：待归类") {
		t.Fatal(text)
	}
}

func TestSummaryMentionsTenantScopedLarkUserID(t *testing.T) {
	r, err := Decode(fixture(t, "release-report.json"), testMonitor())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"hankin-be", "all", "ALL", "bad><at"} {
		payload, err := RenderSummary(r, "job", r.Items, []Routing{{Owners: []Owner{{Name: "Hankin", LarkUserID: id}}}})
		if err != nil {
			t.Fatal(err)
		}
		if id == "hankin-be" && !strings.Contains(payload, "hankin-be") {
			t.Fatal("Lark user_id missing")
		}
		_, els := cardParts(t, payload)
		text := visible(els)
		if id == "hankin-be" && !strings.Contains(text, `<at id=hankin-be></at>`) {
			t.Fatal("expected actual user mention", text)
		}
		if id != "hankin-be" && strings.Contains(text, "<at ") {
			t.Fatal("unsafe mention", text)
		}
	}
}

func TestUnknownCodesAreReadableInSummaryAndDetailWithoutChangingFacts(t *testing.T) {
	r, err := Decode(fixture(t, "release-report.json"), testMonitor())
	if err != nil {
		t.Fatal(err)
	}
	r.ReportURL = "https://example.com/reports/already-uploaded"
	r.Items[0].Unknowns = []string{"runtime_flow", "region_scope", "current_report_not_uploaded", "runtime_flow", "controlled_function_point_unmapped", "未来仍需验证的业务问题", "unexpected_internal_reason", "<at id=all></at>"}
	before, _ := json.Marshal(r)
	summary, err := RenderSummary(r, "job", r.Items, []Routing{{}})
	if err != nil {
		t.Fatal(err)
	}
	detail, err := RenderDetail(r, r.Items[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{summary, detail} {
		_, els := cardParts(t, payload)
		text := visible(els)
		for _, raw := range []string{"runtime_flow", "region_scope", "current_report_not_uploaded", "unexpected_internal_reason", "<at id=all>"} {
			if strings.Contains(text, raw) {
				t.Fatal("raw internal code or unsafe text displayed", raw)
			}
		}
		for _, want := range []string{"实际操作流程尚未验证", "适用地区尚未确认", "功能点尚未完成归类", "未来仍需验证的业务问题"} {
			if !strings.Contains(text, want) {
				t.Fatal("missing readable uncertainty", want)
			}
		}
		if strings.Count(text, "实际操作流程尚未验证") != 1 {
			t.Fatal("duplicate uncertainty")
		}
		if strings.Contains(text, "报告尚未上传") {
			t.Fatal("obsolete upload state displayed")
		}
	}
	after, _ := json.Marshal(r)
	if string(before) != string(after) {
		t.Fatal("rendering modified original facts")
	}
	r.ReportURL = ""
	r.Items[0].Unknowns = []string{"current_report_not_uploaded"}
	payload, _ := RenderDetail(r, r.Items[0])
	_, els := cardParts(t, payload)
	if !strings.Contains(visible(els), "报告上传状态尚未确认") {
		t.Fatal("unresolved upload state was hidden")
	}
	r.Items[0].Unknowns = nil
	payload, _ = RenderDetail(r, r.Items[0])
	_, els = cardParts(t, payload)
	if !strings.Contains(visible(els), "未提供待确认项") {
		t.Fatal("empty uncertainty must not invent a claim")
	}
}

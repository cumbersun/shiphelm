package competitormonitor

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestActivitySummaryUsesActivityTemplateAndChineseLabels(t *testing.T) {
	r, err := Decode(fixture(t, "activity-report.json"), testMonitor())
	if err != nil {
		t.Fatal(err)
	}
	var a Activity
	_ = json.Unmarshal(r.Items[0].Detail, &a)
	a.Surface, a.Type = "未知", "promotion"
	a.Signal = "【据报告·待核验】先报名再完成活动任务"
	r.Items[0].Detail, _ = json.Marshal(a)
	r.Items[0].Summary, r.Items[0].Confidence = a.Signal, "medium"
	routes := []Routing{{BusinessID: "business", BusinessName: "活动", Owners: []Owner{{Name: "Hankin", LarkUserID: "hankin-be"}}}}
	payload, err := RenderSummary(r, "delivery", r.Items, routes)
	if err != nil {
		t.Fatal(err)
	}
	title, els := cardParts(t, payload)
	text := visible(els)
	if title != "【活动监控】【example_exchange】- 未知 -> 未知  - 活动" {
		t.Fatal(title)
	}
	for _, expected := range []string{"摘要", "活动及产品动态", "产品面待确认", "【营销活动】", "待核验", "　中", "待确认内容", "<at id=hankin-be></at>"} {
		if !strings.Contains(text, expected) {
			t.Fatalf("missing %s: %s", expected, text)
		}
	}
	for _, wrong := range []string{"差异业务及模块", "promotion", "medium", "**未知**"} {
		if strings.Contains(text, wrong) {
			t.Fatalf("release/raw label leaked: %s", text)
		}
	}
	extra := els[len(els)-2]["extra"].(map[string]any)
	value := extra["value"].(map[string]any)
	if value["delivery_id"] != "delivery" || value["item_id"] != r.Items[0].ID || !strings.Contains(text, r.Items[0].Source.URL) {
		t.Fatal("activity source or detail action changed", payload)
	}
}

func TestActivityDetailFollowsActivityFieldOrderAndPreservesInference(t *testing.T) {
	r, err := Decode(fixture(t, "activity-report.json"), testMonitor())
	if err != nil {
		t.Fatal(err)
	}
	var a Activity
	_ = json.Unmarshal(r.Items[0].Detail, &a)
	a.Type, a.Claim = "promotion", "inference"
	a.Signal, a.Alternatives = "【推断·待确认】可能降低刷奖励收益", []string{"也可能用于资格核验"}
	r.Items[0].Detail, _ = json.Marshal(a)
	r.Items[0].Confidence = "medium"
	payload, err := RenderDetailForDelivery(r, r.Items[0], "summary-delivery", "https://codrive.example.com")
	if err != nil {
		t.Fatal(err)
	}
	title, els := cardParts(t, payload)
	text := visible(els)
	if title != "【活动详情】"+r.RunID {
		t.Fatal(title)
	}
	previous := -1
	for _, field := range []string{"产品面：", "活动类型：", "信息性质：", "页面事实：", "参与动作：", "参与门槛：", "奖励或权益：", "官方限制：", "策略信号：", "推断置信度：", "其他解释：", "待确认："} {
		n := strings.Index(text, field)
		if n <= previous {
			t.Fatalf("missing/out-of-order %s: %s", field, text)
		}
		previous = n
	}
	for _, expected := range []string{"产品面：Agent", "活动类型：营销活动", "信息性质：推断（待确认）", "推断置信度：中", "也可能用于资格核验", "进行调研", "创建需求单"} {
		if !strings.Contains(payload, expected) {
			t.Fatalf("missing %s: %s", expected, payload)
		}
	}
	if strings.Contains(text, "信息性质：inference") || strings.Contains(text, "活动类型：promotion") {
		t.Fatal("raw activity enums leaked", text)
	}
}

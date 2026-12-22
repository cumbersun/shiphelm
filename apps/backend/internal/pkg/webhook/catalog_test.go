package webhook

import (
	"strings"
	"testing"
)

// TestCatalogCoversEverySupportedEvent 守卫：36 种事件每一条都要有人话说法。
//
// 这是 A6 的兜底——页面上的"事件"列直接显示 label，缺一条就会露出机器名。
// 新增事件时这条测试会先红，逼着补文案，而不是等用户在群里看到 work_item.status_changed。
func TestCatalogCoversEverySupportedEvent(t *testing.T) {
	missing := make([]string, 0)
	for _, eventType := range SupportedEventTypes() {
		if _, ok := eventLabels[eventType]; !ok {
			missing = append(missing, eventType)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("这些事件还没有人话说法，请到 catalog.go 的 eventLabels 里补上：%s", strings.Join(missing, ", "))
	}
	// 反向：目录里不该出现 events.go 没有的事件（写错字会在这里暴露）。
	supported := map[string]struct{}{}
	for _, eventType := range SupportedEventTypes() {
		supported[eventType] = struct{}{}
	}
	for eventType := range eventLabels {
		if _, ok := supported[eventType]; !ok {
			t.Fatalf("eventLabels 里的 %q 不在 supportedEventTypes 中，多半是拼错了", eventType)
		}
	}
}

// TestCatalogEveryEventHasHint 守卫：每一条事件都要有"什么时候触发"的说明。
//
// 2026-09-16 之前 36 条里只有 10 条写了 Hint——当时只给"我觉得需要解释的"写了，
// 于是事件目录页上一半条目后面是空白，用户没法判断该不该订阅。
// 说明的唯一来源就是这张表（没有数据库配置），漏写就只能靠肉眼发现。这条测试替代肉眼。
func TestCatalogEveryEventHasHint(t *testing.T) {
	missing := make([]string, 0)
	for _, eventType := range SupportedEventTypes() {
		if strings.TrimSpace(eventLabels[eventType].Hint) == "" {
			missing = append(missing, eventType)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("这些事件缺「什么时候触发」的说明，请到 catalog.go 的 eventLabels 里补 Hint：%s", strings.Join(missing, ", "))
	}
}

// TestEventCatalogCarriesDomainAndAction 目录下发给前端的每一条都要带领域与动作。
//
// 页面的「事件目录」页签靠它们分组与筛选；缺了就会出现空白列，
// 而空白列没人会当成 bug 报上来，只会默默难用。
func TestEventCatalogCarriesDomainAndAction(t *testing.T) {
	catalog := EventCatalog()
	if len(catalog) != SupportedEventCount() {
		t.Fatalf("目录条数 %d 与事件总数 %d 不一致", len(catalog), SupportedEventCount())
	}
	for _, item := range catalog {
		if strings.TrimSpace(item.Label) == "" {
			t.Fatalf("%s 缺人话说法", item.Type)
		}
		if strings.TrimSpace(item.Domain) == "" || strings.TrimSpace(item.Action) == "" {
			t.Fatalf("%s 缺领域或动作：domain=%q action=%q", item.Type, item.Domain, item.Action)
		}
		// 领域与动作必须是翻译过的人话，不能把机器名原样透出去。
		if strings.Contains(item.Domain, "_") || strings.Contains(item.Action, ".") {
			t.Fatalf("%s 的领域/动作看起来还是机器名：%q / %q", item.Type, item.Domain, item.Action)
		}
	}
}

// TestNormalizeEventTypes 事件整理：去重、按目录顺序、拒绝不存在的事件、允许空集合。
func TestNormalizeEventTypes(t *testing.T) {
	got, err := NormalizeEventTypes([]string{"bug.updated", "bug.created", "bug.created", " "})
	if err != nil {
		t.Fatalf("整理失败：%v", err)
	}
	if strings.Join(got, ",") != "bug.created,bug.updated" {
		t.Fatalf("应去重并按目录顺序，实际 %v", got)
	}

	// 空集合是合法状态：建了 Webhook 但一个事件都没勾（D22）。
	empty, err := NormalizeEventTypes(nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("空集合应当合法，实际 %v err=%v", empty, err)
	}

	if _, err := NormalizeEventTypes([]string{"not.an_event"}); err == nil {
		t.Fatal("不存在的事件应当报错")
	}
}

func TestLabelForEventFallsBackToRawType(t *testing.T) {
	if got := LabelForEvent("something.unknown"); got != "something.unknown" {
		t.Fatalf("未知事件应原样返回，实际 %q", got)
	}
}

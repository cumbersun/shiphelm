package logic

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/webhook"
	"gateai_aicp/apps/backend/internal/repo"
)

// 动态区评论的信封长这样（2026-09-18 从 test 库 nexus_outbox 取的真实结构，已脱敏）：
// 宿主不在顶层，而在 payload.objectType / payload.objectId 里。
func activityCommentEnvelope(hostType, hostID string) json.RawMessage {
	return json.RawMessage(`{
		"object": {"id": "99a6638f-5399-49c3-bed7-c64f741e06f9", "type": "activity_comment"},
		"payload": {
			"id": "99a6638f-5399-49c3-bed7-c64f741e06f9",
			"itemType": "comment",
			"objectType": "` + hostType + `",
			"objectId": "` + hostID + `"
		}
	}`)
}

func TestRequirementTypeChangedIsPublishedByBackend(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "requirement_type_switch_api.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 2 {
			return true
		}
		method, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || method.Sel.Name != "publishRequirementWebhookEventByIDAfterCommitAsync" {
			return true
		}
		event, ok := call.Args[1].(*ast.Ident)
		if ok && event.Name == "requirementTypeChangedWebhookEvent" {
			found = true
		}
		return true
	})
	if !found {
		t.Fatal("backend type switch no longer publishes requirement type change")
	}
}

func activityRow(eventType string, payload json.RawMessage) repo.NexusOutboxRow {
	return repo.NexusOutboxRow{
		ID:            1,
		EventType:     eventType,
		AggregateType: "activity_comment",
		AggregateID:   "99a6638f-5399-49c3-bed7-c64f741e06f9",
		Payload:       payload,
	}
}

// 动态区事件要能归一成订阅目录里的说法，并且把对象换成评论所挂的宿主——
// 否则 lookupOwner 拿到 activity_comment 判不出归属，扇出直接 skip("no_object")。
func TestNormalizeActivityFanoutRowMapsHostToCatalogEvent(t *testing.T) {
	cases := []struct {
		name      string
		eventType string
		hostType  string
		hostID    string
		wantEvent string
	}{
		{"需求下的评论", "activity.comment.created", "requirement", "req-1", "requirement.comment_changed"},
		{"需求下的评论被编辑", "activity.comment.updated", "requirement", "req-1", "requirement.comment_changed"},
		{"需求下的评论被删除", "activity.comment.deleted", "requirement", "req-1", "requirement.comment_changed"},
		{"需求下的回复", "activity.reply.created", "requirement", "req-2", "requirement.comment_changed"},
		{"Bug 下的评论", "activity.comment.created", "bug", "bug-1", "bug.comment_changed"},
		{"Bug 下的回复", "activity.reply.created", "bug", "bug-1", "bug.comment_changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeActivityFanoutRow(activityRow(tc.eventType, activityCommentEnvelope(tc.hostType, tc.hostID)))
			if got.EventType != tc.wantEvent {
				t.Fatalf("事件类型 = %q，期望 %q", got.EventType, tc.wantEvent)
			}
			if got.ObjectType != tc.hostType || got.ObjectID != tc.hostID {
				t.Fatalf("对象 = %s/%s，期望 %s/%s", got.ObjectType, got.ObjectID, tc.hostType, tc.hostID)
			}
		})
	}
}

// 归一化还要落进信封本身：发出去的 JSON 里 eventType 必须是订阅目录里的名字，
// 且 links 要指向所属需求 / Bug，否则订阅者按 eventType 分流会全部落空，
// 信封里也只有一个裸的 comment uuid，认不出是哪条需求下的评论。
func TestNormalizeActivityFanoutRowRewritesEnvelope(t *testing.T) {
	row := normalizeActivityFanoutRow(activityRow("activity.comment.created", activityCommentEnvelope("bug", "bug-1")))

	var envelope map[string]any
	if err := json.Unmarshal(row.Payload, &envelope); err != nil {
		t.Fatalf("信封解析失败：%v", err)
	}
	if got := envelope["eventType"]; got != "bug.comment_changed" {
		t.Fatalf("信封 eventType = %v，期望 bug.comment_changed", got)
	}
	links, _ := envelope["links"].(map[string]any)
	bug, _ := links["bug"].(map[string]any)
	if bug == nil || bug["id"] != "bug-1" {
		t.Fatalf("links.bug = %v，期望指向 bug-1", links["bug"])
	}
	// payload 块要原样留着：订阅者可能在读评论正文。
	if _, ok := envelope["payload"].(map[string]any); !ok {
		t.Fatal("payload 块被改写没了")
	}
}

// 三种动作归一成同一个事件名后，动作本身要靠 payload.action 保住，
// 否则 change_lines 一律显示"新增"——删掉一条评论，订阅者收到的是"评论：新增"。
func TestNormalizeActivityFanoutRowKeepsActionForChangeLines(t *testing.T) {
	for _, tc := range []struct{ source, wantAction, wantLine string }{
		{"activity.comment.created", "created", "评论：新增"},
		{"activity.comment.updated", "updated", "评论：修改"},
		{"activity.comment.deleted", "deleted", "评论：删除"},
		{"activity.reply.created", "created", "评论：新增"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			row := normalizeActivityFanoutRow(activityRow(tc.source, activityCommentEnvelope("requirement", "req-1")))
			var envelope map[string]any
			if err := json.Unmarshal(row.Payload, &envelope); err != nil {
				t.Fatalf("信封解析失败：%v", err)
			}
			payload, _ := envelope["payload"].(map[string]any)
			if got := payload["action"]; got != tc.wantAction {
				t.Fatalf("payload.action = %v，期望 %q", got, tc.wantAction)
			}
			// 真正要保的是这个：文案得说对是增是删。
			lines := webhookAuxiliaryChangeLines(row.EventType, payload)
			if len(lines) != 1 || lines[0] != tc.wantLine {
				t.Fatalf("change_lines = %v，期望 [%q]", lines, tc.wantLine)
			}
		})
	}
}

// 事件源自己给了 action 就不覆盖。
func TestNormalizeActivityFanoutRowKeepsSourceAction(t *testing.T) {
	raw := json.RawMessage(`{"payload":{"objectType":"requirement","objectId":"req-1","action":"updated"}}`)
	row := normalizeActivityFanoutRow(activityRow("activity.comment.deleted", raw))
	var envelope map[string]any
	if err := json.Unmarshal(row.Payload, &envelope); err != nil {
		t.Fatalf("信封解析失败：%v", err)
	}
	payload, _ := envelope["payload"].(map[string]any)
	if got := payload["action"]; got != "updated" {
		t.Fatalf("事件源给的 action 被覆盖成 %v", got)
	}
}

// 信封里本来就有 links 时不能覆盖——那是事件源给的真值。
func TestNormalizeActivityFanoutRowKeepsExistingLinks(t *testing.T) {
	raw := json.RawMessage(`{
		"eventType": "activity.comment.created",
		"links": {"requirement": {"id": "from-source", "type": "requirement"}},
		"payload": {"objectType": "requirement", "objectId": "req-9"}
	}`)
	row := normalizeActivityFanoutRow(activityRow("activity.comment.created", raw))

	var envelope map[string]any
	if err := json.Unmarshal(row.Payload, &envelope); err != nil {
		t.Fatalf("信封解析失败：%v", err)
	}
	links, _ := envelope["links"].(map[string]any)
	req, _ := links["requirement"].(map[string]any)
	if req == nil || req["id"] != "from-source" {
		t.Fatalf("事件源给的 links 被覆盖了：%v", links["requirement"])
	}
}

// 宿主不是需求 / Bug，或者事件压根没带宿主时，必须原样返回。
// 归一化错了比不归一化更糟：会把别人的评论推给无关的订阅者。
func TestNormalizeActivityFanoutRowLeavesUnmappableRowsAlone(t *testing.T) {
	cases := []struct {
		name string
		row  repo.NexusOutboxRow
	}{
		{"task 宿主（目录里没有对应订阅项）", activityRow("activity.comment.created", activityCommentEnvelope("task", "task-1"))},
		{"project 宿主", activityRow("activity.topic.created", activityCommentEnvelope("project", "proj-1"))},
		{"宿主字段为空（旧的删除事件就是这样）", activityRow("activity.comment.deleted", activityCommentEnvelope("", ""))},
		{"宿主类型有但 id 为空", activityRow("activity.comment.created", activityCommentEnvelope("requirement", ""))},
		{"payload 不是合法 JSON", activityRow("activity.comment.created", json.RawMessage(`{`))},
		{"payload 为空", activityRow("activity.comment.created", nil)},
		{"根本不是动态区事件", activityRow("requirement.updated", activityCommentEnvelope("requirement", "req-1"))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := tc.row
			got := normalizeActivityFanoutRow(tc.row)
			if got.EventType != before.EventType || got.ObjectType != before.ObjectType || got.ObjectID != before.ObjectID {
				t.Fatalf("不该改写：得到 %s %s/%s，原本 %s %s/%s",
					got.EventType, got.ObjectType, got.ObjectID,
					before.EventType, before.ObjectType, before.ObjectID)
			}
		})
	}
}

// 订阅目录里的事件必须由 topology、归一化或 Backend 直接发布覆盖。
//
// 这条守卫是 2026-09-18 那个缺陷的直接产物：动态区评论在 9 月初从
// POST /api/comments 迁到了 POST /api/activity/comments，事件名随之从
// requirement.comment_changed 变成 activity.comment.*，而订阅目录没跟着改——
// 用户在页面上勾了"需求评论变更"，一条都收不到，前后持续了三周没人发现。
//
// 原来的 36 事件 harness 只验"给定一个事件能不能正确推出去"，
// 不验"这个事件名平台还发不发"，所以完全没拦住。补上这一条：
// 目录里能勾的必须有可验证的来源，否则说明事件名漂了。
func TestCatalogEventsExistInEventConsumerTopology(t *testing.T) {
	root := repoRootForTopology(t)
	dir := filepath.Join(root, "apps", "event-consumer", "etc", "resources")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Skipf("读不到 topology 资源目录（单仓之外跑测试时会这样）：%v", err)
	}

	// events: 块里的 "<key>: <a.b>"，以及 routes 下的 "event: <a.b>" 与
	// eventSelector.values 里的 "<key>: <a.b>"，都算 topology 会发的事件。
	eventLine := regexp.MustCompile(`(?m)^\s+(?:event:\s*|[A-Za-z_]+:\s*)([a-z_]+\.[a-z_]+(?:\.[a-z_]+)?)\s*$`)
	produced := map[string]struct{}{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yaml") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatalf("读 %s 失败：%v", entry.Name(), err)
		}
		for _, m := range eventLine.FindAllStringSubmatch(string(raw), -1) {
			produced[m[1]] = struct{}{}
		}
	}
	if len(produced) == 0 {
		t.Fatal("topology 里一个事件都没解析出来，说明这条守卫失效了，先修解析再说")
	}

	// 归一化能把动态区事件翻译过来的目录项，不要求 topology 里直接有同名事件。
	coveredByNormalization := map[string]struct{}{}
	for _, eventType := range activityHostEventTypes {
		coveredByNormalization[eventType] = struct{}{}
	}

	// This event is published directly by the backend type-switch path.
	backendProduced := map[string]struct{}{requirementTypeChangedWebhookEvent: {}}
	for _, event := range webhook.SupportedEventTypes() {
		if _, ok := backendProduced[event]; ok {
			continue
		}
		if _, ok := produced[event]; ok {
			continue
		}
		if _, ok := coveredByNormalization[event]; ok {
			continue
		}
		t.Errorf("订阅目录里的 %q 没有已知事件来源——"+
			"要么事件名漂了（像 2026-09 的评论那次），要么这一项根本不该出现在目录里", event)
	}
}

// repoRootForTopology 从当前包往上找到仓库根（含 apps 目录的那一层）。
func repoRootForTopology(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("取当前目录失败：%v", err)
	}
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "apps", "event-consumer")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Skip("没找到仓库根，跳过 topology 守卫")
	return ""
}

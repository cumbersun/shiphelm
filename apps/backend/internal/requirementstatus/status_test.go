package requirementstatus

import (
	"reflect"
	"strings"
	"testing"
)

func TestHistoricalValues(t *testing.T) {
	for old, want := range map[string]string{"需求设计": "设计中", "文档生成中": "设计中", "方案确认中": "设计中", "架构预研中": "开发中", "验证进行中": "测试中", "收益评估": "发布中", "收益评估中": "发布中", "线上回归": "发布中", "UI 验收": "测试中", "预发测试中": "预发测试中", "completed": "completed", "设计中snow": "设计中snow", "需求新建": "新建"} {
		if got := Normalize(old); got != want {
			t.Errorf("%s => %s want %s", old, got, want)
		}
	}
	if got := NormalizeValue([]any{"需求设计", "UI设计", "completed"}); !reflect.DeepEqual(got, []any{"设计中", "completed"}) {
		t.Fatal(got)
	}
	if !strings.Contains(SQL("n.status_text"), "ELSE n.status_text END") {
		t.Fatal("SQL must preserve unknown values and NULL")
	}
	if !strings.Contains(SQL("n.status_text"), "WHEN '需求新建' THEN '新建'") {
		t.Fatal("query view SQL must map historical new status")
	}
	if DisplayNodeTitle("需求新建") != "新建" || DisplayNodeTitle("UI设计") != "UI设计" {
		t.Fatal("only the historical first node title should change")
	}
	if got := FilterJSON(`{"field":"current_visible_node","value":["需求新建"],"dicts":{"需求新建":"需求新建"}}`); !strings.Contains(got, `"新建"`) || strings.Contains(got, "需求新建") {
		t.Fatalf("saved view status was not normalized: %s", got)
	}
	if got := FilterJSON(`{"field":"current_visible_node","value":["预发测试中"],"dicts":{"预发测试中":"预发测试中"}}`); !strings.Contains(got, `"预发测试中"`) {
		t.Fatalf("pre-release status must survive saved-view normalization: %s", got)
	}
}
func TestFilterOnlyChangesStatusAndKeepsStructure(t *testing.T) {
	raw := `{"logic":"AND","children":[{"field":"current_visible_node","operator":"in","value":["需求设计","UI设计"],"dicts":{"需求设计":"需求设计","UI设计":"UI设计"}},{"field":"title","value":"需求设计"}]}`
	got := FilterJSON(raw)
	if strings.Contains(got, `"UI设计"`) || !strings.Contains(got, `"field":"title","value":"需求设计"`) {
		t.Fatal(got)
	}
}

// 有效节点投影必须和 Go 侧可见性内核共用「节点自身角色 ∪ default_task_rules 角色」口径，
// 否则仅靠任务规则角色带出的节点（说明里未启用）会被判成不可见，需求状态定位不到它、
// 只能回退成节点标题/进行中。
func TestEffectiveNodeSQLIncludesRuleRoleVisibility(t *testing.T) {
	sql := EffectiveNodeSQL("r")
	if !strings.Contains(sql, "jsonb_typeof(status_node.default_task_rules)") {
		t.Fatal("default_task_rules must be parsed defensively (NULL / non-array)")
	}
	if !strings.Contains(sql, "task_rule.rule_json ->> 'roleId'") {
		t.Fatal("effective node projection must read default_task_rules[].roleId")
	}
	if !strings.Contains(sql, "rule_enabled_role") {
		t.Fatal("rule roles must be intersected with lifecycle.enabledRoleKeys")
	}
	if !strings.Contains(sql, "status_role.role_key") {
		t.Fatal("own-role visibility must be preserved")
	}
	if !strings.Contains(sql, "status_node.skip_task_generation") {
		t.Fatal("skip_task_generation nodes must always stay visible, same as ShouldShowFlowCardByRoleKeys")
	}
	if strings.Count(sql, "(") != strings.Count(sql, ")") {
		t.Fatalf("unbalanced parentheses: %s", sql)
	}
}

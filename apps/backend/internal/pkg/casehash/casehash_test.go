package casehash

import "testing"

func base() Content {
	return Content{
		Title:        "登录后打开闪兑页",
		Precondition: "已登录",
		Steps: []Step{
			{Step: "打开 /zh/convert", Expected: "首屏加载完成"},
			{Step: "读取主标题", Expected: "首行等于 GT闪兑"},
		},
		TestObject: "UI",
		TestType:   "正常流程",
		CustomFields: map[string]any{
			"用例来源": "PRD方向性",
		},
	}
}

func TestHashDeterministic(t *testing.T) {
	a, b := HashV1(base()), HashV1(base())
	if a != b {
		t.Fatalf("same content must hash equal: %s vs %s", a, b)
	}
	if len(a) != 64 {
		t.Fatalf("expect sha256 hex, got %q", a)
	}
}

func TestStepOrderMatters(t *testing.T) {
	c := base()
	c.Steps[0], c.Steps[1] = c.Steps[1], c.Steps[0]
	if HashV1(c) == HashV1(base()) {
		t.Fatal("step reorder must change hash (§5.4: 步骤重排即变更)")
	}
}

func TestStepTextMatters(t *testing.T) {
	c := base()
	c.Steps[1].Expected = "首行等于 Gate 闪兑"
	if HashV1(c) == HashV1(base()) {
		t.Fatal("expected-text change must change hash")
	}
}

func TestCustomFieldEmptyEqualsAbsent(t *testing.T) {
	withEmpty := base()
	withEmpty.CustomFields = map[string]any{"用例来源": "PRD方向性", "关联功能点": "", "备注": nil}
	if HashV1(withEmpty) != HashV1(base()) {
		t.Fatal("empty-string / nil custom fields must be dropped (缺键、null、空串等价)")
	}
}

func TestCustomFieldValueMatters(t *testing.T) {
	c := base()
	c.CustomFields = map[string]any{"用例来源": "用户口头确认"}
	if HashV1(c) == HashV1(base()) {
		t.Fatal("custom field value change must change hash")
	}
}

func TestCustomFieldKeyOrderIrrelevant(t *testing.T) {
	c := base()
	c.CustomFields = map[string]any{"b": "2", "a": "1"}
	d := base()
	d.CustomFields = map[string]any{"a": "1", "b": "2"}
	if HashV1(c) != HashV1(d) {
		t.Fatal("map key order must not affect hash (规范 JSON 固定键序)")
	}
}

func TestNoDelimiterCollision(t *testing.T) {
	// 结构化序列化必须消除串联碰撞：("ab","c") 与 ("a","bc") 不同
	c := base()
	c.Steps = []Step{{Step: "ab", Expected: "c"}}
	d := base()
	d.Steps = []Step{{Step: "a", Expected: "bc"}}
	if HashV1(c) == HashV1(d) {
		t.Fatal("concatenation collision must be impossible under canonical JSON")
	}
}

func TestVersionConstant(t *testing.T) {
	if Version != 1 {
		t.Fatalf("CaseContentHash version expected 1, got %d", Version)
	}
}

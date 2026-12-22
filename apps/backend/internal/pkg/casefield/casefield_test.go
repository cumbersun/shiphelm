package casefield

import "testing"

func defs() []Def {
	return []Def{
		{Key: "用例来源", Type: TypeSelect, Required: true, Options: []string{"PRD方向性", "用户口头确认"}},
		{Key: "关联功能点", Type: TypeText},
		{Key: "覆盖维度", Type: TypeText, Required: true},
		{Key: "旧字段", Type: TypeText, Disabled: true},
		{Key: "计划日期", Type: TypeDate},
	}
}

func ok(t *testing.T, vs []Violation) {
	t.Helper()
	if len(vs) != 0 {
		t.Fatalf("expected valid, got %+v", vs)
	}
}

func TestActiveValid(t *testing.T) {
	ok(t, Validate(defs(), map[string]string{"用例来源": "PRD方向性", "覆盖维度": "正常流程"}, nil, LifecycleActive))
}

func TestActiveMissingRequired(t *testing.T) {
	vs := Validate(defs(), map[string]string{"用例来源": "PRD方向性"}, nil, LifecycleActive)
	if len(vs) != 1 || vs[0].Key != "覆盖维度" || vs[0].Code != CodeRequired {
		t.Fatalf("expected required violation on 覆盖维度, got %+v", vs)
	}
}

func TestDraftRelaxesRequired(t *testing.T) {
	// DRAFT 放宽必填（§5.1），仅校验类型。
	ok(t, Validate(defs(), map[string]string{}, nil, LifecycleDraft))
}

func TestDraftStillChecksType(t *testing.T) {
	vs := Validate(defs(), map[string]string{"用例来源": "不在枚举里"}, nil, LifecycleDraft)
	if len(vs) != 1 || vs[0].Code != CodeInvalidOption {
		t.Fatalf("draft must still type-check, got %+v", vs)
	}
}

func TestSelectOption(t *testing.T) {
	vs := Validate(defs(), map[string]string{"用例来源": "瞎填", "覆盖维度": "x"}, nil, LifecycleActive)
	if len(vs) != 1 || vs[0].Key != "用例来源" || vs[0].Code != CodeInvalidOption {
		t.Fatalf("got %+v", vs)
	}
	if len(vs[0].ValidValues) == 0 {
		t.Fatal("invalid-option violation must carry valid_values for agent self-repair (§19-13)")
	}
}

func TestDateFormat(t *testing.T) {
	bad := Validate(defs(), map[string]string{"用例来源": "PRD方向性", "覆盖维度": "x", "计划日期": "明天"}, nil, LifecycleActive)
	if len(bad) != 1 || bad[0].Code != CodeInvalidDate {
		t.Fatalf("got %+v", bad)
	}
	ok(t, Validate(defs(), map[string]string{"用例来源": "PRD方向性", "覆盖维度": "x", "计划日期": "2026-10-21"}, nil, LifecycleActive))
}

func TestDisabledKeyUnchangedPasses(t *testing.T) {
	// 停用键旧值原样保留（相对 base 未变）→ 放行（#85）。
	base := map[string]string{"旧字段": "历史值"}
	ok(t, Validate(defs(), map[string]string{"用例来源": "PRD方向性", "覆盖维度": "x", "旧字段": "历史值"}, base, LifecycleActive))
}

func TestDisabledKeyChangedRejected(t *testing.T) {
	base := map[string]string{"旧字段": "历史值"}
	vs := Validate(defs(), map[string]string{"用例来源": "PRD方向性", "覆盖维度": "x", "旧字段": "改了"}, base, LifecycleActive)
	if len(vs) != 1 || vs[0].Code != CodeDisabledField {
		t.Fatalf("disabled-key change must be rejected, got %+v", vs)
	}
}

func TestDisabledKeyNewWriteRejected(t *testing.T) {
	vs := Validate(defs(), map[string]string{"用例来源": "PRD方向性", "覆盖维度": "x", "旧字段": "新写入"}, nil, LifecycleActive)
	if len(vs) != 1 || vs[0].Code != CodeDisabledField {
		t.Fatalf("disabled-key new write must be rejected, got %+v", vs)
	}
}

func TestUnknownKeyPassesThrough(t *testing.T) {
	// 未在字典中的键原样保留（导入历史属性，§3.4 归一规则未命中入 custom_fields）。
	ok(t, Validate(defs(), map[string]string{"用例来源": "PRD方向性", "覆盖维度": "x", "历史自定义": "任意"}, nil, LifecycleActive))
}

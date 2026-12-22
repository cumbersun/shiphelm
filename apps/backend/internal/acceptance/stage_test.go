package acceptance

import "testing"

func TestStageForTitle(t *testing.T) {
	for title, expected := range map[string]Stage{
		"PD验收":   StageTest,
		"PD预发验收": StagePreRelease,
		"PD线上验收": StageProduction,
	} {
		if got, ok := StageForTitle(title); !ok || got != expected {
			t.Fatalf("StageForTitle(%q) = %q, %v; want %q, true", title, got, ok, expected)
		}
	}
	if _, ok := StageForTitle("其他任务"); ok {
		t.Fatal("unrelated task must not be an acceptance task")
	}
}

func TestStageForNodeTitle(t *testing.T) {
	for title, expected := range map[string]Stage{
		"测试验证": StageTest,
		"预发验证": StagePreRelease,
		"生产发布": StageProduction,
	} {
		if got, ok := StageForNodeTitle(title); !ok || got != expected {
			t.Fatalf("StageForNodeTitle(%q) = %q, %v; want %q, true", title, got, ok, expected)
		}
	}
	if _, ok := StageForNodeTitle("自定义流程节点"); ok {
		t.Fatal("unrelated node must not be an acceptance node")
	}
}

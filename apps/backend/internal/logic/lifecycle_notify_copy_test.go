package logic

import "testing"

func TestNotifyCheatsheetLine(t *testing.T) {
	t.Parallel()
	if got := notifyCheatsheetLine("REQ-1", "TASK-2"); got != "📋 编号速查：REQ-1 ｜ TASK-2" {
		t.Fatalf("got %q", got)
	}
	if notifyCheatsheetLine("", "") != "" {
		t.Fatal("expected empty")
	}
}

func TestFormatLifecycleCardPatchActionLine(t *testing.T) {
	t.Parallel()
	got := formatLifecycleCardPatchActionLine("卡片C", "⏳ 待开始", "✅ 已完成")
	want := "1) 更新对象：本需求下的协作卡片「卡片C」\n2) 本次变更：流程/阶段状态 ⏳ 待开始 → ✅ 已完成"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	same := formatLifecycleCardPatchActionLine("卡片C", "✅ 已完成", "✅ 已完成")
	if wantSame := "1) 更新对象：本需求下的协作卡片「卡片C」\n2) 本次变更：流程/阶段状态未变（仍为 ✅ 已完成）"; same != wantSame {
		t.Fatalf("same status: got %q want %q", same, wantSame)
	}
}

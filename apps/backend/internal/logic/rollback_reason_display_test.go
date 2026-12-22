package logic

import "testing"

func TestFormatRollbackReasonDisplay(t *testing.T) {
	t.Run("requirement change with detail", func(t *testing.T) {
		got := formatRollbackReasonDisplay("REQUIREMENT_CHANGE", "测试未通过需返工")
		if got != "需求变更：测试未通过需返工" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("mistake without detail", func(t *testing.T) {
		got := formatRollbackReasonDisplay("MISTAKE", "")
		if got != "误操作" {
			t.Fatalf("got %q", got)
		}
	})
	t.Run("other with detail only", func(t *testing.T) {
		got := formatRollbackReasonDisplay("OTHER", "补充说明")
		if got != "其他：补充说明" {
			t.Fatalf("got %q", got)
		}
	})
}

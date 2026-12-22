package larkabee

import (
	"errors"
	"testing"
)

func TestDisposableRunBudgetBoundsNewWorkNotSnapshotReplay(t *testing.T) {
	b := newRunBudgetGuard(RunBudget{MaxModelCalls: 2, MaxToolCalls: 2, MaxReportedTokens: 100})
	first := map[string]any{"id": "a", "type": "ai", "tool_calls": []any{map[string]any{"id": "t1"}}, "usage_metadata": map[string]any{"total_tokens": float64(40)}}
	for i := 0; i < 10; i++ {
		if err := b([]map[string]any{first}); err != nil {
			t.Fatal(err)
		}
	}
	second := map[string]any{"id": "b", "type": "ai", "usage_metadata": map[string]any{"total_tokens": float64(40)}}
	if err := b([]map[string]any{first, second}); err != nil {
		t.Fatal(err)
	}
	third := map[string]any{"id": "c", "type": "ai", "content": "again"}
	if err := b([]map[string]any{first, second, third}); !errors.Is(err, ErrRunBudgetExceeded) {
		t.Fatalf("loop accepted: %v", err)
	}
	if err := newRunBudgetGuard(RunBudget{MaxModelCalls: 2})([]map[string]any{third}); err != nil {
		t.Fatal("independent run blocked", err)
	}
}
func TestDisposableRunBudgetTokensAndTools(t *testing.T) {
	for _, budget := range []RunBudget{{MaxReportedTokens: 50}, {MaxToolCalls: 1}} {
		g := newRunBudgetGuard(budget)
		msg := map[string]any{"id": "a", "type": "ai", "tool_calls": []any{map[string]any{"id": "1"}, map[string]any{"id": "2"}}, "usage_metadata": map[string]any{"total_tokens": float64(51)}}
		if err := g([]map[string]any{msg}); !errors.Is(err, ErrRunBudgetExceeded) {
			t.Fatalf("budget ignored: %+v %v", budget, err)
		}
	}
}

package larkabee

import (
	"encoding/json"
	"errors"
	"fmt"
)

var ErrRunBudgetExceeded = errors.New("disposable agent run budget exceeded")

// RunBudget bounds observed work in a disposable, read-only run. Usage is
// reported after a model response, so this is not a pre-charge billing limit.
// Zero disables a dimension; interactive conversations do not opt in.
type RunBudget struct {
	MaxModelCalls     int
	MaxToolCalls      int
	MaxReportedTokens int
}

func newRunBudgetGuard(b RunBudget) func([]map[string]any) error {
	type usage struct{ tools, tokens int }
	seen := map[string]usage{}
	return func(messages []map[string]any) error {
		for i, m := range messages {
			if m["type"] != "ai" && m["role"] != "assistant" {
				continue
			}
			id, _ := m["id"].(string)
			// Values snapshots retain message order even when an upstream omits IDs.
			if id == "" {
				id = fmt.Sprintf("position:%d", i)
			}
			v := seen[id]
			if calls, ok := m["tool_calls"].([]any); ok && len(calls) > v.tools {
				v.tools = len(calls)
			}
			if meta, ok := m["usage_metadata"].(map[string]any); ok {
				n := budgetNumber(meta["total_tokens"])
				if n == 0 {
					n = budgetNumber(meta["input_tokens"]) + budgetNumber(meta["output_tokens"])
				}
				if n > v.tokens {
					v.tokens = n
				}
			}
			seen[id] = v
		}
		tools, tokens := 0, 0
		for _, v := range seen {
			tools += v.tools
			tokens += v.tokens
		}
		if b.MaxModelCalls > 0 && len(seen) > b.MaxModelCalls {
			return fmt.Errorf("%w: model calls", ErrRunBudgetExceeded)
		}
		if b.MaxToolCalls > 0 && tools > b.MaxToolCalls {
			return fmt.Errorf("%w: tool calls", ErrRunBudgetExceeded)
		}
		if b.MaxReportedTokens > 0 && tokens > b.MaxReportedTokens {
			return fmt.Errorf("%w: reported tokens", ErrRunBudgetExceeded)
		}
		return nil
	}
}
func budgetNumber(v any) int {
	switch n := v.(type) {
	case float64:
		if n > 0 {
			return int(n)
		}
	case int:
		if n > 0 {
			return n
		}
	case json.Number:
		x, _ := n.Int64()
		if x > 0 {
			return int(x)
		}
	}
	return 0
}

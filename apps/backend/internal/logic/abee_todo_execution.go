package logic

import (
	"fmt"
	"strings"
)

// Execution readiness is interpreted by two independent agents. Backend checks
// the declaration and source grounding; it does not infer meaning from words.
func validateAbeeTodoExecution(p *AbeeTodoExecutionParameters, decision string, parts []string) error {
	if p == nil {
		return nil
	} // Historical receipts use the legacy guard.
	if (p.Status != "ready" && p.Status != "waiting") || strings.TrimSpace(p.Quote) == "" {
		return fmt.Errorf("invalid execution declaration")
	}
	if decision == "create" && p.Status != "ready" {
		return fmt.Errorf("waiting execution cannot create")
	}
	for _, part := range parts {
		if strings.Contains(part, p.Quote) {
			return nil
		}
	}
	return fmt.Errorf("execution quote is absent from source")
}

// Both quotes must already have passed validation against the same source.
func sameAbeeTodoExecution(a, b *AbeeTodoExecutionParameters) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Status == b.Status && abeeTodoDeadlineScopeMatchesQuote(a.Quote, b.Quote)
}

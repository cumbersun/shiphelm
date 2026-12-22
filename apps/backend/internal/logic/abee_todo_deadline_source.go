package logic

import (
	"fmt"
	"time"
)

// A correction is a separately witnessed source, not a replacement for the
// original assignment or permission to mutate an existing remote Task.
func abeeTodoDeadlineEvidence(e AbeeTodoEvidence, c AbeeTodoExtractCandidate) ([]string, string) {
	if c.DeadlineResource != nil {
		return []string{c.DeadlineResource.Quote}, c.DeadlineResource.Quote
	}
	if c.DeadlineSource != nil {
		return []string{c.DeadlineSource.Quote}, c.DeadlineSource.Quote
	}
	return e.parts[c.SourceHandle], c.EvidenceQuote
}

func sameAbeeTodoDeadlineSource(a, b *AbeeTodoSupplement) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func validateAbeeTodoDeadlineSource(e AbeeTodoEvidence, c AbeeTodoExtractCandidate) error {
	if c.DeadlineSource == nil {
		return nil
	}
	if c.Deadline == nil || c.Deadline.Status != "resolved" || c.Decision != "create" || c.DeadlineScopeQuote != "" {
		return fmt.Errorf("deadline correction requires an explicit resolved deadline without a competing scope")
	}
	found := false
	for _, s := range c.Supplements {
		found = found || s == *c.DeadlineSource
	}
	if !found {
		return fmt.Errorf("deadline correction must retain its exact supplementary source")
	}
	if err := validateAbeeTodoSupplements(e, c); err != nil {
		return err
	}
	var original, correction AbeeTodoEvidenceSource
	for _, s := range e.Sources {
		if s.Handle == c.SourceHandle {
			original = s
		}
		if s.Handle == c.DeadlineSource.SourceHandle {
			correction = s
		}
	}
	start, e1 := time.Parse(time.RFC3339, e.WindowStart)
	end, e2 := time.Parse(time.RFC3339, e.WindowEnd)
	first, e3 := time.Parse(time.RFC3339, original.CreatedAt)
	last, e4 := time.Parse(time.RFC3339, correction.CreatedAt)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || !last.After(first) || first.Before(start) || !first.Before(end) || last.Before(start) || !last.Before(end) {
		return fmt.Errorf("deadline correction requires ordered original sources in the same collection window")
	}
	for _, receipt := range e.priorSubmittedActions {
		if receipt.SourceMessageID == c.SourceHandle {
			return fmt.Errorf("deadline correction cannot reinterpret an already submitted assignment")
		}
	}
	return nil
}

package logic

import (
	"fmt"
	"strings"
)

// Supplements retain authored details on a newly reviewed item. They never
// authorize rewriting an already-created Task, changing owners, or completing it.
type AbeeTodoSupplement struct {
	SourceHandle string `json:"source_handle"`
	Quote        string `json:"quote"`
}

func sameAbeeTodoSupplements(a, b []AbeeTodoSupplement) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func validateAbeeTodoSupplements(e AbeeTodoEvidence, c AbeeTodoExtractCandidate) error {
	if len(c.Supplements) == 0 {
		return nil
	}
	if len(c.Supplements) > 20 || c.Decision != "create" {
		return fmt.Errorf("invalid supplementary instruction count or decision")
	}
	sources := map[string]AbeeTodoEvidenceSource{}
	for _, s := range e.Sources {
		sources[s.Handle] = s
	}
	seen := map[string]bool{}
	for _, v := range c.Supplements {
		s, ok := sources[v.SourceHandle]
		if !ok || v.SourceHandle == c.SourceHandle || seen[v.SourceHandle] || s.UpperMessageID != "" || s.FromOtherChat || e.UnavailableSources[v.SourceHandle] != "" || strings.TrimSpace(v.Quote) == "" {
			return fmt.Errorf("supplement requires a distinct available primary source")
		}
		for _, id := range e.ReadOnlySourceHandles {
			if id == v.SourceHandle {
				return fmt.Errorf("read-only source cannot supplement an action")
			}
		}
		allowed := s.SenderOpenID != "" && s.SenderOpenID == c.SourceSenderOpenID
		allowed = allowed || (s.SenderOpenID != "" && s.SenderOpenID == c.AssigneeOpenID)
		for _, id := range c.AssigneeOpenIDs {
			allowed = allowed || (id != "" && id == s.SenderOpenID)
		}
		if !allowed {
			return fmt.Errorf("supplement author is neither original assigner nor verified owner")
		}
		grounded := false
		for _, part := range e.parts[v.SourceHandle] {
			grounded = grounded || strings.Contains(part, v.Quote)
		}
		if !grounded {
			return fmt.Errorf("supplement quote is absent from its own source")
		}
		seen[v.SourceHandle] = true
	}
	return nil
}

package logic

import (
	"fmt"
	"regexp"
	"strings"
)

// Assigned handoffs may be tracked before execution is unblocked. Optional or
// approval-contingent work retains the existing pre-creation condition gate.
var abeeTodoOptionalHandoff = regexp.MustCompile(`如果|假如|是否|再决定|看情况|暂不|先不|审批通过|审批后|获得批准|若`)

func abeeTodoHandoffConditionParts(e AbeeTodoEvidence, c AbeeTodoExtractCandidate, r AbeeTodoReview, parts []string) ([]string, error) {
	if c.DependencyQuote == "" {
		return parts, nil
	}
	quotesRelated := strings.Contains(c.EvidenceQuote, c.DependencyQuote) || strings.Contains(c.DependencyQuote, c.EvidenceQuote)
	if !c.reviewedDependency || c.ConditionText != "" || abeeTodoOptionalHandoff.MatchString(c.DependencyQuote) || !quotesRelated {
		return nil, fmt.Errorf("Abee TODO handoff requires a reviewed assigned sequence, not contingent work")
	}
	owners := map[string]bool{}
	for _, v := range r.Accepted {
		owner := v.AssigneeOpenID
		if v.AssigneeKind == "absent" {
			owner = v.SourceSenderOpenID
		}
		if v.SourceHandle == c.SourceHandle && v.DependencyQuote == c.DependencyQuote && v.reviewedDependency && v.ConditionText == "" && owner != "" {
			owners[owner] = true
			for _, id := range v.AssigneeOpenIDs {
				owners[id] = true
			}
		}
	}
	version := ""
	for _, s := range e.Sources {
		if s.Handle == c.SourceHandle {
			version = s.Version
		}
	}
	for _, v := range e.priorSubmittedActions {
		if v.SourceMessageID == c.SourceHandle && v.SourceVersion == version && v.AssigneeOpenID != "" && (v.LocalStatus == "PENDING" || v.LocalStatus == "PRECHECKING" || v.LocalStatus == "CREATED" || v.LocalStatus == "COMPLETED") {
			owners[v.AssigneeOpenID] = true
			for _, id := range v.AssigneeOpenIDs {
				owners[id] = true
			}
		}
	}
	if len(owners) < 2 {
		return nil, fmt.Errorf("Abee TODO handoff must witness both assigned owners")
	}
	out := make([]string, len(parts))
	found := false
	for i, p := range parts {
		out[i] = strings.ReplaceAll(p, c.DependencyQuote, "")
		found = found || strings.Contains(p, c.DependencyQuote)
	}
	if !found {
		return nil, fmt.Errorf("Abee TODO handoff quote is absent from source")
	}
	return out, nil
}

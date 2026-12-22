package logic

import (
	"encoding/hex"
	"fmt"
	"strings"
)

// Image text is an untrusted model transcription until an independent reviewer
// confirms the exact frozen image, action excerpt and normalized deadline.
// It never becomes message text or an identity source.
type AbeeTodoDeadlineResource struct {
	ResourceHandle string `json:"resource_handle"`
	SHA256         string `json:"sha256"`
	Quote          string `json:"quote"`
}

func validateAbeeTodoDeadlineResource(e AbeeTodoEvidence, c AbeeTodoExtractCandidate) error {
	ref := c.DeadlineResource
	if ref == nil {
		return nil
	}
	if c.DeadlineSource != nil || c.DeadlineScopeQuote != "" || c.Deadline == nil || c.Deadline.Status != "resolved" || c.Decision != "create" {
		return fmt.Errorf("image deadline requires a resolved deadline without competing text correction or scope")
	}
	digest, err := hex.DecodeString(ref.SHA256)
	if err != nil || len(digest) != 32 || strings.TrimSpace(ref.Quote) == "" || len([]rune(ref.Quote)) > 2000 || !strings.Contains(ref.Quote, c.Deadline.Quote) {
		return fmt.Errorf("invalid image deadline evidence")
	}
	for _, r := range e.Resources {
		if r.Handle != ref.ResourceHandle {
			continue
		}
		if r.ResourceType != "image" || r.SHA256 != ref.SHA256 || r.SourceMessageID != c.SourceHandle {
			return fmt.Errorf("image deadline does not match its primary source resource")
		}
		for _, s := range e.Sources {
			if s.Handle == c.SourceHandle && s.Version != "" && s.Version == r.SourceVersion {
				return nil
			}
		}
		return fmt.Errorf("image deadline source version changed")
	}
	return fmt.Errorf("image deadline resource is absent")
}

func sameAbeeTodoDeadlineResource(a, b *AbeeTodoDeadlineResource) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func abeeTodoResourceHasStatus(rows []AbeeTodoResourceCoverage, handle, status string) bool {
	for _, r := range rows {
		if r.ResourceHandle == handle {
			return r.Status == status
		}
	}
	return false
}

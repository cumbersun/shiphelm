package logic

import (
	"context"
	"fmt"
	"gateai_aicp/apps/backend/internal/repo"
	"slices"
	"strings"
)

// These are references already frozen from this exact source, not identities
// inferred from a display name or another message. Keep the same allowlist in
// the final output scope and bounded contract-repair diagnostic.
func abeeTodoSourceMentionKeys(evidence AbeeTodoEvidence, source string) []string {
	keys := make([]string, 0, len(evidence.mentions[source]))
	for key := range evidence.mentions[source] {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

const abeeTodoSourceAuthorRef = "source_author"

// The author is resolved from the candidate's own frozen primary source only.
// Never manufacture a mention or accept an account ID supplied by the model.
func abeeTodoSourceAuthorID(evidence AbeeTodoEvidence, handle string) string {
	for _, source := range evidence.Sources {
		if source.Handle == handle && source.SenderType != "app" &&
			strings.HasPrefix(source.SenderOpenID, "ou_") && strings.TrimSpace(source.SenderOpenID) == source.SenderOpenID &&
			source.SenderOpenID != evidence.BotOpenID {
			return source.SenderOpenID
		}
	}
	return ""
}

// Explicit shared-author references and source-local mentions still require
// independent semantic review; cc participants are never implicitly included.
func abeeTodoCandidateOwners(evidence AbeeTodoEvidence, c AbeeTodoExtractCandidate) ([]string, error) {
	refs := c.AssigneeRefs
	if len(refs) == 0 {
		refs = []string{c.AssigneeRef}
	} else if c.AssigneeRef != "" {
		return nil, fmt.Errorf("contradictory assignee representations")
	}
	ids := make([]string, 0, len(refs))
	seen := map[string]bool{}
	for _, ref := range refs {
		id := evidence.mentions[c.SourceHandle][ref]
		if ref == abeeTodoSourceAuthorRef {
			if len(c.AssigneeRefs) < 2 || id != "" {
				return nil, fmt.Errorf("source_author requires a shared-owner array without mention collision")
			}
			id = abeeTodoSourceAuthorID(evidence, c.SourceHandle)
		}
		if ref == "" || id == "" || !strings.HasPrefix(id, "ou_") || strings.TrimSpace(id) != id || seen[ref] {
			return nil, fmt.Errorf("assignee is not a unique source mention")
		}
		if evidence.BotOpenID != "" && id == evidence.BotOpenID {
			return nil, fmt.Errorf("application mention cannot be a Task owner")
		}
		seen[ref] = true
		ids = append(ids, id)
	}
	slices.Sort(ids)
	ids = slices.Compact(ids)
	if seen[abeeTodoSourceAuthorRef] && len(ids) < 2 {
		return nil, fmt.Errorf("source_author requires another distinct shared owner")
	}
	return ids, nil
}
func abeeTodoSameRefs(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// A shared Task must not silently drop a departed or unresolved co-owner.
func requireAbeeTodoSharedMembers(ctx context.Context, reader any, item repo.AbeeTodoItem) error {
	owners := item.OwnerIDs()
	if len(owners) == 0 {
		return fmt.Errorf("invalid frozen owners")
	}
	if len(owners) == 1 {
		return nil
	}
	members, ok := reader.(interface {
		ListChatMemberOpenIDs(context.Context, string) ([]string, error)
	})
	if !ok {
		return fmt.Errorf("shared owner membership reader unavailable")
	}
	ids, err := members.ListChatMemberOpenIDs(ctx, item.ChatID)
	if err != nil {
		return fmt.Errorf("shared owner membership unavailable: %w", err)
	}
	for _, owner := range owners {
		if !slices.Contains(ids, owner) {
			return fmt.Errorf("shared owner is no longer a group member")
		}
	}
	return nil
}

package logic

import (
	"sort"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestContextV1BrowseSnapshotHashDetectsOrderingInputChanges(t *testing.T) {
	candidates := []contextV1BrowseCandidate{
		contextV1NewBrowseCandidate(types.ContextV1BrowseItem{ObjectType: "document", ObjectID: "document:2", Title: "Second", PathText: "Root > Second"}),
		contextV1NewBrowseCandidate(types.ContextV1BrowseItem{ObjectType: "document", ObjectID: "document:1", Title: "First", PathText: "Root > First"}),
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].sortKey < candidates[j].sortKey })
	before := contextV1BrowseSnapshotHash(candidates)
	if before == "" {
		t.Fatal("snapshot hash must not be empty")
	}

	candidates[0] = contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
		ObjectType: "document", ObjectID: candidates[0].item.ObjectID, Title: "Renamed", PathText: "Root > Renamed",
	})
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].sortKey < candidates[j].sortKey })
	if after := contextV1BrowseSnapshotHash(candidates); after == before {
		t.Fatalf("renamed candidate did not change snapshot hash: %q", after)
	}
}

func TestContextV1BrowseSnapshotHashDetectsMetadataChanges(t *testing.T) {
	candidates := []contextV1BrowseCandidate{
		contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
			ObjectType: "document", ObjectID: "document:1", Title: "First",
			PathText: "Root > First", Status: "ACTIVE", Format: "MARKDOWN",
			UpdatedAt: "2026-08-11T08:00:00Z",
		}),
	}
	before := contextV1BrowseSnapshotHash(candidates)
	candidates[0].item.Status = "ARCHIVED"
	if after := contextV1BrowseSnapshotHash(candidates); after == before {
		t.Fatalf("metadata-only change did not change snapshot hash: %q", after)
	}
}

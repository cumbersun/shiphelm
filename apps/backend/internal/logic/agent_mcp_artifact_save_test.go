package logic

import (
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"testing"
)

func TestV2ArtifactVersionBindsContentAndStorageIdentity(t *testing.T) {
	first := repo.ArtifactRecord{ID: "a", StorageObjectID: "s1", ChecksumSHA256: "one", UpdatedAt: 1, Title: "title", ArtifactType: "FINAL"}
	version := agentArtifactVersion(first)
	changed := first
	changed.StorageObjectID = "s2"
	if agentArtifactVersion(changed) == version {
		t.Fatal("storage replacement not detected")
	}
	changed = first
	changed.ChecksumSHA256 = "two"
	if agentArtifactVersion(changed) == version {
		t.Fatal("same-second content edit not detected")
	}
}

func TestV2WorkbenchCursorBindsServerDay(t *testing.T) {
	r := &types.AgentWorkbenchBoardRequest{Status: "completed", ResourceTypes: []string{"mission", "bug"}}
	if agentWorkbenchFingerprint("u", r, "2026-11-06") == agentWorkbenchFingerprint("u", r, "2026-11-07") {
		t.Fatal("cursor can cross rolling completed window")
	}
}

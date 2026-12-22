package logic

import (
	"testing"

	"gateai_aicp/apps/backend/internal/review"
)

func TestCollaborationAssessmentAlreadyHandled(t *testing.T) {
	snapshot := review.CollaborationSourceSnapshot{
		ArtifactID: "prd-1", Checksum: "checksum-1", ContentHash: "hash-1", CompletionVersion: "v1",
	}
	for _, status := range []string{review.CollaborationFailed, review.CollaborationPendingConfirmation, review.CollaborationConfirmed} {
		unit := &review.CollaborationAssessmentUnit{
			Status: status, SourceCompletionVersion: snapshot.CompletionVersion, SourceArtifact: snapshot,
		}
		if !collaborationAssessmentAlreadyHandled(unit, snapshot) {
			t.Fatalf("same PRD with status %s must not be automatically queued again", status)
		}
		changed := snapshot
		changed.ContentHash = "hash-2"
		if collaborationAssessmentAlreadyHandled(unit, changed) {
			t.Fatalf("changed PRD with status %s must be assessed again", status)
		}
	}
	if collaborationAssessmentAlreadyHandled(&review.CollaborationAssessmentUnit{
		Status: review.CollaborationWaitingAI, SourceCompletionVersion: snapshot.CompletionVersion, SourceArtifact: snapshot,
	}, snapshot) {
		t.Fatal("waiting assessment still needs its job")
	}
}

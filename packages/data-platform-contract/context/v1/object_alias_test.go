package contextv1_test

import (
	"errors"
	"testing"

	contract "gateai_aicp/packages/data-platform-contract"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

func TestActivityAttachmentRetryAliasRoundTrip(t *testing.T) {
	storedType, storedID := contextv1.RetryStorageAlias(contextv1.ObjectActivityAttachment, "attachment-1")
	if storedType != contextv1.ObjectTaskArtifact || storedID != "activity_attachment:attachment-1" {
		t.Fatalf("stored type=%q id=%q", storedType, storedID)
	}
	logicalType, logicalID, err := contextv1.NormalizeFileObjectAlias(storedType, storedID)
	if err != nil {
		t.Fatal(err)
	}
	if logicalType != contextv1.ObjectActivityAttachment || logicalID != "attachment-1" {
		t.Fatalf("logical type=%q id=%q", logicalType, logicalID)
	}
}

func TestNormalizeFileObjectAliasPreservesTaskArtifact(t *testing.T) {
	objectType, objectID, err := contextv1.NormalizeFileObjectAlias(contextv1.ObjectTaskArtifact, "artifact-1")
	if err != nil {
		t.Fatal(err)
	}
	if objectType != contextv1.ObjectTaskArtifact || objectID != "artifact-1" {
		t.Fatalf("type=%q id=%q", objectType, objectID)
	}
}

func TestNormalizeFileObjectAliasRejectsEmptyActivityAttachmentID(t *testing.T) {
	_, _, err := contextv1.NormalizeFileObjectAlias(contextv1.ObjectTaskArtifact, contextv1.ActivityAttachmentTaskArtifactAliasPrefix)
	if !errors.Is(err, contract.ErrInvalidPayload) {
		t.Fatalf("error=%v want ErrInvalidPayload", err)
	}
}

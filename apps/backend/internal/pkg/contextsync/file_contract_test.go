package contextsync

import (
	"testing"
	"time"
)

func TestActivityAttachmentFingerprintTracksFileStateOnly(t *testing.T) {
	input := ActivityAttachmentFingerprintInput{
		ID: "attachment-1", ItemType: "comment", ItemID: "comment-1", RequirementID: "requirement-1",
		FileName: "plan.docx", ContentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document", FileSize: 1024,
		AttachmentUpdated: time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC),
		StorageObjectID:   "storage-1", StoragePresent: true, StorageProvider: "S3", StorageBucket: "context",
		StorageObjectKey: "attachments/plan.docx", StorageContentType: "application/octet-stream", StorageSize: 1024,
		StorageStatus: "active", StorageUpdated: time.Date(2026, 9, 1, 8, 1, 0, 0, time.UTC),
		ParentPresent: true, ParentObjectType: "requirement", ParentObjectID: "requirement-1",
		ParentUpdated: time.Date(2026, 9, 1, 8, 2, 0, 0, time.UTC),
	}

	before := ActivityAttachmentFingerprint(input)
	input.ParentUpdated = input.ParentUpdated.Add(time.Hour)
	if after := ActivityAttachmentFingerprint(input); after != before {
		t.Fatalf("comment body edit changed file fingerprint: before=%s after=%s", before, after)
	}
	input.FileName = "updated-plan.docx"
	if after := ActivityAttachmentFingerprint(input); after == before {
		t.Fatal("file metadata change did not change fingerprint")
	}
}

func TestActivityAttachmentRetryAliasRoundTrip(t *testing.T) {
	storedType, storedID := RetryStorageAlias(ObjectActivityAttachment, "attachment-1")
	if storedType != ObjectTaskArtifact || storedID != "activity_attachment:attachment-1" {
		t.Fatalf("stored type=%q id=%q", storedType, storedID)
	}

	logicalType, logicalID, err := NormalizeFileObjectAlias(storedType, storedID)
	if err != nil {
		t.Fatal(err)
	}
	if logicalType != ObjectActivityAttachment || logicalID != "attachment-1" {
		t.Fatalf("logical type=%q id=%q", logicalType, logicalID)
	}
}

func TestNormalizeFileObjectAliasPreservesTaskArtifact(t *testing.T) {
	objectType, objectID, err := NormalizeFileObjectAlias(ObjectTaskArtifact, "artifact-1")
	if err != nil {
		t.Fatal(err)
	}
	if objectType != ObjectTaskArtifact || objectID != "artifact-1" {
		t.Fatalf("type=%q id=%q", objectType, objectID)
	}
}

func TestNormalizeFileObjectAliasRejectsEmptyActivityAttachmentID(t *testing.T) {
	if _, _, err := NormalizeFileObjectAlias(ObjectTaskArtifact, ActivityAttachmentTaskArtifactAliasPrefix); err == nil {
		t.Fatal("empty activity attachment alias must be rejected")
	}
}

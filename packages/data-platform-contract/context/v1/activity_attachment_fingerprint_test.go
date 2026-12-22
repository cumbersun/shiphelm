package contextv1

import (
	"testing"
	"time"
)

func TestActivityAttachmentFingerprintIgnoresParentContentEditTime(t *testing.T) {
	t.Parallel()

	input := ActivityAttachmentFingerprintInput{
		ID: "attachment-1", ItemType: "comment", ItemID: "comment-1", RequirementID: "requirement-1",
		FileName: "case.docx", ContentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		StorageObjectID: "storage-1", StoragePresent: true, StorageProvider: "s3", StorageBucket: "bucket",
		StorageObjectKey: "path/case.docx", StorageStatus: "ACTIVE", ParentPresent: true,
		ParentObjectType: "requirement", ParentObjectID: "requirement-1",
		ParentUpdated: time.Date(2026, 9, 1, 1, 0, 0, 0, time.UTC),
	}
	before := ActivityAttachmentFingerprint(input)
	input.ParentUpdated = input.ParentUpdated.Add(time.Hour)
	after := ActivityAttachmentFingerprint(input)
	if before != after {
		t.Fatal("editing only the parent comment body must not invalidate an unchanged attachment parse")
	}
}

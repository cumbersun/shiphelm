package handler

import (
	"context"
	"testing"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/postgres/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type fakeActivityAttachmentSource struct {
	value contextrepo.ActivityAttachmentFileSource
	found bool
}

func (f fakeActivityAttachmentSource) FindActivityAttachmentFile(context.Context, string) (contextrepo.ActivityAttachmentFileSource, bool, error) {
	return f.value, f.found, nil
}

func TestActivityAttachmentLoadsSharedFileSnapshot(t *testing.T) {
	t.Parallel()

	handler := NewActivityAttachment(fakeActivityAttachmentSource{found: true, value: contextrepo.ActivityAttachmentFileSource{
		ID: "attachment-1", ItemType: "comment", RequirementID: "requirement-1", FileName: "comment.docx", ContentType: "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		StorageObjectID: "storage-1", StoragePresent: true, StorageProvider: "s3", StorageBucket: "bucket", StorageObjectKey: "key",
		StorageStatus: "ACTIVE", ParentPresent: true,
	}})
	snapshot, err := handler.Load(context.Background(), domain.ObjectRef{
		NamespaceID: "default", ObjectType: contextv1.ObjectActivityAttachment, ObjectID: "attachment-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Deleted || snapshot.Unsupported || snapshot.RequirementID != "requirement-1" || snapshot.Title != "comment.docx" || snapshot.BinaryRef == nil {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

func TestActivityAttachmentRejectsTopicAttachmentFromCommentLane(t *testing.T) {
	t.Parallel()

	handler := NewActivityAttachment(fakeActivityAttachmentSource{found: true, value: contextrepo.ActivityAttachmentFileSource{
		ID: "attachment-1", ItemType: "topic", RequirementID: "requirement-1", FileName: "topic.docx",
		StorageObjectID: "storage-1", StoragePresent: true, StorageProvider: "s3", StorageBucket: "bucket", StorageObjectKey: "key",
		StorageStatus: "ACTIVE", ParentPresent: true,
	}})
	snapshot, err := handler.Load(context.Background(), domain.ObjectRef{
		NamespaceID: "default", ObjectType: contextv1.ObjectActivityAttachment, ObjectID: "attachment-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Unsupported || snapshot.BinaryRef != nil {
		t.Fatalf("snapshot = %+v, want unsupported topic attachment", snapshot)
	}
}

func TestActivityAttachmentTreatsDeletedParentAsDeleted(t *testing.T) {
	t.Parallel()

	handler := NewActivityAttachment(fakeActivityAttachmentSource{found: true, value: contextrepo.ActivityAttachmentFileSource{
		ID: "attachment-1", ParentPresent: true, ParentDeleted: true,
	}})
	snapshot, err := handler.Load(context.Background(), domain.ObjectRef{
		NamespaceID: "default", ObjectType: contextv1.ObjectActivityAttachment, ObjectID: "attachment-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Deleted {
		t.Fatalf("snapshot = %+v, want deleted", snapshot)
	}
}

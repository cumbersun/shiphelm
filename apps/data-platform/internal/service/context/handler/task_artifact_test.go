package handler

import (
	"context"
	"testing"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/postgres/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type fakeTaskArtifactSource struct {
	item  contextrepo.TaskArtifactFileSource
	found bool
	err   error
}

func (f fakeTaskArtifactSource) FindTaskArtifactFile(context.Context, string) (contextrepo.TaskArtifactFileSource, bool, error) {
	return f.item, f.found, f.err
}

func TestTaskArtifactLoadMapsS3BinaryReference(t *testing.T) {
	source := fakeTaskArtifactSource{found: true, item: contextrepo.TaskArtifactFileSource{
		ID: "a1", RequirementID: "r1", FileName: "spec.md", MIMEType: "text/markdown",
		ArtifactKind: "FILE", ArtifactStatus: "ACTIVE", StoragePresent: true,
		StorageObjectID: "s1", StorageProvider: "s3", StorageBucket: "files",
		StorageObjectKey: "spec.md", StorageChecksum: "checksum", StorageStatus: "ACTIVE",
	}}
	handler := NewTaskArtifact(source)
	snapshot, err := handler.Load(context.Background(), domain.ObjectRef{
		NamespaceID: "default", ObjectType: contextv1.ObjectTaskArtifact, ObjectID: "a1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RequirementID != "r1" || snapshot.StorageObjectID != "s1" || snapshot.BinaryRef == nil {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}

func TestTaskArtifactLoadMissingSourceBecomesDeleted(t *testing.T) {
	snapshot, err := NewTaskArtifact(fakeTaskArtifactSource{}).Load(context.Background(), domain.ObjectRef{
		NamespaceID: "default", ObjectType: contextv1.ObjectTaskArtifact, ObjectID: "missing",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Deleted {
		t.Fatal("missing source must remove any stale projection")
	}
}

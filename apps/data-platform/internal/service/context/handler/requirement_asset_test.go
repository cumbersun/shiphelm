package handler

import (
	"context"
	"testing"

	contextrepo "gateai_aicp/apps/data-platform/internal/database/postgres/repository/context"
	"gateai_aicp/apps/data-platform/internal/service/context/domain"
	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"
)

type fakeRequirementAssetSource struct {
	item  contextrepo.RequirementAssetFileSource
	found bool
	err   error
}

func (f fakeRequirementAssetSource) FindRequirementAssetFile(context.Context, string) (contextrepo.RequirementAssetFileSource, bool, error) {
	return f.item, f.found, f.err
}

func TestRequirementAssetLoadMapsS3BinaryReference(t *testing.T) {
	source := fakeRequirementAssetSource{found: true, item: contextrepo.RequirementAssetFileSource{
		ID: "a1", RequirementID: "r1", ProjectID: "p1", AssetType: "TASK_OUTPUT", Title: "任务结果",
		MIMEType: "text/markdown", IsLatest: true, DocumentID: "d1", DocumentPresent: true,
		StorageObjectID: "s1", StoragePresent: true, StorageProvider: "s3", StorageBucket: "files",
		StorageObjectKey: "requirements/r1/result.md", StorageChecksum: "checksum", StorageStatus: "ACTIVE",
	}}
	handler := NewRequirementAsset(source)
	snapshot, err := handler.Load(context.Background(), domain.ObjectRef{
		NamespaceID: "default", ObjectType: contextv1.ObjectRequirementAsset, ObjectID: "a1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RequirementID != "r1" || snapshot.StorageObjectID != "s1" || snapshot.BinaryRef == nil ||
		snapshot.BinaryRef.ObjectKey != "requirements/r1/result.md" {
		t.Fatalf("snapshot = %#v", snapshot)
	}
}

func TestRequirementAssetLoadMissingSourceBecomesDeleted(t *testing.T) {
	snapshot, err := NewRequirementAsset(fakeRequirementAssetSource{}).Load(context.Background(), domain.ObjectRef{
		NamespaceID: "default", ObjectType: contextv1.ObjectRequirementAsset, ObjectID: "missing",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !snapshot.Deleted {
		t.Fatal("missing source must remove any stale projection")
	}
}

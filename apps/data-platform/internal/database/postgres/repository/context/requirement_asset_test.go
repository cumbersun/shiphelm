package contextrepo

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestFindRequirementAssetFileMapsDocumentStorageObject(t *testing.T) {
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	assetUpdated := time.Date(2026, 8, 19, 1, 2, 3, 0, time.UTC)
	documentUpdated := assetUpdated.Add(time.Minute)
	storageUpdated := documentUpdated.Add(time.Minute)
	rows := sqlmock.NewRows([]string{
		"id", "requirement_id", "project_id", "asset_type", "title", "mime_type", "size_bytes", "source_type",
		"is_latest", "asset_deleted", "asset_created", "asset_updated", "document_id", "document_present", "document_title",
		"document_format", "document_file_url", "document_deleted", "document_updated", "storage_object_id",
		"storage_present", "provider", "bucket", "object_key", "region", "content_type", "storage_size",
		"checksum", "storage_status", "storage_deleted", "storage_updated",
	}).AddRow(
		"asset-1", "requirement-1", "project-1", "TASK_OUTPUT", "任务结果", "text/markdown", int64(128), "TASK",
		true, false, assetUpdated.Add(-time.Hour), assetUpdated, "document-1", true, "任务结果", "MARKDOWN", "storage://storage-1", false,
		documentUpdated, "storage-1", true, "s3", "context", "requirements/r1/result.md", "cn-north-1",
		"text/markdown", int64(128), "sha256:abc", "ACTIVE", false, storageUpdated,
	)
	mock.ExpectQuery(regexp.QuoteMeta("FROM requirement_assets ra")).
		WithArgs("asset-1").
		WillReturnRows(rows)

	repository, err := NewRequirementAssetRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	source, found, err := repository.FindRequirementAssetFile(context.Background(), "asset-1")
	if err != nil {
		t.Fatal(err)
	}
	if !found || source.RequirementID != "requirement-1" || source.DocumentID != "document-1" ||
		source.StorageObjectKey != "requirements/r1/result.md" {
		t.Fatalf("source = %#v, found = %v", source, found)
	}
	if source.Deleted() || source.Unsupported() {
		t.Fatalf("active requirement asset = deleted:%v unsupported:%v", source.Deleted(), source.Unsupported())
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListActiveRequirementAssetFileIDsUsesStableCursor(t *testing.T) {
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT ra.id::text")).
		WithArgs("asset-1", 2).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("asset-2").AddRow("asset-3"))
	repository, err := NewRequirementAssetRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := repository.ListActiveRequirementAssetFileIDs(context.Background(), "asset-1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "asset-2" || ids[1] != "asset-3" {
		t.Fatalf("ids = %#v", ids)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementAssetFileSourceState(t *testing.T) {
	source := RequirementAssetFileSource{
		ID: "asset-1", RequirementID: "requirement-1", ProjectID: "project-1", AssetType: "ATTACHMENT",
		IsLatest: true, StoragePresent: true, StorageProvider: "s3", StorageBucket: "context",
		StorageObjectKey: "requirements/r1/spec.pdf", StorageStatus: "ACTIVE",
	}
	if source.Deleted() || source.Unsupported() {
		t.Fatalf("active S3 asset = deleted:%v unsupported:%v", source.Deleted(), source.Unsupported())
	}
	source.AssetType = "LINK"
	if !source.Unsupported() {
		t.Fatal("link asset must be unsupported by the file pipeline")
	}
	source.AssetType = "ATTACHMENT"
	source.IsLatest = false
	if !source.Deleted() || source.Unsupported() {
		t.Fatal("superseded asset must resolve to deleted, not unsupported")
	}
}

func TestRequirementAssetFingerprintIncludesPermissionScope(t *testing.T) {
	source := RequirementAssetFileSource{
		ID: "asset-1", RequirementID: "requirement-1", ProjectID: "project-1", AssetType: "TASK_OUTPUT",
		IsLatest: true, StorageObjectID: "storage-1", StoragePresent: true, StorageProvider: "s3",
		StorageBucket: "context", StorageObjectKey: "result.md", StorageStatus: "ACTIVE",
	}
	first := source.Fingerprint()
	source.RequirementID = "requirement-2"
	if first == "" || source.Fingerprint() == first {
		t.Fatal("fingerprint must change with the inherited requirement permission scope")
	}
}

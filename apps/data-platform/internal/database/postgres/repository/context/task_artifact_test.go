package contextrepo

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestFindTaskArtifactFileMapsBusinessAndStorageFacts(t *testing.T) {
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	artifactUpdated := time.Date(2026, 8, 19, 1, 2, 3, 0, time.UTC)
	storageUpdated := artifactUpdated.Add(time.Minute)
	rows := sqlmock.NewRows([]string{
		"id", "requirement_id", "title", "file_name", "format", "mime_type",
		"artifact_kind", "artifact_status", "artifact_deleted", "artifact_created", "artifact_updated",
		"storage_object_id", "storage_present", "provider", "bucket", "object_key", "region",
		"content_type", "size_bytes", "checksum", "storage_status", "storage_deleted", "storage_updated",
	}).AddRow(
		"artifact-1", "requirement-1", "方案", "plan.md", "markdown", "text/markdown",
		"FILE", "ACTIVE", false, artifactUpdated.Add(-time.Hour), artifactUpdated,
		"storage-1", true, "s3", "context", "requirements/r1/plan.md", "cn-north-1",
		"text/markdown", int64(128), "checksum-1", "ACTIVE", false, storageUpdated,
	)
	mock.ExpectQuery(regexp.QuoteMeta("FROM task_artifacts ta")).
		WithArgs("artifact-1").
		WillReturnRows(rows)

	repository, err := NewTaskArtifactRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	source, found, err := repository.FindTaskArtifactFile(context.Background(), "artifact-1")
	if err != nil {
		t.Fatal(err)
	}
	if !found || source.RequirementID != "requirement-1" || source.StorageObjectKey != "requirements/r1/plan.md" {
		t.Fatalf("source = %#v, found = %v", source, found)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListActiveTaskArtifactFileIDsUsesStableCursor(t *testing.T) {
	database, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	mock.ExpectQuery(regexp.QuoteMeta("SELECT ta.id::text")).
		WithArgs("artifact-1", 2).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("artifact-2").AddRow("artifact-3"))
	repository, err := NewTaskArtifactRepository(database)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := repository.ListActiveTaskArtifactFileIDs(context.Background(), "artifact-1", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != "artifact-2" || ids[1] != "artifact-3" {
		t.Fatalf("ids = %#v", ids)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestTaskArtifactFileSourceState(t *testing.T) {
	source := TaskArtifactFileSource{
		RequirementID:    "requirement-1",
		ArtifactKind:     "FILE",
		ArtifactStatus:   "ACTIVE",
		StoragePresent:   true,
		StorageProvider:  "s3",
		StorageBucket:    "context",
		StorageObjectKey: "requirements/r1/spec.md",
		StorageStatus:    "ACTIVE",
	}
	if source.Deleted() || source.Unsupported() {
		t.Fatalf("active S3 file state = deleted:%v unsupported:%v", source.Deleted(), source.Unsupported())
	}
	source.StorageProvider = "local"
	if !source.Unsupported() {
		t.Fatal("local storage file must be unsupported by the S3 pipeline")
	}
	source.ArtifactDeleted = true
	if !source.Deleted() || source.Unsupported() {
		t.Fatal("deleted artifact must resolve to deleted, not unsupported")
	}
}

func TestTaskArtifactFileSourceFingerprintIsStableAndSensitive(t *testing.T) {
	source := TaskArtifactFileSource{
		ID:               "artifact-1",
		RequirementID:    "requirement-1",
		ArtifactKind:     "FILE",
		ArtifactStatus:   "ACTIVE",
		ArtifactUpdated:  time.Date(2026, 8, 19, 1, 2, 3, 0, time.UTC),
		StorageObjectID:  "storage-1",
		StoragePresent:   true,
		StorageProvider:  "s3",
		StorageBucket:    "context",
		StorageObjectKey: "spec.md",
		StorageStatus:    "ACTIVE",
	}
	first := source.Fingerprint()
	if first == "" || first != source.Fingerprint() {
		t.Fatal("fingerprint must be non-empty and deterministic")
	}
	source.StorageChecksum = "new-checksum"
	if source.Fingerprint() == first {
		t.Fatal("fingerprint must change when storage content identity changes")
	}
}

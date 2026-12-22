package logic

import (
	"context"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestContextV2FileBreadcrumbPathText(t *testing.T) {
	breadcrumb := contextV2FileBreadcrumb{
		SpaceName: " 试用空间 ", BusinessName: "AI 业务线", ProjectName: "Context 项目",
		RequirementTitle: "文件检索需求", PhaseName: "实施阶段", NodeTitle: "后端开发",
		WorkItemTitle: "实现 Search", TaskNo: "TASK-42",
	}
	want := "试用空间 / AI 业务线 / Context 项目 / 文件检索需求 / 实施阶段 / 后端开发 / 实现 Search / TASK-42 / 方案.md"
	if got := breadcrumb.pathText(" 方案.md "); got != want {
		t.Fatalf("pathText = %q, want %q", got, want)
	}
}

func TestContextV2FileBreadcrumbPathTextDeduplicatesAdjacentTitles(t *testing.T) {
	breadcrumb := contextV2FileBreadcrumb{
		ProjectName: "Context 项目", RequirementTitle: "文件检索需求",
		NodeTitle: "需求文档生成", WorkItemTitle: "需求文档生成", TaskNo: "TASK-42",
	}
	want := "Context 项目 / 文件检索需求 / 需求文档生成 / TASK-42 / 方案.md"
	if got := breadcrumb.pathText("方案.md"); got != want {
		t.Fatalf("pathText = %q, want %q", got, want)
	}
}

func TestContextV2CurrentTaskArtifactSourceBuildsBusinessBreadcrumb(t *testing.T) {
	db, mock, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?is)FROM task_artifacts ta.*LEFT JOIN requirements r.*LEFT JOIN spaces s.*WHERE ta.id = \$1 LIMIT 1`).
		WithArgs("artifact-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "space_name", "business_name", "project_name", "requirement_title",
			"phase_name", "node_title", "work_item_title", "task_no", "title", "file_name", "format", "mime_type",
			"artifact_kind", "artifact_status", "artifact_deleted", "artifact_updated", "storage_object_id", "storage_present",
			"storage_provider", "storage_bucket", "storage_object_key", "storage_region", "storage_type", "storage_size",
			"storage_checksum", "storage_status", "storage_deleted", "storage_updated",
		}).AddRow(
			"artifact-1", "requirement-1", "试用空间", "AI 业务线", "Context 项目", "文件检索需求",
			"实施阶段", "后端开发", "实现 Search", "TASK-42", "Artifact title", "方案.md", "MARKDOWN", "text/markdown",
			"FILE", "ACTIVE", false, now, "storage-1", true, "s3", "bucket", "private/object-key", "ap-tokyo",
			"text/markdown", int64(128), "checksum", "ACTIVE", false, now,
		))

	logicSvc := NewContextV2Logic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	source, err := logicSvc.contextV2CurrentFileSource(context.Background(), "task_artifact", "artifact-1")
	if err != nil {
		t.Fatal(err)
	}
	if !source.Eligible {
		t.Fatal("active S3 artifact must be eligible")
	}
	want := "试用空间 / AI 业务线 / Context 项目 / 文件检索需求 / 实施阶段 / 后端开发 / 实现 Search / TASK-42 / 方案.md"
	if source.PathText != want {
		t.Fatalf("PathText = %q, want %q", source.PathText, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextV2CurrentRequirementAssetSourceBuildsBusinessBreadcrumb(t *testing.T) {
	db, mock, closeDB := newContextV2PostgresTestDB(t)
	defer closeDB()
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?is)FROM requirement_assets ra.*LEFT JOIN requirement_tasks rt.*LEFT JOIN requirements r.*LEFT JOIN spaces s.*WHERE ra.id = \$1 LIMIT 1`).
		WithArgs("asset-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "project_id", "space_name", "business_name", "project_name", "requirement_title",
			"phase_name", "node_title", "work_item_title", "task_no", "asset_type", "title", "mime_type", "size_bytes",
			"source_type", "is_latest", "asset_deleted", "asset_updated", "document_id", "document_present", "document_title",
			"document_format", "document_file_url", "document_deleted", "document_updated", "storage_object_id", "storage_present",
			"storage_provider", "storage_bucket", "storage_object_key", "storage_region", "storage_content_type", "storage_size",
			"storage_checksum", "storage_status", "storage_deleted", "storage_updated",
		}).AddRow(
			"asset-1", "requirement-1", "project-1", "试用空间", "AI 业务线", "Context 项目", "文件检索需求",
			"实施阶段", "后端开发", "实现 Search", "TASK-42", "FILE", "Asset title", "application/pdf", int64(256),
			"UPLOAD", true, false, now, "document-1", true, "规格说明.pdf", "PDF", "storage://storage-1", false, now,
			"storage-1", true, "s3", "bucket", "private/object-key", "ap-tokyo", "application/pdf", int64(256),
			"checksum", "ACTIVE", false, now,
		))

	logicSvc := NewContextV2Logic(context.Background(), &svc.ServiceContext{DefaultDB: db})
	source, err := logicSvc.contextV2CurrentFileSource(context.Background(), "requirement_asset", "asset-1")
	if err != nil {
		t.Fatal(err)
	}
	if !source.Eligible {
		t.Fatal("current S3 requirement asset must be eligible")
	}
	want := "试用空间 / AI 业务线 / Context 项目 / 文件检索需求 / 实施阶段 / 后端开发 / 实现 Search / TASK-42 / 规格说明.pdf"
	if source.PathText != want {
		t.Fatalf("PathText = %q, want %q", source.PathText, want)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

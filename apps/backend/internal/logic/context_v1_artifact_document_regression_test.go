package logic

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestContextV1ArtifactQueriesCastMixedRequirementIDsToText(t *testing.T) {
	t.Run("browse", func(t *testing.T) {
		db, mock, closeDB := newContextV1RegressionDB(t)
		defer closeDB()

		mock.ExpectQuery(`(?is)SELECT .*coalesce\(rt\.requirement_id::text, wi\.requirement_id::text, rn\.requirement_id::text\) AS requirement_id.*FROM task_artifacts AS ta.*wi\.id::text = ta\.work_item_id::text.*WHERE coalesce\(rt\.requirement_id::text, wi\.requirement_id::text, rn\.requirement_id::text\) IN \(\$1\)`).
			WithArgs("requirement-1", contextV1MaxBrowseCandidates+1).
			WillReturnRows(sqlmock.NewRows([]string{
				"id", "task_id", "requirement_node_id", "work_item_id", "title", "file_name",
				"format", "mime_type", "status", "updated_at", "requirement_id",
			}))

		logicSvc := NewContextV1Logic(context.Background(), &svc.ServiceContext{DefaultDB: db})
		rows, err := logicSvc.loadContextV1Artifacts([]string{"requirement-1"})
		if err != nil {
			t.Fatalf("loadContextV1Artifacts() error = %v", err)
		}
		if len(rows) != 0 {
			t.Fatalf("loadContextV1Artifacts() rows = %d, want 0", len(rows))
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("read", func(t *testing.T) {
		db, mock, closeDB := newContextV1RegressionDB(t)
		defer closeDB()

		mock.ExpectQuery(`(?is)SELECT coalesce\(rt\.requirement_id::text, wi\.requirement_id::text, rn\.requirement_id::text\) AS requirement_id FROM task_artifacts AS ta.*wi\.id::text = ta\.work_item_id::text.*WHERE ta\.id = \$1 AND ta\.status = 'ACTIVE' AND ta\.deleted_at IS NULL`).
			WithArgs("artifact-1", 1).
			WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("requirement-1"))
		mock.ExpectQuery(`(?is)SELECT count\(\*\) FROM requirements AS r.*r\.id = \$1.*r\.deleted_at IS NULL`).
			WithArgs("requirement-1").
			WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

		logicSvc := NewContextV1Logic(contextV1RegressionAdminContext(), &svc.ServiceContext{DefaultDB: db})
		err := logicSvc.ensureContextV1ArtifactReadable("artifact-1")
		if !errors.Is(err, ErrContextContentUnsupported) {
			t.Fatalf("ensureContextV1ArtifactReadable() error = %v, want CONTENT_UNSUPPORTED", err)
		}
		if err := mock.ExpectationsWereMet(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestContextV1InlineDocumentContent(t *testing.T) {
	tests := []struct {
		name      string
		format    string
		plainText sql.NullString
		raw       string
		want      string
		wantOK    bool
	}{
		{
			name:      "plain text wins over JSONB fallback",
			format:    "MARKDOWN",
			plainText: sql.NullString{String: "# Inline", Valid: true},
			raw:       `{}`,
			want:      "# Inline",
			wantOK:    true,
		},
		{
			name:   "JSON string is decoded as inline text",
			format: "MARKDOWN",
			raw:    `"line one\nline two"`,
			want:   "line one\nline two",
			wantOK: true,
		},
		{
			name:   "JSON string remains valid JSON for JSON documents",
			format: "JSON",
			raw:    `"line one\nline two"`,
			want:   `"line one\nline two"`,
			wantOK: true,
		},
		{
			name:      "invalid JSON plain text falls back to structured content",
			format:    "JSON",
			plainText: sql.NullString{String: "rendered human text", Valid: true},
			raw:       `{"answer":42}`,
			want:      `{"answer":42}`,
			wantOK:    true,
		},
		{
			name:      "invalid JSON plain text is never returned as application json",
			format:    "JSON",
			plainText: sql.NullString{String: "rendered human text", Valid: true},
			raw:       `{}`,
		},
		{name: "empty JSON object is not text", format: "MARKDOWN", raw: `{}`},
		{name: "empty JSON array is not JSON content", format: "JSON", raw: `[]`},
		{name: "structured JSON is not markdown text", format: "MARKDOWN", raw: `{"body":"text"}`},
		{
			name:   "non-empty JSON object is valid for JSON documents",
			format: "JSON",
			raw:    `{"answer":42}`,
			want:   `{"answer":42}`,
			wantOK: true,
		},
		{name: "JSON null is not content", format: "JSON", raw: `null`},
		{name: "invalid JSONB representation is rejected", format: "TEXT", raw: `raw text`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := contextV1InlineDocumentContent(tt.format, tt.plainText, tt.raw)
			if ok != tt.wantOK || got != tt.want {
				t.Fatalf("contextV1InlineDocumentContent() = (%q, %v), want (%q, %v)", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}

func TestContextV1DocumentWithStorageURLAndEmptyJSONReturnsUnsupported(t *testing.T) {
	db, mock, closeDB := newContextV1RegressionDB(t)
	defer closeDB()

	now := time.Date(2026, 8, 11, 8, 0, 0, 0, time.UTC)
	mock.ExpectQuery(`(?is)SELECT id, doc_key, version_no, biz_type, biz_id, title, format, content, plain_text, file_url, checksum, updated_at, deleted_at FROM "documents".*doc_key = \$1.*version_no DESC.*LIMIT \$2`).
		WithArgs("storage-doc", 1).
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "doc_key", "version_no", "biz_type", "biz_id", "title", "format", "content",
			"plain_text", "file_url", "checksum", "updated_at", "deleted_at",
		}).AddRow(
			"document-1", "storage-doc", 1, "REQUIREMENT", "requirement-1", "Stored PDF", "MARKDOWN", `{}`,
			nil, "storage://private-object", "checksum-1", now, nil,
		))
	mock.ExpectQuery(`(?is)SELECT count\(\*\) FROM requirements AS r.*r\.id = \$1.*r\.deleted_at IS NULL`).
		WithArgs("requirement-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))

	logicSvc := NewContextV1Logic(contextV1RegressionAdminContext(), &svc.ServiceContext{DefaultDB: db})
	resolved, err := logicSvc.resolveContextV1DocumentRead("storage-doc")
	if resolved != nil {
		t.Fatalf("resolveContextV1DocumentRead() result = %+v, want nil", resolved)
	}
	if !errors.Is(err, ErrContextContentUnsupported) {
		t.Fatalf("resolveContextV1DocumentRead() error = %v, want CONTENT_UNSUPPORTED", err)
	}
	if strings.Contains(strings.ToLower(err.Error()), "storage://") {
		t.Fatalf("error leaks storage URL: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestContextV1ReadPreservesDatabaseFailuresButHidesMissingRows(t *testing.T) {
	t.Run("database failure", func(t *testing.T) {
		db, mock, closeDB := newContextV1RegressionDB(t)
		defer closeDB()

		databaseErr := errors.New("database unavailable")
		mock.ExpectQuery(`(?is)SELECT name, description, status, updated_at FROM "business".*id = \$1.*deleted_at IS NULL`).
			WithArgs("business-1", 1).WillReturnError(databaseErr)
		logicSvc := NewContextV1Logic(contextV1RegressionAdminContext(), &svc.ServiceContext{DefaultDB: db})
		_, err := logicSvc.resolveContextV1BusinessRead("business-1")
		if !errors.Is(err, databaseErr) || errors.Is(err, ErrContextObjectNotFoundOrForbidden) {
			t.Fatalf("resolveContextV1BusinessRead() error = %v, want database error", err)
		}
	})

	t.Run("missing row", func(t *testing.T) {
		db, mock, closeDB := newContextV1RegressionDB(t)
		defer closeDB()

		mock.ExpectQuery(`(?is)SELECT name, description, status, updated_at FROM "business".*id = \$1.*deleted_at IS NULL`).
			WithArgs("business-1", 1).
			WillReturnRows(sqlmock.NewRows([]string{"name", "description", "status", "updated_at"}))
		logicSvc := NewContextV1Logic(contextV1RegressionAdminContext(), &svc.ServiceContext{DefaultDB: db})
		_, err := logicSvc.resolveContextV1BusinessRead("business-1")
		if !errors.Is(err, ErrContextObjectNotFoundOrForbidden) {
			t.Fatalf("resolveContextV1BusinessRead() error = %v, want not-found-or-forbidden", err)
		}
	})
}

func newContextV1RegressionDB(t *testing.T) (*gorm.DB, sqlmock.Sqlmock, func()) {
	t.Helper()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		sqlDB.Close()
		t.Fatal(err)
	}
	return db, mock, func() { _ = sqlDB.Close() }
}

func contextV1RegressionAdminContext() context.Context {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")
	return context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
}

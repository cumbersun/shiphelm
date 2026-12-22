package logic

import (
	"context"
	"regexp"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestAgentProjectKnowledgeMappingRepositoryWritesJSONBAsText(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}

	projectID := "5a8c1cf1-8ed2-4a4f-bbb8-a4914c58dc90"
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT * FROM "knowledge_source_mappings" WHERE project_id = $1 AND skill_id IS NULL ORDER BY enabled DESC, updated_at DESC LIMIT $2`)).
		WithArgs(projectID, 1).
		WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectExec(`(?is)UPDATE knowledge_source_mappings\s+SET enabled = FALSE, updated_at = \$1\s+WHERE project_id = \$2 AND skill_id IS NULL AND enabled = TRUE`).
		WithArgs(sqlmock.AnyArg(), projectID).
		WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec(`(?is)INSERT INTO knowledge_source_mappings .* CAST\(\$5 AS jsonb\).*CAST\(\$6 AS jsonb\)`).
		WithArgs(
			sqlmock.AnyArg(), projectID,
			"c35e8208-6f28-4bc4-ab62-f3f2356812d0", "哈哈",
			`{}`, `{}`, true, sqlmock.AnyArg(), sqlmock.AnyArg(),
		).
		WillReturnResult(sqlmock.NewResult(0, 1))

	mappingRepo := newAgentProjectKnowledgeMappingRepository(db)
	created, err := mappingRepo.UpsertProjectDefault(context.Background(), repo.KnowledgeMappingRecord{
		ProjectID:       projectID,
		WikiID:          "c35e8208-6f28-4bc4-ab62-f3f2356812d0",
		WikiName:        "哈哈",
		RetrievalPolicy: map[string]any{},
		MaterialPolicy:  map[string]any{},
		Enabled:         true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ProjectID != projectID || created.WikiID == "" {
		t.Fatalf("created=%+v", created)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

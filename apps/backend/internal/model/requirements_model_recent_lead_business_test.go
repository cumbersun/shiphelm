package model

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/core/stores/sqlx"
)

func TestRequirementsFindRecentRequirementSelectionByCreatorAndSpace(t *testing.T) {
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	model := NewRequirementsModel(sqlx.NewSqlConnFromDB(db))
	query := `select r\.lead_business_id, p\.id as project_id, p\.name as project_name\s+from "public"\."requirements" r\s+join projects p on p\.id = r\.project_id\s+where r\.created_by = \$1 and r\.lead_business_id is not null and r\.deleted_at is null\s+and p\.space_id = \$2 and p\.deleted_at is null\s+order by r\.created_at desc\s+limit 1`
	mock.ExpectQuery(query).
		WithArgs("user-1", "space-1").
		WillReturnRows(sqlmock.NewRows([]string{"lead_business_id", "project_id", "project_name"}).AddRow("biz-1", "project-1", "历史项目"))

	selection, err := model.FindRecentRequirementSelectionByCreatorAndSpace(context.Background(), " user-1 ", " space-1 ")
	if err != nil {
		t.Fatalf("FindRecentRequirementSelectionByCreatorAndSpace() error = %v", err)
	}
	if selection != (RecentRequirementSelection{LeadBusinessID: "biz-1", ProjectID: "project-1", ProjectName: "历史项目"}) {
		t.Fatalf("FindRecentRequirementSelectionByCreatorAndSpace() = %#v", selection)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestRequirementsFindRecentLeadBusinessIDByCreatorAndSpaceSkipsEmptyCreator(t *testing.T) {
	model := NewRequirementsModel(nil)
	leadBusinessID, err := model.FindRecentLeadBusinessIDByCreatorAndSpace(context.Background(), "   ", "space-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if leadBusinessID != "" {
		t.Fatalf("leadBusinessID = %q, want empty", leadBusinessID)
	}
}

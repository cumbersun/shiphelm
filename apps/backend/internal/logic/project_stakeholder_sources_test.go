package logic

import (
	"context"
	"reflect"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type projectStakeholderAttachmentStub struct {
	model.AttachmentsModel
	t *testing.T
}

func (s projectStakeholderAttachmentStub) FindByEntity(_ context.Context, entityType, entityID string, offset, _ int) ([]*model.Attachments, int64, error) {
	s.t.Helper()
	if entityType != "project-document" || entityID != "project-1" {
		s.t.Fatalf("unexpected attachment scope %s:%s", entityType, entityID)
	}
	switch offset {
	case 0:
		return []*model.Attachments{
			{Id: "upload", EntityType: "project-document", EntityId: "project-1", FileUrl: "https://objects.example.test/design.md"},
			{Id: "description", EntityType: "project", EntityId: "project-1", FileUrl: "https://objects.example.test/description.md"},
		}, 4, nil
	case 2:
		return []*model.Attachments{
			{Id: "link", EntityType: "project-document", EntityId: "project-1", FileUrl: "https://example.feishu.cn/docx/source"},
			{Id: "other-project", EntityType: "project-document", EntityId: "project-2", FileUrl: "https://example.feishu.cn/docx/excluded"},
		}, 4, nil
	default:
		s.t.Fatalf("unexpected page offset %d", offset)
		return nil, 0, nil
	}
}

func TestLoadProjectStakeholderSourcesProjectsOnlyDocumentsAndRequirementLeadIDs(t *testing.T) {
	conn, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	visible := db.Table("requirements AS visible").Where("visible.id = ?", "visible-1").Select("visible.id")
	mock.ExpectQuery(`SELECT DISTINCT "r"\."lead_business_id" FROM requirements AS r WHERE .*r\.project_id.*r\.deleted_at IS NULL.*r\.id IN \(SELECT visible\.id.*r\.lead_business_id IS NOT NULL.*ORDER BY r\.lead_business_id`).
		WithArgs("project-1", "visible-1").
		WillReturnRows(sqlmock.NewRows([]string{"lead_business_id"}).AddRow("lead-1").AddRow("lead-2"))

	got, err := loadProjectStakeholderSources(context.Background(), projectStakeholderAttachmentStub{t: t}, db, visible, "project-1")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, document := range got.Documents {
		ids = append(ids, document.Id)
	}
	if !reflect.DeepEqual(ids, []string{"upload", "link"}) {
		t.Fatalf("analysis document IDs = %v", ids)
	}
	if !reflect.DeepEqual(got.RequirementLeadBusinessIDs, []string{"lead-1", "lead-2"}) {
		t.Fatalf("lead candidates = %v", got.RequirementLeadBusinessIDs)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMergeProjectStakeholderBusinessesDeduplicatesWithoutChangingExisting(t *testing.T) {
	got := mergeProjectStakeholderBusinesses(
		[]string{"lead-1", "lead-2", "lead-2", "project-lead", "not-available"},
		[]string{"lead-2", "from-document", ""},
		[]string{"lead-1"},
		[]CollaborationBusinessOption{{ID: "lead-1"}, {ID: "lead-2"}, {ID: "from-document"}, {ID: "project-lead"}},
		"project-lead",
	)
	if !reflect.DeepEqual(got, []string{"lead-2", "from-document"}) {
		t.Fatalf("new collaboration business IDs = %v", got)
	}
}

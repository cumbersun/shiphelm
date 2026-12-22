package logic

import (
	"context"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestRemoveRestrictedRequirementTags_RemovesOnlyConfiguredCodes(t *testing.T) {
	tags := &recordingRequirementTagRepository{
		current: []repo.TagRecord{
			{ID: "tag-gatepay-l1", Code: "gatepay_l1_potential_impact"},
			{ID: "tag-promo", Code: "promo"},
			{ID: "tag-gatepay-l2", Code: "gatepay_l2_needs_change"},
		},
	}
	logic := NewTagLogic(context.Background(), &svc.ServiceContext{
		Config: config.Config{
			RequirementInteractionPolicy: config.RequirementInteractionPolicyConf{
				ControlledBusinessLineID: "business-a",
				RestrictedTagCodes:       []string{"gatepay_l1_potential_impact", "gatepay_l2_needs_change"},
			},
		},
		RequirementTagRepo: tags,
	})

	if err := logic.RemoveRestrictedRequirementTags("requirement-1", "business-b"); err != nil {
		t.Fatalf("RemoveRestrictedRequirementTags() error = %v", err)
	}
	if !equalStringSlices(tags.replacedIDs, []string{"tag-promo"}) {
		t.Fatalf("replaced tag IDs = %v, want [tag-promo]", tags.replacedIDs)
	}
}

func TestRemoveRestrictedRequirementTags_ControlledBusinessLineKeepsTags(t *testing.T) {
	tags := &recordingRequirementTagRepository{
		current: []repo.TagRecord{{ID: "tag-gatepay-l1", Code: "gatepay_l1_potential_impact"}},
	}
	logic := NewTagLogic(context.Background(), &svc.ServiceContext{
		Config: config.Config{
			RequirementInteractionPolicy: config.RequirementInteractionPolicyConf{
				ControlledBusinessLineID: "business-a",
				RestrictedTagCodes:       []string{"gatepay_l1_potential_impact"},
			},
		},
		RequirementTagRepo: tags,
	})

	if err := logic.RemoveRestrictedRequirementTags("requirement-1", "business-a"); err != nil {
		t.Fatalf("RemoveRestrictedRequirementTags() error = %v", err)
	}
	if tags.replaceCalls != 0 {
		t.Fatalf("Replace calls = %d, want 0", tags.replaceCalls)
	}
}

type recordingRequirementTagRepository struct {
	current      []repo.TagRecord
	replacedIDs  []string
	replaceCalls int
}

func (r *recordingRequirementTagRepository) ListByRequirementID(_ context.Context, _ string) ([]repo.TagRecord, error) {
	return append([]repo.TagRecord(nil), r.current...), nil
}

func (r *recordingRequirementTagRepository) ListByRequirementIDs(_ context.Context, requirementIDs []string) (map[string][]repo.TagRecord, error) {
	out := make(map[string][]repo.TagRecord, len(requirementIDs))
	for _, requirementID := range requirementIDs {
		out[requirementID] = append([]repo.TagRecord(nil), r.current...)
	}
	return out, nil
}

func (r *recordingRequirementTagRepository) Replace(_ context.Context, _ string, tagIDs []string, _ string) error {
	r.replaceCalls++
	r.replacedIDs = append([]string(nil), tagIDs...)
	return nil
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

type stubInteractionTagRepository struct{}

func (stubInteractionTagRepository) List(context.Context, repo.TagListFilter) ([]repo.TagRecord, int64, error) {
	return nil, 0, nil
}
func (stubInteractionTagRepository) Get(context.Context, string) (repo.TagRecord, error) {
	return repo.TagRecord{}, nil
}
func (stubInteractionTagRepository) FindVisibleByName(context.Context, string, string) (repo.TagRecord, error) {
	return repo.TagRecord{}, nil
}
func (stubInteractionTagRepository) Create(context.Context, repo.CreateTagInput) (repo.TagRecord, error) {
	return repo.TagRecord{}, nil
}
func (stubInteractionTagRepository) Update(context.Context, repo.UpdateTagInput) (repo.TagRecord, error) {
	return repo.TagRecord{}, nil
}
func (stubInteractionTagRepository) SoftDelete(context.Context, string) error { return nil }

func TestGetRequirementInteractionPolicy_NullLeadBusinessID(t *testing.T) {
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	query := `SELECT coalesce\(lead_business_id::text, ''\) FROM requirements WHERE id = \$1 AND deleted_at IS NULL`
	mock.ExpectQuery(query).WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"lead_business_id"}).AddRow(""))

	logic := NewTagLogic(context.Background(), &svc.ServiceContext{
		Config: config.Config{
			RequirementInteractionPolicy: config.RequirementInteractionPolicyConf{
				ControlledBusinessLineID: "business-a",
				RestrictedTagCodes:       []string{"gatepay_l1_potential_impact"},
			},
		},
		TagRepo:   stubInteractionTagRepository{},
		DefaultDB: gormDB,
	})
	view, err := logic.GetRequirementInteractionPolicy("req-1")
	if err != nil {
		t.Fatalf("GetRequirementInteractionPolicy() error = %v", err)
	}
	if view == nil {
		t.Fatal("view is nil")
	}
	if view.IsControlledBusinessLine {
		t.Fatal("IsControlledBusinessLine = true, want false for an unset lead business")
	}
	if !equalStringSlices(view.DisabledTagCodes, []string{"gatepay_l1_potential_impact"}) {
		t.Fatalf("DisabledTagCodes = %v, want configured restriction", view.DisabledTagCodes)
	}
	if len(view.HiddenDecisionCodes) != 0 {
		t.Fatalf("HiddenDecisionCodes = %v, want empty", view.HiddenDecisionCodes)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

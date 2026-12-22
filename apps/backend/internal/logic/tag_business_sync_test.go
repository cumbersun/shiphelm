package logic

import (
	"context"
	"database/sql"
	"reflect"
	"sort"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"

	"gorm.io/gorm"
)

func TestTagBusinessSyncMirrorsRequirementBusinessLines(t *testing.T) {
	db := openTerminateBusinessLineDB(t, true)
	ctx := context.Background()
	const requirementID = "req-1"
	rows := &replacementRequirementsModel{rows: map[string]*model.Requirements{
		requirementID: {
			Id:             requirementID,
			BusinessId:     sql.NullString{String: "init-biz", Valid: true},
			LeadBusinessId: sql.NullString{String: "lead-biz", Valid: true},
		},
	}}
	links := repo.NewBusinessLinkRepository(db)
	if err := links.ReplaceRequirementBusinesses(ctx, requirementID, []string{"manual-biz"}); err != nil {
		t.Fatal(err)
	}
	if err := model.ReplaceRequirementBusinessLines(ctx, db, requirementID, "init-biz", "lead-biz", []string{"manual-biz", "stale-biz"}); err != nil {
		t.Fatal(err)
	}
	mapping := &securityAcceptanceTagMappingStub{businessIDsByTagID: map[string][]string{
		"security-tag": {"appsec-biz", "lead-biz"},
	}}
	sync := NewTagBusinessSync(ctx, mapping, links, rows, db)

	if err := sync.SyncBusinessLinesByTags(requirementID, nil, []string{"security-tag"}); err != nil {
		t.Fatal(err)
	}
	assertMirroredCollaborations(t, ctx, db, links, requirementID, []string{"appsec-biz", "manual-biz"})

	if err := sync.SyncBusinessLinesByTags(requirementID, []string{"security-tag"}, nil); err != nil {
		t.Fatal(err)
	}
	assertMirroredCollaborations(t, ctx, db, links, requirementID, []string{"manual-biz"})

	if err := sync.RefreshBusinessLinesByTags(requirementID, []string{"security-tag"}); err != nil {
		t.Fatal(err)
	}
	assertMirroredCollaborations(t, ctx, db, links, requirementID, []string{"appsec-biz"})
}

func assertMirroredCollaborations(t *testing.T, ctx context.Context, db *gorm.DB, links repo.BusinessLinkRepository, requirementID string, want []string) {
	t.Helper()
	gotLinks, err := links.GetRequirementBusinessIDs(ctx, requirementID)
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(gotLinks)
	sort.Strings(want)
	if !reflect.DeepEqual(gotLinks, want) {
		t.Fatalf("requirement_business = %v, want %v", gotLinks, want)
	}
	lines, err := model.LoadRequirementBusinessLines(ctx, db, requirementID)
	if err != nil {
		t.Fatal(err)
	}
	if lines.BusinessID != "init-biz" || lines.LeadBusinessID != "lead-biz" || !reflect.DeepEqual(lines.BusinessIDs, want) {
		t.Fatalf("requirement_business_line = %+v, want collaborations %v", lines, want)
	}
}

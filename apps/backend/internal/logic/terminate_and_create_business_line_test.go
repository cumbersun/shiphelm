package logic

import (
	"context"
	"database/sql"
	"reflect"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openTerminateBusinessLineDB(t *testing.T, withLineTable bool) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`
CREATE TABLE requirement_business (
    requirement_id text NOT NULL,
    business_id text NOT NULL,
    created_at datetime NOT NULL
);
CREATE TABLE work_items (
    id text,
    requirement_id text,
    work_item_type text,
    deleted_at datetime
);
`).Error; err != nil {
		t.Fatal(err)
	}
	if !withLineTable {
		return db
	}
	if err := db.Exec(`
CREATE TABLE requirement_business_line (
    requirement_id text NOT NULL,
    business_id text NOT NULL,
    business_type text NOT NULL,
    created_at datetime NOT NULL,
    updated_at datetime NOT NULL,
    deleted_at datetime,
    PRIMARY KEY (requirement_id, business_id, business_type),
    CHECK (business_type IN ('INITIATOR', 'LEAD', 'COLLABORATION'))
);
`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func TestTerminateAndCreateMirrorsBusinessLines(t *testing.T) {
	for _, tc := range []struct {
		name           string
		selected, want []string
	}{
		{"does not infer initiator", []string{"collab-biz"}, []string{"collab-biz"}},
		{"preserves explicit initiator", []string{"init-biz", "lead-biz"}, []string{"init-biz"}},
		{"keeps empty collaboration", []string{}, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openTerminateBusinessLineDB(t, true)
			const oldID = "old"
			for _, id := range tc.selected {
				if err := db.Exec(
					`INSERT INTO requirement_business (requirement_id, business_id, created_at) VALUES (?, ?, ?)`,
					oldID, id, time.Now().UTC(),
				).Error; err != nil {
					t.Fatal(err)
				}
			}
			extra, err := writeExtraBucket(nil, lifecycleRequirementExtra{CreatorID: "creator-1"})
			if err != nil {
				t.Fatal(err)
			}
			rows := &replacementRequirementsModel{rows: map[string]*model.Requirements{
				oldID: {
					Id:             oldID,
					Title:          "Old",
					Status:         "ACTIVE",
					BusinessId:     sql.NullString{String: "init-biz", Valid: true},
					LeadBusinessId: sql.NullString{String: "lead-biz", Valid: true},
					CreatedBy:      nullableStringFromRaw("creator-1"),
					Extra:          extra,
				},
			}}
			ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "creator-1")
			service := &svc.ServiceContext{
				DefaultDB:        db,
				BusinessLinkRepo: repo.NewBusinessLinkRepository(db),
				ModelStores: svc.ModelStores{
					RequirementsModel:      rows,
					RequirementPhasesModel: &replacementTaskPhases{rows: map[string][]*model.RequirementPhases{}},
					RequirementNodesModel:  &replacementTaskNodes{rows: map[string][]*model.RequirementNodes{}},
					UsersModel:             &replacementUsersModel{},
				},
			}
			apiLogic := NewLifecycleAPILogic(ctx, service)
			_, newID, _, err := NewTerminateAndCreateLogic(ctx, service).terminateAndCreateInTx(apiLogic, oldID, "replace")
			if err != nil {
				t.Fatal(err)
			}
			created := rows.rows[newID]
			if created == nil || created.BusinessId.String != "init-biz" || created.LeadBusinessId.String != "lead-biz" {
				t.Fatalf("new requirement lost business roles: %+v", created)
			}
			lines, err := model.LoadRequirementBusinessLines(ctx, db, newID)
			if err != nil {
				t.Fatal(err)
			}
			if lines.BusinessID != "init-biz" || lines.LeadBusinessID != "lead-biz" || !reflect.DeepEqual(lines.BusinessIDs, tc.want) {
				t.Fatalf("requirement_business_line = %+v", lines)
			}
			legacy, err := service.BusinessLinkRepo.GetRequirementBusinessIDs(ctx, newID)
			if err != nil || !reflect.DeepEqual(normalizeRequirementCollaborationBusinessIDs(legacy, "lead-biz"), tc.want) {
				t.Fatalf("legacy collaboration = %v, err = %v, want %v", legacy, err, tc.want)
			}

			var oldLines int64
			if err := db.Model(&model.RequirementBusinessLine{}).Where("requirement_id = ?", oldID).Count(&oldLines).Error; err != nil {
				t.Fatal(err)
			}
			if oldLines != 0 {
				t.Fatalf("old requirement business lines were rewritten: %d", oldLines)
			}
		})
	}
}

func TestTerminateAndCreateBusinessLineWriteFailureKeepsOldRequirement(t *testing.T) {
	db := openTerminateBusinessLineDB(t, false)
	const oldID = "old"
	extra, err := writeExtraBucket(nil, lifecycleRequirementExtra{CreatorID: "creator-1"})
	if err != nil {
		t.Fatal(err)
	}
	rows := &replacementRequirementsModel{rows: map[string]*model.Requirements{
		oldID: {
			Id:             oldID,
			Title:          "Old",
			Status:         "ACTIVE",
			BusinessId:     sql.NullString{String: "init-biz", Valid: true},
			LeadBusinessId: sql.NullString{String: "lead-biz", Valid: true},
			CreatedBy:      nullableStringFromRaw("creator-1"),
			Extra:          extra,
		},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "creator-1")
	service := &svc.ServiceContext{
		DefaultDB:        db,
		BusinessLinkRepo: repo.NewBusinessLinkRepository(db),
		ModelStores: svc.ModelStores{
			RequirementsModel:      rows,
			RequirementPhasesModel: &replacementTaskPhases{rows: map[string][]*model.RequirementPhases{}},
			RequirementNodesModel:  &replacementTaskNodes{rows: map[string][]*model.RequirementNodes{}},
			UsersModel:             &replacementUsersModel{},
		},
	}
	apiLogic := NewLifecycleAPILogic(ctx, service)
	_, _, _, err = NewTerminateAndCreateLogic(ctx, service).terminateAndCreateInTx(apiLogic, oldID, "replace")
	if err == nil || !strings.Contains(err.Error(), "requirement_business_line") {
		t.Fatalf("expected requirement_business_line write failure, got %v", err)
	}
	if rows.rows[oldID].Status != "ACTIVE" {
		t.Fatalf("old requirement status = %s, want ACTIVE", rows.rows[oldID].Status)
	}
}

func TestTerminateAndCreateBusinessLineReadFailureKeepsOldRequirement(t *testing.T) {
	db := openTerminateBusinessLineDB(t, true)
	if err := db.Exec("DROP TABLE requirement_business").Error; err != nil {
		t.Fatal(err)
	}
	extra, err := writeExtraBucket(nil, lifecycleRequirementExtra{CreatorID: "creator-1"})
	if err != nil {
		t.Fatal(err)
	}
	rows := &replacementRequirementsModel{rows: map[string]*model.Requirements{
		"old": {Id: "old", Status: "ACTIVE", CreatedBy: nullableStringFromRaw("creator-1"), Extra: extra},
	}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "creator-1")
	service := &svc.ServiceContext{
		DefaultDB: db, BusinessLinkRepo: repo.NewBusinessLinkRepository(db),
		ModelStores: svc.ModelStores{RequirementsModel: rows},
	}
	_, _, _, err = NewTerminateAndCreateLogic(ctx, service).terminateAndCreateInTx(nil, "old", "replace")
	if err == nil || !strings.Contains(err.Error(), "load requirement_business links") {
		t.Fatalf("expected collaboration read failure, got %v", err)
	}
	if len(rows.rows) != 1 || rows.rows["old"].Status != "ACTIVE" {
		t.Fatalf("read failure changed requirements: %+v", rows.rows)
	}
}

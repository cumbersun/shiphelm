package model

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func openRequirementBusinessLineDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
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
CREATE UNIQUE INDEX uk_requirement_business_line_initiator
    ON requirement_business_line (requirement_id)
    WHERE business_type = 'INITIATOR' AND deleted_at IS NULL;
CREATE UNIQUE INDEX uk_requirement_business_line_lead
    ON requirement_business_line (requirement_id)
    WHERE business_type = 'LEAD' AND deleted_at IS NULL;
`).Error; err != nil {
		t.Fatal(err)
	}
	return db
}

func TestReplaceRequirementBusinessLinesMirrorsRoles(t *testing.T) {
	db := openRequirementBusinessLineDB(t)
	ctx := context.Background()
	const requirementID = "req-1"

	if err := ReplaceRequirementBusinessLines(ctx, db, requirementID, "A", "A", []string{"A", "B", "B", " "}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRequirementBusinessLines(ctx, db, requirementID)
	if err != nil {
		t.Fatal(err)
	}
	if got.BusinessID != "A" || got.LeadBusinessID != "A" {
		t.Fatalf("initiator/lead = %q/%q, want A/A", got.BusinessID, got.LeadBusinessID)
	}
	if len(got.BusinessIDs) != 1 || got.BusinessIDs[0] != "B" {
		t.Fatalf("collaboration = %#v, want [B]", got.BusinessIDs)
	}

	var active int64
	if err := db.Model(&RequirementBusinessLine{}).Where("requirement_id = ? AND deleted_at IS NULL", requirementID).Count(&active).Error; err != nil {
		t.Fatal(err)
	}
	if active != 3 {
		t.Fatalf("active rows = %d, want 3 (INITIATOR, LEAD, COLLABORATION)", active)
	}
}

func TestReplaceRequirementBusinessLinesSoftDeletesAndRevives(t *testing.T) {
	db := openRequirementBusinessLineDB(t)
	ctx := context.Background()
	const requirementID = "req-1"

	if err := ReplaceRequirementBusinessLines(ctx, db, requirementID, "", "A", []string{"B"}); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceRequirementBusinessLines(ctx, db, requirementID, "", "B", []string{"C"}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadRequirementBusinessLines(ctx, db, requirementID)
	if err != nil {
		t.Fatal(err)
	}
	if got.BusinessID != "" || got.LeadBusinessID != "B" {
		t.Fatalf("initiator/lead = %q/%q, want empty/B", got.BusinessID, got.LeadBusinessID)
	}
	if len(got.BusinessIDs) != 1 || got.BusinessIDs[0] != "C" {
		t.Fatalf("collaboration = %#v, want [C]", got.BusinessIDs)
	}

	var leadA RequirementBusinessLine
	if err := db.Where("requirement_id = ? AND business_id = ? AND business_type = ?", requirementID, "A", RequirementBusinessTypeLead).Take(&leadA).Error; err != nil {
		t.Fatal(err)
	}
	if !leadA.DeletedAt.Valid {
		t.Fatal("previous LEAD=A should be soft-deleted")
	}
	var collabB RequirementBusinessLine
	if err := db.Where("requirement_id = ? AND business_id = ? AND business_type = ?", requirementID, "B", RequirementBusinessTypeCollaboration).Take(&collabB).Error; err != nil {
		t.Fatal(err)
	}
	if !collabB.DeletedAt.Valid {
		t.Fatal("previous COLLABORATION=B should be soft-deleted after it becomes lead")
	}

	if err := ReplaceRequirementBusinessLines(ctx, db, requirementID, "", "A", nil); err != nil {
		t.Fatal(err)
	}
	revived, err := LoadRequirementBusinessLines(ctx, db, requirementID)
	if err != nil {
		t.Fatal(err)
	}
	if revived.LeadBusinessID != "A" || len(revived.BusinessIDs) != 0 {
		t.Fatalf("revived = %+v, want lead A and no collaboration", revived)
	}
	if err := db.Where("requirement_id = ? AND business_id = ? AND business_type = ? AND deleted_at IS NULL", requirementID, "A", RequirementBusinessTypeLead).Take(&leadA).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReplaceRequirementBusinessLinesRollsBackWithCallerTransaction(t *testing.T) {
	db := openRequirementBusinessLineDB(t)
	ctx := context.Background()
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := ReplaceRequirementBusinessLines(ctx, tx, "req-1", "", "A", []string{"B"}); err != nil {
			return err
		}
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("expected caller transaction to fail")
	}
	var count int64
	if err := db.Model(&RequirementBusinessLine{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("rows left after rollback = %d, want 0", count)
	}
}

func TestRequirementBusinessLinesAllowInitiatorCollaboration(t *testing.T) {
	for _, initiator := range []string{"A", "C"} {
		t.Run(initiator, func(t *testing.T) {
			db := openRequirementBusinessLineDB(t)
			ctx := context.Background()
			for _, selected := range [][]string{{initiator, "B", initiator}, {}} {
				if err := ReplaceRequirementBusinessLines(ctx, db, "req-rule", initiator, "B", selected); err != nil {
					t.Fatal(err)
				}
				got, err := LoadRequirementBusinessLines(ctx, db, "req-rule")
				if err != nil {
					t.Fatal(err)
				}
				batch, err := LoadRequirementBusinessLinesByRequirementIDs(ctx, db, []string{"req-rule"})
				if err != nil {
					t.Fatal(err)
				}
				want := []string{}
				if len(selected) > 0 {
					want = []string{initiator}
				}
				if got.BusinessID != initiator || got.LeadBusinessID != "B" || !reflect.DeepEqual(got.BusinessIDs, want) || !reflect.DeepEqual(batch["req-rule"], got) {
					t.Fatalf("single=%+v batch=%+v want collaborators=%v", got, batch, want)
				}
			}
		})
	}
}

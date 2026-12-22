package logic

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type acceptanceMovedWorkItem struct {
	model.WorkItemsModel
	db       *gorm.DB
	scenario string
	calls    int
}

func (m *acceptanceMovedWorkItem) FindOne(ctx context.Context, id string) (*model.WorkItems, error) {
	m.calls++
	var row struct{ ID, RequirementID, Title, Status string }
	found := m.db.WithContext(ctx).Raw(`SELECT id,requirement_id,title,status FROM work_items WHERE id=? AND deleted_at IS NULL`, id).Scan(&row)
	if found.Error != nil {
		return nil, found.Error
	}
	if found.RowsAffected == 0 {
		return nil, model.ErrNotFound
	}
	out := &model.WorkItems{Id: row.ID, RequirementId: row.RequirementID, Title: row.Title, Status: row.Status, WorkItemType: "task"}
	if m.calls == 1 {
		switch m.scenario {
		case "moved":
			if err := m.db.Exec(`UPDATE work_items SET requirement_id=? WHERE id=?`, uuid.NewString(), id).Error; err != nil {
				return nil, err
			}
		case "deleted":
			if err := m.db.Exec(`UPDATE work_items SET deleted_at=clock_timestamp() WHERE id=?`, id).Error; err != nil {
				return nil, err
			}
		case "case only":
			out.RequirementId = strings.ToUpper(out.RequirementId)
		}
	}
	return out, nil
}

type acceptanceRequirementBoundary struct {
	model.RequirementsModel
	calls int
	stop  error
}

func (r *acceptanceRequirementBoundary) FindOne(context.Context, string) (*model.Requirements, error) {
	r.calls++
	return nil, r.stop
}

// Authoritative SQL re-reads without a review source lock; parent validation is a boundary
// sentinel proving a moved work item stops before touching the unlocked parent.
func TestAcceptanceWorkItemMutationRejectsChangedRequirementPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated acceptance fixture")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var name string
	var marker bool
	if err := db.Raw(`SELECT current_database(),to_regclass('public.acceptance_test_events') IS NOT NULL`).Row().Scan(&name, &marker); err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("isolated fixture required", err)
	}
	for _, operation := range []string{"patch", "delete"} {
		for _, scenario := range []string{"moved", "deleted", "unchanged", "case only"} {
			t.Run(operation+"/"+scenario, func(t *testing.T) {
				tx := db.Begin()
				if tx.Error != nil {
					t.Fatal(tx.Error)
				}
				defer tx.Rollback()
				var item struct{ ID, RequirementID string }
				if err := tx.Raw(`SELECT id,requirement_id FROM work_items WHERE title='PD验收' AND deleted_at IS NULL ORDER BY id LIMIT 1`).Scan(&item).Error; err != nil || item.ID == "" {
					t.Fatal("fixture missing", err)
				}
				stop := errors.New("parent boundary reached")
				parent := &acceptanceRequirementBoundary{stop: stop}
				work := &acceptanceMovedWorkItem{db: tx, scenario: scenario}
				service := &svc.ServiceContext{DefaultDB: tx}
				service.WorkItemsModel = work
				service.RequirementsModel = parent
				before := int64(0)
				if err := tx.Table("product_acceptance_candidate_revisions").Where("requirement_id=?", item.RequirementID).Count(&before).Error; err != nil {
					t.Fatal(err)
				}
				mutation := NewWorkItemService(context.Background(), service)
				var mutationErr error
				if operation == "patch" {
					_, mutationErr = mutation.patchRow(item.ID, &types.PatchWorkItemRequest{})
				} else {
					mutationErr = mutation.deleteRow(item.ID)
				}
				want, calls := stop, 1
				if scenario == "moved" {
					want = ErrWorkItemMutationConflict
					calls = 0
				} else if scenario == "deleted" {
					want = model.ErrNotFound
					calls = 0
				}
				if !errors.Is(mutationErr, want) || parent.calls != calls || work.calls != 2 {
					t.Fatalf("result=%v parent calls=%d reads=%d want=%v/%d/2", mutationErr, parent.calls, work.calls, want, calls)
				}
				var after int64
				if err := tx.Table("product_acceptance_candidate_revisions").Where("requirement_id=?", item.RequirementID).Count(&after).Error; err != nil {
					t.Fatal(err)
				}
				if before != after {
					t.Fatal("rejected or boundary-stopped mutation changed eligibility")
				}
				// A stopped mutation must not hold the retired requirement advisory lock.
				probe := db.Begin()
				if probe.Error != nil {
					t.Fatal(probe.Error)
				}
				defer probe.Rollback()
				var acquired bool
				if err := probe.Raw(`SELECT pg_try_advisory_xact_lock(hashtextextended(?,0))`, "product_acceptance/"+item.RequirementID).Scan(&acquired).Error; err != nil || !acquired {
					t.Fatalf("retired source lock still held: acquired=%v err=%v", acquired, err)
				}
			})
		}
	}
}

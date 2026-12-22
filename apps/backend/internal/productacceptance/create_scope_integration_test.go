package productacceptance

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Creation fixtures explicitly provide a valid frozen destination; no runtime
// validation is bypassed, and existing inactive/deleted rows are not repaired.
func seedCreationScope(t *testing.T, db *gorm.DB, space, business string) {
	t.Helper()
	if err := db.Exec(`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE') ON CONFLICT(id) DO NOTHING`, space).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO space_business(space_id,business_id) SELECT ?::uuid,?::uuid WHERE NOT EXISTS(SELECT 1 FROM space_business WHERE space_id=? AND business_id=? AND deleted_at IS NULL)`, space, business, space, business).Error; err != nil {
		t.Fatal(err)
	}
}

func seedRequirementScope(t *testing.T, db *gorm.DB, requirement string, typedBusiness ...string) {
	t.Helper()
	var scope struct{ SpaceID, BusinessID string }
	if err := db.Raw(`SELECT p.space_id::text AS space_id,r.lead_business_id::text AS business_id FROM requirements r JOIN projects p ON p.id=r.project_id WHERE r.id=?`, requirement).Scan(&scope).Error; err != nil {
		t.Fatal(err)
	}
	if len(typedBusiness) > 0 {
		scope.BusinessID = typedBusiness[0]
	}
	if scope.SpaceID == "" || scope.BusinessID == "" {
		t.Fatal("valid fixture scope missing", requirement)
	}
	seedCreationScope(t, db, scope.SpaceID, scope.BusinessID)
}

func testCreationScopeConcurrency(t *testing.T, db *gorm.DB, kind string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	space, business, req, reviewer, sel := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	seedCreationScope(t, db, space, business)
	facts := FrozenFacts{RequirementID: req, RequirementNo: "REQ-SCOPE-RACE", Title: "scope race", SpaceID: space, BusinessID: business, ExecutionPDID: uuid.NewString(), SnapshotIDs: []string{uuid.NewString()}}
	body, err := json.Marshal(facts)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{reviewer}},
		{`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, []any{business}},
		{`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, []any{req}},
		{`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state) VALUES (?,?,1,'leader','manual',?::jsonb,'{}',?,'assigned')`, []any{sel, req, string(body), reviewer}},
	} {
		if err := db.Exec(q.sql, q.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	creatorPID := make(chan int, 1)
	created := make(chan error, 1)
	resume := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(resume) }) }
	defer func() { release(); cancel(); <-created }()
	go func() {
		_, err := NewStore(db).CreateReview(ctx, CreateReviewInput{SelectionID: sel, RequirementURL: "https://codrive.test/board/" + req}, func(tx *gorm.DB, event Event) error {
			var pid int
			if err := tx.Raw(`SELECT pg_backend_pid()`).Scan(&pid).Error; err != nil {
				return err
			}
			creatorPID <- pid
			select {
			case <-resume:
				return tx.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		created <- err
		close(created)
	}()
	var creator int
	select {
	case creator = <-creatorPID:
	case err := <-created:
		t.Fatal("creation ended before scope barrier", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	type outcome struct {
		err       error
		published bool
	}
	written := make(chan outcome, 1)
	writerPID := make(chan int, 1)
	go func() {
		tx := db.WithContext(ctx).Begin()
		defer tx.Rollback()
		if tx.Error != nil {
			written <- outcome{err: tx.Error}
			close(written)
			return
		}
		var pid int
		if err := tx.Raw(`SELECT pg_backend_pid()`).Scan(&pid).Error; err != nil {
			written <- outcome{err: err}
			close(written)
			return
		}
		writerPID <- pid
		var err error
		switch kind {
		case "business":
			err = tx.Exec(`UPDATE business SET status='INACTIVE' WHERE id=?`, business).Error
		case "space":
			err = tx.Exec(`UPDATE spaces SET deleted_at=clock_timestamp() WHERE id=?`, space).Error
		case "binding":
			err = tx.Exec(`UPDATE space_business SET deleted_at=clock_timestamp() WHERE space_id=? AND business_id=?`, space, business).Error
		}
		var count int64
		if err == nil {
			err = tx.Table("mission_acceptance_records").Where("selection_id=?", sel).Count(&count).Error
		}
		if err == nil {
			err = tx.Commit().Error
		}
		written <- outcome{err: err, published: count == 1}
		close(written)
	}()
	defer func() { release(); cancel(); <-written }()
	var writer int
	select {
	case writer = <-writerPID:
	case out := <-written:
		t.Fatal("scope writer did not start", out.err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	for {
		select {
		case out := <-written:
			t.Fatal("scope change escaped creation transaction", out.err)
		default:
		}
		var blocked bool
		if err := db.Raw(`SELECT ?=ANY(pg_blocking_pids(?))`, creator, writer).Scan(&blocked).Error; err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case <-poll.C:
		case <-ctx.Done():
			t.Fatal("scope writer never waited for creation")
		}
	}
	release()
	if err := <-created; err != nil {
		t.Fatal(err)
	}
	result := <-written
	if result.err != nil || !result.published {
		t.Fatal("scope writer resumed before review committed", result.err, result.published)
	}
}

func testCreationScope(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	for _, scenario := range []string{"missing_space", "inactive_space", "deleted_space", "inactive_business", "wrong_space", "deleted_binding", "scope_change_before_commit", "valid_scope"} {
		t.Run(scenario, func(t *testing.T) {
			tx := db.Begin()
			defer tx.Rollback()
			req, sel, space, business, reviewer := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			facts := FrozenFacts{RequirementID: req, RequirementNo: "REQ-SCOPE", Title: "scope", SpaceID: space, BusinessID: business, ExecutionPDID: uuid.NewString(), SnapshotIDs: []string{uuid.NewString()}}
			body, err := json.Marshal(facts)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range []struct {
				sql  string
				args []any
			}{
				{`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, []any{reviewer}},
				{`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, []any{business}},
				{`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE')`, []any{space}},
				{`INSERT INTO space_business(space_id,business_id) VALUES (?,?)`, []any{space, business}},
				{`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, []any{req}},
				{`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,reviewer_id,assignment_state) VALUES (?,?,1,'leader','manual',?::jsonb,'{}',?,'assigned')`, []any{sel, req, string(body), reviewer}},
			} {
				if err := tx.Exec(q.sql, q.args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			switch scenario {
			case "missing_space":
				err = tx.Exec(`DELETE FROM spaces WHERE id=?`, space).Error
			case "inactive_space":
				err = tx.Exec(`UPDATE spaces SET status='INACTIVE' WHERE id=?`, space).Error
			case "deleted_space":
				err = tx.Exec(`UPDATE spaces SET deleted_at=clock_timestamp() WHERE id=?`, space).Error
			case "inactive_business":
				err = tx.Exec(`UPDATE business SET status='INACTIVE' WHERE id=?`, business).Error
			case "wrong_space":
				err = tx.Exec(`UPDATE space_business SET space_id=? WHERE business_id=?`, uuid.NewString(), business).Error
			case "deleted_binding":
				err = tx.Exec(`UPDATE space_business SET deleted_at=clock_timestamp() WHERE business_id=?`, business).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			var eventID string
			got, err := NewStore(tx).CreateReview(ctx, CreateReviewInput{SelectionID: sel, RequirementURL: "https://codrive.test/board/" + req}, func(db *gorm.DB, event Event) error {
				eventID = event.ID
				if err := db.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error; err != nil {
					return err
				}
				if scenario == "scope_change_before_commit" {
					return db.Exec(`UPDATE space_business SET deleted_at=clock_timestamp() WHERE business_id=?`, business).Error
				}
				return nil
			})
			if scenario == "valid_scope" {
				if err != nil || got == nil || got.SpaceID != space {
					t.Fatal("valid scope rejected", got, err)
				}
				return
			}
			if !errors.Is(err, ErrInvalidState) {
				t.Fatal("invalid frozen scope published", scenario, got, err)
			}
			for _, table := range []string{"missions", "mission_members", "mission_business", "mission_acceptance_records", "product_acceptance_deliveries"} {
				var count int64
				query := tx.Table(table)
				if table == "missions" {
					query = query.Where("space_id=?", space)
				} else if table == "mission_members" {
					query = query.Where("user_id=?", reviewer)
				} else if table == "mission_business" {
					query = query.Where("business_id=?", business)
				} else if table == "mission_acceptance_records" {
					query = query.Where("selection_id=?", sel)
				} else {
					query = query.Where("event_key=?", eventID)
				}
				if err := query.Count(&count).Error; err != nil || count != 0 {
					t.Fatal("invalid scope left writes", table, count, err)
				}
			}
			var events int64
			if err := tx.Table("acceptance_test_events").Where("id::text=?", eventID).Count(&events).Error; err != nil || events != 0 {
				t.Fatal("scope error leaked event", events, err)
			}
			var retained SelectionRecord
			if err := tx.Where("id=?", sel).Take(&retained).Error; err != nil || retained.MissionID != nil || retained.ReviewerID == nil || *retained.ReviewerID != reviewer || retained.Mode != "manual" {
				t.Fatal("scope error changed frozen selection", retained, err)
			}
		})
	}
	for _, kind := range []string{"business", "space", "binding"} {
		t.Run("concurrent "+kind+" waits for creation commit", func(t *testing.T) {
			testCreationScopeConcurrency(t, db, kind)
		})
	}

}

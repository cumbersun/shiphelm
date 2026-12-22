package productacceptance

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func testOwnerSpace(t *testing.T, db *gorm.DB) {
	ctx := context.Background()
	store := NewStore(db)
	good, wrong, pmo, pd, business, space, otherSpace := uuid.NewString(), "00000000-0000-4000-8000-000000000031", uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	seedCreationScope(t, db, space, business)
	var role string
	if err := db.Raw(`SELECT id FROM roles WHERE role_key='PD' AND status='ACTIVE' LIMIT 1`).Scan(&role).Error; err != nil {
		t.Fatal(err)
	}
	exec := func(t *testing.T, q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(t, `INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business)
	exec(t, `INSERT INTO spaces(id,status) VALUES (?,'ACTIVE')`, otherSpace)
	for _, person := range []struct{ id, space string }{{good, space}, {wrong, otherSpace}} {
		exec(t, `INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, person.id)
		exec(t, `INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, person.id)
		exec(t, `INSERT INTO user_roles(id,user_id,role_id,created_at) VALUES (?,?,?,clock_timestamp())`, uuid.NewString(), person.id, role)
		exec(t, `INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, person.id, business, person.space)
		exec(t, `INSERT INTO resource_pool_business_owners(user_id,business_id) VALUES (?,?)`, person.id, business)
	}
	exec(t, `INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, pmo)
	makeSelection := func(t *testing.T) string {
		t.Helper()
		req, selection := uuid.NewString(), uuid.NewString()
		pmoRole := uuid.NewString()
		exec(t, `INSERT INTO roles(id,role_key,status) VALUES (?,'PMO','ACTIVE')`, pmoRole)
		exec(t, `INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type) VALUES (?,?,?,?,'PARTICIPANT')`, uuid.NewString(), req, pmo, pmoRole)
		facts := FrozenFacts{RequirementID: req, RequirementNo: "REQ-OWNER-SPACE", Title: "Owner space", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}}
		body, err := json.Marshal(facts)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, `INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
		exec(t, `INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,1,'owner','manual',?::jsonb,'{}')`, selection, req, string(body))
		return selection
	}
	t.Run("roster excludes membership in unrelated space", func(t *testing.T) {
		roster, err := store.ResolveRoster(ctx, nil, pmo, []string{business})
		if err != nil || len(roster.Owners[business]) != 1 || roster.Owners[business][0] != good {
			t.Fatal("cross-space Owner entered roster", roster.Owners, err)
		}
	})
	t.Run("allocation matches requirement space inside frozen roster", func(t *testing.T) {
		// Even if a business has two effective links, each candidate uses its
		// own frozen workspace. The wrong-space Owner has the lower stable ID.
		exec(t, `INSERT INTO space_business(space_id,business_id) VALUES (?,?)`, otherSpace, business)
		roster, err := store.ResolveRoster(ctx, nil, pmo, []string{business})
		if err != nil {
			t.Fatal(err)
		}
		req, selection := uuid.NewString(), uuid.NewString()
		facts := FrozenFacts{RequirementID: req, RequirementNo: "REQ-OWNER-SPACE", Title: "Owner space", SpaceID: space, BusinessID: business, ExecutionPDID: pd, SnapshotIDs: []string{uuid.NewString()}}
		body, err := json.Marshal(facts)
		if err != nil {
			t.Fatal(err)
		}
		exec(t, `INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
		exec(t, `INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,1,'owner','manual',?::jsonb,'{}')`, selection, req, string(body))
		assignment, err := store.AssignSelection(ctx, selection, roster, "", 0, time.Now().UTC())
		if err != nil || assignment.ReviewerID != good || assignment.PendingPMO {
			t.Fatal("assigned Owner from another space", assignment, err)
		}
	})
	t.Run("multiple space evidence does not duplicate allocation candidates", func(t *testing.T) {
		exec(t, `INSERT INTO resource_pool_businesses(user_id,business_id,space_id) VALUES (?,?,?)`, good, business, otherSpace)
		roster, err := store.ResolveRoster(ctx, nil, pmo, []string{business})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, id := range roster.Owners[business] {
			if id == good {
				count++
			}
		}
		if count != 1 {
			t.Fatal("Owner with two memberships counted twice", roster.Owners)
		}
		assignment, err := store.AssignSelection(ctx, makeSelection(t), roster, "", 0, time.Now().UTC())
		if err != nil || assignment.ReviewerID != good {
			t.Fatal("multi-space Owner allocation failed", assignment, err)
		}
	})
	t.Run("no Owner in frozen space routes to designated PMO", func(t *testing.T) {
		exec(t, `DELETE FROM resource_pool_businesses WHERE user_id=? AND space_id=?`, good, space)
		roster, err := store.ResolveRoster(ctx, nil, pmo, []string{business})
		if err != nil {
			t.Fatal(err)
		}
		assignment, err := store.AssignSelection(ctx, makeSelection(t), roster, "", 0, time.Now().UTC())
		if err != nil || assignment.ReviewerID != pmo || !assignment.PendingPMO {
			t.Fatal("cross-space Owner replaced PMO fallback", assignment, err)
		}
	})
	t.Run("missing frozen space evidence remains a private error", func(t *testing.T) {
		roster, err := store.ResolveRoster(ctx, nil, pmo, []string{business})
		if err != nil {
			t.Fatal(err)
		}
		delete(roster.OwnerIdentities, business)
		selection := makeSelection(t)
		if _, err := store.AssignSelection(ctx, selection, roster, "", 0, time.Now().UTC()); err == nil {
			t.Fatal("incomplete evidence silently allocated")
		}
		var row SelectionRecord
		if err := db.Where("id=?", selection).Take(&row).Error; err != nil || row.ReviewerID != nil {
			t.Fatal("failed evidence persisted an assignment", row, err)
		}
	})
}

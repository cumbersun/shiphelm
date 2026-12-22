package productacceptance

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestOwnerParentFallbackPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_OWNER_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL test database")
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
	for _, tc := range []struct {
		name, childOwner, parentOwner, parentStatus string
		wrongSpace                                  bool
		want                                        string
	}{
		{"missing child owner inherits parent", "", "parent", "ACTIVE", false, "parent"},
		{"child owner takes priority", "child", "parent", "ACTIVE", false, "child"},
		{"configured inactive child does not inherit", "inactive", "parent", "ACTIVE", false, ""},
		{"configured self child does not inherit", "pd", "parent", "ACTIVE", false, ""},
		{"self parent fails creation", "", "pd", "ACTIVE", false, ""},
		{"missing parent owner fails creation", "", "", "ACTIVE", false, ""},
		{"inactive parent owner fails creation", "", "inactive", "ACTIVE", false, ""},
		{"inactive parent business not inherited", "", "parent", "INACTIVE", false, ""},
		{"parent owner from another space not inherited", "", "parent", "ACTIVE", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tx := db.Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			exec := func(q string, args ...any) {
				t.Helper()
				if err := tx.Exec(q, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			exec(`CREATE TEMP TABLE users(id uuid,status text,user_key text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE business(id uuid,parent_id uuid,status text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE spaces(id uuid,status text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE space_business(space_id uuid,business_id uuid,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE resource_pool_profiles(user_id uuid,in_sync_scope boolean,employment_status text) ON COMMIT DROP;
CREATE TEMP TABLE resource_pool_businesses(user_id uuid,business_id uuid,space_id uuid) ON COMMIT DROP;
CREATE TEMP TABLE resource_pool_business_owners(user_id uuid,business_id uuid) ON COMMIT DROP;
CREATE TEMP TABLE roles(id uuid,role_key text,status text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE user_roles(id uuid,user_id uuid,role_id uuid,created_at timestamptz,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_participants(requirement_id uuid,user_id uuid,role_id uuid,member_type text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE missions(id uuid PRIMARY KEY,status text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE mission_acceptance_records(mission_id uuid,reviewer_id uuid,role text) ON COMMIT DROP;
CREATE TEMP TABLE product_acceptance_selections(id uuid,run_id uuid,requirement_id uuid,role text,mode text,frozen_facts jsonb,effective_reviewer_id uuid,reviewer_id uuid,assignment_state text,assignment_reason text,mission_id uuid,state text,reservation_active boolean,assigned_at timestamptz,assignment_snapshot jsonb,updated_at timestamptz) ON COMMIT DROP`)
			receiptDDL := strings.ReplaceAll(reviewTableDDL(t, "product_acceptance_action_receipts"), "public.", "")
			receiptDDL = strings.Replace(receiptDDL, "CREATE TABLE IF NOT EXISTS", "CREATE TEMP TABLE", 1)
			exec(receiptDDL)
			parent, child, space, otherSpace, req, selection, pdRole, pmoRole := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			people := map[string]string{}
			for _, name := range []string{"parent", "child", "pd", "pmo", "inactive"} {
				id := uuid.NewString()
				people[name] = id
				status := "ACTIVE"
				if name == "inactive" {
					status = "INACTIVE"
				}
				exec(`INSERT INTO users VALUES (?,?,?,NULL)`, id, status, name)
				exec(`INSERT INTO resource_pool_profiles VALUES (?,true,'ACTIVE')`, id)
				exec(`INSERT INTO user_roles VALUES (?,?,?,now(),NULL)`, uuid.NewString(), id, pdRole)
			}
			exec(`INSERT INTO roles VALUES (?,'PD','ACTIVE',NULL),(?,'PMO','ACTIVE',NULL)`, pdRole, pmoRole)
			exec(`INSERT INTO business VALUES (?,NULL,?,NULL),(?,?,'ACTIVE',NULL)`, parent, tc.parentStatus, child, parent)
			exec(`INSERT INTO spaces VALUES (?,'ACTIVE',NULL),(?,'ACTIVE',NULL)`, space, otherSpace)
			exec(`INSERT INTO space_business VALUES (?,?,NULL),(?,?,NULL),(?,?,NULL)`, space, parent, space, child, otherSpace, parent)
			for _, owner := range []struct{ name, business string }{{tc.parentOwner, parent}, {tc.childOwner, child}} {
				if owner.name == "" {
					continue
				}
				ownerSpace := space
				if tc.wrongSpace && owner.business == parent {
					ownerSpace = otherSpace
				}
				exec(`INSERT INTO resource_pool_business_owners VALUES (?,?)`, people[owner.name], owner.business)
				exec(`INSERT INTO resource_pool_businesses VALUES (?,?,?)`, people[owner.name], owner.business, ownerSpace)
			}
			exec(`INSERT INTO requirement_participants VALUES (?,?,?,'PARTICIPANT',NULL)`, req, people["pmo"], pmoRole)
			facts, _ := json.Marshal(FrozenFacts{RequirementID: req, BusinessID: child, SpaceID: space, ExecutionPDID: people["pd"]})
			exec(`INSERT INTO product_acceptance_selections(id,requirement_id,role,mode,frozen_facts) VALUES (?,?,'owner','mandatory',?::jsonb)`, selection, req, string(facts))
			store := &Store{db: tx, inTx: true, now: time.Now}
			roster, err := store.ResolveRoster(context.Background(), nil, "", []string{child})
			if err != nil {
				t.Fatal(err)
			}
			got, err := store.AssignSelection(context.Background(), selection, roster, "", 0, time.Now())
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), "no_non_self_owner") || got.ReviewerID != "" || got.PendingPMO {
					t.Fatalf("unavailable Owner must fail without PMO fallback: %+v %v", got, err)
				}
				return
			}
			if err != nil || got.ReviewerID != people[tc.want] || got.PendingPMO {
				t.Fatalf("wrong Owner assignment: %+v want=%s roster=%+v err=%v", got, tc.want, roster, err)
			}
			var saved SelectionRecord
			if err := tx.Where("id=?", selection).Take(&saved).Error; err != nil {
				t.Fatal(err)
			}
			if err := store.validateCreationReviewer(context.Background(), saved, FrozenFacts{BusinessID: child, SpaceID: space}); err != nil {
				t.Fatalf("assigned Owner failed creation validation: %v", err)
			}
			// A new child configuration must not silently reassign a locked parent.
			if tc.name == "missing child owner inherits parent" {
				exec(`INSERT INTO resource_pool_business_owners VALUES (?,?)`, people["child"], child)
				exec(`INSERT INTO resource_pool_businesses VALUES (?,?,?)`, people["child"], child, space)
				if err := store.validateCreationReviewer(context.Background(), saved, FrozenFacts{BusinessID: child, SpaceID: space}); err == nil {
					t.Fatal("stale inherited Owner remained qualified after child configuration changed")
				}
				retry, err := store.AssignSelection(context.Background(), selection, ReviewerRoster{}, "", 0, time.Now())
				if err != nil || retry.ReviewerID != got.ReviewerID {
					t.Fatalf("retry reselected locked Owner: %+v %v", retry, err)
				}
			}
		})
	}
}

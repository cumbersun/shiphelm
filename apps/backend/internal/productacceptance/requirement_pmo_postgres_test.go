package productacceptance

import (
	"context"
	"os"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Uses only transaction-local temporary tables on an explicitly supplied test DB.
func TestRequirementPMOAuthorizationAndAlertsPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_PMO_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable PostgreSQL test database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	exec := func(query string, args ...any) {
		t.Helper()
		if err := tx.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE users(id uuid,status text,user_key text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE roles(id uuid,role_key text,status text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_participants(id uuid,requirement_id uuid,user_id uuid,role_id uuid,member_type text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE user_group_members(user_id uuid,user_group_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE role_assignments(user_group_id uuid,role_type text,deleted_at timestamptz) ON COMMIT DROP`)
	a, b, watcher, admin, role, group, reqA, reqB := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, user := range []string{a, b, watcher, admin} {
		exec(`INSERT INTO users(id,status) VALUES (?,'ACTIVE')`, user)
	}
	exec(`INSERT INTO roles(id,role_key,status) VALUES (?,'PMO','ACTIVE')`, role)
	for _, member := range []struct{ user, req, kind string }{{a, reqA, "PARTICIPANT"}, {b, reqB, "OWNER"}, {watcher, reqA, "WATCHER"}} {
		exec(`INSERT INTO requirement_participants(id,requirement_id,user_id,role_id,member_type) VALUES (?,?,?,?,?)`, uuid.NewString(), member.req, member.user, role, member.kind)
	}
	exec(`INSERT INTO user_group_members(user_id,user_group_id) VALUES (?,?)`, admin, group)
	exec(`INSERT INTO role_assignments(user_group_id,role_type) VALUES (?,'SYSTEM_ADMIN')`, group)
	store, ctx := NewStore(tx), context.Background()
	for _, tc := range []struct {
		user, req string
		allowed   bool
	}{{a, reqA, true}, {a, reqB, false}, {b, reqB, true}, {watcher, reqA, false}} {
		got, err := store.IsRequirementPMO(ctx, tc.user, tc.req)
		if err != nil || got != tc.allowed {
			t.Fatalf("authorization=%t expected=%t err=%v", got, tc.allowed, err)
		}
	}
	if err := store.denyUnpublishedSelf(ctx, ManagementActor{UserID: a, CanManage: true, RequirementScoped: true}, reqB, "", true); err != ErrForbidden {
		t.Fatalf("cross-requirement management: %v", err)
	}
	issues := []AlertIssue{{Kind: "delivery", ID: "a", RequirementID: reqA, Published: true}, {Kind: "delivery", ID: "b", RequirementID: reqB, Published: true}, {Kind: "missed_schedule", ID: "global"}}
	grouped, _, unrouted, err := store.routeAlertIssues(ctx, AlertScope{Environment: "test", PolicyKey: "weekly", PMOUserID: watcher}, issues)
	if err != nil || unrouted != 0 || len(grouped[a]) != 1 || grouped[a][0].RequirementID != reqA || len(grouped[b]) != 1 || grouped[b][0].RequirementID != reqB || len(grouped[admin]) != 1 || len(grouped[watcher]) != 0 {
		t.Fatalf("routes=%+v unrouted=%d err=%v", grouped, unrouted, err)
	}
	exec(`UPDATE requirement_participants SET deleted_at=now() WHERE user_id=?`, a)
	visible, err := store.resolvedAlertVisible(ctx, a, issues[0])
	if err != nil || visible {
		t.Fatalf("removed PMO retains notification access: %t %v", visible, err)
	}
	grouped, _, _, err = store.routeAlertIssues(ctx, AlertScope{Environment: "test", PolicyKey: "weekly"}, issues[:1])
	if err != nil || len(grouped[a]) != 0 || len(grouped[admin]) != 1 {
		t.Fatalf("missing PMO fallback: %+v %v", grouped, err)
	}
	if _, err := store.requirementPMO(ctx, reqB); err != nil {
		t.Fatal(err)
	}
	exec(`UPDATE users SET status='INACTIVE' WHERE id=?`, b)
	if _, err := store.requirementPMO(ctx, reqB); err == nil {
		t.Fatal("inactive PMO selected")
	}
	// Configured operational notices are independent of requirement PMO roles.
	exec(`UPDATE users SET user_key='Hankin-BE' WHERE id=?`, watcher)
	exec(`UPDATE users SET user_key='replacement' WHERE id=?`, admin)
	scope := AlertScope{Environment: "test", PolicyKey: "weekly", AlertRecipientUserKey: "Hankin-BE"}
	grouped, allowed, unrouted, err := store.routeAlertIssues(ctx, scope, issues)
	if err != nil || unrouted != 0 || len(grouped) != 1 || len(grouped[watcher]) != 3 || !allowed[watcher] {
		t.Fatalf("configured recipient routing: %+v %+v %d %v", grouped, allowed, unrouted, err)
	}
	if pmo, err := store.IsRequirementPMO(ctx, watcher, reqA); err != nil || pmo {
		t.Fatalf("notification config granted PMO access: %t %v", pmo, err)
	}
	if visible, err := store.resolvedDigestVisible(ctx, scope, watcher, issues[0]); err != nil || !visible {
		t.Fatalf("generic recovery notice missing: %t %v", visible, err)
	}
	scope.AlertRecipientUserKey = "replacement"
	grouped, allowed, _, err = store.routeAlertIssues(ctx, scope, issues)
	if err != nil || allowed[watcher] || !allowed[admin] || len(grouped[admin]) != 3 || len(grouped[watcher]) != 0 {
		t.Fatalf("old recipient retained after config change: %+v %+v %v", grouped, allowed, err)
	}
	exec(`UPDATE users SET deleted_at=now() WHERE id=?`, admin)
	if _, _, _, err := store.routeAlertIssues(ctx, scope, issues); err == nil {
		t.Fatal("deleted configured recipient silently accepted")
	}
}

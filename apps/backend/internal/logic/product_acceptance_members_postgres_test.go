package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/productacceptance"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Add only missing generated-model columns to the disposable domain fixture.
// Existing UUID/text types and constraints are retained; no app schema is migrated.
func acceptanceMemberFixtureColumns(t *testing.T, db *gorm.DB, table string, example any) {
	t.Helper()
	typ := reflect.TypeOf(example)
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		name := field.Tag.Get("db")
		if name == "" || name == "-" {
			continue
		}
		kind := ""
		switch field.Type {
		case reflect.TypeOf(sql.NullTime{}):
			kind = "timestamptz"
		case reflect.TypeOf(time.Time{}):
			kind = "timestamptz DEFAULT now()"
		case reflect.TypeOf(sql.NullString{}):
			kind = "text"
		case reflect.TypeOf(sql.NullInt64{}):
			kind = "bigint"
		default:
			switch field.Type.Kind() {
			case reflect.String:
				kind = "text DEFAULT ''"
			case reflect.Bool:
				kind = "boolean DEFAULT false"
			case reflect.Float64:
				kind = "double precision DEFAULT 0"
			case reflect.Int64, reflect.Int:
				kind = "bigint DEFAULT 0"
			case reflect.Slice:
				kind = "text[]"
			default:
				t.Fatalf("unsupported fixture field %s.%s", table, name)
			}
		}
		if err := db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN IF NOT EXISTS %s %s", table, name, kind)).Error; err != nil {
			t.Fatal(err)
		}
	}
}

type acceptanceMigrationDispatcher func(context.Context, string, string) (bool, error)

func (f acceptanceMigrationDispatcher) Dispatch(ctx context.Context, kind, id string) (bool, error) {
	return f(ctx, kind, id)
}

func TestAcceptanceRequirementMemberSourcesPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_MEMBER_TEST_DSN")
	if dsn == "" {
		t.Skip("requires cloned disposable acceptance fixture")
	}
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: true}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var marker bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_member_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker {
		t.Fatal("dedicated member fixture required", err)
	}
	if err := db.Exec(`CREATE TABLE IF NOT EXISTS requirement_phases(id uuid PRIMARY KEY)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`ALTER TABLE requirement_nodes ADD COLUMN IF NOT EXISTS requirement_phase_id uuid,ADD COLUMN IF NOT EXISTS role_id uuid,ADD COLUMN IF NOT EXISTS default_task_rules jsonb`).Error; err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		table string
		value any
	}{{"requirements", model.Requirements{}}, {"requirement_participants", model.RequirementParticipants{}}, {"users", model.Users{}}, {"roles", model.Roles{}}, {"requirement_nodes", model.RequirementNodes{}}, {"requirement_phases", model.RequirementPhases{}}} {
		acceptanceMemberFixtureColumns(t, db, x.table, x.value)
	}
	for _, query := range []string{
		`ALTER TABLE requirement_nodes ADD COLUMN IF NOT EXISTS requirement_id uuid,ADD COLUMN IF NOT EXISTS role_id uuid,ADD COLUMN IF NOT EXISTS node_code text,ADD COLUMN IF NOT EXISTS status text,ADD COLUMN IF NOT EXISTS default_task_rules jsonb,ADD COLUMN IF NOT EXISTS skip_task_generation boolean`,
		`ALTER TABLE work_items ADD COLUMN IF NOT EXISTS source_task_rule_key text,ADD COLUMN IF NOT EXISTS extra jsonb`,
		`ALTER TABLE resource_pool_profiles ADD COLUMN IF NOT EXISTS lark_user_id text,ADD COLUMN IF NOT EXISTS lark_tenant_id text,ADD COLUMN IF NOT EXISTS is_owner boolean DEFAULT false,ADD COLUMN IF NOT EXISTS module_id uuid,ADD COLUMN IF NOT EXISTS version bigint DEFAULT 1,ADD COLUMN IF NOT EXISTS last_seen_sync_id uuid,ADD COLUMN IF NOT EXISTS created_at timestamptz DEFAULT now(),ADD COLUMN IF NOT EXISTS updated_at timestamptz DEFAULT now(),ADD COLUMN IF NOT EXISTS updated_by uuid`,
		`ALTER TABLE requirement_nodes ADD COLUMN IF NOT EXISTS closed_by_user_id uuid, ADD COLUMN IF NOT EXISTS closed_at timestamptz`,
		`CREATE TABLE IF NOT EXISTS activity_outbox(id uuid PRIMARY KEY,operation_id text,event_payload jsonb,status text,retry_count integer,next_retry_at timestamptz,last_error text,created_at timestamptz,updated_at timestamptz)`,
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	service := &svc.ServiceContext{DefaultDB: db, ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(gosql.NewSqlConnFromDB(raw)), db)
	actor := uuid.NewString()
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, actor)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	if _, err := service.UsersModel.Insert(ctx, &model.Users{Id: actor, UserKey: actor, Username: "member manager", Status: "ACTIVE", Extra: "{}", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	logic := NewLifecycleAPILogic(ctx, service)
	pdRole, err := logic.ensureRole("PD")
	if err != nil {
		t.Fatal(err)
	}
	qcRole, err := logic.ensureRole("QC")
	if err != nil {
		t.Fatal(err)
	}
	type sourceFixture struct{ id, oldPD, newPD, node string }
	makeFixture := func(withPending bool, beforeRefresh ...func(sourceFixture)) sourceFixture {
		f := sourceFixture{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
		business, project, space, task, report := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
		now := time.Now().UTC()
		completed := now.Add(-time.Hour)
		submitted := completed.Add(-time.Minute)
		for _, id := range []string{f.oldPD, f.newPD} {
			if _, err := service.UsersModel.Insert(ctx, &model.Users{Id: id, UserKey: id, Username: id, Status: "ACTIVE", Extra: "{}", CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`INSERT INTO resource_pool_profiles(user_id,in_sync_scope,employment_status) VALUES (?,true,'ACTIVE')`, id).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Exec(`INSERT INTO business(id,status) VALUES (?,'ACTIVE')`, business).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO projects(id,space_id) VALUES (?,?)`, project, space).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO spaces(id,status) VALUES (?,'ACTIVE')`, space).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO space_business(space_id,business_id) VALUES (?,?)`, space, business).Error; err != nil {
			t.Fatal(err)
		}
		row := &model.Requirements{Id: f.id, RequirementNo: "REQ-MEMBER", Title: "member source", Status: "ACTIVE", Priority: "P2", ProjectId: sql.NullString{String: project, Valid: true}, LeadBusinessId: sql.NullString{String: business, Valid: true}, InfoReviewComplexity: sql.NullString{String: "L2", Valid: true}, Extra: "{}", CreatedAt: now, UpdatedAt: now}
		if _, err := service.RequirementsModel.Insert(ctx, row); err != nil {
			t.Fatal(err)
		}
		if _, err := service.RequirementParticipantsModel.Insert(ctx, &model.RequirementParticipants{Id: uuid.NewString(), RequirementId: f.id, UserId: f.oldPD, RoleId: pdRole, MemberType: "OWNER", IsPrimary: true, Extra: "{}", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO requirement_nodes(id,requirement_id,role_id,node_code,title,status) VALUES (?,?,?,'testing','测试验证','in_progress')`, f.node, f.id, qcRole).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status,completed_at) VALUES (?,?,?,?,'PD验收','requirement','completed',?)`, task, f.id, f.node, f.oldPD, completed).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO work_item_acceptance_reports(id,work_item_id,requirement_id,environment,content,version,submission_count,last_submitted_at,last_submitted_content,last_submitted_by,updated_at) VALUES (?,?,?,'test','{"text":"completed evidence"}',1,1,?,'{"text":"completed evidence"}',?,?)`, report, task, f.id, submitted, f.oldPD, submitted).Error; err != nil {
			t.Fatal(err)
		}
		if withPending {
			if err := db.Exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,assignee_user_id,title,work_item_type,status) VALUES (?,?,?,?,'custom PD task','requirement','pending')`, uuid.NewString(), f.id, f.node, f.newPD).Error; err != nil {
				t.Fatal(err)
			}
		}
		for _, apply := range beforeRefresh {
			apply(f)
		}
		if err := refreshProductAcceptanceSource(ctx, service, f.id); err != nil {
			t.Fatal(err)
		}
		return f
	}
	candidate := func(id string) *productacceptance.CandidateFacts {
		var row struct{ Facts []byte }
		if err := db.Table("product_acceptance_candidate_revisions").Select("facts").Where("requirement_id=?", id).Order("revision DESC").Take(&row).Error; err != nil {
			t.Fatal(err)
		}
		var facts productacceptance.CandidateFacts
		if err := json.Unmarshal(row.Facts, &facts); err != nil {
			t.Fatal(err)
		}
		return &facts
	}
	t.Run("task member synchronization retains explicit primary PD", func(t *testing.T) {
		f := makeFixture(true)
		if err := db.Exec(`UPDATE requirement_nodes SET role_id=? WHERE id=?`, pdRole, f.node).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`UPDATE requirements SET extra=? WHERE id=?`, fmt.Sprintf(`{"lifecycle":{"members":[{"roleKey":"PD","memberType":"OWNER","users":["%s"]}]}}`, f.oldPD), f.id).Error; err != nil {
			t.Fatal(err)
		}
		if err := logic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
			if err := syncMembersFromTasksDirect(tx.svcCtx, tx.ctx, f.id); err != nil {
				return err
			}
			return refreshProductAcceptanceSource(tx.ctx, tx.svcCtx, f.id)
		}); err != nil {
			t.Fatal(err)
		}
		if facts := candidate(f.id); facts.State != "paused" {
			t.Fatalf("task members did not pause current primary's source: %+v", facts)
		}
		var owners int64
		if err := db.Table("requirement_participants").Where("requirement_id=? AND user_id=? AND member_type='OWNER' AND is_primary AND deleted_at IS NULL", f.id, f.oldPD).Count(&owners).Error; err != nil || owners != 1 {
			t.Fatal("task sync lost explicit primary owner", owners, err)
		}
	})
	t.Run("task synchronization retains watcher without promoting membership", func(t *testing.T) {
		f := makeFixture(false)
		if err := db.Exec(`UPDATE requirement_nodes SET role_id=? WHERE id=?`, pdRole, f.node).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := service.RequirementParticipantsModel.Insert(ctx, &model.RequirementParticipants{Id: uuid.NewString(), RequirementId: f.id, UserId: f.newPD, RoleId: pdRole, MemberType: "WATCHER", Extra: "{}"}); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"lifecycle":{"members":[{"roleKey":"PD","memberType":"OWNER","users":["%s"]},{"roleKey":"PD","memberType":"WATCHER","users":["%s"]}]}}`, f.oldPD, f.newPD)
		if err := db.Exec(`UPDATE requirements SET extra=? WHERE id=?`, body, f.id).Error; err != nil {
			t.Fatal(err)
		}
		if err := logic.withRequirementMemberMutation(f.id, func(tx *LifecycleAPILogic) error { return syncMembersFromTasksDirect(tx.svcCtx, tx.ctx, f.id) }); err != nil {
			t.Fatal(err)
		}
		var rows []struct{ MemberType string }
		if err := db.Table("requirement_participants").Select("member_type").Where("requirement_id=? AND user_id=? AND deleted_at IS NULL", f.id, f.newPD).Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].MemberType != "WATCHER" {
			t.Fatal("watcher promoted or removed", rows, err)
		}
		row, err := service.RequirementsModel.FindOne(ctx, f.id)
		if err != nil {
			t.Fatal(err)
		}
		var extra lifecycleRequirementExtra
		if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, group := range extra.Members {
			if group.MemberType == "WATCHER" && len(group.Users) == 1 && group.Users[0] == f.newPD {
				found = true
			}
		}
		if !found {
			t.Fatal("watcher omitted from member projection")
		}
		if facts := candidate(f.id); facts.State != "eligible" || facts.ExecutionPDID != f.oldPD {
			t.Fatal("watcher changed source eligibility", facts)
		}
	})
	for _, variant := range []string{"uuid", "text"} {
		t.Run("node source failure with "+variant+" references rolls back node members and qualification", func(t *testing.T) {
			if err := db.Exec("ALTER TABLE work_items ALTER COLUMN requirement_node_id TYPE " + variant + " USING requirement_node_id::" + variant).Error; err != nil {
				t.Fatal(err)
			}
			f := makeFixture(false)
			phase := uuid.NewString()
			if err := db.Exec(`INSERT INTO requirement_phases(id,requirement_id,phase_code,phase_name,status,extra) VALUES (?,?,'TEST','test','active','{}')`, phase, f.id).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`UPDATE requirement_nodes SET requirement_phase_id=?,extra='{}',status='active',skip_task_generation=false WHERE id=?`, phase, f.node).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,role_id,node_code,title,status,extra,skip_task_generation) VALUES (?,?,?,?,'remaining','remaining','pending','{}',false)`, uuid.NewString(), f.id, phase, qcRole).Error; err != nil {
				t.Fatal(err)
			}
			extra := fmt.Sprintf(`{"lifecycle":{"enabledRoleKeys":["QC","PD"],"cards":{"testing":{"status":"active"},"remaining":{"status":"pending"}},"members":[{"roleKey":"PD","memberType":"OWNER","users":["%s"]}]}}`, f.oldPD)
			if err := db.Exec(`UPDATE requirements SET extra=? WHERE id=?`, extra, f.id).Error; err != nil {
				t.Fatal(err)
			}
			before := candidate(f.id)
			if err := db.Exec(`CREATE OR REPLACE FUNCTION acceptance_test_node_refresh_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced node source failure'; END $$`).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`CREATE TRIGGER acceptance_test_node_refresh_failure BEFORE INSERT ON product_acceptance_candidate_revisions FOR EACH ROW EXECUTE FUNCTION acceptance_test_node_refresh_failure()`).Error; err != nil {
				t.Fatal(err)
			}
			defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_node_refresh_failure ON product_acceptance_candidate_revisions`)
			skipped := types.LifecycleCardStatusSkipped
			if _, err := logic.PatchRequirementCard(f.id, "testing", &types.LifecyclePatchRequirementCardRequest{Status: &skipped}); err == nil || !strings.Contains(err.Error(), "forced node source failure") {
				t.Fatalf("node did not reach transactional source refresh: %v", err)
			}
			outerCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			outer := NewLifecycleAPILogic(outerCtx, service)
			if err := outer.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
				_, err := tx.PatchRequirementCard(f.id, "testing", &types.LifecyclePatchRequirementCardRequest{Status: &skipped})
				return err
			}); err == nil || !strings.Contains(err.Error(), "forced node source failure") {
				t.Fatalf("nested card mutation did not reuse source transaction: %v", err)
			}
			var state string
			if err := db.Table("requirement_nodes").Select("status").Where("id=?", f.node).Scan(&state).Error; err != nil || state != "active" {
				t.Fatal("node escaped rollback", state, err)
			}
			var afterExtra string
			if err := db.Table("requirements").Select("extra").Where("id=?", f.id).Scan(&afterExtra).Error; err != nil || afterExtra != extra {
				t.Fatal("member extra escaped rollback", err)
			}
			if !reflect.DeepEqual(before, candidate(f.id)) {
				t.Fatal("source escaped rollback")
			}
			var owner int64
			db.Table("requirement_participants").Where("requirement_id=? AND user_id=? AND is_primary AND deleted_at IS NULL", f.id, f.oldPD).Count(&owner)
			if owner != 1 {
				t.Fatal("primary escaped rollback")
			}
		})
	}
	cleanFixture := func() sourceFixture {
		f := makeFixture(true)
		if err := db.Exec(`UPDATE requirement_nodes SET role_id=? WHERE id=?`, pdRole, f.node).Error; err != nil {
			t.Fatal(err)
		}
		return f
	}
	t.Run("data clean refreshes source and retains primary", func(t *testing.T) {
		f := cleanFixture()
		out, err := logic.SyncAllDataClean([]string{f.id}, false)
		if err != nil || out == nil || len(out.Errors) != 0 || out.Affected != 1 || out.MembersSynced != 1 {
			t.Fatalf("clean failed: %+v %v", out, err)
		}
		if got := candidate(f.id); got.State != "paused" {
			t.Fatal("clean left stale source", got)
		}
		var owners int64
		db.Table("requirement_participants").Where("requirement_id=? AND user_id=? AND member_type='OWNER' AND is_primary AND deleted_at IS NULL", f.id, f.oldPD).Count(&owners)
		if owners != 1 {
			t.Fatal("clean lost explicit primary")
		}
	})
	t.Run("data clean isolates failed source transaction", func(t *testing.T) {
		bad, good := cleanFixture(), cleanFixture()
		if err := db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION acceptance_test_clean_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.requirement_id='%s'::uuid THEN RAISE EXCEPTION 'forced clean source failure'; END IF; RETURN NEW; END $$`, bad.id)).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`CREATE TRIGGER acceptance_test_clean_failure BEFORE INSERT ON product_acceptance_candidate_revisions FOR EACH ROW EXECUTE FUNCTION acceptance_test_clean_failure()`).Error; err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_clean_failure ON product_acceptance_candidate_revisions`)
		before := candidate(bad.id)
		out, err := logic.SyncAllDataClean([]string{bad.id, good.id}, false)
		if err != nil || out == nil || len(out.Errors) != 1 || !strings.Contains(out.Errors[0], "forced clean source failure") || out.Affected != 1 || out.MembersSynced != 1 {
			t.Fatalf("bad per-requirement receipt: %+v %v", out, err)
		}
		if !reflect.DeepEqual(before, candidate(bad.id)) || candidate(good.id).State != "paused" {
			t.Fatal("failed source changed or good source did not refresh")
		}
		var n int64
		db.Table("requirement_participants").Where("requirement_id=? AND user_id=? AND deleted_at IS NULL", bad.id, bad.newPD).Count(&n)
		if n != 0 {
			t.Fatal("failed clean leaked member write")
		}
		var body string
		db.Table("requirements").Select("extra").Where("id=?", bad.id).Scan(&body)
		if body != "{}" {
			t.Fatal("failed clean leaked extra", body)
		}
	})
	t.Run("data clean dry run changes no source or members", func(t *testing.T) {
		f := cleanFixture()
		before := candidate(f.id)
		row, err := service.RequirementsModel.FindOne(ctx, f.id)
		if err != nil {
			t.Fatal(err)
		}
		out, err := logic.SyncAllDataClean([]string{f.id}, true)
		if err != nil || out == nil || len(out.Errors) != 0 || out.MembersSynced != 1 {
			t.Fatal("dry run failed", out, err)
		}
		after, err := service.RequirementsModel.FindOne(ctx, f.id)
		if err != nil || !reflect.DeepEqual(row, after) || !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("dry run mutated source", err)
		}
		var n int64
		db.Table("requirement_participants").Where("requirement_id=? AND user_id=? AND deleted_at IS NULL", f.id, f.newPD).Count(&n)
		if n != 0 {
			t.Fatal("dry run added member")
		}
	})
	t.Run("data clean does not promote management watcher", func(t *testing.T) {
		f := cleanFixture()
		pmo, err := logic.ensureRole("PMO")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.RequirementParticipantsModel.Insert(ctx, &model.RequirementParticipants{Id: uuid.NewString(), RequirementId: f.id, UserId: f.newPD, RoleId: pmo, MemberType: "WATCHER", Extra: "{}"}); err != nil {
			t.Fatal(err)
		}
		body := fmt.Sprintf(`{"lifecycle":{"members":[{"roleKey":"PMO","memberType":"WATCHER","users":["%s"]}]}}`, f.newPD)
		if err := db.Exec(`UPDATE requirements SET extra=? WHERE id=?`, body, f.id).Error; err != nil {
			t.Fatal(err)
		}
		out, err := logic.SyncAllDataClean([]string{f.id}, false)
		if err != nil || out == nil || len(out.Errors) != 0 {
			t.Fatal("watcher cleanup failed", out, err)
		}
		var rows []struct{ MemberType string }
		if err := db.Table("requirement_participants").Select("member_type").Where("requirement_id=? AND user_id=? AND role_id=? AND deleted_at IS NULL", f.id, f.newPD, pmo).Find(&rows).Error; err != nil || len(rows) != 1 || rows[0].MemberType != "WATCHER" {
			t.Fatal("management watcher was promoted", rows, err)
		}
	})
	t.Run("data clean preserves committed qualification", func(t *testing.T) {
		f := cleanFixture()
		before := candidate(f.id)
		if err := productacceptance.NewStore(db).Transaction(ctx, func(tx *productacceptance.Store) error {
			_, _, err := tx.Claim(ctx, productacceptance.Claim{RequirementID: f.id, Source: "manual", State: "committed"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		var events int64
		db.Table("activity_outbox").Count(&events)
		out, err := logic.SyncAllDataClean([]string{f.id}, false)
		if err != nil || out == nil || len(out.Errors) != 0 || out.Affected != 1 {
			t.Fatal("committed clean failed", out, err)
		}
		if !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("clean changed frozen facts")
		}
		var afterEvents int64
		db.Table("activity_outbox").Count(&afterEvents)
		if afterEvents != events {
			t.Fatal("clean exposed source activity")
		}
	})
	t.Run("data clean role migration error rolls back members", func(t *testing.T) {
		f := cleanFixture()
		be, err := logic.ensureRole("BE")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := logic.ensureRole("DEV"); err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`UPDATE requirement_nodes SET role_id=? WHERE id=?`, be, f.node).Error; err != nil {
			t.Fatal(err)
		}
		before := candidate(f.id)
		if err := db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION acceptance_test_clean_role_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF OLD.requirement_id::text='%s' THEN RAISE EXCEPTION 'forced clean role failure'; END IF; RETURN NEW; END $$`, f.id)).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`CREATE TRIGGER acceptance_test_clean_role_failure BEFORE UPDATE OF role_id ON requirement_nodes FOR EACH ROW EXECUTE FUNCTION acceptance_test_clean_role_failure()`).Error; err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_clean_role_failure ON requirement_nodes`)
		out, err := logic.SyncAllDataClean([]string{f.id}, false)
		if err != nil || out == nil || len(out.Errors) != 1 || !strings.Contains(out.Errors[0], "forced clean role failure") || out.Affected != 0 || out.MembersSynced != 0 || out.BEToDevFixed != 0 {
			t.Fatal("role failure did not abort cleanup", out, err)
		}
		if !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("role failure changed source")
		}
		var n int64
		db.Table("requirement_participants").Where("requirement_id=? AND user_id=? AND is_primary AND deleted_at IS NULL", f.id, f.oldPD).Count(&n)
		if n != 1 {
			t.Fatal("role failure removed primary")
		}
		var body string
		db.Table("requirements").Select("extra").Where("id=?", f.id).Scan(&body)
		if body != "{}" {
			t.Fatal("role failure leaked extra", body)
		}
	})
	migrationSvc := &svc.ServiceContext{DefaultDB: db, ModelStores: service.ModelStores}
	migrationSvc.Config.Migration.Enabled = true
	migrationReady := false
	migrationFixture := func() sourceFixture {
		if !migrationReady {
			for _, query := range []string{
				`CREATE TABLE IF NOT EXISTS requirement_tasks(id uuid PRIMARY KEY,requirement_id uuid,requirement_node_id uuid,assignee_user_id uuid,work_item_id uuid REFERENCES work_items(id),deleted_at timestamptz,updated_at timestamptz)`,
				`CREATE TABLE IF NOT EXISTS task_artifacts(id uuid PRIMARY KEY,requirement_node_id uuid,created_by uuid,task_id uuid,work_item_id uuid REFERENCES work_items(id),deleted_at timestamptz)`,
			} {
				if err := db.Exec(query).Error; err != nil {
					t.Fatal(err)
				}
			}
			acceptanceMemberFixtureColumns(t, db, "work_items", model.WorkItems{})
			migrationReady = true
		}
		f := makeFixture(false)
		if err := db.Exec(`UPDATE work_items SET extra='{}' WHERE requirement_id=?`, f.id).Error; err != nil {
			t.Fatal(err)
		}
		phase := uuid.NewString()
		if err := db.Exec(`INSERT INTO requirement_phases(id,requirement_id,phase_code,phase_name,status,extra) VALUES (?,?,'TEST','test','active','{}')`, phase, f.id).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`UPDATE requirement_nodes SET requirement_phase_id=?,assignee_user_id=?,extra='{}',status='in_progress',skip_task_generation=false WHERE id=?`, phase, f.oldPD, f.node).Error; err != nil {
			t.Fatal(err)
		}
		return f
	}
	migrationItemID := func(f sourceFixture) string {
		var id string
		if err := db.Table("work_items").Select("id").Where("requirement_id=? AND assignee_user_id=?", f.id, f.oldPD).Scan(&id).Error; err != nil {
			t.Fatal(err)
		}
		return id
	}
	migrationLinks := func(f sourceFixture) (string, string) {
		task, artifact := uuid.NewString(), uuid.NewString()
		if err := db.Exec(`INSERT INTO requirement_tasks(id,requirement_id,requirement_node_id,assignee_user_id) VALUES (?,?,?,?)`, task, f.id, f.node, f.oldPD).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO task_artifacts(id,requirement_node_id,created_by) VALUES (?,?,?)`, artifact, f.node, f.oldPD).Error; err != nil {
			t.Fatal(err)
		}
		return task, artifact
	}
	t.Run("migration refreshes existing task qualification", func(t *testing.T) {
		f := migrationFixture()
		out, err := NewWorkItemMigration(ctx, migrationSvc).Run(false, []string{f.id})
		if err != nil || out == nil || len(out.Errors) != 0 || out.SkippedWorkItems != 1 {
			t.Fatal("migration failed", out, err)
		}
		if facts := candidate(f.id); facts.State != "paused" {
			t.Fatal("migration left stale qualification", facts)
		}
		before := candidate(f.id)
		out, err = NewWorkItemMigration(ctx, migrationSvc).Run(false, []string{f.id})
		if err != nil || len(out.Errors) != 0 || !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("migration retry changed source", out, err)
		}
	})
	for _, mode := range []string{"legacy", "scheduled"} {
		t.Run("migration "+mode+" links actual existing ID", func(t *testing.T) {
			f := migrationFixture()
			if mode == "scheduled" {
				body := fmt.Sprintf(`{"lifecycle":{"schedules":[{"assigneeUserId":"%s"}]}}`, f.oldPD)
				if err := db.Exec(`UPDATE requirement_nodes SET extra=? WHERE id=?`, body, f.node).Error; err != nil {
					t.Fatal(err)
				}
			}
			task, artifact := migrationLinks(f)
			actual := migrationItemID(f)
			out, err := NewWorkItemMigration(ctx, migrationSvc).Run(false, []string{f.id})
			if err != nil || out == nil || len(out.Errors) != 0 || out.LinkedTasks != 1 || out.LinkedArtifacts != 1 {
				t.Fatal("migration links failed", out, err)
			}
			var taskID, artifactID string
			db.Table("requirement_tasks").Select("work_item_id").Where("id=?", task).Scan(&taskID)
			db.Table("task_artifacts").Select("work_item_id").Where("id=?", artifact).Scan(&artifactID)
			if taskID != actual || artifactID != actual {
				t.Fatal("migration linked a replacement identity", actual, taskID, artifactID)
			}
		})
	}
	t.Run("migration source failure rolls back task and links", func(t *testing.T) {
		f := migrationFixture()
		good := migrationFixture()
		migrationLinks(f)
		before := candidate(f.id)
		if err := db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION acceptance_test_migration_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.requirement_id='%s'::uuid THEN RAISE EXCEPTION 'forced migration source failure'; END IF; RETURN NEW; END $$`, f.id)).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`CREATE TRIGGER acceptance_test_migration_failure BEFORE INSERT ON product_acceptance_candidate_revisions FOR EACH ROW EXECUTE FUNCTION acceptance_test_migration_failure()`).Error; err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_migration_failure ON product_acceptance_candidate_revisions`)
		events := make(chan string, 1)
		dispatchSvc := &svc.ServiceContext{DefaultDB: db, ModelStores: service.ModelStores}
		dispatchSvc.Config.Migration.Enabled = true
		dispatchSvc.ContextSyncDispatcher = acceptanceMigrationDispatcher(func(_ context.Context, kind, id string) (bool, error) { events <- kind + ":" + id; return true, nil })
		out, err := NewWorkItemMigration(ctx, dispatchSvc).Run(false, []string{f.id, good.id})
		if err != nil || out == nil || len(out.Errors) != 1 || !strings.Contains(out.Errors[0], "forced migration source failure") || out.SkippedWorkItems != 1 || out.LinkedTasks != 0 || out.LinkedArtifacts != 0 {
			t.Fatal("migration did not roll back source failure", out, err)
		}
		var state string
		db.Table("work_items").Select("status").Where("id=?", migrationItemID(f)).Scan(&state)
		if state != "completed" || !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("migration leaked task mutation", state)
		}
		var goodState string
		db.Table("work_items").Select("status").Where("id=?", migrationItemID(good)).Scan(&goodState)
		if goodState != "in_progress" || candidate(good.id).State != "paused" {
			t.Fatal("healthy requirement did not commit independently", goodState)
		}
		var linked int64
		db.Table("requirement_tasks").Where("requirement_id=? AND work_item_id IS NOT NULL", f.id).Count(&linked)
		if linked != 0 {
			t.Fatal("migration leaked task link")
		}
		db.Table("task_artifacts").Where("requirement_node_id=? AND work_item_id IS NOT NULL", f.node).Count(&linked)
		if linked != 0 {
			t.Fatal("migration leaked artifact link")
		}
		select {
		case event := <-events:
			t.Fatal("rolled back artifact dispatched", event)
		case <-time.After(100 * time.Millisecond):
		}
	})
	t.Run("migration dry run has no source writes", func(t *testing.T) {
		f := migrationFixture()
		migrationLinks(f)
		before := candidate(f.id)
		out, err := NewWorkItemMigration(ctx, migrationSvc).Run(true, []string{f.id})
		if err != nil || out == nil || len(out.Errors) != 0 || out.SkippedWorkItems != 1 || out.LinkedTasks != 1 || out.LinkedArtifacts != 1 {
			t.Fatal("migration dry run failed", out, err)
		}
		var state string
		db.Table("work_items").Select("status").Where("id=?", migrationItemID(f)).Scan(&state)
		if state != "completed" || !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("dry run mutated task source")
		}
	})
	t.Run("migration creates scheduled task within source transaction", func(t *testing.T) {
		f := migrationFixture()
		body := fmt.Sprintf(`{"lifecycle":{"schedules":[{"assigneeUserId":"%s"},{"assigneeUserId":"%s"}]}}`, f.oldPD, f.newPD)
		if err := db.Exec(`UPDATE requirement_nodes SET extra=? WHERE id=?`, body, f.node).Error; err != nil {
			t.Fatal(err)
		}
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, err := NewWorkItemMigration(wait, migrationSvc).Run(false, []string{f.id})
		if err != nil || out == nil || len(out.Errors) != 0 || out.CreatedWorkItems != 1 || out.SkippedWorkItems != 1 {
			t.Fatal("scheduled creation failed", out, err)
		}
		var count int64
		db.Table("work_items").Where("requirement_id=?", f.id).Count(&count)
		if count != 2 || candidate(f.id).State != "paused" {
			t.Fatal("created task or source not committed", count, candidate(f.id))
		}
	})
	t.Run("migration created task rolls back with final source failure", func(t *testing.T) {
		f := migrationFixture()
		body := fmt.Sprintf(`{"lifecycle":{"schedules":[{"assigneeUserId":"%s"},{"assigneeUserId":"%s"}]}}`, f.oldPD, f.newPD)
		if err := db.Exec(`UPDATE requirement_nodes SET extra=? WHERE id=?`, body, f.node).Error; err != nil {
			t.Fatal(err)
		}
		before := candidate(f.id)
		if err := db.Exec(`CREATE OR REPLACE FUNCTION acceptance_test_migration_create_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'forced migration create failure'; END $$`).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`CREATE TRIGGER acceptance_test_migration_create_failure BEFORE INSERT ON product_acceptance_candidate_revisions FOR EACH ROW EXECUTE FUNCTION acceptance_test_migration_create_failure()`).Error; err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_migration_create_failure ON product_acceptance_candidate_revisions`)
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		out, err := NewWorkItemMigration(wait, migrationSvc).Run(false, []string{f.id})
		if err != nil || out == nil || len(out.Errors) != 1 || !strings.Contains(out.Errors[0], "forced migration create failure") || out.CreatedWorkItems != 0 || out.SkippedWorkItems != 0 {
			t.Fatal("created task did not join outer source transaction", out, err)
		}
		var count int64
		db.Table("work_items").Where("requirement_id=?", f.id).Count(&count)
		if count != 1 || !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("creation escaped rollback", count)
		}
	})
	t.Run("migration dispatch sees committed artifact and qualification", func(t *testing.T) {
		f := migrationFixture()
		_, artifact := migrationLinks(f)
		actual := migrationItemID(f)
		events := make(chan string, 2)
		dispatchSvc := &svc.ServiceContext{DefaultDB: db, ModelStores: service.ModelStores}
		dispatchSvc.Config.Migration.Enabled = true
		dispatchSvc.ContextSyncDispatcher = acceptanceMigrationDispatcher(func(_ context.Context, kind, id string) (bool, error) {
			var target, state string
			err := db.Table("task_artifacts").Select("work_item_id").Where("id=?", id).Scan(&target).Error
			if err == nil {
				err = db.Table("product_acceptance_candidates").Select("state").Where("requirement_id=?", f.id).Scan(&state).Error
			}
			if err != nil || kind != "task_artifact" || id != artifact || target != actual || state != "paused" {
				events <- fmt.Sprintf("uncommitted dispatch: %s %s %s %s %v", kind, id, target, state, err)
			} else {
				events <- "committed"
			}
			return true, nil
		})
		out, err := NewWorkItemMigration(ctx, dispatchSvc).Run(false, []string{f.id})
		if err != nil || out == nil || len(out.Errors) != 0 {
			t.Fatal("dispatch migration failed", out, err)
		}
		select {
		case event := <-events:
			if event != "committed" {
				t.Fatal(event)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("committed artifact event missing")
		}
	})
	t.Run("migration multi node failure rolls back earlier node", func(t *testing.T) {
		f := migrationFixture()
		item := migrationItemID(f)
		second := uuid.MustParse(f.node)
		for i := len(second) - 1; i >= 0; i-- {
			second[i]++
			if second[i] != 0 {
				break
			}
		}
		if err := db.Exec(`INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,role_id,node_code,title,status,assignee_user_id,extra,skip_task_generation) SELECT ?,requirement_id,requirement_phase_id,role_id,'migration-second','测试验证','in_progress',assignee_user_id,'{}',false FROM requirement_nodes WHERE id=?`, second.String(), f.node).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION acceptance_test_migration_second_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.requirement_node_id::text='%s' THEN IF (SELECT status FROM work_items WHERE id='%s'::uuid)<>'in_progress' THEN RAISE EXCEPTION 'earlier node not exercised'; END IF; RAISE EXCEPTION 'forced migration second node failure'; END IF; RETURN NEW; END $$`, second.String(), item)).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`CREATE TRIGGER acceptance_test_migration_second_failure BEFORE INSERT ON work_items FOR EACH ROW EXECUTE FUNCTION acceptance_test_migration_second_failure()`).Error; err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_migration_second_failure ON work_items`)
		before := candidate(f.id)
		out, err := NewWorkItemMigration(ctx, migrationSvc).Run(false, []string{f.id})
		if err != nil || out == nil || len(out.Errors) != 1 || !strings.Contains(out.Errors[0], "forced migration second node failure") || out.CreatedWorkItems != 0 || out.SkippedWorkItems != 0 {
			t.Fatal("multi node migration did not fail atomically", out, err)
		}
		var state string
		db.Table("work_items").Select("status").Where("id=?", item).Scan(&state)
		if state != "completed" || !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("earlier node escaped requirement rollback", state)
		}
	})
	t.Run("migration active node preserves frozen qualification", func(t *testing.T) {
		f := migrationFixture()
		if err := db.Exec(`UPDATE requirement_nodes SET status='active' WHERE id=?`, f.node).Error; err != nil {
			t.Fatal(err)
		}
		before := candidate(f.id)
		if err := productacceptance.NewStore(db).Transaction(ctx, func(tx *productacceptance.Store) error {
			_, _, err := tx.Claim(ctx, productacceptance.Claim{RequirementID: f.id, Source: "manual", State: "committed"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		out, err := NewWorkItemMigration(ctx, migrationSvc).Run(false, []string{f.id})
		if err != nil || out == nil || len(out.Errors) != 0 {
			t.Fatal("frozen migration failed", out, err)
		}
		var state string
		db.Table("work_items").Select("status").Where("id=?", migrationItemID(f)).Scan(&state)
		if state != "in_progress" || !reflect.DeepEqual(before, candidate(f.id)) {
			t.Fatal("migration changed frozen facts or misread active", state)
		}
	})
	t.Run("migration completed node preserves acceptance completion", func(t *testing.T) {
		f := migrationFixture()
		if err := db.Exec(`UPDATE requirement_nodes SET status='done',completed_at=? WHERE id=?`, time.Now().Add(-time.Hour), f.node).Error; err != nil {
			t.Fatal(err)
		}
		out, err := NewWorkItemMigration(ctx, migrationSvc).Run(false, []string{f.id})
		if err != nil || out == nil || len(out.Errors) != 0 {
			t.Fatal("completed node migration failed", out, err)
		}
		var state string
		db.Table("work_items").Select("status").Where("id=?", migrationItemID(f)).Scan(&state)
		if state != "completed" || candidate(f.id).State != "eligible" {
			t.Fatal("migration reopened completed acceptance", state, candidate(f.id))
		}
	})
	t.Run("owner replacement isolates missing primary", func(t *testing.T) {
		f := makeFixture(false)
		before := candidate(f.id)
		if before.State != "eligible" {
			t.Fatalf("fixture not eligible: %+v", before)
		}
		if _, err := logic.PatchRequirementMembers(f.id, &types.PatchLifecycleRequirementMembersRequest{RoleKey: "PD", MemberType: "OWNER", Users: []string{f.newPD}}); err != nil {
			t.Fatal(err)
		}
		after := candidate(f.id)
		if after.State != "quarantined" || after.Reason != "primary_pd_missing" || after.Revision <= before.Revision {
			t.Fatalf("member patch left stale eligibility: %+v", after)
		}
	})

	for _, variant := range []string{"uuid", "text"} {
		t.Run("PD addition and removal with "+variant+" references", func(t *testing.T) {
			if err := db.Exec("ALTER TABLE work_items ALTER COLUMN requirement_id TYPE " + variant + " USING requirement_id::" + variant + ", ALTER COLUMN requirement_node_id TYPE " + variant + " USING requirement_node_id::" + variant + ", ALTER COLUMN assignee_user_id TYPE " + variant + " USING assignee_user_id::" + variant).Error; err != nil {
				t.Fatal(err)
			}
			f := makeFixture(true)
			if _, err := logic.AddRequirementMember(f.id, &types.AddLifecycleRequirementMemberRequest{RoleKey: "PD", MemberType: "PARTICIPANT", Users: []string{f.newPD}}); err != nil {
				t.Fatal(err)
			}
			if facts := candidate(f.id); facts.State != "paused" || facts.Reason != "test_pd_tasks_incomplete" {
				t.Fatalf("added PD task omitted: %+v", facts)
			}
			if err := logic.DeleteRequirementMember(f.id, f.newPD, "PARTICIPANT", "PD"); err != nil {
				t.Fatal(err)
			}
			if facts := candidate(f.id); facts.State != "eligible" {
				t.Fatalf("removed PD membership left paused candidate: %+v", facts)
			}
		})
	}

	t.Run("source failure rolls back members and public event", func(t *testing.T) {
		f := makeFixture(true)
		var beforeExtra string
		db.Table("requirements").Select("extra").Where("id=?", f.id).Scan(&beforeExtra)
		if err := db.Exec(`CREATE OR REPLACE FUNCTION reject_member_candidate() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.requirement_id::text=TG_ARGV[0] THEN RAISE EXCEPTION 'candidate-write-rejected'; END IF; RETURN NEW; END $$`).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(fmt.Sprintf(`CREATE TRIGGER reject_member_candidate BEFORE INSERT ON product_acceptance_candidate_revisions FOR EACH ROW EXECUTE FUNCTION reject_member_candidate('%s')`, f.id)).Error; err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER reject_member_candidate ON product_acceptance_candidate_revisions`)
		var beforeCount int64
		db.Table("activity_outbox").Count(&beforeCount)
		if _, err := logic.AddRequirementMember(f.id, &types.AddLifecycleRequirementMemberRequest{RoleKey: "PD", MemberType: "PARTICIPANT", Users: []string{f.newPD}}); err == nil {
			t.Fatal("candidate failure ignored")
		}
		var n int64
		db.Table("requirement_participants").Where("requirement_id=? AND user_id=? AND deleted_at IS NULL", f.id, f.newPD).Count(&n)
		if n != 0 {
			t.Fatal("member write escaped rollback")
		}
		var afterExtra string
		db.Table("requirements").Select("extra").Where("id=?", f.id).Scan(&afterExtra)
		var afterCount int64
		db.Table("activity_outbox").Count(&afterCount)
		if beforeExtra != afterExtra || beforeCount != afterCount {
			t.Fatal("public source mutation escaped rollback")
		}
	})
	t.Run("existing shared transaction is reused", func(t *testing.T) {
		f := makeFixture(true)
		rollback := errors.New("outer rollback")
		err := logic.withSharedWebhookTransaction(func(tx *LifecycleAPILogic) error {
			if _, err := tx.AddRequirementMember(f.id, &types.AddLifecycleRequirementMemberRequest{RoleKey: "PD", MemberType: "PARTICIPANT", Users: []string{f.newPD}}); err != nil {
				return err
			}
			var state string
			if err := tx.svcCtx.DefaultDB.Table("product_acceptance_candidates").Select("state").Where("requirement_id=?", f.id).Scan(&state).Error; err != nil {
				return err
			}
			if state != "paused" {
				return errors.New("source not refreshed in outer transaction")
			}
			return rollback
		})
		if !errors.Is(err, rollback) {
			t.Fatal(err)
		}
		if facts := candidate(f.id); facts.State != "eligible" {
			t.Fatal("candidate escaped outer rollback")
		}
	})
	t.Run("committed participation keeps source snapshot frozen", func(t *testing.T) {
		f := makeFixture(false)
		before := candidate(f.id)
		if err := productacceptance.NewStore(db).Transaction(ctx, func(tx *productacceptance.Store) error {
			_, _, err := tx.Claim(ctx, productacceptance.Claim{RequirementID: f.id, Source: "manual", State: "committed"})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := logic.PatchRequirementMembers(f.id, &types.PatchLifecycleRequirementMembersRequest{RoleKey: "PD", MemberType: "OWNER", Users: []string{f.newPD}}); err != nil {
			t.Fatal(err)
		}
		after := candidate(f.id)
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("committed source changed: before=%+v after=%+v", before, after)
		}
		var events []struct{ EventPayload string }
		if err := db.Table("activity_outbox").Where("event_payload->>'objectId'=?", f.id).Find(&events).Error; err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if strings.Contains(event.EventPayload, "product_acceptance") || strings.Contains(event.EventPayload, "candidate_revision") {
				t.Fatal("member change exposed sampling state")
			}
		}
	})
	t.Run("original PD cannot inspect quarantine after removal", func(t *testing.T) {
		f := makeFixture(false)
		if _, err := logic.PatchRequirementMembers(f.id, &types.PatchLifecycleRequirementMembersRequest{RoleKey: "PD", MemberType: "OWNER", Users: []string{f.newPD}}); err != nil {
			t.Fatal(err)
		}
		page, err := productacceptance.NewStore(db).Diagnostics(ctx, productacceptance.ManagementActor{UserID: f.oldPD, CanManage: true}, productacceptance.DiagnosticsQuery{RequirementID: f.id})
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Entries) != 0 || page.HasMore {
			t.Fatalf("original execution PD saw unpublished quarantine: %+v", page)
		}
	})
	t.Run("original PD is excluded from unpublished exception alerts", func(t *testing.T) {
		f := makeFixture(false)
		if _, err := logic.PatchRequirementMembers(f.id, &types.PatchLifecycleRequirementMembersRequest{RoleKey: "PD", MemberType: "OWNER", Users: []string{f.newPD}}); err != nil {
			t.Fatal(err)
		}
		scope := productacceptance.AlertScope{Environment: "member-blind-" + uuid.NewString(), PolicyKey: "weekly-v1", PMOUserID: f.oldPD}
		if _, err := productacceptance.NewStore(db).RefreshAlerts(ctx, scope); err != nil {
			t.Fatal(err)
		}
		var state productacceptance.AlertState
		if err := db.Where("environment=? AND policy_key=? AND recipient_id=?", scope.Environment, scope.PolicyKey, f.oldPD).Find(&state).Error; err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(state.Payload), f.id) {
			t.Fatal("original PD received own unpublished exception")
		}
	})

	t.Run("primary PD history protects candidates that were never eligible", func(t *testing.T) {
		f := makeFixture(false, func(f sourceFixture) {
			if err := db.Exec(`UPDATE requirements SET info_review_complexity='invalid' WHERE id=?`, f.id).Error; err != nil {
				t.Fatal(err)
			}
		})
		if facts := candidate(f.id); facts.ExecutionPDID != "" || len(facts.PrimaryParticipantIDs) != 1 {
			t.Fatalf("missing invalid-candidate primary evidence: %+v", facts)
		}
		if _, err := logic.PatchRequirementMembers(f.id, &types.PatchLifecycleRequirementMembersRequest{RoleKey: "PD", MemberType: "OWNER", Users: []string{f.newPD}}); err != nil {
			t.Fatal(err)
		}
		store := productacceptance.NewStore(db)
		old, err := store.Diagnostics(ctx, productacceptance.ManagementActor{UserID: f.oldPD, CanManage: true}, productacceptance.DiagnosticsQuery{RequirementID: f.id})
		if err != nil || len(old.Entries) != 0 {
			t.Fatalf("historical primary saw private candidate: %+v %v", old, err)
		}
		other, err := store.Diagnostics(ctx, productacceptance.ManagementActor{UserID: actor, CanManage: true}, productacceptance.DiagnosticsQuery{RequirementID: f.id})
		if err != nil || len(other.Entries) != 1 {
			t.Fatalf("unrelated authorized manager lost candidate: %+v %v", other, err)
		}
	})

	// The canonical WorkItemService needs the generated-model columns used by
	// runtime patching. Enrich only this disposable fixture after earlier cases.
	acceptanceMemberFixtureColumns(t, db, "work_items", model.WorkItems{})
	for _, q := range []string{
		`ALTER TABLE work_items ALTER COLUMN requirement_id TYPE text USING requirement_id::text,ALTER COLUMN requirement_node_id TYPE text USING requirement_node_id::text,ALTER COLUMN assignee_user_id TYPE text USING assignee_user_id::text`,
		`ALTER TABLE requirements ALTER COLUMN template_id DROP DEFAULT,ALTER COLUMN template_id TYPE uuid USING NULLIF(template_id::text,'')::uuid,ALTER COLUMN extra DROP DEFAULT,ALTER COLUMN extra TYPE jsonb USING (CASE WHEN btrim(extra::text)='' THEN '{}' ELSE extra::text END)::jsonb,ALTER COLUMN extra SET DEFAULT '{}'::jsonb`,
		`ALTER TABLE work_items ALTER COLUMN extra DROP DEFAULT,ALTER COLUMN extra TYPE jsonb USING (CASE WHEN btrim(extra::text)='' THEN '{}' ELSE extra::text END)::jsonb,ALTER COLUMN extra SET DEFAULT '{}'::jsonb`,
		`CREATE TABLE IF NOT EXISTS task_artifacts(id uuid PRIMARY KEY,storage_object_id uuid,task_id uuid,requirement_id uuid,requirement_node_id uuid,work_item_id uuid)`,
		`CREATE TABLE IF NOT EXISTS storage_objects(id uuid PRIMARY KEY,object_key text,bucket text)`,
		`ALTER TABLE work_item_acceptance_reports ADD COLUMN IF NOT EXISTS checklist_template_version integer DEFAULT 1,ADD COLUMN IF NOT EXISTS source_work_item_id uuid,ADD COLUMN IF NOT EXISTS source_report_version integer`,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	acceptanceMemberFixtureColumns(t, db, "task_artifacts", model.TaskArtifact{})
	for _, q := range []string{
		`ALTER TABLE task_artifacts ALTER COLUMN storage_object_id DROP DEFAULT,ALTER COLUMN storage_object_id TYPE uuid USING NULLIF(storage_object_id::text,'')::uuid`,
		`ALTER TABLE requirement_nodes ALTER COLUMN requirement_id DROP DEFAULT,ALTER COLUMN requirement_id TYPE uuid USING NULLIF(requirement_id::text,'')::uuid`,
		`CREATE TABLE IF NOT EXISTS requirement_template_phases(id uuid,template_id uuid,phase_code text,deleted_at timestamptz)`,
		`CREATE TABLE IF NOT EXISTS requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz)`,
	} {
		if err := db.Exec(q).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Run("submitted report survives failed first PD completion", func(t *testing.T) {
		f := makeFixture(false, func(f sourceFixture) {
			if err := db.Exec(`UPDATE work_items SET status='in_progress',completed_at=NULL WHERE requirement_id=?`, f.id).Error; err != nil {
				t.Fatal(err)
			}
		})
		phase := uuid.NewString()
		if _, err := service.RequirementPhasesModel.Insert(ctx, &model.RequirementPhases{Id: phase, RequirementId: f.id, PhaseCode: "testing", PhaseName: "测试", Status: "active", Extra: "{}", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`UPDATE requirement_nodes SET requirement_phase_id=?,role_id=?,status='active' WHERE id=?`, phase, pdRole, f.node).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,role_id,node_code,title,status,skip_task_generation) VALUES (?,?,?,?,'completion-control','后续流程','pending',true)`, uuid.NewString(), f.id, phase, qcRole).Error; err != nil {
			t.Fatal(err)
		}
		var task string
		if err := db.Table("work_items").Select("id").Where("requirement_id=? AND title='PD验收'", f.id).Scan(&task).Error; err != nil || task == "" {
			t.Fatal(task, err)
		}
		// Submission is already committed. A later draft must neither make the
		// incomplete task eligible nor replace its submitted completion basis.
		if err := db.Exec(`UPDATE work_item_acceptance_reports SET content='{"text":"later draft"}',version=2,updated_at=clock_timestamp() WHERE work_item_id=?`, task).Error; err != nil {
			t.Fatal(err)
		}
		before := candidate(f.id)
		if before.State != "paused" {
			t.Fatal("submitted report qualified before completion", before)
		}
		readState := func() string {
			t.Helper()
			var body string
			if err := db.Raw(`SELECT jsonb_build_object('work', (SELECT to_jsonb(w) FROM work_items w WHERE id=?), 'report',(SELECT to_jsonb(r) FROM work_item_acceptance_reports r WHERE work_item_id=?), 'requirement',(SELECT to_jsonb(r) FROM requirements r WHERE id=?), 'node',(SELECT to_jsonb(n) FROM requirement_nodes n WHERE id=?), 'snapshots',(SELECT COALESCE(jsonb_agg(to_jsonb(s)),'[]'::jsonb) FROM product_acceptance_snapshots s WHERE requirement_id=?), 'outbox',(SELECT count(*) FROM activity_outbox))::text`, task, task, f.id, f.node, f.id).Row().Scan(&body); err != nil {
				t.Fatal(err)
			}
			return body
		}
		var snapshots int64
		if err := db.Table("product_acceptance_snapshots").Where("requirement_id=?", f.id).Count(&snapshots).Error; err != nil || snapshots != 0 {
			t.Fatal("unfinished first completion has snapshot", snapshots, err)
		}
		stateBefore := readState()
		if err := db.Exec(fmt.Sprintf(`CREATE OR REPLACE FUNCTION acceptance_test_completion_failure() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.requirement_id='%s'::uuid THEN RAISE EXCEPTION 'forced first completion failure'; END IF; RETURN NEW; END $$`, f.id)).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(`CREATE TRIGGER acceptance_test_completion_failure BEFORE INSERT ON product_acceptance_candidate_revisions FOR EACH ROW EXECUTE FUNCTION acceptance_test_completion_failure()`).Error; err != nil {
			t.Fatal(err)
		}
		defer db.Exec(`DROP TRIGGER IF EXISTS acceptance_test_completion_failure ON product_acceptance_candidate_revisions`)
		completed := "completed"
		if _, err := NewWorkItemService(ctx, service).Patch(task, &types.PatchWorkItemRequest{Status: &completed}); err == nil || !strings.Contains(err.Error(), "forced first completion failure") {
			t.Fatal("completion failure did not propagate", err)
		}
		if readState() != stateBefore || !reflect.DeepEqual(candidate(f.id), before) {
			t.Fatal("failed completion changed submitted report/task/source/evidence/outbox")
		}
		if err := db.Exec(`DROP TRIGGER acceptance_test_completion_failure ON product_acceptance_candidate_revisions`).Error; err != nil {
			t.Fatal(err)
		}
		response, err := NewWorkItemService(ctx, service).Patch(task, &types.PatchWorkItemRequest{Status: &completed})
		if err != nil || response.Status != "completed" || candidate(f.id).State != "eligible" {
			t.Fatal("completion recovery failed", response, err)
		}
		var frozen struct {
			Version   int64
			Submitter string
			Content   string
		}
		if err := db.Raw(`SELECT report_version AS version,submitted_by::text AS submitter,content->'report'->>'text' AS content FROM product_acceptance_snapshots WHERE work_item_id=?`, task).Scan(&frozen).Error; err != nil || frozen.Version != 1 || frozen.Submitter != f.oldPD || frozen.Content != "completed evidence" {
			t.Fatal("completion did not freeze submitted report", frozen, err)
		}
	})
	for _, stage := range []string{"before freeze", "frozen before commit", "formally committed"} {
		t.Run("PD work item reopen "+stage, func(t *testing.T) {
			f := makeFixture(false)
			phase := uuid.NewString()
			if _, err := service.RequirementPhasesModel.Insert(ctx, &model.RequirementPhases{Id: phase, RequirementId: f.id, PhaseCode: "testing", PhaseName: "测试", Status: "active", Extra: "{}", CreatedAt: time.Now(), UpdatedAt: time.Now()}); err != nil {
				t.Fatal(err)
			}
			if err := db.Exec(`UPDATE requirement_nodes SET requirement_phase_id=?,role_id=?,status='active' WHERE id=?`, phase, pdRole, f.node).Error; err != nil {
				t.Fatal(err)
			}
			if stage == "before freeze" {
				// Keep a separate workflow step pending so PD recompletion is
				// verified without also completing the entire source requirement.
				if err := db.Exec(`INSERT INTO requirement_nodes(id,requirement_id,requirement_phase_id,role_id,node_code,title,status,skip_task_generation) VALUES (?,?,?,?,'reopen-control','后续流程','pending',true)`, uuid.NewString(), f.id, phase, qcRole).Error; err != nil {
					t.Fatal(err)
				}
			}
			var task string
			if err := db.Table("work_items").Select("id").Where("requirement_id=? AND title='PD验收' AND deleted_at IS NULL", f.id).Scan(&task).Error; err != nil || task == "" {
				t.Fatal(task, err)
			}
			if stage == "formally committed" {
				// Both roles must be selected regardless of other earlier fixtures.
				if err := db.Exec(`UPDATE requirements SET info_review_complexity='L4' WHERE id=?`, f.id).Error; err != nil {
					t.Fatal(err)
				}
				if err := refreshProductAcceptanceSource(ctx, service, f.id); err != nil {
					t.Fatal(err)
				}
			}
			before := candidate(f.id)
			cutoff, err := productacceptance.NextFriday(time.Now().UTC(), "17:00")
			if err != nil {
				t.Fatal(err)
			}
			zone, _ := time.LoadLocation("Asia/Shanghai")
			store := productacceptance.NewStore(db)
			var run productacceptance.Run
			var fence int64
			readFrozen := func() string {
				t.Helper()
				var body string
				if err := db.Raw(`SELECT COALESCE(jsonb_agg(to_jsonb(s) ORDER BY role),'[]'::jsonb)::text FROM product_acceptance_selections s WHERE requirement_id=?`, f.id).Scan(&body).Error; err != nil {
					t.Fatal(err)
				}
				return body
			}
			readMissions := func() string {
				t.Helper()
				var body string
				if err := db.Raw(`SELECT COALESCE(jsonb_agg(jsonb_build_object('record',to_jsonb(ar),'mission',to_jsonb(m)) ORDER BY ar.role),'[]'::jsonb)::text FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE ar.requirement_id=?`, f.id).Scan(&body).Error; err != nil {
					t.Fatal(err)
				}
				return body
			}
			if stage != "before freeze" {
				run, _, err = store.EstablishRun(ctx, productacceptance.EstablishRunInput{Environment: "reopen-" + uuid.NewString(), PolicyKey: "weekly", InitialWeekStart: cutoff.In(zone).AddDate(0, 0, -4).Format("2006-01-02"), ScheduledAt: cutoff, ConfigSnapshot: json.RawMessage(`{"Schedule":"17:00","RevalidateSources":true}`), Seed: 97})
				if err != nil {
					t.Fatal(err)
				}
				lease, err := store.AcquireRunLease(ctx, run.ID, "reopen-worker", time.Minute)
				if err != nil {
					t.Fatal(err)
				}
				fence = lease.FencingToken
				if _, err := store.FreezeRun(ctx, run.ID, "reopen-worker", fence); err != nil {
					t.Fatal(err)
				}
				var included int64
				if err := db.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", run.ID, f.id).Count(&included).Error; err != nil || included != 1 {
					t.Fatal("source absent from frozen pool", included, err)
				}
				if stage == "formally committed" {
					if err := store.SampleRun(ctx, run.ID, "reopen-worker", fence); err != nil {
						t.Fatal(err)
					}
					var selections []productacceptance.SelectionRecord
					if err := db.Where("requirement_id=?", f.id).Find(&selections).Error; err != nil || len(selections) != 2 {
						t.Fatal("formal role decisions", len(selections), err)
					}
					for _, selected := range selections {
						if _, err := store.OverrideSelectionAssignment(ctx, productacceptance.ManagementActor{UserID: actor, CanManage: true}, productacceptance.OverrideAssignmentInput{SelectionID: selected.ID, ReviewerID: f.newPD, Reason: "reopen fixture reviewer", IdempotencyKey: selected.ID, ExpectedVersion: 0}); err != nil {
							t.Fatal(err)
						}
						if _, err := store.CreateReview(ctx, productacceptance.CreateReviewInput{SelectionID: selected.ID, RunOwner: "reopen-worker", FencingToken: fence, RequirementURL: "https://codrive.test/board/" + f.id, CreatedAt: time.Now().UTC()}, func(bound *gorm.DB, e productacceptance.Event) error {
							return bound.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, e.ID).Error
						}); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			frozenBefore, missionsBefore := readFrozen(), readMissions()
			status := "in_progress"
			response, err := NewWorkItemService(ctx, service).Patch(task, &types.PatchWorkItemRequest{Status: &status})
			if err != nil || response.Status != "in_progress" {
				t.Fatal("canonical reopen", response, err)
			}
			after := candidate(f.id)
			if stage == "formally committed" {
				if !reflect.DeepEqual(before, after) || frozenBefore != readFrozen() || missionsBefore != readMissions() {
					t.Fatal("formal draw/person/report/task changed after PD reopen")
				}
			} else {
				if after.State != "paused" || after.Reason != "test_pd_tasks_incomplete" || after.Revision <= before.Revision {
					t.Fatal("reopen left eligible source", after)
				}
				if stage == "before freeze" {
					completed := "completed"
					response, err := NewWorkItemService(ctx, service).Patch(task, &types.PatchWorkItemRequest{Status: &completed})
					if err != nil || response.Status != "completed" {
						t.Fatal("canonical recompletion", response, err)
					}
					requalified := candidate(f.id)
					next, err := productacceptance.NextFriday(time.Now().UTC(), "17:00")
					if err != nil || requalified.State != "eligible" || requalified.Revision <= after.Revision || !requalified.PDCompletedAt.After(before.PDCompletedAt) || requalified.EligibleFromRunDate != next.In(zone).Format("2006-01-02") {
						t.Fatal("recompletion did not establish next valid qualification", requalified, err)
					}
				}
				if stage == "frozen before commit" {
					if err := store.SampleRun(ctx, run.ID, "reopen-worker", fence); !errors.Is(err, productacceptance.ErrStaleCandidate) {
						t.Fatal("reopened source formally sampled", err)
					}
					var n int64
					if err := db.Table("product_acceptance_claims").Where("run_id=?", run.ID).Count(&n).Error; err != nil || n != 0 {
						t.Fatal("stale reservation not released", n, err)
					}
					if _, err := store.FreezeRun(ctx, run.ID, "reopen-worker", fence); err != nil {
						t.Fatal(err)
					}
					if err := db.Table("product_acceptance_run_candidates").Where("run_id=? AND requirement_id=?", run.ID, f.id).Count(&n).Error; err != nil || n != 0 {
						t.Fatal("reopened source returned to frozen pool", n, err)
					}
				}
			}
		})
	}

}

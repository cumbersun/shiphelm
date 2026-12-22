package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/sqladapter"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
	gosql "github.com/zeromicro/go-zero/core/stores/sqlx"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Exercises the public WorkItemService mutation and its real SQL transaction.
// The dedicated clone contains frozen Owner/Leader reviews; no workers or
// outbound clients are configured, and all fixture writes stay in this clone.
func TestAcceptanceReviewDoesNotBlockReleasePostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_RELEASE_TEST_DSN")
	if dsn == "" {
		t.Skip("requires dedicated disposable release fixture")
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
	var isolated bool
	if err := db.Raw(`SELECT current_database() LIKE 'product_acceptance_release_%' AND to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&isolated).Error; err != nil || !isolated {
		t.Fatal("dedicated release fixture required", err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE IF NOT EXISTS requirement_phases(id uuid PRIMARY KEY)`)
	exec(`ALTER TABLE requirement_nodes ADD COLUMN IF NOT EXISTS default_task_rules jsonb, ADD COLUMN IF NOT EXISTS closed_by_user_id uuid, ADD COLUMN IF NOT EXISTS closed_at timestamptz`)
	exec(`CREATE TABLE IF NOT EXISTS task_artifacts(id uuid PRIMARY KEY,storage_object_id uuid,task_id uuid,requirement_id uuid,requirement_node_id uuid,work_item_id uuid)`)
	exec(`CREATE TABLE IF NOT EXISTS storage_objects(id uuid PRIMARY KEY,object_key text,bucket text)`)
	for _, x := range []struct {
		table string
		value any
	}{
		{"requirements", model.Requirements{}}, {"requirement_participants", model.RequirementParticipants{}}, {"users", model.Users{}}, {"roles", model.Roles{}}, {"requirement_nodes", model.RequirementNodes{}}, {"requirement_phases", model.RequirementPhases{}}, {"work_items", model.WorkItems{}}, {"task_artifacts", model.TaskArtifact{}},
	} {
		acceptanceMemberFixtureColumns(t, db, x.table, x.value)
	}
	exec(`ALTER TABLE work_items ALTER COLUMN requirement_id TYPE text USING requirement_id::text, ALTER COLUMN requirement_node_id TYPE text USING requirement_node_id::text, ALTER COLUMN extra DROP DEFAULT, ALTER COLUMN extra TYPE jsonb USING (CASE WHEN btrim(extra::text)='' THEN '{}' ELSE extra::text END)::jsonb, ALTER COLUMN extra SET DEFAULT '{}'::jsonb`)
	exec(`ALTER TABLE requirement_nodes ALTER COLUMN requirement_id DROP DEFAULT, ALTER COLUMN requirement_id TYPE uuid USING NULLIF(requirement_id::text,'')::uuid, ALTER COLUMN requirement_phase_id DROP DEFAULT, ALTER COLUMN requirement_phase_id TYPE uuid USING NULLIF(requirement_phase_id::text,'')::uuid, ALTER COLUMN role_id DROP DEFAULT, ALTER COLUMN role_id TYPE uuid USING NULLIF(role_id::text,'')::uuid`)
	exec(`ALTER TABLE requirements ALTER COLUMN template_id TYPE uuid USING NULLIF(template_id::text,'')::uuid, ALTER COLUMN extra DROP DEFAULT, ALTER COLUMN extra TYPE jsonb USING (CASE WHEN btrim(extra::text)='' THEN '{}' ELSE extra::text END)::jsonb, ALTER COLUMN extra SET DEFAULT '{}'::jsonb`)
	exec(`CREATE TABLE IF NOT EXISTS activity_outbox(id uuid PRIMARY KEY,operation_id text,event_payload jsonb,status text,retry_count integer,next_retry_at timestamptz,last_error text,created_at timestamptz,updated_at timestamptz)`)
	exec(`CREATE TABLE IF NOT EXISTS requirement_template_phases(id uuid,template_id uuid,phase_code text,deleted_at timestamptz)`)
	exec(`CREATE TABLE IF NOT EXISTS requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz)`)
	for _, path := range []string{"add_tags.sql", "add_requirement_tags.sql", "add_collaboration_assessment.sql"} {
		data, err := os.ReadFile("../../sql/migrations/" + path)
		if err != nil {
			t.Fatal(err)
		}
		exec(string(data))
	}
	service := &svc.ServiceContext{DefaultDB: db, ActivityOutboxRepo: repo.NewActivityOutboxRepository(db)}
	service.ModelStores = svc.NewModelStores(sqladapter.ModelConn(gosql.NewSqlConnFromDB(raw)), db)
	var source struct{ RequirementID, ReviewerID string }
	if err := db.Raw(`SELECT ar.requirement_id,ar.reviewer_id FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE m.title LIKE '%REQ-PREPARED%' AND ar.role='owner' LIMIT 1`).Scan(&source).Error; err != nil || source.RequirementID == "" {
		t.Fatal("prepared reviews missing", err)
	}
	var reviewCount int64
	if err := db.Table("mission_acceptance_records").Where("requirement_id=?", source.RequirementID).Count(&reviewCount).Error; err != nil || reviewCount != 2 {
		t.Fatalf("expected two role reviews: count=%d err=%v", reviewCount, err)
	}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, source.ReviewerID)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	role, err := NewLifecycleAPILogic(ctx, service).ensureRole("PD")
	if err != nil {
		t.Fatal(err)
	}
	// Permit repeat runs on this disposable clone without counting earlier intents.
	exec(`DELETE FROM activity_outbox WHERE event_payload->>'objectType'='requirement' AND event_payload->>'objectId'=? AND event_payload->>'eventType' LIKE 'product_acceptance.%'`, source.RequirementID)
	for _, scenario := range []string{"pending", "overdue", "failed", "existing quality gate"} {
		t.Run(scenario, func(t *testing.T) {
			now := time.Now().UTC()
			exec(`UPDATE requirement_nodes SET deleted_at=now() WHERE requirement_id=?`, source.RequirementID)
			exec(`UPDATE work_items SET deleted_at=now() WHERE requirement_id=?`, source.RequirementID)
			exec(`DELETE FROM requirements WHERE id=?`, source.RequirementID)
			row := &model.Requirements{Id: source.RequirementID, RequirementNo: "REQ-RELEASE", Title: "release with independent reviews", Status: "ACTIVE", Priority: "P2", Extra: `{"lifecycle":{"enabledRoleKeys":["PD"],"cards":{"release-check":{"status":"active","runCompleted":false}}}}`, CreatedAt: now, UpdatedAt: now}
			if _, err := service.RequirementsModel.Insert(ctx, row); err != nil {
				t.Fatal(err)
			}
			phase, node, item := uuid.NewString(), uuid.NewString(), uuid.NewString()
			if _, err := service.RequirementPhasesModel.Insert(ctx, &model.RequirementPhases{Id: phase, RequirementId: source.RequirementID, PhaseCode: "release", PhaseName: "发布", Status: "active", Extra: "{}", CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			if _, err := service.RequirementNodesModel.Insert(ctx, &model.RequirementNodes{Id: node, RequirementId: source.RequirementID, RequirementPhaseId: phase, RoleId: role, NodeCode: "release-check", Title: "需求发布", NodeType: "manual", Status: "active", InputContext: "{}", OutputSummary: "{}", Extra: `{"lifecycle":{"cardId":"release-check"}}`, CreatedAt: now, UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
			wi := &model.WorkItems{Id: item, RequirementId: source.RequirementID, RequirementNodeId: node, WorkItemType: "requirement", Title: "发布实施", Description: "release", Status: "pending", AssigneeUserId: sql.NullString{String: source.ReviewerID, Valid: true}, PlannedEndAt: sql.NullTime{Time: now.Add(time.Hour), Valid: true}, TaskKind: sql.NullString{String: "operation", Valid: true}, TaskSubType: sql.NullString{String: "release", Valid: true}, Extra: "{}", CreatedAt: now, UpdatedAt: now}
			if _, err := service.WorkItemsModel.Insert(ctx, wi); err != nil {
				t.Fatal(err)
			}
			exec(`UPDATE missions SET status='pending',completed_at=NULL,started_at=NULL,planned_end_at=now()+interval '5 days' WHERE id IN (SELECT mission_id FROM mission_acceptance_records WHERE requirement_id=?)`, source.RequirementID)
			exec(`UPDATE mission_acceptance_records SET result=NULL WHERE requirement_id=?`, source.RequirementID)
			if scenario == "overdue" {
				exec(`UPDATE missions SET planned_end_at=now()-interval '5 days' WHERE id IN (SELECT mission_id FROM mission_acceptance_records WHERE requirement_id=?)`, source.RequirementID)
			}
			if scenario == "failed" {
				exec(`UPDATE mission_acceptance_records SET result='failed' WHERE requirement_id=?`, source.RequirementID)
			}
			if scenario == "existing quality gate" {
				gate := *wi
				gate.Id = uuid.NewString()
				gate.WorkItemType = "review"
				gate.Extra = `{"review":{"reviewType":"REQUIREMENT_QUALITY_REVIEW","blocksNextNode":true}}`
				if _, err := service.WorkItemsModel.Insert(ctx, &gate); err != nil {
					t.Fatal(err)
				}
			}
			readReviews := func() string {
				var snapshot string
				if err := db.Raw(`SELECT jsonb_agg(jsonb_build_object('mission',to_jsonb(m),'record',to_jsonb(ar)) ORDER BY ar.role)::text FROM mission_acceptance_records ar JOIN missions m ON m.id=ar.mission_id WHERE ar.requirement_id=?`, source.RequirementID).Scan(&snapshot).Error; err != nil {
					t.Fatal(err)
				}
				return snapshot
			}
			before := readReviews()
			completed := "completed"
			response, err := NewWorkItemService(ctx, service).Patch(item, &types.PatchWorkItemRequest{Status: &completed})
			if err != nil {
				t.Fatal(err)
			}
			if response.Status != "completed" {
				t.Fatalf("work item=%s", response.Status)
			}
			actual, err := service.RequirementsModel.FindOne(ctx, source.RequirementID)
			if err != nil {
				t.Fatal(err)
			}
			actualNode, err := service.RequirementNodesModel.FindOne(ctx, node)
			if err != nil || actualNode.Status != "done" || !actualNode.CompletedAt.Valid {
				t.Fatalf("node=%+v err=%v", actualNode, err)
			}
			want := "DONE"
			if scenario == "existing quality gate" {
				want = "ACTIVE"
			}
			if actual.Status != want || (want == "DONE" && !actual.CompletedAt.Valid) || !actual.ReleasedAt.Valid || !actual.ReleasedDate.Valid {
				t.Fatalf("source status=%s completed=%v released=%v release date=%v want=%s", actual.Status, actual.CompletedAt, actual.ReleasedAt, actual.ReleasedDate, want)
			}
			if after := readReviews(); before != after {
				t.Fatal("source release mutated independent review tasks or results")
			}
			if scenario == "pending" {
				// A completed source must not make the independent review read-only.
				var review struct{ MissionID string }
				if err := db.Raw(`SELECT mission_id FROM mission_acceptance_records WHERE requirement_id=? AND role='owner'`, source.RequirementID).Scan(&review).Error; err != nil {
					t.Fatal(err)
				}
				actorCtx := context.WithValue(context.Background(), ctxkey.UserIDKey, source.ReviewerID)
				reviewer := NewMissionService(actorCtx, service)
				sourceSnapshot := func() string {
					var snapshot string
					if err := db.Raw(`SELECT to_jsonb(r)::text FROM requirements r WHERE id=?`, source.RequirementID).Scan(&snapshot).Error; err != nil {
						t.Fatal(err)
					}
					return snapshot
				}
				frozenSource := sourceSnapshot()
				for _, result := range []string{"passed", "conditional_passed"} {
					state, err := reviewer.Acceptance(review.MissionID)
					if err != nil {
						t.Fatal(err)
					}
					if !state.CanSubmitAcceptance || !state.CanComplete {
						t.Fatal("completed source disabled reviewer capabilities")
					}
					if _, err := reviewer.SaveAcceptanceResult(review.MissionID, types.SaveMissionAcceptanceResultRequest{Result: result, ExpectedVersion: &state.ResultVersion, IdempotencyKey: uuid.NewString()}); err != nil {
						t.Fatal(err)
					}
					var status string
					if err := db.Raw(`SELECT status FROM missions WHERE id=?`, review.MissionID).Scan(&status).Error; err != nil || status != "pending" {
						t.Fatalf("result selection completed task: status=%s err=%v", status, err)
					}
				}
				state, err := reviewer.Acceptance(review.MissionID)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := reviewer.Patch(review.MissionID, &types.PatchMissionRequest{AcceptanceAction: "complete", ExpectedResultVersion: &state.ResultVersion, IdempotencyKey: uuid.NewString()}); err != nil {
					t.Fatal(err)
				}
				closed, err := reviewer.Acceptance(review.MissionID)
				if err != nil || closed.CanComplete || !closed.CanSubmitAcceptance || closed.Result == nil || *closed.Result != "conditional_passed" {
					t.Fatalf("completed task capabilities/result=%+v err=%v", closed, err)
				}
				if sourceSnapshot() != frozenSource {
					t.Fatal("independent review changed completed source attributes")
				}
				var events []struct{ EventPayload []byte }
				if err := db.Table("activity_outbox").Where("event_payload->>'objectType'='requirement' AND event_payload->>'objectId'=? AND event_payload->>'eventType' LIKE 'product_acceptance.%'", source.RequirementID).Find(&events).Error; err != nil {
					t.Fatal(err)
				}
				counts := map[string]int{}
				for _, event := range events {
					var command CreateActivityEventCommand
					if err := json.Unmarshal(event.EventPayload, &command); err != nil {
						t.Fatal(err)
					}
					counts[command.EventType]++
					if command.Detail == nil || command.Detail.DetailTarget["missionId"] != review.MissionID {
						t.Fatal("source event missing task relation")
					}
				}
				if len(events) != 3 || counts["product_acceptance.result_confirmed"] != 1 || counts["product_acceptance.result_changed"] != 1 || counts["product_acceptance.task_completed"] != 1 {
					t.Fatalf("source review events=%v", counts)
				}
			}
		})
	}
}

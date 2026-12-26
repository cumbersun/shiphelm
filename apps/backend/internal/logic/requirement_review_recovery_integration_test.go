package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/google/uuid"
	"os"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/review"
	"gateai_aicp/apps/backend/internal/svc"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/integration/mtest"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Real PostgreSQL validates the locks, UUID/text joins, JSONB filter and audit
// writes. Mongo protocol responses are isolated; no platform services are used.
func TestInformationRecoveryPostgresContract(t *testing.T) {
	dsn := os.Getenv("REVIEW_RECOVERY_TEST_DSN")
	if dsn == "" {
		t.Skip("REVIEW_RECOVERY_TEST_DSN not configured")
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
	raw.SetMaxOpenConns(1)
	exec := func(q string, args ...any) {
		t.Helper()
		if err := db.Exec(q, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TEMP TABLE requirements(id uuid PRIMARY KEY,status text,deleted_at timestamptz,info_review_sites text[],info_review_requirement_type text,info_review_complexity text,info_review_client_types text[]);
CREATE TEMP TABLE requirement_nodes(id uuid PRIMARY KEY,node_code text,status text,completed_at timestamptz,deleted_at timestamptz);
CREATE TEMP TABLE work_items(id uuid PRIMARY KEY,requirement_id text,requirement_node_id text,status text,work_item_type text,completed_at timestamptz,extra jsonb,deleted_at timestamptz);
CREATE TEMP TABLE audit_logs(resource_type text,resource_id text,action_type text,actor_id uuid,context jsonb,created_at timestamptz);`)
	const req = "11111111-1111-4111-8111-111111111111"
	const node = "22222222-2222-4222-8222-222222222222"
	const wi = "33333333-3333-4333-8333-333333333333"
	now := time.Date(2026, 10, 21, 0, 0, 0, 0, time.UTC)
	exec(`INSERT INTO requirements(id,status) VALUES(?,'ACTIVE')`, req)
	exec(`INSERT INTO requirement_nodes(id,node_code,status,completed_at) VALUES(?,'start_1','done',?)`, node, now)
	exec(`INSERT INTO work_items(id,requirement_id,requirement_node_id,status,work_item_type,extra) VALUES(?,?,?,'in_progress','review','{"review":{"reviewType":"REQUIREMENT_INFO_REVIEW"}}')`, wi, req, node)
	mt := mtest.New(t, mtest.NewOptions().ClientType(mtest.Mock))
	mt.Run("restart and internal repair are idempotent", func(mt *mtest.T) {
		ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "44444444-4444-4444-8444-444444444444")
		s := &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB}
		cursor := func(collection string, doc bson.D) bson.D {
			return mtest.CreateCursorResponse(0, mt.DB.Name()+"."+collection, mtest.FirstBatch, doc)
		}
		// Create the manual review through the real initialization store path.
		newInstance := bson.D{{Key: "instanceId", Value: "i"}, {Key: "currentRoundNo", Value: 0}}
		updated := mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1})
		mt.AddMockResponses(mtest.CreateCursorResponse(0, mt.DB.Name()+"."+review.RoundsCollection, mtest.FirstBatch), cursor(review.InstancesCollection, newInstance), mtest.CreateSuccessResponse(), updated, cursor(review.InstancesCollection, newInstance))
		_, created, err := review.NewMongoStore(mt.DB).EnsureRound(ctx, review.TriggerInput{RequirementID: req, WorkItemID: wi, RequirementNodeID: node, NodeCode: "start_1", CompletedAt: now, CompletionVersion: now.Format(time.RFC3339Nano)}, review.ReviewSourceSnapshot{EditableFields: review.ReviewSnapshotEditableFields{Title: "test requirement"}})
		if err != nil {
			mt.Fatal(err)
		}
		roundID := created.RoundID
		instance := bson.D{{Key: "instanceId", Value: "i"}, {Key: "requirementId", Value: req}, {Key: "workItemId", Value: wi}, {Key: "requirementNodeId", Value: node}, {Key: "reviewType", Value: review.TypeRequirementInfo}, {Key: "status", Value: "pending"}, {Key: "currentRoundNo", Value: 1}, {Key: "currentTriggerAt", Value: now}}
		round := bson.D{{Key: "roundId", Value: roundID}, {Key: "instanceId", Value: "i"}, {Key: "requirementId", Value: req}, {Key: "workItemId", Value: wi}, {Key: "reviewType", Value: review.TypeRequirementInfo}, {Key: "roundNo", Value: 1}, {Key: "status", Value: "superseded"}, {Key: "manualReview", Value: true}, {Key: "trigger", Value: bson.M{"nodeId": node, "nodeCompletedAt": now}}}
		// Terminate using the production callback, then perform the recovery step
		// used by restart. PG contains real requirement/node/task rows throughout.
		activeInstance := append(bson.D{}, instance...)
		activeInstance = append(activeInstance, bson.E{Key: "currentRoundId", Value: roundID})
		for i := range activeInstance {
			if activeInstance[i].Key == "status" {
				activeInstance[i].Value = "pending_confirm"
			}
		}
		activeRound := append(bson.D{}, round...)
		for i := range activeRound {
			if activeRound[i].Key == "status" {
				activeRound[i].Value = "pending_confirm"
			}
		}
		exec(`UPDATE requirements SET status='TERMINATED' WHERE id=?`, req)
		mt.AddMockResponses(cursor(review.InstancesCollection, activeInstance), cursor(review.RoundsCollection, activeRound), updated, updated)
		if err := supersedeReviewsIfTerminal(ctx, s, req, []string{wi}); err != nil {
			mt.Fatal(err)
		}
		exec(`UPDATE requirements SET status='ACTIVE' WHERE id=?`, req)
		mt.AddMockResponses(cursor(review.InstancesCollection, instance), cursor(review.RoundsCollection, round), updated, updated)
		// Run the same recovery step used inside the restart transaction.
		err = db.Transaction(func(tx *gorm.DB) error {
			origDefaultDB := s.DefaultDB
			s.DefaultDB = tx
			defer func() { s.DefaultDB = origDefaultDB }()
			return NewLifecycleAPILogic(ctx, s).recoverInformationReviewsInTx(req)
		})
		if err != nil {
			mt.Fatal(err)
		}
		instance = append(instance, bson.E{Key: "currentRoundId", Value: roundID})
		for i := range instance {
			if instance[i].Key == "status" {
				instance[i].Value = "pending_confirm"
			}
		}
		for i := range round {
			if round[i].Key == "status" {
				round[i].Value = "pending_confirm"
			}
		}
		mt.AddMockResponses(cursor(review.InstancesCollection, instance), cursor(review.RoundsCollection, round))
		got, err := RecoverInformationReview(ctx, s, wi)
		if err != nil {
			mt.Fatal(err)
		}
		if got.Recovered || got.RoundID != roundID {
			mt.Fatalf("repeat: %+v", got)
		}
		var stored struct {
			Status      string
			CompletedAt time.Time
		}
		if err := db.Raw(`SELECT status,completed_at FROM requirement_nodes WHERE id=?`, node).Scan(&stored).Error; err != nil {
			mt.Fatal(err)
		}
		if stored.Status != "done" || !stored.CompletedAt.Equal(now) {
			mt.Fatalf("node was changed: %+v", stored)
		}
		var status string
		db.Raw(`SELECT status FROM work_items WHERE id=?`, wi).Scan(&status)
		if status != "in_progress" {
			mt.Fatalf("work item was completed: %s", status)
		}
		var audits int64
		db.Table("audit_logs").Count(&audits)
		if audits != 1 {
			mt.Fatalf("audit count=%d", audits)
		}
	})
	mt.Run("legacy restart commits without changing completed nodes", func(mt *mtest.T) {
		exec(`UPDATE requirements SET status='TERMINATED' WHERE id=?`, req)
		instance := review.AIReviewInstance{InstanceID: "legacy", RequirementID: req, WorkItemID: wi, RequirementNodeID: node, ReviewType: review.TypeRequirementInfo, Status: review.InstancePending, CurrentRoundNo: 1, CurrentTriggerAt: &now}
		round := review.AIReviewRound{RoundID: "legacy-round", InstanceID: "legacy", RequirementID: req, WorkItemID: wi, ReviewType: review.TypeRequirementInfo, RoundNo: 1, Status: review.RoundSuperseded, ManualReview: false, Attempts: []review.ReviewAttempt{{}}, Trigger: review.ReviewTrigger{NodeID: node, NodeCompletedAt: now}}
		mt.AddMockResponses(recoveryMongoCursor(mt, review.InstancesCollection, instance), recoveryMongoCursor(mt, review.RoundsCollection, round))
		err := db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec(`UPDATE requirements SET status='ACTIVE' WHERE id=?`, req).Error; err != nil {
				return err
			}
			s := &svc.ServiceContext{DefaultDB: tx, MongoDB: mt.DB}
			return NewLifecycleAPILogic(context.Background(), s).recoverInformationReviewsInTx(req)
		})
		if err != nil {
			mt.Fatal(err)
		}
		var status string
		if err := db.Raw(`SELECT status FROM requirements WHERE id=?`, req).Scan(&status).Error; err != nil || status != "ACTIVE" {
			mt.Fatalf("restart not committed: %s %v", status, err)
		}
		var stored struct {
			Status      string
			CompletedAt time.Time
		}
		if err := db.Raw(`SELECT status,completed_at FROM requirement_nodes WHERE id=?`, node).Scan(&stored).Error; err != nil {
			mt.Fatal(err)
		}
		if stored.Status != "done" || !stored.CompletedAt.Equal(now) {
			mt.Fatalf("completed node modified: %+v", stored)
		}
		for _, event := range mt.GetAllStartedEvents() {
			if event.CommandName != "find" {
				mt.Fatalf("legacy history modified: %s", event.CommandName)
			}
		}
		// Maintenance opts into a fresh manual round, reusing a prepared candidate.
		id := uuid.NewSHA1(uuid.NameSpaceOID, []byte("INFORMATION_RECOVERY:legacy:legacy-round")).String()
		candidate := review.AIReviewRound{ID: id, RoundID: id, InstanceID: "legacy", RequirementID: req, WorkItemID: wi, ReviewType: review.TypeRequirementInfo, RoundNo: 2, Status: review.RoundPendingConfirm, ManualReview: true, RecoveredFromRoundID: "legacy-round", Trigger: review.ReviewTrigger{NodeID: node, NodeCompletedAt: now, IdempotencyKey: "INFORMATION_RECOVERY:legacy:legacy-round"}}
		mt.AddMockResponses(recoveryMongoCursor(mt, review.InstancesCollection, instance), recoveryMongoCursor(mt, review.RoundsCollection, round), recoveryMongoCursor(mt, review.RoundsCollection, candidate), mtest.CreateSuccessResponse(bson.E{Key: "n", Value: 1}, bson.E{Key: "nModified", Value: 1}))
		result, err := RecoverInformationReview(context.Background(), &svc.ServiceContext{DefaultDB: db, MongoDB: mt.DB}, wi)
		if err != nil || !result.Recovered || result.RoundID != id {
			mt.Fatalf("legacy maintenance failed: %+v %v", result, err)
		}
		var after struct {
			Status      string
			CompletedAt time.Time
		}
		if err := db.Raw(`SELECT status,completed_at FROM requirement_nodes WHERE id=?`, node).Scan(&after).Error; err != nil {
			mt.Fatal(err)
		}
		if after.Status != stored.Status || !after.CompletedAt.Equal(stored.CompletedAt) {
			mt.Fatal("maintenance changed completed node")
		}

	})

}

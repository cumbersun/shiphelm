package productacceptance

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestLegacyTestAlignmentPreservesDataWithoutTriggersPostgres(t *testing.T) {
	tx := productionPlatformDB(t)
	compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261102_product_acceptance_review.sql"))
	compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261104_product_acceptance_testbench_delete.sql"))
	compactExec(t, tx, compactSQL(t, "testdata/legacy_independent_exemption.sql"))
	mission, actor, req, selection, event := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	compactExec(t, tx, `INSERT INTO missions(id,task_type,status) VALUES (?,'acceptance','completed')`, mission)
	compactExec(t, tx, `INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, req)
	compactExec(t, tx, `INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?)`, selection, req, mission)
	compactExec(t, tx, `INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids,result,result_version,explanation) VALUES (?,?,?,'owner',?,?,'assigned','[]','not_required',1,'历史说明')`, mission, selection, req, actor, uuid.NewString())
	compactExec(t, tx, `INSERT INTO mission_acceptance_result_history(mission_id,idempotency_key,request_fingerprint,new_result,result_version,actor_id,event_id,explanation) VALUES (?,'old','hash','not_required',1,?,?,'历史说明')`, mission, actor, event)
	compactExec(t, tx, `INSERT INTO product_acceptance_action_receipts(mission_id,idempotency_key,request_fingerprint,actor_id,action,response) VALUES (?,'old','hash',?,'result','{}')`, mission, actor)
	compactExec(t, tx, `INSERT INTO product_acceptance_management_receipts(actor_id,idempotency_key,request_fingerprint,action,requirement_id,selection_id,reason,response) VALUES (?,'manual','hash','manual',?,?,'historical','{}')`, actor, req, selection)
	compactExec(t, tx, `INSERT INTO product_acceptance_assignment_overrides(selection_id,version,reviewer_id,actor_id,reason) VALUES (?,1,?,?,'historical')`, selection, actor, actor)
	compactExec(t, tx, `INSERT INTO product_acceptance_deliveries(mission_id,recipient_id,event_key,payload,state) VALUES (?,?,'old-message','{}','error')`, mission, actor)
	for _, recipient := range []string{actor, uuid.NewString()} {
		compactExec(t, tx, `INSERT INTO product_acceptance_alert_states(environment,policy_key,recipient_id,fingerprint,version,payload) VALUES ('test','weekly',?,'hash',1,'{}')`, recipient)
	}
	alignment := compactSQL(t, "../../sql/maintenance/20261120_test_acceptance_align_seven_tables.sql")
	if err := tx.Transaction(func(db *gorm.DB) error { return db.Exec(alignment).Error }); err == nil {
		t.Fatal("accepted without test opt-in")
	}
	compactExec(t, tx, `SET LOCAL codrive.allow_test_acceptance_alignment='on'`)
	if err := tx.Transaction(func(db *gorm.DB) error { return db.Exec(alignment).Error }); err == nil {
		t.Fatal("legacy triggers did not expose the unsafe upgrade")
	}
	cleanup := compactSQL(t, "../../sql/migrations/20261120_product_acceptance_remove_legacy_triggers.sql")
	compactExec(t, tx, cleanup)
	compactExec(t, tx, cleanup)
	compactExec(t, tx, alignment)
	compactExec(t, tx, compactSQL(t, "../../sql/migrations/20261118_acceptance_review_exemption.sql"))
	var n int64
	if err := tx.Raw(`SELECT count(*) FROM pg_tables WHERE schemaname='public' AND (tablename LIKE 'product_acceptance_%' OR tablename LIKE 'mission_acceptance_%')`).Scan(&n).Error; err != nil || n != 7 {
		t.Fatal("not seven public tables", n, err)
	}
	if err := tx.Raw(`SELECT count(*) FROM pg_trigger t JOIN pg_proc p ON p.oid=t.tgfoid WHERE NOT t.tgisinternal AND p.proname LIKE 'product_acceptance_%'`).Scan(&n).Error; err != nil || n != 0 {
		t.Fatal("acceptance triggers remain", n, err)
	}
	var explanation string
	if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='result_history' AND event_id=?", event).Pluck("explanation", &explanation).Error; err != nil || explanation != "历史说明" {
		t.Fatal("history lost", explanation, err)
	}
	if err := tx.Table("acceptance_legacy_20261120_req12387.mission_acceptance_result_history").Count(&n).Error; err != nil || n != 1 {
		t.Fatal("archive lost", n, err)
	}
	if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='notification' AND response->>'kind'='alert_state'").Count(&n).Error; err != nil || n != 2 {
		t.Fatal("alert states lost", n, err)
	}
	store := NewStore(tx)
	if _, err := store.SaveResult(context.Background(), ResultInput{MissionID: mission, ActorID: actor, Result: NotRequired, Explanation: "更正说明", ExpectedVersion: 1, IdempotencyKey: "after-alignment"}, func(db *gorm.DB, e Event) error {
		return db.Exec("INSERT INTO acceptance_test_events(id) VALUES (?)", e.ID).Error
	}); err != nil {
		t.Fatal("new writer failed", err)
	}
	// Duplicate application is rejected, rather than copying or deleting rows again.
	if err := tx.Transaction(func(db *gorm.DB) error { return db.Exec(alignment).Error }); err == nil {
		t.Fatal("repeated alignment accepted")
	}
}

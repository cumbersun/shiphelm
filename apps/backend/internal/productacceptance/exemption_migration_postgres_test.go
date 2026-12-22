package productacceptance

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Exercise both seven-table creation paths, never the shared test or production DB.
func TestProductionExemptionUpgradePostgres(t *testing.T) {
	for _, upgraded := range []bool{false, true} {
		name := "fresh-install"
		if upgraded {
			name = "upgraded-seven-tables"
		}
		t.Run(name, func(t *testing.T) {
			tx := productionBaseDB(t, upgraded)
			mission, actor, req, selection, history := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
			compactExec(t, tx, `INSERT INTO missions(id,task_type,status,completed_at) VALUES (?,'acceptance','completed',now())`, mission)
			compactExec(t, tx, `INSERT INTO product_acceptance_claims(requirement_id,source) VALUES (?,'manual')`, req)
			compactExec(t, tx, `INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts,mission_id) VALUES (?,?,1,'owner','manual','{}','{}',?)`, selection, req, mission)
			compactExec(t, tx, `INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids,result,result_version) VALUES (?,?,?,'owner',?,?,'assigned','[]','passed',1)`, mission, selection, req, actor, uuid.NewString())
			input := ResultInput{MissionID: mission, ActorID: actor, Result: Passed, ExpectedVersion: 0, IdempotencyKey: "pre-upgrade"}
			hash, err := fingerprint(input)
			if err != nil {
				t.Fatal(err)
			}
			compactExec(t, tx, `INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,actor_id,action,response) VALUES ('mission',?,?,'pre-upgrade',?,?,'result','{"result":"passed","resultVersion":1,"changed":true,"status":"completed"}')`, mission, mission, hash, actor)
			compactExec(t, tx, `INSERT INTO product_acceptance_action_receipts(id,receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,actor_id,action,new_result,result_version,event_id) VALUES (?,'result_history',?,?,'pre-upgrade',?,?,'result_history','passed',1,?)`, history, mission, mission, hash, actor, uuid.NewString())
			var before, after string
			compactExec(t, tx, `SELECT 1`)
			if err := tx.Raw(`SELECT (to_jsonb(r)-'explanation')::text FROM product_acceptance_action_receipts r WHERE id=?`, history).Scan(&before).Error; err != nil {
				t.Fatal(err)
			}
			migration := compactSQL(t, "../../sql/migrations/20261118_acceptance_review_exemption.sql")
			compactExec(t, tx, migration)
			compactExec(t, tx, migration)
			if err := tx.Raw(`SELECT (to_jsonb(r)-'explanation')::text FROM product_acceptance_action_receipts r WHERE id=?`, history).Scan(&after).Error; err != nil || before != after {
				t.Fatal("historical receipt changed", err)
			}
			var legacy *string
			if err := tx.Raw(`SELECT to_regclass('public.mission_acceptance_result_history')::text`).Row().Scan(&legacy); err != nil || legacy != nil {
				t.Fatal("created legacy history", err)
			}
			store := NewStore(tx)
			writer := func(db *gorm.DB, event Event) error {
				return db.Exec(`INSERT INTO acceptance_test_events(id) VALUES (?)`, event.ID).Error
			}
			replay, err := store.SaveResult(context.Background(), input, writer)
			if err != nil || replay.ResultVersion != 1 {
				t.Fatal("old command replay", replay, err)
			}
			input.ExpectedVersion = 1
			input.IdempotencyKey = "after-upgrade"
			input.Result = NotRequired
			input.Explanation = "无需复验"
			if _, err := store.SaveResult(context.Background(), input, writer); err != nil {
				t.Fatal("production save", err)
			}
			input.ExpectedVersion = 2
			input.IdempotencyKey = "correct-note"
			input.Explanation = "更正说明"
			if _, err := store.SaveResult(context.Background(), input, writer); err != nil {
				t.Fatal("production correction", err)
			}
			var notes []string
			if err := tx.Table("product_acceptance_action_receipts").Where("receipt_scope='result_history' AND mission_id=?", mission).Order("result_version").Pluck("explanation", &notes).Error; err != nil || len(notes) != 3 || notes[0] != "" || notes[2] != "更正说明" {
				t.Fatal("history", notes, err)
			}
			reject := func(query string, args ...any) {
				t.Helper()
				if err := tx.Transaction(func(db *gorm.DB) error { return db.Exec(query, args...).Error }); err == nil {
					t.Fatal("invalid data accepted", query)
				}
			}
			reject(`UPDATE mission_acceptance_records SET explanation='  ' WHERE mission_id=?`, mission)
			for _, pair := range [][3]string{{"not_required", "not_required", " "}, {"passed", "passed", ""}, {"passed", "invalid", ""}} {
				reject(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,mission_id,idempotency_key,request_fingerprint,actor_id,action,old_result,new_result,result_version,event_id,explanation) VALUES ('result_history',?,?,?,'hash',?,'result_history',?,?,4,?,?)`, mission, mission, uuid.NewString(), actor, pair[0], pair[1], uuid.NewString(), pair[2])
			}
			reject(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action) VALUES ('assignment',?,?,'hash',?,'override_assignment')`, selection, uuid.NewString(), actor)
			reject(`INSERT INTO product_acceptance_action_receipts(receipt_scope,scope_id,idempotency_key,request_fingerprint,actor_id,action,response) VALUES ('notification',?,?,'hash',?,'operational_notice',?::jsonb)`, uuid.NewString(), uuid.NewString(), actor, json.RawMessage(`{}`))
		})
	}
}

package model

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

func TestAcceptanceMissionsBoardPostgres(t *testing.T) {
	dsn := os.Getenv("PRODUCT_ACCEPTANCE_READ_TEST_DSN")
	if dsn == "" {
		t.Skip("requires disposable acceptance fixture")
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
	var marker bool
	var name string
	if err := db.Raw(`SELECT current_database()`).Scan(&name).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Raw(`SELECT to_regclass('public.acceptance_test_events') IS NOT NULL`).Scan(&marker).Error; err != nil || !marker || !strings.HasPrefix(name, "product_acceptance_") {
		t.Fatal("disposable fixture missing", err)
	}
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
	exec(`ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_url text;
 CREATE TEMP TABLE task_artifacts(id uuid PRIMARY KEY,deleted_at timestamptz,status text,artifact_type text,task_id uuid) ON COMMIT DROP;
 CREATE TEMP TABLE artifacts_owner_bindings(artifact_id uuid,deleted_at timestamptz,owner_type text,owner_id uuid) ON COMMIT DROP;
 CREATE TEMP TABLE task_owner_bindings(task_id uuid,deleted_at timestamptz,owner_type text,owner_id uuid) ON COMMIT DROP`)
	owner, review, normal := uuid.NewString(), uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO users(id,status,username) VALUES (?,'ACTIVE','reviewer')`, owner)
	start := time.Date(2026, 11, 5, 16, 0, 0, 0, time.UTC)
	end := time.Date(2026, 11, 13, 16, 0, 0, 0, time.UTC)
	exec(`INSERT INTO missions(id,task_type,mission_no,title,status,priority,planned_start_at,planned_end_at,created_at,updated_at) VALUES (?,'acceptance','991','source acceptance','pending','P2',?,?,clock_timestamp(),clock_timestamp()),(?,'normal','992','ordinary mission','pending','P2','2026-11-06T00:00:00Z','2026-11-13T00:00:00Z',clock_timestamp(),clock_timestamp())`, review, start, end, normal)
	for _, id := range []string{review, normal} {
		exec(`INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES (?,?,?,'OWNER')`, uuid.NewString(), id, owner)
		artifact := uuid.NewString()
		exec(`INSERT INTO task_artifacts(id,status,artifact_type) VALUES (?,'ACTIVE','FINAL')`, artifact)
		exec(`INSERT INTO artifacts_owner_bindings(artifact_id,owner_type,owner_id) VALUES (?,'mission',?)`, artifact, id)
	}
	req, selection := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, req)
	exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,1,'owner','manual','{}','{}')`, selection, req)
	exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, review, selection, req, owner, uuid.NewString())
	orphan, stale := uuid.NewString(), uuid.NewString()
	for _, id := range []string{orphan, stale} {
		exec(`INSERT INTO missions(id,task_type,status,created_at,updated_at) VALUES (?,'acceptance','pending',clock_timestamp(),clock_timestamp())`, id)
		exec(`INSERT INTO mission_members(id,mission_id,user_id,member_type) VALUES (?,?,?,'OWNER')`, uuid.NewString(), id, owner)
	}
	staleReq, staleSelection := uuid.NewString(), uuid.NewString()
	exec(`INSERT INTO product_acceptance_claims(requirement_id,source,state) VALUES (?,'manual','committed')`, staleReq)
	exec(`INSERT INTO product_acceptance_selections(id,requirement_id,candidate_revision,role,mode,frozen_facts,group_counts) VALUES (?,?,1,'owner','manual','{}','{}')`, staleSelection, staleReq)
	exec(`INSERT INTO mission_acceptance_records(mission_id,selection_id,requirement_id,role,reviewer_id,execution_pd_id,assignment_state,snapshot_ids) VALUES (?,?,?,'owner',?,?,'assigned','[]')`, stale, staleSelection, staleReq, uuid.NewString(), uuid.NewString())
	store := NewMissionModel(tx)
	rows, err := store.FindBoardMissions(context.Background(), owner, time.Time{}, BoardMissionFilter{})
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, row := range rows {
		var data map[string]any
		body, _ := json.Marshal(row)
		_ = json.Unmarshal(body, &data)
		want := "normal"
		if row.ID == review {
			want = "acceptance"
		}
		if data["TaskType"] != want || !row.HasMaterials {
			t.Error("real board query lost type or material fixture", data)
		}
	}
	for _, test := range []struct {
		filter, day string
		want        int
	}{{"starts_today", "2026-11-06", 2}, {"starts_today", "2026-11-05", 0}, {"due_today", "2026-11-13", 2}, {"due_today", "2026-11-14", 0}, {"overdue", "2026-11-13", 0}, {"overdue", "2026-11-14", 2}} {
		t.Run(test.filter+"_"+test.day, func(t *testing.T) {
			day, _ := time.Parse("2006-01-02", test.day)
			rows, err := store.FindBoardMissions(context.Background(), owner, time.Time{}, BoardMissionFilter{QuickFilter: test.filter, ReferenceDay: day})
			if err != nil || len(rows) != test.want {
				t.Errorf("date filter shifted acceptance or changed ordinary task: rows=%+v err=%v", rows, err)
			}
		})
	}
}

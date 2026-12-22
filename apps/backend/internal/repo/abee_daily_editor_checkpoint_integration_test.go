package repo

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestDailyEditorCheckpointPostgresFencesClaimsAndKeepsNonpublishable(t *testing.T) {
	db, _, job, _ := dailyTwoPhaseFixture(t)
	job.GroupScope = "auto_requirement"
	b, e := os.ReadFile("../../sql/migrations/add_lark_abee_daily_editor_checkpoints.sql")
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Exec(string(b)).Error; e != nil {
		t.Fatal(e)
	}
	store := NewAbeeDailySummaryJobRepository(db).(AbeeDailyEditorCheckpointRepository)
	ctx := context.Background()
	digest := strings.Repeat("b", 64)
	c := AbeeDailyEditorCheckpoint{Receipt: `{"verdict":"skip","issues":[{"code":"selection","keys":[],"source_message_ids":["om_one"],"reason":"没有新内容"}],"decision":"skip","markdown":"","facts":[]}`, Trace: `[{"type":"ai"}]`, Attempts: 1, ElapsedMS: 1400}
	if ok, e := store.SaveEditorCheckpoint(ctx, job, digest, c); e != nil || !ok {
		t.Fatal(ok, e)
	}
	loaded, e := store.LoadEditorCheckpoint(ctx, job, digest)
	if e != nil || loaded == nil || *loaded != c {
		t.Fatal(loaded, e)
	}
	wrong := job
	wrong.AppID = "other"
	if loaded, e = store.LoadEditorCheckpoint(ctx, wrong, digest); e != nil || loaded != nil {
		t.Fatal("cross-app cache", loaded, e)
	}
	old := job
	job.AttemptCount++
	if e = db.Exec("UPDATE lark_abee_daily_summary_jobs SET attempt_count=? WHERE id=?::uuid", job.AttemptCount, job.ID).Error; e != nil {
		t.Fatal(e)
	}
	if ok, e := store.SaveEditorCheckpoint(ctx, old, strings.Repeat("c", 64), c); e != nil || ok {
		t.Fatal("stale claim wrote", ok, e)
	}
	if loaded, e = store.LoadEditorCheckpoint(ctx, job, digest); e != nil || loaded == nil {
		t.Fatal("new legitimate claim lost valid checkpoint", loaded, e)
	}
	if loaded, e = store.LoadEditorCheckpoint(ctx, job, strings.Repeat("c", 64)); e != nil || loaded != nil {
		t.Fatal("wrong input reused", loaded, e)
	}
	if e = db.Exec("UPDATE lark_abee_daily_editor_checkpoints SET receipt='{}' WHERE job_id=?::uuid", job.ID).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = store.LoadEditorCheckpoint(ctx, job, digest); e == nil {
		t.Fatal("corrupt receipt accepted")
	}
	dailyTwoPhaseNoIntent(t, db)
	var status string
	db.Raw("SELECT status FROM lark_abee_daily_summary_jobs WHERE id=?::uuid", job.ID).Scan(&status)
	if status != "CLAIMED" {
		t.Fatal("candidate became approved/publication", status)
	}
}

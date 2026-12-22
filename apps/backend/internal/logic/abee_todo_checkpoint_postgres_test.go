package logic

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/repo"
)

func TestTodoCheckpointPostgresExactScopeImmutableAndRetryCounters(t *testing.T) {
	db := tasklistPipelineDB(t)
	sql, err := os.ReadFile("../../sql/migrations/add_lark_abee_todo_extraction_checkpoints.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(sql)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := repo.NewAbeeTodoRunRepository(db)
	start, end := todoEvidenceWindow()
	in := repo.AbeeTodoRun{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end, EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
	first, err := store.Freeze(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if ok, e := store.ReserveInferenceAttempt(ctx, first, in.Environment, in.AppID, in.EvidenceDigest); e != nil || !ok {
		t.Fatal(e)
	}
	key := strings.Repeat("c", 64)
	winner, err := store.ExtractionCheckpoint(ctx, first, in.Environment, in.AppID, in.EvidenceDigest, key, []byte(`{"schema_version":"1","coverage":[],"candidates":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	// A different proposal cannot overwrite the first validated checkpoint.
	other, err := store.ExtractionCheckpoint(ctx, first, in.Environment, in.AppID, in.EvidenceDigest, key, []byte(`{"must_not_replace":true}`))
	if err != nil || string(other) != string(winner) {
		t.Fatalf("checkpoint was mutable: %s %v", other, err)
	}
	// Machine retry state creates a new run but not a new model input.
	in.EvidenceDigest = strings.Repeat("d", 64)
	second, err := store.Freeze(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if ok, e := store.ReserveInferenceAttempt(ctx, second, in.Environment, in.AppID, in.EvidenceDigest); e != nil || !ok {
		t.Fatal(e)
	}
	got, err := store.ExtractionCheckpoint(ctx, second, in.Environment, in.AppID, in.EvidenceDigest, key, nil)
	if err != nil || string(got) != string(winner) {
		t.Fatalf("retry lost prior validated stage: %s %v", got, err)
	}
	miss, err := store.ExtractionCheckpoint(ctx, second, in.Environment, in.AppID, in.EvidenceDigest, strings.Repeat("e", 64), nil)
	if err != nil || len(miss) != 0 {
		t.Fatalf("changed source manifest reused proposal: %s %v", miss, err)
	}
	if _, err = store.ExtractionCheckpoint(ctx, second, "prod", in.AppID, in.EvidenceDigest, key, nil); err == nil {
		t.Fatal("cross environment read allowed")
	}
	in.ContractDigest = strings.Repeat("f", 64)
	third, err := store.Freeze(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if ok, e := store.ReserveInferenceAttempt(ctx, third, in.Environment, in.AppID, in.EvidenceDigest); e != nil || !ok {
		t.Fatal(e)
	}
	miss, err = store.ExtractionCheckpoint(ctx, third, in.Environment, in.AppID, in.EvidenceDigest, key, nil)
	if err != nil || len(miss) != 0 {
		t.Fatalf("changed contract reused proposal: %s %v", miss, err)
	}
	var counts []int
	if err = db.Raw("SELECT inference_attempt_count FROM lark_abee_group_todo_runs ORDER BY id").Scan(&counts).Error; err != nil || len(counts) != 3 {
		t.Fatal(err)
	}
	for _, n := range counts {
		if n != 1 {
			t.Fatalf("checkpoint reset attempt: %v", counts)
		}
	}
	var canonical map[string]any
	if err = json.Unmarshal(winner, &canonical); err != nil || canonical["schema_version"] != "1" {
		t.Fatal("typed proposal damaged")
	}
}

func TestTodoCheckpointPostgresAgentResumeAfterAuditDeadline(t *testing.T) {
	db := tasklistPipelineDB(t)
	ctx := context.Background()
	store := repo.NewAbeeTodoRunRepository(db)
	e := todoPlanEvidence(t, "请整理登录问题")
	start, end := todoEvidenceWindow()
	x := &todoReviewSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`}}
	good := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`
	for attempt := 1; attempt <= 2; attempt++ {
		e.RetryAttempt = attempt
		digest, err := e.Digest()
		if err != nil {
			t.Fatal(err)
		}
		id, err := store.Freeze(ctx, repo.AbeeTodoRun{Environment: "test", AppID: "abee-dev", ChatID: e.ChatID, MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end, EvidenceDigest: digest, ContractDigest: strings.Repeat("b", 64)})
		if err != nil {
			t.Fatal(err)
		}
		if ok, err := store.ReserveInferenceAttempt(ctx, id, "test", "abee-dev", digest); err != nil || !ok {
			t.Fatal(err)
		}
		cp := abeeTodoRunCheckpoint{store: store, id: id, env: "test", app: "abee-dev", digest: digest}
		r := &abeeTodoAgentFake{reply: good}
		if attempt == 1 {
			r.err = context.DeadlineExceeded
		}
		out, err := RunAbeeTodoAgents(ctx, x, r, e, cp)
		if attempt == 1 && err == nil {
			t.Fatal("failed audit passed")
		}
		if attempt == 2 && (err != nil || !out.Ready || len(out.Accepted) != 1 || x.calls != 1) {
			t.Fatalf("PG checkpoint did not resume real pipeline: out=%+v calls=%d err=%v", out, x.calls, err)
		}
	}
	var checkpoints, items int64
	db.Table("lark_abee_todo_extraction_checkpoints").Count(&checkpoints)
	db.Table("lark_abee_group_todos").Count(&items)
	if checkpoints != 1 || items != 0 {
		t.Fatalf("proposal became a Task intent: checkpoints=%d items=%d", checkpoints, items)
	}
}

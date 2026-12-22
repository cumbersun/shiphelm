package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
)

func TestTodoFrozenEvidenceBudgetPersistsAcrossRestartAndNewVersion(t *testing.T) {
	db := tasklistPipelineDB(t)
	ctx := context.Background()
	start, end := todoEvidenceWindow()
	r := repo.NewAbeeTodoRunRepository(db)
	run := repo.AbeeTodoRun{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end, EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64)}
	id, err := r.Freeze(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		ok, e := r.ReserveInferenceAttempt(ctx, id, run.Environment, run.AppID, run.EvidenceDigest)
		if e != nil || !ok {
			t.Fatal(i, ok, e)
		}
	}
	restarted := repo.NewAbeeTodoRunRepository(db)
	if ok, e := restarted.ReserveInferenceAttempt(ctx, id, run.Environment, run.AppID, run.EvidenceDigest); e != nil || ok {
		t.Fatal("same frozen evidence loop", ok, e)
	}
	run.EvidenceDigest = strings.Repeat("c", 64)
	next, e := r.Freeze(ctx, run)
	if e != nil || next == id {
		t.Fatal(next, e)
	}
	if ok, e := restarted.ReserveInferenceAttempt(ctx, next, run.Environment, run.AppID, run.EvidenceDigest); e != nil || !ok {
		t.Fatal("new evidence blocked", ok, e)
	}
	if ok, e := restarted.ReserveInferenceAttempt(ctx, next, run.Environment, "other", run.EvidenceDigest); e != nil || ok {
		t.Fatal("cross-app attempt", ok, e)
	}
}

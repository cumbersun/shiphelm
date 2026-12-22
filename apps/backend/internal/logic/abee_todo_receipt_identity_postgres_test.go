package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

func TestTodoSharedQuotePostgresRebindPreservesBothOriginalTokens(t *testing.T) {
	db := tasklistPipelineDB(t)
	ctx := context.Background()
	store := repo.NewAbeeTodoRepository(db)
	runs := repo.NewAbeeTodoRunRepository(db)
	now := time.Now().UTC().Truncate(time.Second)
	due := now.Add(24 * time.Hour)
	run := repo.AbeeTodoRun{Environment: "test", AppID: "shared-quote", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: now.Add(-time.Hour), WindowEnd: now.Add(-time.Minute), EvidenceDigest: strings.Repeat("a", 64), ContractDigest: strings.Repeat("b", 64), ResourcePartition: `{"enabled":true}`}
	id, err := runs.Freeze(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	base := repo.AbeeTodoItem{Environment: run.Environment, AppID: run.AppID, ChatID: run.ChatID, MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", SourceMessageID: "om_two", SourceVersion: "v1", Summary: "补说明", AssigneeOpenID: "ou_one", DueDate: due.In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateOnly), DueAt: &due, RecognizedAt: now, CreateAfter: now.Add(10 * time.Minute)}
	second := base
	second.Summary = "列验收点"
	second.AssigneeOpenID = "ou_two"
	proposals := []repo.AbeeTodoSubmission{{CandidateHandle: "first", EvidenceQuote: "我补说明，你列验收点", Item: base}, {CandidateHandle: "second", EvidenceQuote: "我补说明，你列验收点", Item: second}}
	old, err := store.SubmitReviewedRun(ctx, id, "test", run.AppID, run.EvidenceDigest, strings.Repeat("c", 64), proposals)
	if err != nil || len(old) != 2 {
		t.Fatalf("initial: %+v %v", old, err)
	}
	if err = db.Exec("UPDATE lark_abee_group_todos SET status='PRECHECK_BLOCKED',last_error_code='REVIEW_REFRESH_REQUIRED' WHERE app_id=?", run.AppID).Error; err != nil {
		t.Fatal(err)
	}
	run.EvidenceDigest = strings.Repeat("d", 64)
	next, err := runs.Freeze(ctx, run)
	if err != nil {
		t.Fatal(err)
	}
	for i := range proposals {
		proposals[i].CandidateHandle = "renamed-" + proposals[i].CandidateHandle
		proposals[i].Item.RecognizedAt = now.Add(time.Minute)
		proposals[i].Item.CreateAfter = now.Add(11 * time.Minute)
	}
	proposals[0], proposals[1] = proposals[1], proposals[0]
	healthy := base
	healthy.SourceMessageID = "om_independent"
	healthy.RecognizedAt = now.Add(time.Minute)
	healthy.CreateAfter = now.Add(11 * time.Minute)
	proposals = append(proposals, repo.AbeeTodoSubmission{CandidateHandle: "new", EvidenceQuote: "独立事项", Item: healthy})
	got, err := store.SubmitReviewedRun(ctx, next, "test", run.AppID, run.EvidenceDigest, strings.Repeat("e", 64), proposals)
	if err != nil || len(got) != 3 {
		t.Fatalf("rebind: %+v %v", got, err)
	}
	for _, before := range old {
		found := false
		for _, after := range got {
			if before.ID == after.ID {
				found = true
				if before.CreateToken != after.CreateToken || before.SourceItemKey != after.SourceItemKey {
					t.Fatal("durable identity changed")
				}
			}
		}
		if !found {
			t.Fatal("original action lost")
		}
	}
	again, err := store.SubmitReviewedRun(ctx, next, "test", run.AppID, run.EvidenceDigest, strings.Repeat("e", 64), proposals)
	if err != nil || len(again) != 3 {
		t.Fatalf("replay: %+v %v", again, err)
	}
	var total int64
	if err = db.Table("lark_abee_group_todos").Count(&total).Error; err != nil || total != 3 {
		t.Fatalf("duplicate: %d %v", total, err)
	}
}

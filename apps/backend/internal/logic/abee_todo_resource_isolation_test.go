package logic

import (
	"context"
	"encoding/json"
	"errors"
	"gateai_aicp/apps/backend/internal/repo"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

func TestTodoResourcesIsolateFailureAndRetainReplyForSemanticReview(t *testing.T) {
	good := todoEvidenceMessage("om_good", "我今天整理截图")
	bad := todoResourceMessage("om_bad", "image", `{"image_key":"bad"}`)
	reply := todoEvidenceMessage("om_reply", "这个我负责")
	reply.ParentID = "om_bad"
	got, resources, failed := isolateAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{failKey: "bad"}, []larkopenapi.ChatMessage{good, bad, reply}, nil)
	if len(got) != 2 || got[0].MessageID != "om_good" || got[1].MessageID != "om_reply" || len(resources) != 0 || failed["om_bad"] == "" || failed["om_reply"] != "" {
		t.Fatalf("unsafe partition: sources=%v resources=%d failures=%v", got, len(resources), failed)
	}
}

func TestTodoRichPostMirroredContentIsOneAttachment(t *testing.T) {
	m := todoResourceMessage("om_rich", "post", `{"content":[[{"tag":"img","image_key":"img_1"}]],"content_v2":[[{"tag":"img","image_key":"img_1"}]]}`)
	r, err := ReadAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{}, []larkopenapi.ChatMessage{m})
	if err != nil || len(r) != 1 {
		t.Fatalf("mirrored rich post rejected: resources=%d err=%v", len(r), err)
	}
	start, end := todoEvidenceWindow()
	if _, err = BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}, Resources: r, ResourceLookup: abeeTodoResourceLookupFake{}}); err != nil {
		t.Fatalf("download succeeded but evidence freeze rejected same mirrored post: %v", err)
	}
}

type todoFailureRecorderFake struct {
	failures map[string]string
	fail     bool
}

func (f *todoFailureRecorderFake) RecordResourceFailures(_ context.Context, _ repo.AbeeTodoResourceRetry, failures map[string]string) error {
	if f.fail {
		return errors.New("database unavailable")
	}
	f.failures = failures
	return nil
}

func TestTodoIsolatedWindowDurablyRetainsBadSourceAndPreflightPartition(t *testing.T) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我明天整理截图")
	bad := todoResourceMessage("om_bad", "image", `{"image_key":"bad"}`)
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{good, bad}}, contents: []larkopenapi.ChatMessage{good}}
	sink := &todoFailureRecorderFake{}
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	in := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc", Group: group, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute, ResourceLookup: abeeTodoResourceLookupFake{failKey: "bad"}, ResourceFailures: sink}
	clock := func() time.Time { return end.Add(time.Minute) }
	e, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, in, clock)
	if err != nil || len(e.Sources) != 1 || e.Sources[0].Handle != "om_good" || sink.failures["om_bad"] == "" {
		t.Fatalf("partition lost: %+v failures=%v error=%v", e, sink.failures, err)
	}
	original, _ := e.Digest()
	partition, err := decodeAbeeTodoResourcePartition(abeeTodoResourcePartitionJSON(e))
	if err != nil {
		t.Fatal(err)
	}
	// Successful later download must not expand the already approved partition.
	in.ResourceLookup = abeeTodoResourceLookupFake{}
	in.ResourceFailures = partition.recorder()
	in.FrozenResourceFailures = partition.UnavailableSources
	replay, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, in, clock)
	digest, _ := replay.Digest()
	if err != nil || digest != original {
		t.Fatalf("preflight partition drift: %v %s/%s", err, digest, original)
	}
	in.ResourceFailures = sink
	sink.fail = true
	if _, err = CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, in, clock); err == nil {
		t.Fatal("failure record loss was treated as success")
	}
}

func TestTodoResourceRetryQueueSurvivesRestartAndFencesOldClaim(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := repo.NewAbeeTodoThreadRepository(db)
	start, end := todoEvidenceWindow()
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_bad": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"})
	if err != nil || claim == nil {
		t.Fatal(claim, err)
	}
	// A new process sees the same durable failure after its lost claim expires.
	if err = db.Exec("UPDATE lark_abee_group_todo_resource_retries SET locked_until=now()-interval '1 second'").Error; err != nil {
		t.Fatal(err)
	}
	restarted := repo.NewAbeeTodoThreadRepository(db)
	next, err := restarted.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"})
	if err != nil || next == nil || next.ID != claim.ID || next.AttemptCount != 2 {
		t.Fatal(next, err)
	}
	if err = store.FinishResourceRetry(ctx, *claim, nil, true); err == nil {
		t.Fatal("stale worker resolved new claim")
	}
	if err = restarted.FinishResourceRetry(ctx, *next, nil, false); err != nil {
		t.Fatal(err)
	}
	var row struct {
		Status         string
		FailedSources  string
		FailureHistory string
	}
	db.Raw("SELECT status,failed_sources::text, failure_history::text FROM lark_abee_group_todo_resource_retries WHERE id=?::uuid", next.ID).Scan(&row)
	if row.Status != "PENDING" || !strings.Contains(row.FailedSources, "om_bad") {
		t.Fatalf("failed inference lost retry: %+v", row)
	}
	db.Exec("UPDATE lark_abee_group_todo_resource_retries SET next_retry_at=now()-interval '1 second'")
	last, err := restarted.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"})
	if err != nil || last == nil {
		t.Fatal(last, err)
	}
	if err = restarted.FinishResourceRetry(ctx, *last, nil, true); err != nil {
		t.Fatal(err)
	}
	db.Raw("SELECT status,failed_sources::text,failure_history::text FROM lark_abee_group_todo_resource_retries WHERE id=?::uuid", last.ID).Scan(&row)
	if row.Status != "RESOLVED" || row.FailedSources != "{}" || !strings.Contains(row.FailureHistory, "om_bad") {
		t.Fatalf("resolved outcome lost history: %+v", row)
	}
	if other, err := restarted.ClaimResourceRetry(ctx, "test", "other-app", "debug", "qc", []string{"oc_group"}); err != nil || other != nil {
		t.Fatal("cross-app claim", other, err)
	}
}

func TestTodoResourceRetryRejectsLateFinishWithSameAttemptDifferentToken(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	store := repo.NewAbeeTodoThreadRepository(db)
	start, end := todoEvidenceWindow()
	ctx := context.Background()
	err = store.RecordResourceFailures(ctx, repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}, map[string]string{"om_one": "RESOURCE_UNAVAILABLE"})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"})
	if err != nil || claim == nil {
		t.Fatal(err)
	}
	// A replacement execution must fence the old callback even when continuing
	// the same counted attempt. Counters alone cannot express this ownership.
	if err = db.Exec("ALTER TABLE lark_abee_group_todo_resource_retries ADD COLUMN IF NOT EXISTS claim_token text NOT NULL DEFAULT ''").Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("UPDATE lark_abee_group_todo_resource_retries SET claim_token='replacement-owner'").Error; err != nil {
		t.Fatal(err)
	}
	if err = store.FinishResourceRetry(ctx, *claim, nil, true); err == nil {
		t.Fatal("late callback cleared a replacement execution with the same attempt count")
	}
}

func TestTodoResourceRetryServesUntriedSourcesBeforeRepeatedFailures(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	store := repo.NewAbeeTodoThreadRepository(db)
	start, end := todoEvidenceWindow()
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	ctx := context.Background()
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_old": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("UPDATE lark_abee_group_todo_resource_retries SET attempt_count=15,next_retry_at=now()-interval '1 hour'").Error; err != nil {
		t.Fatal(err)
	}
	scope.WindowStart = start.Add(time.Minute)
	scope.WindowEnd = end.Add(time.Minute)
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_new": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"}, 20)
	if err != nil || claim == nil || len(claim.SourceIDs()) != 1 || claim.SourceIDs()[0] != "om_new" {
		t.Fatalf("fresh work stuck behind repeated failure: %+v %v", claim, err)
	}
	if err = store.FinishResourceRetry(ctx, *claim, nil, true); err != nil {
		t.Fatal(err)
	}
	claim, err = store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"}, 20)
	if err != nil || claim == nil || claim.SourceIDs()[0] != "om_old" {
		t.Fatalf("old failure was lost: %+v %v", claim, err)
	}
}

func isolationExpertReply(e AbeeTodoEvidence, review bool) string {
	coverage := []map[string]string{}
	candidates := []map[string]string{}
	verdicts := []map[string]string{}
	resources := []map[string]string{}
	for _, source := range e.Sources {
		text := "我明天整理截图A"
		if source.Handle == "om_bad" {
			text = "我明天整理截图B"
		}
		status := "candidate"
		if review {
			status = "checked"
		}
		coverage = append(coverage, map[string]string{"source_handle": source.Handle, "status": status})
		candidates = append(candidates, map[string]string{"candidate_handle": "c_" + source.Handle, "source_handle": source.Handle, "evidence_quote": text, "action": text, "decision": "create", "assignee_kind": "absent", "due_text": "明天"})
		verdicts = append(verdicts, map[string]string{"candidate_handle": "c_" + source.Handle, "decision": "accept", "evidence_quote": text, "reason": "明确承诺"})
	}
	for _, resource := range e.Resources {
		status := "read"
		if review {
			status = "checked"
		}
		resources = append(resources, map[string]string{"resource_handle": resource.Handle, "status": status})
	}
	out := map[string]any{"schema_version": "1", "coverage": coverage, "resource_coverage": resources}
	if review {
		out["verdicts"] = verdicts
	} else {
		out["candidates"] = candidates
	}
	raw, _ := json.Marshal(out)
	return string(raw)
}

func TestTodoResourceRecoveryReplayKeepsExactlyOneIntentPerOriginalSource(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	start, end := todoEvidenceWindow()
	ctx := context.Background()
	clock := func() time.Time { return end.Add(time.Minute) }
	good := todoEvidenceMessage("om_good", "我明天整理截图A")
	bad := todoResourceMessage("om_bad", "post", `{"content":[[{"tag":"text","text":"我明天整理截图B"},{"tag":"img","image_key":"bad"}]]}`)
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{good, bad}}}
	group := AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}
	in := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc", Group: group, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute, ResourceLookup: abeeTodoResourceLookupFake{failKey: "bad"}, ResourceFailures: repo.NewAbeeTodoThreadRepository(db)}
	agentInput := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc", DebugCreateDelay: abeeTodoRollingCreateDelay, ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute}
	sources := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_good": {good}, "om_bad": {bad}}}
	var evidence AbeeTodoEvidence
	for pass := 0; pass < 3; pass++ {
		if pass > 0 {
			in.ResourceLookup = abeeTodoResourceLookupFake{}
			in.RetrySourceIDs = []string{"om_bad"}
		}
		evidence, err = CollectAbeeTodoWindowEvidence(ctx, reader, membership, in, clock)
		if err != nil {
			t.Fatal(err)
		}
		extract := &abeeTodoUploadingExpert{abeeTodoAgentFake: abeeTodoAgentFake{reply: isolationExpertReply(evidence, false)}}
		review := &abeeTodoUploadingExpert{abeeTodoAgentFake: abeeTodoAgentFake{reply: isolationExpertReply(evidence, true)}}
		result, e := ProcessAbeeTodoEvidence(ctx, membership, sources, repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db), extract, review, evidence, agentInput, clock)
		if e != nil {
			t.Fatalf("pass %d: %v", pass, e)
		}
		if pass == 2 && result.Disposition != "already_submitted" {
			t.Fatalf("restart replay did not reuse receipt: %+v", result)
		}
	}
	var counts []struct {
		SourceMessageID string
		N               int
	}
	if e := db.Raw("SELECT source_message_id,count(*) AS n FROM lark_abee_group_todos GROUP BY source_message_id").Scan(&counts).Error; e != nil {
		t.Fatal(e)
	}
	if len(counts) != 2 {
		t.Fatalf("lost recovered source: %+v", counts)
	}
	for _, row := range counts {
		if row.N != 1 {
			t.Fatalf("duplicate after recovery/restart: %+v", counts)
		}
	}
}

func TestTodoFailedForwardChildHoldsEnvelopeNotUnrelatedMessage(t *testing.T) {
	good := todoEvidenceMessage("om_good", "我明天整理截图")
	envelope := todoEvidenceMessage("om_forward", "转发安排")
	envelope.MsgType = "merge_forward"
	child := todoResourceMessage("om_child", "image", `{"image_key":"bad"}`)
	child.UpperMessageID = "om_forward"
	healthy, _, failed := isolateAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{failKey: "bad"}, []larkopenapi.ChatMessage{good, envelope}, []larkopenapi.ChatMessage{child})
	if len(healthy) != 1 || healthy[0].MessageID != "om_good" || failed["om_forward"] == "" {
		t.Fatalf("partial forward accepted: %+v %+v", healthy, failed)
	}
}

func TestTodoUnreadAttachmentCannotBecomeReadableDeferredContext(t *testing.T) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我明天整理截图")
	bad := todoResourceMessage("om_bad", "image", `{"image_key":"bad"}`)
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{good, bad}}}
	sink := &todoFailureRecorderFake{}
	e, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, RunKind: "daily", WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute, ResourceLookup: abeeTodoResourceLookupFake{failKey: "bad"}, ResourceFailures: sink, FrozenResourceFailures: map[string]string{"om_bad": "REVIEW_NEEDS_RECHECK"}, FrozenReadOnlySources: []string{"om_bad"}}, func() time.Time { return end.Add(time.Minute) })
	if err != nil || len(e.Sources) != 1 || e.Sources[0].Handle != "om_good" || len(e.ContextSources) != 0 || len(e.ReadOnlySourceHandles) != 0 || e.UnavailableSources["om_bad"] == "REVIEW_NEEDS_RECHECK" {
		t.Fatalf("unread attachment promoted or healthy task lost: %+v error=%v", e, err)
	}
}

func TestTodoResourceRetryAgesOverdueFailuresWithoutStarvation(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	store := repo.NewAbeeTodoThreadRepository(db)
	start, end := todoEvidenceWindow()
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	ctx := context.Background()
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_old": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("UPDATE lark_abee_group_todo_resource_retries SET attempt_count=9,next_retry_at=now()-interval '2 hours'").Error; err != nil {
		t.Fatal(err)
	}
	scope.WindowStart = start.Add(time.Minute)
	scope.WindowEnd = end.Add(time.Minute)
	if err = store.RecordResourceFailures(ctx, scope, map[string]string{"om_new": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("UPDATE lark_abee_group_todo_resource_retries SET attempt_count=6 WHERE failed_sources->>'om_new' IS NOT NULL").Error; err != nil {
		t.Fatal(err)
	}
	claim, err := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"}, 20)
	if err != nil || claim == nil || len(claim.SourceIDs()) != 1 || claim.SourceIDs()[0] != "om_old" {
		t.Fatalf("overdue retry starved behind recent failures: %+v %v", claim, err)
	}
	if err = store.FinishResourceRetry(ctx, *claim, nil, true); err != nil {
		t.Fatal(err)
	}
	claim, err = store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"}, 20)
	if err != nil || claim == nil || claim.SourceIDs()[0] != "om_new" {
		t.Fatalf("old failure was lost: %+v %v", claim, err)
	}
}

func TestTodoResourceRetryBudgetSurvivesReplayAndAllowsNewIndependentSource(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := repo.NewAbeeTodoThreadRepository(db)
	start, end := todoEvidenceWindow()
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	record := func(f map[string]string) {
		t.Helper()
		if err := store.RecordResourceFailures(ctx, scope, f); err != nil {
			t.Fatal(err)
		}
	}
	claim := func() *repo.AbeeTodoResourceRetry {
		t.Helper()
		c, e := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"}, 2)
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	due := func() {
		t.Helper()
		if err := db.Exec("UPDATE lark_abee_group_todo_resource_retries SET locked_until=NULL,next_retry_at=now()-interval '1 second'").Error; err != nil {
			t.Fatal(err)
		}
	}
	record(map[string]string{"om_bad": "RESOURCE_UNAVAILABLE"})
	for i := 0; i < 2; i++ {
		c := claim()
		if c == nil {
			t.Fatal("stopped before budget")
		}
		if err := store.FinishResourceRetry(ctx, *c, nil, false); err != nil {
			t.Fatal(err)
		}
		due()
	}
	record(map[string]string{"om_bad": "RESOURCE_UNAVAILABLE"})
	if c := claim(); c != nil {
		t.Fatal("replayed old source reset budget", c)
	}
	record(map[string]string{"om_new": "RESOURCE_UNAVAILABLE"})
	c := claim()
	if c == nil || len(c.SourceIDs()) != 1 || c.SourceIDs()[0] != "om_new" {
		t.Fatal("exhausted source blocked new independent source", c)
	}
	if err := store.FinishResourceRetry(ctx, *c, nil, true); err != nil {
		t.Fatal(err)
	}
	due()
	if c := claim(); c != nil {
		t.Fatal("exhausted work restarted", c)
	}
	var history string
	if err := db.Raw("SELECT failure_history::text FROM lark_abee_group_todo_resource_retries").Scan(&history).Error; err != nil || !strings.Contains(history, "om_bad") {
		t.Fatal("lost failure history", err)
	}
}

func TestTodoResourceRetryLegacyBudgetAndLostClaimStayBounded(t *testing.T) {
	db := tasklistPipelineDB(t)
	raw, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Exec(string(raw)).Error; err != nil {
		t.Fatal(err)
	}
	migration, err := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_retry_budget.sql")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = db.Exec(string(migration)).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	store := repo.NewAbeeTodoThreadRepository(db)
	start, end := todoEvidenceWindow()
	scope := repo.AbeeTodoResourceRetry{Environment: "test", AppID: "abee-dev", ChatID: "oc_group", MembershipGeneration: 3, RunKind: "debug", DebugRunID: "qc", WindowStart: start, WindowEnd: end}
	if err := store.RecordResourceFailures(ctx, scope, map[string]string{"om_old": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("UPDATE lark_abee_group_todo_resource_retries SET attempt_count=16,source_attempts='{}'").Error; err != nil {
		t.Fatal(err)
	}
	if c, e := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"}); e != nil || c != nil {
		t.Fatal("legacy exhausted source restarted", c, e)
	}
	if err := store.RecordResourceFailures(ctx, scope, map[string]string{"om_fresh": "RESOURCE_UNAVAILABLE"}); err != nil {
		t.Fatal(err)
	}
	c, e := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"}, 1)
	if e != nil || c == nil || len(c.SourceIDs()) != 1 || c.SourceIDs()[0] != "om_fresh" {
		t.Fatal(c, e)
	}
	// A crash before Finish must still consume the durable attempt.
	if err := db.Exec("UPDATE lark_abee_group_todo_resource_retries SET locked_until=NULL,next_retry_at=now()").Error; err != nil {
		t.Fatal(err)
	}
	if c, e := store.ClaimResourceRetry(ctx, "test", "abee-dev", "debug", "qc", []string{"oc_group"}, 1); e != nil || c != nil {
		t.Fatal("lost worker reset budget", c, e)
	}
}

func TestTodoWindowSkipsOnlyTheMessageReadTwoWays(t *testing.T) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我明天整理截图")
	first, second := todoEvidenceMessage("om_conflict", "我明天改文案"), todoEvidenceMessage("om_conflict", "我后天改文案")
	first.ThreadID, second.ThreadID = "omt_one", "omt_one"
	history := &abeeDailyHistoryFake{chats: []larkopenapi.ChatSummary{{ChatID: "oc_group"}}, chatItems: []larkopenapi.ChatMessage{good, first}, threadItems: map[string][]larkopenapi.ChatMessage{"omt_one": {second, first}}}
	reader := &abeeTodoForwardReader{abeeDailyHistoryFake: history, contents: []larkopenapi.ChatMessage{good}}
	sink := &todoFailureRecorderFake{}
	membership := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	in := AbeeTodoWindowCollectionInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "qc", Group: AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3}, WindowStart: start, WindowEnd: end, CoverageComplete: true, MembershipMaxAge: 5 * time.Minute, ResourceFailures: sink}
	clock := func() time.Time { return end.Add(time.Minute) }
	e, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, in, clock)
	if err != nil || len(e.Sources) != 1 || e.Sources[0].Handle != "om_good" || len(e.ContextSources) != 0 || sink.failures["om_conflict"] != abeeTodoSourceReadConflict {
		t.Fatalf("sources=%+v context=%+v failures=%v err=%v", e.Sources, e.ContextSources, sink.failures, err)
	}
	original, _ := e.Digest()
	partition, err := decodeAbeeTodoResourcePartition(abeeTodoResourcePartitionJSON(e))
	if err != nil {
		t.Fatal(err)
	}
	// Agreement later must not add the message to an already reviewed window.
	history.threadItems["omt_one"] = []larkopenapi.ChatMessage{first}
	in.ResourceFailures, in.FrozenResourceFailures = partition.recorder(), partition.UnavailableSources
	replay, err := CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, in, clock)
	if digest, _ := replay.Digest(); err != nil || digest != original {
		t.Fatalf("reviewed window changed: %v", err)
	}
	second.Sender.ID = "ou_other"
	history.threadItems["omt_one"] = []larkopenapi.ChatMessage{second}
	in.ResourceFailures, in.FrozenResourceFailures = sink, nil
	if _, err = CollectAbeeTodoWindowEvidence(context.Background(), reader, membership, in, clock); err == nil {
		t.Fatal("a different sender must still stop the window")
	}
}

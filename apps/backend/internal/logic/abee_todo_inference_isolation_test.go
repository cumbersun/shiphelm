package logic

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

func TestTodoInvalidQuoteDoesNotBlockHealthySource(t *testing.T) {
	testTodoInvalidQuotePartition(t, false, false)
}

func TestTodoInvalidQuotePartitionDatabaseReplay(t *testing.T) {
	testTodoInvalidQuotePartition(t, true, false)
}

func TestTodoUnsupportedPlanDoesNotBlockHealthySource(t *testing.T) {
	testTodoInvalidQuotePartition(t, false, true)
}

func TestTodoUnsupportedPlanDatabaseReplay(t *testing.T) {
	testTodoInvalidQuotePartition(t, true, true)
}

func testTodoInvalidQuotePartition(t *testing.T, persistent, planFailure bool) {
	start, end := todoEvidenceWindow()
	good := todoEvidenceMessage("om_good", "我负责今天18:00前整理截图")
	bad := todoEvidenceMessage("om_bad", "请整理清单")
	if planFailure {
		bad = todoEvidenceMessage("om_bad", "我月底整理清单")
	}
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{good, bad}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	valid := `{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_good","evidence_quote":"我负责今天18:00前整理截图","action":"整理截图","decision":"create","assignee_kind":"absent","due_text":"今天18:00前"}]}`
	invalid := strings.Replace(valid, `"status":"candidate"}`, `"status":"candidate"},{"source_handle":"om_bad","status":"candidate"}`, 1)
	invalid = strings.Replace(invalid, `"candidates":[`, `"candidates":[{"candidate_handle":"bad","source_handle":"om_bad","evidence_quote":"原文不存在的改写","action":"整理清单","decision":"create","assignee_kind":"absent"},`, 1)
	extract := &todoPartitionSequence{replies: []string{invalid, invalid, valid}}
	review := &todoPartitionSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我负责今天18:00前整理截图","reason":"明确承诺"}]}`}}
	wantCode, wantExtract, wantReview := "EXTRACT_SOURCE_CONTRACT_INVALID", 3, 1
	if planFailure {
		full := strings.Replace(valid, `"status":"candidate"}`, `"status":"candidate"},{"source_handle":"om_bad","status":"candidate"}`, 1)
		full = strings.Replace(full, `"candidates":[`, `"candidates":[{"candidate_handle":"bad","source_handle":"om_bad","evidence_quote":"我月底整理清单","action":"整理清单","decision":"create","assignee_kind":"absent","due_text":"月底"},`, 1)
		extract.replies = []string{full, valid}
		fullReview := strings.Replace(review.replies[0], `"status":"checked"}`, `"status":"checked"},{"source_handle":"om_bad","status":"checked"}`, 1)
		fullReview = strings.Replace(fullReview, `"verdicts":[`, `"verdicts":[{"candidate_handle":"bad","decision":"accept","evidence_quote":"我月底整理清单","reason":"明确承诺"},`, 1)
		review.replies = []string{fullReview, review.replies[0]}
		wantCode, wantExtract, wantReview = "PLAN_SOURCE_CONTRACT_INVALID", 1, 1
	}
	sink := &todoFailureRecorderFake{}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: sink}
	var runs abeeTodoRunStore = &abeeTodoRunStoreFake{}
	var items abeeTodoReviewedSubmissionStore = &abeeTodoSubmitStoreFake{}
	verify := func() {}
	if persistent {
		db := tasklistPipelineDB(t)
		migration, readErr := os.ReadFile("../../sql/migrations/add_lark_abee_group_todo_resource_retries.sql")
		if readErr != nil {
			t.Fatal(readErr)
		}
		if err := db.Exec(string(migration)).Error; err != nil {
			t.Fatal(err)
		}
		runs, items, input.ReviewFailures = repo.NewAbeeTodoRunRepository(db), repo.NewAbeeTodoRepository(db), repo.NewAbeeTodoThreadRepository(db)
		verify = func() {
			var count int64
			if err := db.Raw("SELECT count(*) FROM lark_abee_group_todos WHERE source_message_id='om_good'").Scan(&count).Error; err != nil || count != 1 {
				t.Fatalf("healthy intent count=%d error=%v", count, err)
			}
			if err := db.Raw("SELECT count(*) FROM lark_abee_group_todos WHERE source_message_id='om_bad'").Scan(&count).Error; err != nil || count != 0 {
				t.Fatalf("invalid quote created task count=%d error=%v", count, err)
			}
			if err := db.Raw("SELECT count(*) FROM lark_abee_group_todo_resource_retries WHERE status='PENDING' AND failed_sources ? 'om_bad'").Scan(&count).Error; err != nil || count != 1 {
				t.Fatalf("failed source lost count=%d error=%v", count, err)
			}
		}
	}
	result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_good": {good}, "om_bad": {bad}}}, runs, items, extract, review, e, input, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "submitted" || len(result.Items) != 1 || result.Items[0].SourceMessageID != "om_good" || result.ResourceFailures["om_bad"] != wantCode {
		t.Fatalf("healthy source blocked or bad source escaped: %+v %v", result, err)
	}
	if extract.calls != wantExtract || review.calls != wantReview {
		t.Fatalf("must independently re-extract/review reduced sources: extract=%d review=%d", extract.calls, review.calls)
	}
	verify()
	if persistent {
		result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{}, nil, runs, items, nil, nil, e, input, func() time.Time { return end.Add(2 * time.Minute) })
		if err != nil || result.Disposition != "already_submitted" || extract.calls != wantExtract || review.calls != wantReview {
			t.Fatalf("replay lost failure partition or reran models: %+v %v", result, err)
		}
		verify()
	}
}

type todoUnavailableExpert struct{ err error }

func (f todoUnavailableExpert) AskWithSnapshot(context.Context, larkabee.AskInput) (string, []map[string]any, error) {
	return "", nil, f.err
}

func TestTodoInferenceFailureIsDeferredWithoutInventingAcceptance(t *testing.T) {
	start, end := todoEvidenceWindow()
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "我整理截图")}})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	for _, tc := range []struct {
		name      string
		expert    abeeTodoAgentAsker
		cancelled bool
	}{
		{"dependency", todoUnavailableExpert{errors.New("dependency failed")}, false},
		{"invalid-json", &abeeTodoAgentFake{reply: "not json"}, false},
		{"cancelled", todoUnavailableExpert{context.Canceled}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, err := RunAbeeTodoAgents(context.Background(), tc.expert, &abeeTodoAgentFake{}, e)
			if tc.cancelled {
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("cancellation swallowed: %v", err)
				}
				return
			}
			if err != nil || r.Ready || len(r.Accepted) != 0 || r.PendingSources["om_one"] == "" || r.ResultDigest == "" {
				t.Fatalf("failure lost or accepted: %+v %v", r, err)
			}
		})
	}
	e.isolationEnabled = false
	if _, err := RunAbeeTodoAgents(context.Background(), todoUnavailableExpert{errors.New("dependency failed")}, &abeeTodoAgentFake{}, e); err == nil {
		t.Fatal("legacy non-isolated error behavior changed")
	}
}

func TestTodoFailedInferenceRequiresDurableQueueBeforeAdvancing(t *testing.T) {
	for _, queueFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "queued", true: "queue-unavailable"}[queueFails], func(t *testing.T) {
			start, end := todoEvidenceWindow()
			m := todoEvidenceMessage("om_one", "我整理截图")
			e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
			if err != nil {
				t.Fatal(err)
			}
			e.isolationEnabled = true
			items := &abeeTodoSubmitStoreFake{}
			sink := &todoFailureRecorderFake{fail: queueFails}
			input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: sink}
			result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {m}}}, &abeeTodoRunStoreFake{}, items, todoUnavailableExpert{errors.New("dependency failed")}, &abeeTodoAgentFake{}, e, input, func() time.Time { return end.Add(time.Minute) })
			if items.called {
				t.Fatal("failed inference submitted an intent")
			}
			if queueFails {
				if err == nil || result.Disposition == "no_todo" {
					t.Fatalf("queue failure silently advanced: %+v %v", result, err)
				}
				return
			}
			if err != nil || result.Disposition != "no_todo" || result.ResourceFailures["om_one"] != "EXTRACT_INFERENCE_FAILED" {
				t.Fatalf("inference failure not retained: %+v %v", result, err)
			}
		})
	}
}

type todoScopedContextExpert struct{ reply string }

func (f todoScopedContextExpert) AskWithSnapshot(_ context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	if strings.Contains(input.Prompt, `"unavailable_sources":`) || !strings.Contains(input.Prompt, `"context_sources":`) || !strings.Contains(input.Prompt, `"source_handle":"om_bad"`) {
		return "", nil, errors.New("harness audit was exposed as unread evidence, or readable deferred context was lost")
	}
	return f.reply, []map[string]any{{"type": "ai", "content": f.reply}}, nil
}

func TestTodoReadableDeferredContextDoesNotPoisonHealthyTask(t *testing.T) {
	start, end := todoEvidenceWindow()
	good, bad := todoEvidenceMessage("om_good", "我负责今天18:00前整理截图"), todoEvidenceMessage("om_bad", "发布吧")
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{good, bad}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	reduced := partitionAbeeTodoReviewEvidence(e, map[string]string{"om_bad": "REVIEW_NEEDS_RECHECK"})
	extract := todoScopedContextExpert{`{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_good","evidence_quote":"我负责今天18:00前整理截图","action":"整理截图","decision":"create","assignee_kind":"absent","due_text":"今天18:00前"}]}`}
	review := todoScopedContextExpert{`{"schema_version":"1","coverage":[{"source_handle":"om_good","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我负责今天18:00前整理截图","reason":"可读上下文未取消该明确承诺"}]}`}
	result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_good": {good}, "om_bad": {bad}}}, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, extract, review, reduced, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: &todoFailureRecorderFake{}}, func() time.Time { return end.Add(time.Minute) })
	if err != nil || result.Disposition != "submitted" || len(result.Items) != 1 || result.Items[0].SourceMessageID != "om_good" {
		t.Fatalf("readable deferred source poisoned healthy task: %+v %v", result, err)
	}
	if len(reduced.ContextSources) != 1 || reduced.ContextSources[0].Handle != "om_bad" || reduced.UnavailableSources["om_bad"] != "REVIEW_NEEDS_RECHECK" {
		t.Fatal("deferred discussion or durable failure audit was discarded")
	}
}

// Routes like the Limen client: attachments reach the multimodal expert, a
// pack without files reaches the text expert.
type todoModalityExpert struct {
	multimodalErr   error
	multimodalReply string
	textReply       string
	multimodalCalls int
	textCalls       int
	textPrompts     []string
}

func (f *todoModalityExpert) AskWithSnapshot(_ context.Context, input larkabee.AskInput) (string, []map[string]any, error) {
	if len(input.Files) > 0 {
		f.multimodalCalls++
		if f.multimodalErr != nil {
			return "", nil, f.multimodalErr
		}
		return f.multimodalReply, []map[string]any{{"type": "ai", "content": f.multimodalReply}}, nil
	}
	f.textCalls++
	f.textPrompts = append(f.textPrompts, input.Prompt)
	return f.textReply, []map[string]any{{"type": "ai", "content": f.textReply}}, nil
}

func (f *todoModalityExpert) UploadFiles(_ context.Context, _ larkabee.AskInput, files []larkabee.UploadFile) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(files))
	for i := range files {
		out = append(out, map[string]any{"file_id": "fid-" + string(rune('a'+i))})
	}
	return out, nil
}

const (
	todoModalityTextExtract = `{"schema_version":"1","coverage":[{"source_handle":"om_t1","status":"candidate"},{"source_handle":"om_t2","status":"none"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_t1","evidence_quote":"我负责今天18:00前整理截图","action":"整理截图","decision":"create","assignee_kind":"absent","due_text":"今天18:00前"}]}`
	todoModalityTextReview  = `{"schema_version":"1","coverage":[{"source_handle":"om_t1","status":"checked"},{"source_handle":"om_t2","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"我负责今天18:00前整理截图","reason":"明确承诺"}]}`
	todoModalityFullExtract = `{"schema_version":"1","coverage":[{"source_handle":"om_image","status":"none"},{"source_handle":"om_t1","status":"candidate"},{"source_handle":"om_t2","status":"none"}],"resource_coverage":[{"resource_handle":"om_image/0","status":"read"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_t1","evidence_quote":"我负责今天18:00前整理截图","action":"整理截图","decision":"create","assignee_kind":"absent","due_text":"今天18:00前"}]}`
)

func todoModalityEvidence(t *testing.T, mutate func(image, t1, t2 *larkopenapi.ChatMessage)) (AbeeTodoEvidence, []larkopenapi.ChatMessage) {
	t.Helper()
	lookup := &abeeTodoMutableResourceLookup{data: []byte("screenshot bytes")}
	image := todoResourceMessage("om_image", "image", `{"image_key":"img_1"}`)
	t1 := todoEvidenceMessage("om_t1", "我负责今天18:00前整理截图")
	t2 := todoEvidenceMessage("om_t2", "收到")
	if mutate != nil {
		mutate(&image, &t1, &t2)
	}
	resources, err := ReadAbeeTodoResources(context.Background(), lookup, []larkopenapi.ChatMessage{image})
	if err != nil {
		t.Fatal(err)
	}
	start, end := todoEvidenceWindow()
	messages := []larkopenapi.ChatMessage{image, t1, t2}
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: messages, Resources: resources, ResourceLookup: lookup}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	e.isolationEnabled = true
	return e, messages
}

func TestTodoMultimodalInferenceFailureIsolatesOnlyAttachmentOwners(t *testing.T) {
	for _, stage := range []string{"extract", "review"} {
		t.Run(stage, func(t *testing.T) {
			e, messages := todoModalityEvidence(t, nil)
			extractor := &todoModalityExpert{textReply: todoModalityTextExtract}
			reviewer := &todoModalityExpert{textReply: todoModalityTextReview}
			wantCode := abeeTodoExtractResourceInferenceFailed
			if stage == "extract" {
				extractor.multimodalErr = errors.New("model produced no text: output tokens exhausted")
			} else {
				extractor.multimodalReply = todoModalityFullExtract
				reviewer.multimodalErr = errors.New("model produced no text: output tokens exhausted")
				wantCode = abeeTodoReviewResourceInferenceFailed
			}
			sink := &todoFailureRecorderFake{}
			input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", ContractDigest: strings.Repeat("b", 64), MembershipMaxAge: 5 * time.Minute, ReviewFailures: sink}
			byID := map[string][]larkopenapi.ChatMessage{}
			for _, m := range messages {
				byID[m.MessageID] = []larkopenapi.ChatMessage{m}
			}
			_, end := todoEvidenceWindow()
			result, err := ProcessAbeeTodoEvidence(context.Background(), abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}, abeeTodoSourceReaderFake{items: byID}, &abeeTodoRunStoreFake{}, &abeeTodoSubmitStoreFake{}, extractor, reviewer, e, input, func() time.Time { return end.Add(time.Minute) })
			if err != nil || result.Disposition != "submitted" || len(result.Items) != 1 || result.Items[0].SourceMessageID != "om_t1" {
				t.Fatalf("text-only sources were not processed in the same pass: %+v %v", result, err)
			}
			if len(result.ResourceFailures) != 1 || result.ResourceFailures["om_image"] != wantCode {
				t.Fatalf("only the attachment owner may stay pending: %v", result.ResourceFailures)
			}
			if len(sink.failures) != 1 || sink.failures["om_image"] != wantCode {
				t.Fatalf("durable retry must contain only the attachment owner: %v", sink.failures)
			}
			if extractor.textCalls != 1 || reviewer.textCalls != 1 {
				t.Fatalf("reduced pack must go to the text experts once: extract=%d review=%d", extractor.textCalls, reviewer.textCalls)
			}
			if strings.Contains(extractor.textPrompts[0], "om_image") || strings.Contains(reviewer.textPrompts[0], "om_image") {
				t.Fatal("held-back attachment owner leaked into the text-only pack")
			}
		})
	}
}

func TestTodoMultimodalInferenceIsolationKeepsExplicitFamily(t *testing.T) {
	e, _ := todoModalityEvidence(t, func(image, t1, _ *larkopenapi.ChatMessage) {
		t1.ParentID, t1.RootID = image.MessageID, image.MessageID
	})
	r, err := RunAbeeTodoAgents(context.Background(), &todoModalityExpert{multimodalErr: errors.New("no text")}, &todoModalityExpert{}, e)
	if err != nil || r.Ready {
		t.Fatalf("failure became ready: %+v %v", r, err)
	}
	if len(r.PendingSources) != 2 || r.PendingSources["om_image"] != abeeTodoExtractResourceInferenceFailed || r.PendingSources["om_t1"] != abeeTodoExtractResourceInferenceFailed {
		t.Fatalf("reply family of the attachment owner must stay together: %v", r.PendingSources)
	}
}

func TestTodoMultimodalInferenceIsolationPreservesOtherFailureBranches(t *testing.T) {
	all := func(t *testing.T, r AbeeTodoReview, code string, sources int) {
		t.Helper()
		if r.Ready || len(r.PendingSources) != sources {
			t.Fatalf("expected every source pending: %+v", r.PendingSources)
		}
		for id, got := range r.PendingSources {
			if got != code {
				t.Fatalf("%s code=%s want %s", id, got, code)
			}
		}
	}
	t.Run("contract_invalid", func(t *testing.T) {
		e, _ := todoModalityEvidence(t, nil)
		r, err := RunAbeeTodoAgents(context.Background(), &todoModalityExpert{multimodalReply: "not json"}, &todoModalityExpert{}, e)
		if err != nil {
			t.Fatal(err)
		}
		all(t, r, "EXTRACT_CONTRACT_INVALID", 3)
	})
	t.Run("scoped_source_contract", func(t *testing.T) {
		e, _ := todoModalityEvidence(t, nil)
		r, err := abeeTodoFailedInference(e, "EXTRACT_INFERENCE_FAILED", "", &abeeTodoSourceContractError{SourceHandle: "om_t2", Code: "EXTRACT_SOURCE_CONTRACT_INVALID", Message: "scoped"})
		if err != nil || len(r.PendingSources) != 1 || r.PendingSources["om_t2"] != "EXTRACT_SOURCE_CONTRACT_INVALID" {
			t.Fatalf("scoped contract branch changed: %+v %v", r, err)
		}
	})
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(cause.Error(), func(t *testing.T) {
			e, _ := todoModalityEvidence(t, nil)
			if _, err := RunAbeeTodoAgents(context.Background(), &todoModalityExpert{multimodalErr: cause}, &todoModalityExpert{}, e); !errors.Is(err, cause) {
				t.Fatalf("cancellation branch changed: %v", err)
			}
		})
	}
	t.Run("no_resources", func(t *testing.T) {
		start, end := todoEvidenceWindow()
		e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_t1", "我负责整理截图"), todoEvidenceMessage("om_t2", "收到")}})
		if err != nil {
			t.Fatal(err)
		}
		e.isolationEnabled = true
		r, err := RunAbeeTodoAgents(context.Background(), todoUnavailableExpert{errors.New("dependency failed")}, &abeeTodoAgentFake{}, e)
		if err != nil {
			t.Fatal(err)
		}
		all(t, r, "EXTRACT_INFERENCE_FAILED", 2)
	})
	t.Run("every_source_owns_resource", func(t *testing.T) {
		e := todoImageEvidence(t, &abeeTodoMutableResourceLookup{data: []byte("image")})
		e.isolationEnabled = true
		r, err := RunAbeeTodoAgents(context.Background(), &todoModalityExpert{multimodalErr: errors.New("no text")}, &todoModalityExpert{}, e)
		if err != nil {
			t.Fatal(err)
		}
		all(t, r, "EXTRACT_INFERENCE_FAILED", 1)
	})
}

func TestTodoResourceRetryPartsKeepIsolatedAttachmentOwnersApart(t *testing.T) {
	parts := abeeTodoResourceRetryParts(map[string]string{
		"om_image":  abeeTodoExtractResourceInferenceFailed,
		"om_image2": abeeTodoReviewResourceInferenceFailed,
		"om_t1":     "EXTRACT_INFERENCE_FAILED",
		"om_t2":     "REVIEW_NEEDS_RECHECK",
		"om_lookup": "TASK_CONTEXT_LOOKUP_REQUIRED",
	})
	var resourcePart, ordinaryPart map[string]string
	for _, part := range parts {
		if part["om_image"] != "" {
			resourcePart = part
		}
		if part["om_t1"] != "" {
			ordinaryPart = part
		}
	}
	if len(parts) != 3 || len(resourcePart) != 2 || resourcePart["om_image2"] == "" || len(ordinaryPart) != 2 || ordinaryPart["om_t2"] == "" {
		t.Fatalf("attachment owners must be retried as their own part: %v", parts)
	}
	if ordinaryPart["om_image"] != "" || resourcePart["om_t1"] != "" || resourcePart["om_t2"] != "" {
		t.Fatalf("text sources were re-merged with attachment owners: %v", parts)
	}
}

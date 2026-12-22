package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
)

type todoCheckpointFake struct {
	raw   []byte
	key   string
	saves int
}

func TestTodoStageContextsRetainParentLeaseCancellation(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	group, stop := newAbeeTodoGroupContext(parent, time.Second)
	defer stop()
	stage, finish := newAbeeTodoStageContext(group)
	defer finish()
	deadline, _ := group.Deadline()
	if time.Until(deadline) > 2*time.Second {
		t.Fatal("unbounded total group time")
	}
	cancel()
	if group.Err() == nil || stage.Err() == nil {
		t.Fatal("stage detached from cancelled lease")
	}
	if errors.Is(abeeTodoCheckpointReviewError(nil, context.DeadlineExceeded), errAbeeTodoReviewCheckpointPending) {
		t.Fatal("no checkpoint authorized resume")
	}
	if errors.Is(abeeTodoCheckpointReviewError(&todoCheckpointFake{}, context.Canceled), errAbeeTodoReviewCheckpointPending) {
		t.Fatal("cancelled lease authorized resume")
	}
}

func TestTodoCheckpointV2RepairsBeforeSavingAndPreservesBusinessHold(t *testing.T) {
	e := todoPlanEvidence(t, "我负责整理失败日志")
	bad := `{"schema_version":"2","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"我负责整理失败日志","action":"整理失败日志","decision":"create","assignee_kind":"absent","deadline":{"status":"none","quote":"我负责整理失败日志"}}]}`
	good := strings.Replace(bad, `"deadline":`, `"execution":{"status":"ready","quote":"我负责整理失败日志"},"deadline":`, 1)
	deferVerdict := `{"schema_version":"2","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"defer","evidence_quote":"我负责整理失败日志","reason":"待核关联材料","execution":{"status":"ready","quote":"我负责整理失败日志"},"deadline":{"status":"none","quote":"我负责整理失败日志"}}]}`
	x := &todoReviewSequence{replies: []string{bad, good}}
	cp := &todoCheckpointFake{}
	_, err := RunAbeeTodoAgents(context.Background(), x, &abeeTodoAgentFake{err: context.DeadlineExceeded}, e, cp)
	if !errors.Is(err, context.DeadlineExceeded) || x.calls != 2 || cp.saves != 1 {
		t.Fatalf("invalid extraction saved or valid stage lost: calls=%d saves=%d err=%v", x.calls, cp.saves, err)
	}
	r := &todoReviewSequence{replies: []string{deferVerdict}}
	out, err := RunAbeeTodoAgents(context.Background(), x, r, e, cp)
	if err != nil || len(out.Accepted) != 0 || r.calls != 1 || x.calls != 2 {
		t.Fatalf("checkpoint bypassed independent defer: %+v calls=%d/%d err=%v", out, x.calls, r.calls, err)
	}
}

func (f *todoCheckpointFake) Load(_ context.Context, key string) ([]byte, error) {
	if key != f.key {
		return nil, nil
	}
	return f.raw, nil
}
func (f *todoCheckpointFake) Save(_ context.Context, key string, raw []byte) ([]byte, error) {
	f.key = key
	f.raw = append([]byte(nil), raw...)
	f.saves++
	return f.raw, nil
}

func TestTodoCheckpointResumesIndependentReviewWithoutReextracting(t *testing.T) {
	start, end := todoEvidenceWindow()
	e, err := BuildAbeeTodoEvidence(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}})
	if err != nil {
		t.Fatal(err)
	}
	x := &todoReviewSequence{replies: []string{`{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请整理登录问题","action":"整理登录问题","decision":"create","assignee_kind":"absent"}]}`}}
	good := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"accept","evidence_quote":"请整理登录问题","reason":"明确委派"}]}`
	cp := &todoCheckpointFake{}
	if _, err = RunAbeeTodoAgents(context.Background(), x, &abeeTodoAgentFake{err: context.DeadlineExceeded}, e, cp); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("failed audit became success: %v", err)
	}
	// A new bounded retry may change its machine counter, never its sources.
	e.RetryAttempt = 2
	out, err := RunAbeeTodoAgents(context.Background(), x, &abeeTodoAgentFake{reply: good}, e, cp)
	if err != nil || !out.Ready || len(out.Accepted) != 1 || x.calls != 1 || cp.saves != 1 {
		t.Fatalf("validated extraction was lost: calls=%d saves=%d ready=%v err=%v", x.calls, cp.saves, out.Ready, err)
	}
	// A cached proposal is still untrusted and gets the complete validator.
	cp.raw = []byte(`{"schema_version":"1","coverage":[],"candidates":[]}`)
	if _, err = RunAbeeTodoAgents(context.Background(), x, &abeeTodoAgentFake{reply: good}, e, cp); err == nil {
		t.Fatal("bad persisted proposal bypassed source coverage")
	}
}

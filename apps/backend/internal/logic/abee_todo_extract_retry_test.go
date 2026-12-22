package logic

import (
	"context"
	"errors"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"strings"
	"testing"
)

func TestAbeeTodoExtractionMalformedAssigneeGetsOneContractRetry(t *testing.T) {
	evidence := todoPlanEvidence(t, "请小李提交接口说明")
	good := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"candidate"}],"candidates":[{"candidate_handle":"c1","source_handle":"om_one","evidence_quote":"请小李提交接口说明","action":"提交接口说明","decision":"defer","assignee_kind":"unresolved","assignee_ref":"小李"}]}`
	bad := strings.Replace(good, `"assignee_ref":"小李"`, `"assignee_ref":42`, 1)
	verdict := `{"schema_version":"1","coverage":[{"source_handle":"om_one","status":"checked"}],"verdicts":[{"candidate_handle":"c1","decision":"defer","evidence_quote":"请小李提交接口说明","reason":"身份待核，不可默认作者"}]}`
	for _, tc := range []struct {
		name      string
		replies   []string
		wantCalls int
		wantErr   bool
	}{{"repair", []string{bad, good}, 2, false}, {"still_invalid", []string{bad, bad}, 2, true}, {"valid_defer", []string{good}, 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			extract := &todoReviewSequence{replies: tc.replies}
			review := &todoReviewSequence{replies: []string{verdict}}
			result, err := RunAbeeTodoAgents(context.Background(), extract, review, evidence)
			if (err != nil) != tc.wantErr || extract.calls != tc.wantCalls {
				t.Fatalf("calls=%d err=%v", extract.calls, err)
			}
			if len(result.Accepted) != 0 {
				t.Fatal("unknown assignee was coerced into an executable task")
			}
			if tc.wantErr && review.calls != 0 {
				t.Fatal("invalid extraction reached reviewer")
			}
			if tc.name == "repair" {
				if !strings.HasPrefix(extract.inputs[1].Prompt, extract.inputs[0].Prompt) || !strings.Contains(extract.inputs[1].Prompt, "assignee_ref") {
					t.Fatal("retry changed frozen evidence or omitted required field correction")
				}
			}
		})
	}
}

type failedTodoExtract struct{ calls int }

func (f *failedTodoExtract) AskWithSnapshot(context.Context, larkabee.AskInput) (string, []map[string]any, error) {
	f.calls++
	return "", nil, errors.New("transport unavailable")
}
func TestAbeeTodoExtractionDoesNotRetryTransportOrCancelledContext(t *testing.T) {
	e := todoPlanEvidence(t, "请小李提交接口说明")
	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "transport", true: "cancelled"}[cancelled], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if cancelled {
				cancel()
			}
			x := &failedTodoExtract{}
			r := &todoReviewSequence{replies: []string{"unused"}}
			_, err := RunAbeeTodoAgents(ctx, x, r, e)
			want := 1
			if cancelled {
				want = 0
			}
			if err == nil || x.calls != want || r.calls != 0 {
				t.Fatalf("calls=%d review=%d err=%v", x.calls, r.calls, err)
			}
		})
	}
}

package logic

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestTodoNumberedReviewedActionsKeepIndependentDeadlines(t *testing.T) {
	clauses := []string{"我今天修复导出问题", "我整理业务线逻辑", "我补齐权限用例并提测", "我明天进行预发验收"}
	for _, separator := range []string{"、", ". ", "）"} {
		t.Run(separator, func(t *testing.T) {
			var list []string
			for i, c := range clauses {
				list = append(list, fmt.Sprintf("%d%s%s", i+1, separator, c))
			}
			e := todoPlanEvidence(t, "会议安排："+strings.Join(list, " "))
			r := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone)}
			for i, c := range clauses {
				due := ""
				if i == 0 {
					due = "今天"
				}
				if i == 3 {
					due = "明天"
				}
				r.Accepted = append(r.Accepted, AbeeTodoExtractCandidate{CandidateHandle: fmt.Sprintf("c%d", i), SourceHandle: "om_one", EvidenceQuote: c, Action: c, Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender", DueText: due})
			}
			p, err := PlanAbeeTodoReviewedRun(e, r, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
			if err != nil || len(p) != 4 {
				t.Fatalf("independent numbered actions blocked each other: count=%d err=%v", len(p), err)
			}
			for i, x := range p {
				want := "2026-10-20"
				if i == 0 {
					want = "2026-10-19"
				}
				if x.Item.DueDate != want {
					t.Fatalf("item %d deadline=%s want=%s", i, x.Item.DueDate, want)
				}
			}
		})
	}
}

func TestTodoNumberedActionScopeRetainsUnreviewedAndSharedConstraints(t *testing.T) {
	first, second := "我今天修复导出问题", "我整理业务线逻辑"
	for _, text := range []string{
		"如果审批通过，才执行：1、" + first + " 2、" + second,
		"明天完成以下事项：1、" + first + " 2、" + second,
		"会议安排：1、" + first + " 2、" + second + "，但两项都要明天完成",
		"会议安排：1、" + first + " 1、" + second,
		"会议安排：1、" + first + " 或者 2、" + second,
		"会议安排：1、" + first + " 2、" + second + " 3、我后天交报告",
	} {
		t.Run(text, func(t *testing.T) {
			e := todoPlanEvidence(t, text)
			r := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone)}
			for i, clause := range []string{first, second} {
				due := ""
				if i == 0 {
					due = "今天"
				}
				r.Accepted = append(r.Accepted, AbeeTodoExtractCandidate{CandidateHandle: fmt.Sprintf("c%d", i), SourceHandle: "om_one", EvidenceQuote: clause, Action: clause, Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender", DueText: due})
			}
			if _, err := PlanAbeeTodoReviewedRun(e, r, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
				t.Fatal("list scoping hid a shared or unreviewed constraint")
			}
		})
	}
}

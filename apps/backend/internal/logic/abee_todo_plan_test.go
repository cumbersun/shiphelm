package logic

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
)

type abeeTodoSubmitStoreFake struct {
	called         bool
	evidenceDigest string
	items          []repo.AbeeTodoSubmission
	err            error
}

func (f *abeeTodoSubmitStoreFake) SubmitReviewedRun(_ context.Context, _, _, _, evidenceDigest, _ string, items []repo.AbeeTodoSubmission) ([]repo.AbeeTodoItem, error) {
	f.called = true
	f.evidenceDigest = evidenceDigest
	f.items = items
	if f.err != nil {
		return nil, f.err
	}
	return []repo.AbeeTodoItem{items[0].Item}, nil
}

func todoPlanEvidence(t *testing.T, content string) AbeeTodoEvidence {
	t.Helper()
	start, _ := todoEvidenceWindow()
	end := time.Date(2026, 10, 19, 11, 15, 0, 0, abeeDailyZone)
	evidence, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{
		ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true,
		Messages: []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", content)},
	}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	return evidence
}

func TestAbeeTodoPlanFreezesTrustedSourceIdentityAndSchedule(t *testing.T) {
	evidence := todoPlanEvidence(t, "请整理登录问题")
	review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理登录问题",
			Action: "整理登录问题", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	recognized := time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone)
	review.RecognizedAt = recognized
	plan, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
	item := plan[0].Item
	if plan[0].CandidateHandle != "c1" || item.SourceMessageID != "om_one" || item.SourceVersion != evidence.Sources[0].Version ||
		item.MembershipGeneration != 3 || item.AssigneeOpenID != "ou_sender" || item.DueDate != "2026-10-20" ||
		item.CreateAfter.Format(time.RFC3339) != "2026-10-19T13:00:00+08:00" || item.Summary != "整理登录问题" {
		t.Fatalf("frozen plan item=%+v", item)
	}
}

func TestAbeeTodoPlanExplicitNoDeadlineStillCreatesTask(t *testing.T) {
	for _, tc := range []struct {
		text    string
		blocked bool
	}{
		{"Bug导出这条麻烦核对下严重等级和负责人筛选，没写截止日期，先按排期走。", false},
		{"请核对筛选条件，没有明确截止时间。", false},
		{"请核对筛选条件，未指定截止日期。", false},
		{"请核对筛选条件，不设置截止时间。", false},
		{"请核对筛选条件，没写截止日期，但明天前交付。", true},
		{"请核对筛选条件，没有明确截止时间，但18:00前交付。", true},
		{"请核对筛选条件，截止日期待确认。", true},
		{"请核对筛选条件，不能不设置截止时间。", true},
		{"请核对筛选条件，未截止。", true},
	} {
		t.Run(tc.text, func(t *testing.T) {
			ev := todoPlanEvidence(t, tc.text)
			rv := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: tc.text, Action: "核对筛选条件", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
			plan, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
			if tc.blocked {
				if err == nil {
					t.Fatal("unreviewed positive deadline escaped validation")
				}
				return
			}
			if err != nil || len(plan) != 1 || plan[0].Item.DueDate != "2026-10-20" {
				t.Fatalf("explicit absence of deadline blocked default schedule: plan=%+v err=%v", plan, err)
			}
		})
	}
}

func TestTodoAttachmentMetadataIsNotABusinessDeadline(t *testing.T) {
	start, end := todoEvidenceWindow()
	m := todoResourceMessage("om_one", "post", `{"content":[[{"tag":"img","image_key":"img_v3_0216r_afbe21b4-7251-4edd-a64b-0d85481e58ix"}],[{"tag":"text","text":"请整理截图"}]]}`)
	resources, err := ReadAbeeTodoResources(context.Background(), abeeTodoResourceLookupFake{}, []larkopenapi.ChatMessage{m})
	if err != nil {
		t.Fatal(err)
	}
	e, err := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}, Resources: resources, ResourceLookup: abeeTodoResourceLookupFake{}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if err != nil {
		t.Fatal(err)
	}
	r := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: end.Add(time.Minute), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理截图", Action: "整理截图", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: m.Sender.ID}}}
	plan, err := PlanAbeeTodoReviewedRun(e, r, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 {
		t.Fatalf("attachment UUID misread as deadline: plan=%+v error=%v", plan, err)
	}
}

func TestTodoBusinessTextKeepsAuthoredDeadlineAndCondition(t *testing.T) {
	for _, tc := range []struct {
		name, content, deadline string
		blocked                 bool
	}{
		{"metadata", `{"text":"请整理截图","file_name":"2026-10-26.png","image_key":"image_2026-10-26","user_name":"周一","href":"https://example.test/上线后/2026-10-26"}`, "", false},
		{"linked-date", `{"text":"资料见 https://example.test/2026-10-26，今天18:00前整理截图"}`, "今天18:00前", false},
		{"same-day-context", `{"text":"我整理今天的验收截图，今天18:00前发群里"}`, "今天18:00前", false},
		{"real-ambiguity", `{"text":"今天18:00前整理截图，或者明天再发"}`, "今天18:00前", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parts := abeeTodoBusinessTextParts(tc.content)
			_, _, err := abeeTodoDeadline(tc.deadline, time.Date(2026, 10, 26, 13, 0, 0, 0, abeeDailyZone), parts)
			if (err != nil) != tc.blocked {
				t.Fatalf("deadline behavior changed: parts=%v err=%v", parts, err)
			}
		})
	}
	if !abeeTodoConditional.MatchString(strings.Join(abeeTodoBusinessTextParts(`{"content":[[{"tag":"text","text":"审批后再处理"}]]}`), "")) {
		t.Fatal("authored condition was stripped with metadata")
	}
}

func TestTodoSeparateReviewedClausesKeepTheirOwnDeadlines(t *testing.T) {
	text := "我今天18:00前整理截图；我今天19:00前提交清单"
	e := todoPlanEvidence(t, text)
	r := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone)}
	for i, clause := range strings.Split(text, "；") {
		r.Accepted = append(r.Accepted, AbeeTodoExtractCandidate{CandidateHandle: []string{"c1", "c2"}[i], SourceHandle: "om_one", EvidenceQuote: clause, Action: []string{"整理截图", "提交清单"}[i], Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender", DueText: []string{"今天18:00前", "今天19:00前"}[i]})
	}
	plan, err := PlanAbeeTodoReviewedRun(e, r, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 2 || plan[0].Item.DueAt == nil || plan[1].Item.DueAt == nil || !plan[0].Item.DueAt.Before(*plan[1].Item.DueAt) {
		t.Fatalf("independent deadlines conflated: plan=%+v error=%v", plan, err)
	}
	ambiguous := todoPlanEvidence(t, "我今天18:00前整理截图；或者今天19:00前整理截图")
	r.Accepted = r.Accepted[:1]
	if _, err := PlanAbeeTodoReviewedRun(ambiguous, r, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
		t.Fatal("narrow quote concealed an alternative deadline")
	}
}

func TestAbeeTodoPlanUsesOnlyValidatedTestDebugCreateWindow(t *testing.T) {
	evidence := todoPlanEvidence(t, "请整理登录问题")
	review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone),
		Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理登录问题",
			Action: "整理登录问题", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	short := time.Date(2026, 10, 19, 11, 45, 0, 0, abeeDailyZone)
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "debug", DebugRunID: "smoke", DebugCreateAfter: short}
	plan, err := PlanAbeeTodoReviewedRun(evidence, review, input)
	if err != nil || len(plan) != 1 || !plan[0].Item.CreateAfter.Equal(short) {
		t.Fatalf("debug creation override=%+v err=%v", plan, err)
	}
	input.RunKind, input.DebugRunID = "daily", ""
	if _, err := PlanAbeeTodoReviewedRun(evidence, review, input); err == nil {
		t.Fatal("debug override leaked into formal daily run")
	}
	input.RunKind, input.DebugRunID = "debug", "smoke"
	input.DebugCreateAfter = review.RecognizedAt.Add(-time.Minute)
	if _, err := PlanAbeeTodoReviewedRun(evidence, review, input); err == nil {
		t.Fatal("already missed debug creation time accepted")
	}
}

func TestAbeeTodoPlanResolvesGroundedRelativeDateFromSourceDay(t *testing.T) {
	evidence := todoPlanEvidence(t, "请后天整理登录问题")
	review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请后天整理登录问题",
			Action: "整理登录问题", DueText: "后天", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	review.RecognizedAt = time.Date(2026, 10, 19, 13, 10, 0, 0, abeeDailyZone)
	plan, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 || plan[0].Item.DueDate != "2026-10-21" || plan[0].Item.CreateAfter.Format(time.RFC3339) != "2026-10-19T13:10:01+08:00" {
		t.Fatalf("relative due plan=%+v err=%v", plan, err)
	}
}

func TestAbeeTodoPlanDoesNotSilentlyDefaultOverAnUnparsedSourceDate(t *testing.T) {
	evidence := todoPlanEvidence(t, "请整理登录问题，下周交付")
	review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone),
		Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理登录问题",
			Action: "整理登录问题", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	if _, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
		t.Fatal("source date omitted by model was silently replaced with tomorrow")
	}
	evidence = todoPlanEvidence(t, "请在2026-10-25整理登录问题")
	review.Accepted[0].DueText = "2026-10-25"
	review.Accepted[0].EvidenceQuote = "请在2026-10-25整理登录问题"
	plan, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err != nil || len(plan) != 1 || plan[0].Item.DueDate != "2026-10-25" {
		t.Fatalf("grounded absolute date=%+v err=%v", plan, err)
	}
}

func TestAbeeTodoPlanDefersTimeOfDayThatDateOnlyTaskWouldLose(t *testing.T) {
	evidence := todoPlanEvidence(t, "请明天上午整理登录问题")
	review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone),
		Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请明天上午整理登录问题",
			Action: "整理登录问题", DueText: "明天", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	if _, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
		t.Fatal("time of day was silently discarded from task deadline")
	}
}

func TestAbeeTodoPlanDefersConditionOmittedByExtractor(t *testing.T) {
	evidence := todoPlanEvidence(t, "请上线后整理登录问题")
	review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone),
		Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请上线后整理登录问题",
			Action: "整理登录问题", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	if _, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
		t.Fatal("source condition omitted by model was treated as unconditional")
	}
}

func TestAbeeTodoPlanDefersUnverifiedConstraintsAndForgedIdentity(t *testing.T) {
	for name, mutate := range map[string]func(*AbeeTodoExtractCandidate){
		"unverified_object": func(c *AbeeTodoExtractCandidate) { c.ObjectReference = "登录问题" },
		"unmet_condition":   func(c *AbeeTodoExtractCandidate) { c.ConditionText = "上线后" },
		"unknown_date":      func(c *AbeeTodoExtractCandidate) { c.DueText = "下周" },
		"foreign_source":    func(c *AbeeTodoExtractCandidate) { c.SourceHandle = "om_other" },
		"wrong_sender":      func(c *AbeeTodoExtractCandidate) { c.SourceSenderOpenID = "ou_other" },
		"invented_quote":    func(c *AbeeTodoExtractCandidate) { c.EvidenceQuote = "请上线生产" },
	} {
		t.Run(name, func(t *testing.T) {
			evidence := todoPlanEvidence(t, "请整理登录问题，登录问题上线后再说下周")
			candidate := AbeeTodoExtractCandidate{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理登录问题",
				Action: "整理登录问题", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}
			mutate(&candidate)
			review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{candidate}}
			if _, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"}); err == nil {
				t.Fatal("unsafe plan accepted")
			}
		})
	}
}

func TestAbeeTodoSubmitRechecksSourceAndGroupBeforeStore(t *testing.T) {
	evidence := todoPlanEvidence(t, "请整理登录问题")
	review := AbeeTodoReview{Ready: true, ResultDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理登录问题",
			Action: "整理登录问题", Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily", MembershipMaxAge: 5 * time.Minute}
	reader := abeeTodoSourceReaderFake{items: map[string][]larkopenapi.ChatMessage{"om_one": {todoEvidenceMessage("om_one", "请整理登录问题")}}}
	joined := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupJoined, Generation: 3}}
	store := &abeeTodoSubmitStoreFake{}
	now := func() time.Time { return time.Date(2026, 10, 19, 12, 10, 0, 0, abeeDailyZone) }
	review.RecognizedAt = time.Date(2026, 10, 19, 11, 50, 0, 0, abeeDailyZone)
	items, err := SubmitAbeeTodoReviewedWindow(context.Background(), joined, reader, store, evidence, review, "run-id", input, now)
	wantDigest, digestErr := evidence.Digest()
	if err != nil || digestErr != nil || !store.called || store.evidenceDigest != wantDigest || len(items) != 1 || len(store.items) != 1 || store.items[0].Item.CreateAfter.Format(time.RFC3339) != "2026-10-19T13:00:00+08:00" {
		t.Fatalf("safe submit=%+v called=%v err=%v", items, store.called, err)
	}
	store.called = false
	reader.items["om_one"] = []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "不要整理登录问题")}
	if _, err := SubmitAbeeTodoReviewedWindow(context.Background(), joined, reader, store, evidence, review, "run-id", input, now); err == nil || store.called {
		t.Fatal("changed message reached store")
	}
	reader.items["om_one"] = []larkopenapi.ChatMessage{todoEvidenceMessage("om_one", "请整理登录问题")}
	left := abeeTodoMembershipFake{status: repo.AbeeGroupMembershipStatus{State: repo.AbeeGroupLeft, Generation: 3}}
	if _, err := SubmitAbeeTodoReviewedWindow(context.Background(), left, reader, store, evidence, review, "run-id", input, now); err == nil || store.called {
		t.Fatal("bot left group but submission reached store")
	}
}

func TestAbeeTodoPlanReportsUnverifiedRequirementWithoutDroppingClock(t *testing.T) {
	evidence := todoPlanEvidence(t, "REQ-3981 的来源跳转已经能定位到原消息。我来把这次核对结果补进验收记录，明天中午前整理完。")
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", Action: "把这次核对结果补进验收记录", EvidenceQuote: "我来把这次核对结果补进验收记录，明天中午前整理完。", AssigneeKind: "absent", DueText: "明天中午前", ObjectReference: "REQ-3981"}}}
	_, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
	if err == nil || !strings.Contains(err.Error(), "object_reference_unverified") || strings.Contains(err.Error(), "time_of_day_unsupported") {
		t.Fatalf("missing requirement blocker or supported clock was lost: %v", err)
	}
	if strings.Contains(err.Error(), "REQ-3981") || strings.Contains(err.Error(), "验收记录") {
		t.Fatal("diagnostic exposed source content")
	}
}

func TestAbeeTodoDueDateAcceptsGroundedRelativeDateWithActionSuffix(t *testing.T) {
	source := time.Date(2026, 10, 20, 18, 15, 0, 0, abeeDailyZone)
	for _, tc := range []struct{ raw, source, want string }{{"明天补齐截图和使用步骤", "我来整理操作说明，明天补齐截图和使用步骤。", "2026-10-21"}, {"后天整理完", "后天整理完", "2026-10-22"}, {"明天之前完成", "明天之前完成", "2026-10-21"}, {"明天或后天补齐", "明天或后天补齐", ""}, {"明天中午前整理完", "明天中午前整理完", ""}, {"明天不行改下周", "明天不行改下周", ""}} {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := abeeTodoDueDate(tc.raw, source, []string{tc.source})
			if tc.want == "" {
				if err == nil {
					t.Fatal("ambiguous or timed deadline became an all-day date")
				}
			} else if err != nil || got != tc.want {
				t.Fatalf("date=%s err=%v", got, err)
			}
		})
	}
}

func TestAbeeTodoDeadlineKeepsExplicitNoonAndClock(t *testing.T) {
	sent := time.Date(2026, 10, 20, 18, 15, 0, 0, abeeDailyZone)
	for _, tc := range []struct{ raw, want string }{{"明天中午前", "2026-10-21T12:00:00+08:00"}, {"明天中午前整理完", "2026-10-21T12:00:00+08:00"}, {"后天15:30前", "2026-10-22T15:30:00+08:00"}} {
		t.Run(tc.raw, func(t *testing.T) {
			day, at, err := abeeTodoDeadline(tc.raw, sent, []string{"我来把验收记录补齐，" + tc.raw})
			if err != nil || at == nil || at.Format(time.RFC3339) != tc.want || day != tc.want[:10] {
				t.Fatalf("day=%s at=%v err=%v", day, at, err)
			}
		})
	}
	for _, raw := range []string{"明天上午", "明天中午或下午前", "明天25:30前", "明天15:90前"} {
		if _, _, err := abeeTodoDeadline(raw, sent, []string{raw}); err == nil {
			t.Fatalf("ambiguous clock accepted: %s", raw)
		}
	}
}

func TestAbeeTodoPlanFreezesExactClockInsteadOfAllDay(t *testing.T) {
	text := "我来整理验收记录，明天中午前整理完。"
	evidence := todoPlanEvidence(t, text)
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", Action: "整理验收记录", AssigneeKind: "absent", DueText: "明天中午前", EvidenceQuote: text}}}
	plan, err := PlanAbeeTodoReviewedRun(evidence, review, AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily"})
	sent, _ := time.Parse(time.RFC3339, evidence.Sources[0].CreatedAt)
	day := sent.In(abeeDailyZone).AddDate(0, 0, 1)
	want := time.Date(day.Year(), day.Month(), day.Day(), 12, 0, 0, 0, abeeDailyZone)
	if err != nil || len(plan) != 1 || plan[0].Item.DueAt == nil || !plan[0].Item.DueAt.Equal(want) || plan[0].Item.DueDate != want.Format(time.DateOnly) {
		t.Fatalf("plan=%+v err=%v", plan, err)
	}
}

func TestAbeeTodoDeadlineUnderstandsExplicitAfternoonClockWithSpaces(t *testing.T) {
	sent := time.Date(2026, 10, 20, 22, 30, 0, 0, abeeDailyZone)
	for _, tc := range []struct{ raw, source, want string }{
		{"明天下午 17:00 前", "REQ-3981 的验收步骤我来补充，明天下午 17:00 前把检查项写清楚。", "2026-10-21T17:00:00+08:00"},
		{"明天下午16:00前", "明天下午 16:00 前把缺失链接补齐。", "2026-10-21T16:00:00+08:00"},
		{"明天下午5:00前", "明天下午 5:00 前整理完。", "2026-10-21T17:00:00+08:00"},
		{"明天上午9:30前", "明天上午 9:30 前处理。", "2026-10-21T09:30:00+08:00"},
	} {
		day, at, err := abeeTodoDeadline(tc.raw, sent, []string{tc.source})
		if err != nil || at == nil || day != "2026-10-21" || at.Format(time.RFC3339) != tc.want {
			t.Fatalf("%s day=%s at=%v err=%v", tc.raw, day, at, err)
		}
	}
	for _, raw := range []string{"明天下午", "明天上午17:00前", "明天下午00:30前", "明天下午23:00前", "明天下午7:00前", "明天下午11:00前", "明天下午5:00或6:00前"} {
		if _, _, err := abeeTodoDeadline(raw, sent, []string{raw}); err == nil {
			t.Fatalf("vague or conflicting period accepted: %s", raw)
		}
	}
}

func TestAbeeTodoEditedExplicitDeadlineUsesEditTimeAndCannotSubmitCreate(t *testing.T) {
	created := time.Date(2026, 10, 19, 10, 0, 0, 0, abeeDailyZone)
	edited := created.AddDate(0, 0, 2)
	message := todoEvidenceMessage("om_one", "我明天下午15:30提交移动端回归记录，Web不纳入")
	message.CreateTime = timeStringMillis(created)
	message.UpdateTime = timeStringMillis(edited)
	evidence, e := BuildAbeeTodoEvidenceForGroup(AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: edited, WindowEnd: edited.Add(time.Minute), Complete: true, Messages: []larkopenapi.ChatMessage{message}}, AbeeTodoGroupContext{ChatID: "oc_group", GroupScope: "unbound", MembershipGeneration: 3})
	if e != nil {
		t.Fatal(e)
	}
	review := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: edited.Add(2 * time.Minute), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", Decision: "create", Action: "提交移动端回归记录", AssigneeKind: "absent", DueText: "明天下午15:30", EvidenceQuote: "我明天下午15:30提交移动端回归记录，Web不纳入"}}}
	input := AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily", SourceEditMessageID: "om_one"}
	plan, e := PlanAbeeTodoReviewedRun(evidence, review, input)
	if e != nil || len(plan) != 1 || plan[0].Item.DueDate != "2026-10-22" || plan[0].Item.DueAt == nil || plan[0].Item.DueAt.In(abeeDailyZone).Hour() != 15 {
		t.Fatalf("edited deadline anchored to old message: %+v %v", plan, e)
	}
	input.RunKind = "debug"
	input.DebugRunID = "original-debug-run"
	if _, e = PlanAbeeTodoReviewedRun(evidence, review, input); e != nil {
		t.Fatalf("existing Task edit demanded a new create window: %v", e)
	}
	store := &abeeTodoSubmitStoreFake{}
	if _, e = SubmitAbeeTodoReviewedWindow(context.Background(), nil, nil, store, evidence, review, "edit-run", input, time.Now); e == nil || store.called {
		t.Fatal("source-edit proposal reached new Task submission")
	}
}

func TestAbeeTodoDeadlineKeepsExplicitCalendarClock(t *testing.T) {
	sent := time.Date(2026, 10, 24, 1, 0, 0, 0, abeeDailyZone)
	for _, tc := range []struct{ raw, want string }{
		{"10月25日18:00前", "2026-10-25T18:00:00+08:00"},
		{"10月25日中午前", "2026-10-25T12:00:00+08:00"},
		{"2026年10月25日下午5:30前", "2026-10-25T17:30:00+08:00"},
		{"2026-10-25上午9:30前", "2026-10-25T09:30:00+08:00"},
	} {
		day, at, err := abeeTodoDeadline(tc.raw, sent, []string{"我负责整理回归记录，" + tc.raw + "提交。"})
		if err != nil || at == nil || at.Format(time.RFC3339) != tc.want || day != "2026-10-25" {
			t.Fatalf("%s lost calendar clock: %s %v %v", tc.raw, day, at, err)
		}
	}
	for _, raw := range []string{"2月30日18:00前", "2026-02-29中午前", "10月25日上午17:00前", "10月25日18:00或10月26日前", "10月25日18:00前或明天提交"} {
		if _, _, err := abeeTodoDeadline(raw, sent, []string{raw}); err == nil {
			t.Fatalf("ambiguous/invalid date accepted: %s", raw)
		}
	}
	if _, _, err := abeeTodoDeadline("10月25日18:00前", sent, []string{"10月25日18:00前提交，或者10月26日提交。"}); err == nil {
		t.Fatal("omitted competing date accepted")
	}
}

func TestTodoPartialActionPreservesMessageWideCondition(t *testing.T) {
	candidate := AbeeTodoExtractCandidate{SourceHandle: "om_one", EvidenceQuote: "我今天18:00前提交报表"}
	review := AbeeTodoReview{DeferredCandidates: []AbeeTodoExtractCandidate{{SourceHandle: "om_one", EvidenceQuote: "审批通过后发布页面"}}}
	got := abeeTodoCandidateConditionParts([]string{"如果审批通过，才做下面这些：\n我今天18:00前提交报表；审批通过后发布页面"}, candidate, review)
	if !strings.Contains(strings.Join(got, "\n"), "如果审批通过") || strings.Contains(strings.Join(got, "\n"), "审批通过后发布页面") {
		t.Fatalf("global condition cropped or exact deferred sibling retained: %v", got)
	}
}

func TestAbeeTodoTrackingNumericTokenIsNotDeadline(t *testing.T) {
	for _, tc := range []struct {
		text    string
		blocked bool
	}{
		{"【链接跟进验收 1028-1148】请整理需求的三条验收检查点，在本话题回复", false},
		{"【验收编号 2026-1028】请整理需求的三条验收检查点", false},
		{"请在2026-10-29前整理需求的三条验收检查点", true},
		{"请在2026-10整理需求的三条验收检查点", true},
	} {
		t.Run(tc.text, func(t *testing.T) {
			ev := todoPlanEvidence(t, tc.text)
			rv := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", SourceSenderOpenID: "ou_sender", EvidenceQuote: tc.text, Action: "整理需求的三条验收检查点", Decision: "create", AssigneeKind: "absent"}}}
			plan, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "app", RunKind: "daily"})
			if tc.blocked {
				if err == nil {
					t.Fatal("real unreviewed calendar deadline escaped")
				}
				return
			}
			if err != nil || len(plan) != 1 {
				t.Fatalf("tracking digits mistaken for deadline: %v %+v", err, plan)
			}
		})
	}
}

func TestAbeeTodoPlanRendersTitleMentionsFromOwnSource(t *testing.T) {
	for _, tc := range []struct{ name, action, want string }{
		{"reported", "把 @_user_3（Jory-AI）加入明天的评审会", "把 @Jory-AI（Jory-AI）加入明天的评审会"},
		{"token_boundaries", "请 @_user_3 与 @_user_30 核对", "请 @Jory-AI 与 @Sally 核对"},
		{"unresolved", "请 @_user_300 核对", "请 @原消息提及成员 核对"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := todoPlanEvidence(t, "请整理登录问题")
			ev.Sources[0].Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_3","id":"ou_jory","name":"Jory-AI"}`), json.RawMessage(`{"key":"@_user_30","id":"ou_sally","name":"Sally"}`)}
			ev.ContextSources = []AbeeTodoEvidenceSource{{Handle: "om_other", Mentions: []json.RawMessage{json.RawMessage(`{"key":"@_user_3","id":"ou_wrong","name":"错误成员"}`)}}}
			rv := AbeeTodoReview{Ready: true, ResultDigest: strings.Repeat("a", 64), RecognizedAt: time.Date(2026, 10, 19, 11, 30, 0, 0, abeeDailyZone), Accepted: []AbeeTodoExtractCandidate{{CandidateHandle: "c1", SourceHandle: "om_one", EvidenceQuote: "请整理登录问题", Action: tc.action, Decision: "create", AssigneeKind: "absent", SourceSenderOpenID: "ou_sender"}}}
			plan, err := PlanAbeeTodoReviewedRun(ev, rv, AbeeTodoAgentRunInput{Environment: "test", AppID: "abee-dev", RunKind: "daily"})
			if err != nil || len(plan) != 1 {
				t.Fatalf("plan error: %v", err)
			}
			if plan[0].Item.Summary != tc.want || plan[0].Item.AssigneeOpenID != "ou_sender" {
				t.Fatalf("unexpected rendered item: %+v", plan[0].Item)
			}
			if rv.Accepted[0].Action != tc.action {
				t.Fatal("original reviewed action rewritten")
			}
		})
	}
}

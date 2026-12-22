package logic

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const dailyUnreviewedWarning = "本轮独立审稿未完成，内容未经独立核对"

func hasDailyWarning(warnings []string, text string) bool {
	for _, w := range warnings {
		if strings.Contains(w, text) {
			return true
		}
	}
	return false
}

// 纯文本群里审稿专家就是撰稿人；它失败时改由撰稿专家直接生成并照发，卡片带信息范围提示。
func TestDailyTextOnlyEditorFailurePublishesDirectDraftWithDisclosure(t *testing.T) {
	for _, scope := range []string{"unbound", "auto_requirement"} {
		t.Run(scope, func(t *testing.T) {
			in := dailyEditorInput()
			in.Environment, in.LocalDate, in.GroupScope = "test", "2026-10-21", scope
			if scope == "auto_requirement" {
				in.GroupRequirement = &AbeeDailyGroupRequirement{ID: "req-one", Title: "行情验收"}
			}
			in.reviewer = &dailyEditorFake{err: errors.New("editor transport failed")}
			reply := dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")})
			var summary abeeDailySummaryAsker
			calls := func() int { return 0 }
			if scope == "unbound" {
				// 普通群撰稿以纯 JSON 文本交付，不走提交工具。
				f := &ordinaryDailyAskerFake{reply: reply, snapshot: []map[string]any{{"type": "ai"}}}
				summary, calls = f, func() int { return f.calls }
			} else {
				f := &dailySummaryAskerFake{reply: reply}
				summary, calls = f, func() int { return f.calls }
			}
			got, err := GenerateAbeeDailyDraft(context.Background(), nil, summary, nil, nil, in)
			if err != nil || calls() != 1 || got.Outcome != "changes" || strings.TrimSpace(got.CardBody) == "" {
				t.Fatalf("single review failure must not fail the whole report: err=%v calls=%d outcome=%s", err, calls(), got.Outcome)
			}
			if got.Review == nil || got.Review.Status != "unavailable" || !hasDailyWarning(got.InputWarnings, dailyUnreviewedWarning) {
				t.Fatalf("unreviewed publication must stay disclosed: review=%+v warnings=%v", got.Review, got.InputWarnings)
			}
			prepared, err := PrepareAbeeDailyPublication(in.LocalDate, in.ChatID, []byte("[]"), got, nil)
			if err != nil || prepared.Outcome != "changes" || !strings.Contains(string(prepared.CardContent), "信息范围") {
				t.Fatalf("card must carry the scope notice: err=%v outcome=%s", err, prepared.Outcome)
			}
		})
	}
}

// 审稿失败、兜底生成也失败：没有可发内容，仍报错重试，不发空日报。
func TestDailyEditorAndDirectDraftBothFailingStillRetries(t *testing.T) {
	in := dailyEditorInput()
	in.Environment, in.LocalDate = "test", "2026-10-21"
	in.reviewer = &dailyEditorFake{err: errors.New("editor transport failed")}
	generator := &dailyDiscardedDraftDependency{}
	got, err := GenerateAbeeDailyDraft(context.Background(), nil, generator, nil, nil, in)
	if err == nil || generator.calls != 1 || got.CardBody != "" {
		t.Fatalf("nothing publishable must retry: err=%v calls=%d body=%q", err, generator.calls, got.CardBody)
	}
}

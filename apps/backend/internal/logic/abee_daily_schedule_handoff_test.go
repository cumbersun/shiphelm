package logic

import (
	"context"
	"errors"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/pkg/larkabee"
)

type dailySchedulePolicyRecorder struct{ prompts []string }

func (f *dailySchedulePolicyRecorder) AskWithSnapshot(_ context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	f.prompts = append(f.prompts, in.Prompt)
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		return dailyAuditReceiptForTest(in, `{"verdict":"approve","issues":[]}`), []map[string]any{{"type": "ai"}}, nil
	}
	return dailySourceRewriteFixture("业务侧11月18日提测、12月2日测试完成；Admin侧11月24日提测，测试完成日12月2日与12月10日冲突，待确认；PD分批验收。"), []map[string]any{{"type": "ai"}}, nil
}
func TestDailyScheduleHandoffPolicyReachesGenerationEditAndFinalAudit(t *testing.T) {
	in := dailyEditorInput()
	in.Environment = "test"
	in.LocalDate = "2026-10-21"
	prompt, err := BuildAbeeDailySummaryPrompt(in)
	if err != nil {
		t.Fatal(err)
	}
	draft, err := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "plan", "排期更新，Admin结束日期仍待确认。")}), in, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder := &dailySchedulePolicyRecorder{}
	result, err := ReviewAbeeDailySummary(context.Background(), recorder, in, draft)
	if err != nil || result.Review == nil || result.Review.Status != "revise" {
		t.Fatalf("review failed: %+v %v", result.Review, err)
	}
	prompts := append([]string{prompt}, recorder.prompts...)
	if len(prompts) != 3 {
		t.Fatalf("expected generation, edit, audit; got %d", len(prompts))
	}
	for phase, prompt := range prompts {
		for _, required := range []string{"排期只交接最新有效安排", "中间分工日期和推演过程留在来源", "冲突未解决时不擅自选定最终日期", "不因原文出现日期就逐个补回", "原A→现B", "独立决定与独立计划分别归栏"} {
			if !strings.Contains(prompt, required) {
				t.Errorf("phase %d lacks handoff selection: %s", phase, required)
			}
		}
		if strings.Contains(prompt, "只交接“15:00提测、17:00验收”") {
			t.Errorf("phase %d still instructs dropping the known prior schedule against PRD", phase)
		}
	}
	if !strings.Contains(result.CardBody, "12月2日与12月10日冲突") || !strings.Contains(result.CardBody, "14:20") {
		t.Fatalf("compact conclusion lost conflict or source: %s", result.CardBody)
	}
}

// 审稿不可用不拖垮整份日报：改由撰稿专家直接生成并照发，告警让卡片注明未经独立核对。
func TestDailyDraftPublishesDisclosedOriginalWhenEditingUnavailable(t *testing.T) {
	in := dailyEditorInput()
	in.Environment = "test"
	in.LocalDate = "2026-10-21"
	in.reviewer = &dailyEditorFake{err: errors.New("editor unavailable")}
	summary := &dailySummaryAskerFake{reply: dailyFactsReply([]abeeDailyFact{dailyFact("a", "plan", "业务侧完整逐端排期和全部过程。")})}
	got, err := GenerateAbeeDailyDraft(context.Background(), nil, summary, nil, nil, in)
	if err != nil || got.Outcome != "changes" || !containsAbeeDailyWarning(got.InputWarnings, abeeDailyUnreviewedWarning) {
		t.Fatalf("editorial failure must publish the disclosed original: err=%v outcome=%s warnings=%v", err, got.Outcome, got.InputWarnings)
	}
}

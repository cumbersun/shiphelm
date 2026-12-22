package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/repo"
	"strings"
	"testing"
	"time"
)

type dailyCheckpointMemory struct {
	deny bool
	rows map[string]repo.AbeeDailyEditorCheckpoint
}

func (f *dailyCheckpointMemory) LoadEditorCheckpoint(_ context.Context, j repo.AbeeDailySummaryJob, k string) (*repo.AbeeDailyEditorCheckpoint, error) {
	v, ok := f.rows[j.ID+"/"+k]
	if !ok {
		return nil, nil
	}
	return &v, nil
}
func (f *dailyCheckpointMemory) SaveEditorCheckpoint(_ context.Context, j repo.AbeeDailySummaryJob, k string, v repo.AbeeDailyEditorCheckpoint) (bool, error) {
	if f.deny {
		return false, nil
	}
	if f.rows == nil {
		f.rows = map[string]repo.AbeeDailyEditorCheckpoint{}
	}
	f.rows[j.ID+"/"+k] = v
	return true, nil
}

type dailyCheckpointExpert struct {
	edits, audits int
	failAudit     bool
}

func (f *dailyCheckpointExpert) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	if strings.Contains(in.Prompt, "review_mode=factual_final_audit") {
		f.audits++
		if f.failAudit {
			f.failAudit = false
			return "", nil, context.DeadlineExceeded
		}
		return dailyAuditReceiptForTest(in, `{"verdict":"approve","issues":[]}`), []map[string]any{{"type": "ai"}}, nil
	}
	f.edits++
	return dailySourceRewriteFixture("仅iOS仍需验收。"), []map[string]any{{"type": "ai"}}, nil
}
func TestDailyEditorCheckpointRetryRevalidatesAndStillAudits(t *testing.T) {
	in := dailyEditorInput()
	in.Environment = "test"
	store := &dailyCheckpointMemory{}
	in.editorCheckpoint = &abeeDailyEditorCheckpointBinding{Store: store, Job: repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app", ChatID: in.ChatID, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}}
	draft, e := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
	if e != nil {
		t.Fatal(e)
	}
	expert := &dailyCheckpointExpert{failAudit: true}
	first, firstErr := ReviewAbeeDailySummary(context.Background(), expert, in, draft)
	if firstErr == nil && (first.Review == nil || first.Review.Status != "unavailable") {
		t.Fatal("failed audit was accepted")
	}
	got, e := ReviewAbeeDailySummary(context.Background(), expert, in, draft)
	if e != nil || got.Review == nil || got.Review.AuditStatus != "approve" || expert.edits != 1 || expert.audits != 2 {
		t.Fatalf("editor repeated or audit skipped: edits=%d audits=%d review=%+v err=%v", expert.edits, expert.audits, got.Review, e)
	}
	// A different source conclusion changes the complete editor request.
	in.Messages[0].Body.Content = `{"text":"iOS仍需验收，Android也新增了检查。"}`
	if _, e = ReviewAbeeDailySummary(context.Background(), expert, in, draft); e != nil {
		t.Fatal(e)
	}
	if expert.edits != 2 {
		t.Fatal("changed source reused stale editor")
	}
}

type dailyCheckpointSlowExpert struct{ cancel context.CancelFunc }

func (f dailyCheckpointSlowExpert) AskWithSnapshot(ctx context.Context, in larkabee.AskInput) (string, []map[string]any, error) {
	audit := strings.Contains(in.Prompt, "review_mode=factual_final_audit")
	delay := 100 * time.Millisecond
	if audit {
		delay = 150 * time.Millisecond
		if f.cancel != nil {
			f.cancel()
		}
	}
	select {
	case <-ctx.Done():
		return "", nil, ctx.Err()
	case <-time.After(delay):
	}
	if audit {
		return dailyAuditReceiptForTest(in, `{"verdict":"approve","issues":[]}`), []map[string]any{{"type": "ai"}}, nil
	}
	return dailySourceRewriteFixture("仅iOS仍需验收。"), []map[string]any{{"type": "ai"}}, nil
}
func TestDailyCheckpointGrantsOnlyOneBoundedAuditStage(t *testing.T) {
	for _, mode := range []string{"saved", "not_saved", "parent_cancelled"} {
		t.Run(mode, func(t *testing.T) {
			in := dailyEditorInput()
			in.Environment = "test"
			store := &dailyCheckpointMemory{deny: mode == "not_saved"}
			in.editorCheckpoint = &abeeDailyEditorCheckpointBinding{Store: store, Job: repo.AbeeDailySummaryJob{ID: "job", Environment: "test", AppID: "app", ChatID: in.ChatID, WindowStart: in.WindowStart, WindowEnd: in.WindowEnd}}
			parent, stop := context.WithTimeout(context.Background(), 400*time.Millisecond)
			defer stop()
			prep, cancel := context.WithTimeout(parent, 200*time.Millisecond)
			defer cancel()
			prep = context.WithValue(prep, abeeDailyStageKey{}, abeeDailyStageParent{parent: parent, budget: 200 * time.Millisecond})
			draft, e := parseAbeeDailyMarkdown(dailyFactsReply([]abeeDailyFact{dailyFact("a", "todo", "仅iOS仍需验收。")}), in, nil)
			if e != nil {
				t.Fatal(e)
			}
			expert := dailyCheckpointSlowExpert{}
			if mode == "parent_cancelled" {
				expert.cancel = stop
			}
			got, e := ReviewAbeeDailySummary(prep, expert, in, draft)
			passed := e == nil && got.Review != nil && got.Review.AuditStatus == "approve"
			if passed != (mode == "saved") {
				t.Fatalf("mode=%s passed=%v review=%+v err=%v", mode, passed, got.Review, e)
			}
			if mode == "saved" {
				if prep.Err() == nil || !got.checkpointAuditComplete || abeeDailyPublicationContext(prep, got).Err() != nil {
					t.Fatal("legitimate post-audit publication inherited expired preparation context")
				}
			}
		})
	}
}

func TestDailyEditorCheckpointRetainsOnlyOriginalReadTraceMetadata(t *testing.T) {
	snapshot := []map[string]any{{"type": "ai", "content": "private-thinking-do-not-save", "tool_calls": []any{map[string]any{"id": "call1", "name": "read_file", "args": map[string]any{"secret": "do-not-save-token"}}}}, {"type": "tool", "tool_call_id": "call1", "content": "private-tool-output"}}
	raw, e := abeeDailyEditorCheckpointTrace(snapshot)
	if e != nil {
		t.Fatal(e)
	}
	if strings.Contains(raw, "private") || strings.Contains(raw, "secret") || strings.Contains(raw, "token") || !strings.Contains(raw, "read_file") {
		t.Fatal("private state persisted", raw)
	}
	snapshot[0]["tool_calls"] = []any{map[string]any{"id": "call1", "name": "create_task"}}
	if _, e = abeeDailyEditorCheckpointTrace(snapshot); e == nil {
		t.Fatal("unauthorized tool became a reusable checkpoint")
	}
}

package taskprogress

import (
	"strings"
	"testing"
	"time"
)

func TestBuildAbeeCommentUsesStableOriginAndStructuredPayload(t *testing.T) {
	t.Parallel()
	request := validResultRequest()
	request.EvaluatedAt = time.Date(2026, 9, 4, 0, 0, 0, 0, time.UTC)
	doc := buildAbeeComment("result-1", "task_progress_comment", "result-1", request, "comment-1")
	if doc.ID != "comment-1" || doc.Origin.Type != "task_progress_comment" || doc.Origin.RefID != "result-1" {
		t.Fatalf("document = %#v", doc)
	}
	if doc.TaskProgress.ResultID != "result-1" || doc.TaskProgress.Urgency != "RED" || !strings.Contains(doc.Content.Raw, "处理阻塞") {
		t.Fatalf("task progress = %#v, content = %q", doc.TaskProgress, doc.Content.Raw)
	}
}

func TestBuildAbeeDailyNoActionUsesDailyCopy(t *testing.T) {
	t.Parallel()
	request := validResultRequest()
	request.TriggerType = TriggerDailyScan
	request.TriggerLocalDate = "2026-09-04"
	request.Result.ActionRequired = false
	request.Result.ActionCode = "NONE"
	doc := buildAbeeComment("result-1", "task_progress_daily", "space-1:work-1:2026-09-04", request, "comment-1")
	if !strings.Contains(doc.Content.Raw, "当前暂无待推进项") {
		t.Fatalf("content = %q", doc.Content.Raw)
	}
}

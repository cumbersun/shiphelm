package logic

import (
	"context"
	"gateai_aicp/apps/backend/internal/pkg/larkabee"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestDailyDraftKeepsVerifiedNumberSeparateFromUnrelatedTitle(t *testing.T) {
	for _, tc := range []struct {
		name, tool, id, status string
		want                   bool
	}{
		{"exact read", "mcp__codriver_agent_mcp__codrive_requirement_context", "56f97377-7f3e-4cdd-a746-38f28ec86927", "succeeded", true},
		{"other object", "mcp__codriver_agent_mcp__codrive_requirement_context", "other-uuid", "succeeded", false},
		{"search is not identity", "mcp__codriver_agent_mcp__codrive_requirement_search", "56f97377-7f3e-4cdd-a746-38f28ec86927", "succeeded", false},
		{"failed result", "mcp__codriver_agent_mcp__codrive_requirement_context", "56f97377-7f3e-4cdd-a746-38f28ec86927", "failed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Date(2026, 11, 4, 12, 40, 0, 0, abeeDailyZone)
			m := dailyRefMessage("om_a", "ou_a", `{"text":"REQ-4427这份需求的灰度复核问题清单明天15点前整理好"}`)
			m.ChatID, m.CreateTime = "oc_group", strconv.FormatInt(start.Add(time.Minute).UnixMilli(), 10)
			obj := map[string]any{"id": tc.id, "requirement_no": "REQ-4427", "title": "REQ9756 E2E 缺省优先级", "status": "IN_PROGRESS"}
			v := &dailyDraftVerifier{reply: `{"schema_version":"1","results":[{"source_message_id":"om_a","reference":"REQ-4427","object_type":"requirement","object_id":"56f97377-7f3e-4cdd-a746-38f28ec86927","status":"verified"}]}`, snapshot: []map[string]any{
				{"type": "ai", "tool_calls": []any{map[string]any{"id": "get", "name": tc.tool, "args": map[string]any{"requirement_id": "56f97377-7f3e-4cdd-a746-38f28ec86927"}}}},
				{"type": "tool", "tool_call_id": "get", "content": map[string]any{"ok": tc.status == "succeeded", "status": tc.status, "result": map[string]any{"requirement": obj}}},
			}}
			summary := &dailySummaryAskerFake{reply: dailySkipReply}
			_, err := GenerateAbeeDailyDraft(context.Background(), v, summary, dailyVerifyResolverFunc(func(context.Context, string) (larkabee.UserIdentity, error) {
				return larkabee.UserIdentity{UserID: "user-a", UserKey: "a"}, nil
			}), larkabee.SessionIssuerFunc(func(context.Context, larkabee.UserIdentity) (string, error) { return "session", nil }), AbeeDailySummaryInput{Environment: "test", ChatID: "oc_group", LocalDate: "2026-11-04", WindowStart: start, WindowEnd: start.Add(10 * time.Minute), Messages: []larkopenapi.ChatMessage{m}})
			if err != nil {
				t.Fatal(err)
			}
			has := strings.Contains(summary.input.Prompt, `"object_no":"REQ-4427"`)
			if has != tc.want {
				t.Fatalf("trusted number handoff=%v want=%v; title and number must not be conflated", has, tc.want)
			}
			if tc.want && !strings.Contains(summary.input.Prompt, `"object_title":"REQ9756 E2E 缺省优先级"`) {
				t.Fatal("verified title lost while carrying number")
			}
		})
	}
}

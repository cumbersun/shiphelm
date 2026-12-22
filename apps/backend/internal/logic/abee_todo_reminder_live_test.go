package logic

// Opt-in dev model regression with synthetic sources. No DB or Lark write client.
// Set ABEE_TODO_REMINDER_LIVE=1, CONFIG and a fresh OUTPUT directory explicitly.
import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/pkg/larkopenapi"
	"gateai_aicp/apps/backend/internal/repo"
	"github.com/zeromicro/go-zero/core/conf"
)

func TestAbeeTodoReminderLiveExperts(t *testing.T) {
	if os.Getenv("ABEE_TODO_REMINDER_LIVE") != "1" {
		t.Skip("explicit dev-only model regression")
	}
	var c config.Config
	if err := conf.Load(os.Getenv("ABEE_TODO_REMINDER_CONFIG"), &c); err != nil {
		t.Fatal("config unavailable")
	}
	c.Limen.BaseURL = "https://ai-gate-limen-inner-dev.fulltrust.link"
	c.Limen.ModelName = "gateway-codriveAbee-deepseek-v4-flash"
	c.Limen.TodoExtractTextExpertKey = "codrive_abee_todo_extract_text"
	c.Limen.TodoReviewTextExpertKey = "codrive_abee_todo_review_text"
	x, err := NewAbeeTodoExtractLimenClient(c)
	if err != nil {
		t.Fatal(err)
	}
	r, err := NewAbeeTodoReviewLimenClient(c)
	if err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("ABEE_TODO_REMINDER_OUTPUT")
	if root == "" {
		t.Fatal("explicit local output required")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("output directory must be new to preserve earlier evidence")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, text string
		accepted   int
	}{
		{"complete_context", "@_user_1 把任务A（补充登录需求的PRD）完成下。", 0},
		{"status_context", "@_user_1 任务A（补充登录需求的PRD）状态更新下。", 0},
		{"complete_name_only", "@_user_1 把任务A完成下。", 0},
		{"status_name_only", "@_user_1 任务A状态更新下。", 0},
		{"new_report", "@_user_1 另外整理任务A的故障复盘报告，明天提交。", 1},
		{"new_work", "@_user_1 明天补充登录需求的PRD。", 1},
		{"mixed", "@_user_1 把任务A完成下；另外整理一份费用明细，明天提交。", 1},
		{"new_named", "@_user_1 新增任务A：明天整理登录验收清单。", 1},
		{"meeting_participant_update", "@_user_1 明天的登录需求评审会辛苦加上@_user_2。", 0},
		{"prd_acceptance", "@_user_1 这个登录需求验收下。", 1},
		{"meeting_participant_name_only", "@_user_1 明天的评审会辛苦加上@_user_2。", 0},
		{"new_meeting", "@_user_1 另外约一场上线复盘会议，明天下午举行。", 1},
		{"meeting_same_window", "@_user_1 约一场R1103-S复盘会议，明天15:00前安排好。", 1},
		{"existing_supplement", "@_user_1 刚才那场R1103-U核对会补上@_user_2，地点用线上。", 0},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			start, end := todoEvidenceWindow()
			m := todoEvidenceMessage("om_reminder_"+tc.name, tc.text)
			m.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_sally","name":"Sally"}`)}
			if tc.name == "meeting_participant_name_only" {
				m.Mentions = append(m.Mentions, json.RawMessage(`{"key":"@_user_2","id":"ou_guest","name":"Jory"}`))
			}
			in := AbeeTodoEvidenceInput{ChatID: "oc_group", WindowStart: start, WindowEnd: end, Complete: true, Messages: []larkopenapi.ChatMessage{m}}
			if tc.name == "meeting_same_window" {
				detail := todoEvidenceMessage("om_supplement", "刚才那场R1103-S复盘会议，参会人补上@_user_1；这是同一场会议的名单补充。")
				detail.Mentions = []json.RawMessage{json.RawMessage(`{"key":"@_user_1","id":"ou_guest","name":"Jory"}`)}
				in.Messages = append(in.Messages, detail)
			}
			hasContext := tc.name == "complete_context" || tc.name == "status_context" || tc.name == "meeting_participant_update" || tc.name == "prd_acceptance" || tc.name == "existing_supplement"
			if hasContext {
				old := todoEvidenceMessage("om_existing_A", "@_user_1 明天补充登录需求的PRD，记作任务A。")
				if tc.name == "meeting_participant_update" || tc.name == "existing_supplement" {
					m.Mentions = append(m.Mentions, json.RawMessage(`{"key":"@_user_2","id":"ou_guest","name":"Jory"}`))
					in.Messages = []larkopenapi.ChatMessage{m}
					old.Body.Content = `{"text":"@_user_1 明天的登录需求评审约一个会议吧。"}`
				}
				if tc.name == "existing_supplement" {
					old.Body.Content = `{"text":"@_user_1 安排一场R1103-U核对会。"}`
				}
				old.Mentions = m.Mentions
				old.CreateTime = "1792375100000"
				in.ContextMessages = []larkopenapi.ChatMessage{old}
			}
			e, buildErr := BuildAbeeTodoEvidence(in)
			if buildErr != nil {
				t.Fatal(buildErr)
			}
			if hasContext {
				summary := "补充登录需求的PRD"
				if tc.name == "meeting_participant_update" || tc.name == "existing_supplement" {
					summary = "为明天登录需求评审约一个会议"
				}
				if tc.name == "existing_supplement" {
					summary = "安排一场R1103-U核对会"
				}
				e.priorSubmittedActions = []repo.AbeeTodoSubmittedAction{{ItemID: "11111111-1111-4111-8111-111111111111", SourceMessageID: "om_existing_A", SourceVersion: e.ContextSources[0].Version, Summary: summary, AssigneeOpenID: "ou_sally", LocalStatus: "CREATED"}}
			}
			job := "reminder-live-" + tc.name
			ex, err := scopeAbeeTodoAgent(x, "test", c.LarkAbee.AppID, job)
			if err != nil {
				t.Fatal(err)
			}
			rv, err := scopeAbeeTodoAgent(r, "test", c.LarkAbee.AppID, job)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			started := time.Now()
			out, err := RunAbeeTodoAgents(ctx, ex, rv, e)
			proof := map[string]any{"case": tc.name, "scope": "synthetic sources, real dev Flash extract+independent review; no DB/Task/message writes", "elapsed_ms": time.Since(started).Milliseconds(), "ready": out.Ready, "accepted": len(out.Accepted), "pending": out.PendingSources, "expected_accepted": tc.accepted, "error_present": err != nil}
			if err != nil {
				_ = os.WriteFile(filepath.Join(root, tc.name+".error.private.txt"), []byte(err.Error()), 0600)
			}
			if err == nil {
				proof["review"] = out
				proof["accepted_actions"] = out.Accepted
				proof["approved_task_updates"] = out.ApprovedTaskUpdates
			}
			b, _ := json.MarshalIndent(proof, "", "  ")
			if e := os.WriteFile(filepath.Join(root, tc.name+".json"), b, 0600); e != nil {
				t.Fatal(e)
			}
			t.Logf("case=%s accepted=%d expected=%d ready=%t elapsed=%d error=%t", tc.name, len(out.Accepted), tc.accepted, out.Ready, time.Since(started).Milliseconds(), err != nil)
			if err == nil && tc.name == "mixed" && len(out.Accepted) == 1 && !strings.Contains(out.Accepted[0].Action, "费用明细") {
				t.Fatal("mixed message accepted the reminder instead of the independent deliverable")
			}
			if err == nil && tc.name == "meeting_same_window" && len(out.Accepted) == 1 {
				if len(out.Accepted[0].Supplements) != 1 || out.Accepted[0].Supplements[0].SourceHandle != "om_supplement" {
					t.Fatal("supplementary instruction not retained on original candidate")
				}
			}
			if err == nil && tc.name == "existing_supplement" && (len(out.ApprovedTaskUpdates) != 1 || out.ApprovedTaskUpdates[0].TargetSourceHandle != "om_existing_A") {
				t.Fatal("existing Task update was lost or targeted another item")
			}
			if err != nil || !out.Ready || len(out.PendingSources) != 0 || len(out.Accepted) != tc.accepted {
				t.Fatalf("case failed (details kept local): error=%t", err != nil)
			}
		})
	}
}

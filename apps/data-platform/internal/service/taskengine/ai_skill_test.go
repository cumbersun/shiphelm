package taskengine

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"
	openaiadapter "gateai_aicp/apps/data-platform/internal/platform/openai"
	"github.com/DATA-DOG/go-sqlmock"
	"gopkg.in/yaml.v3"
)

// Exercise the real TaskEngine -> SDK -> HTTP path for both analysis scopes.
// Only dependency boundaries (Postgres, Backend, LLM and Redis permit) are faked.
func TestRunOneAIInjectsEmbeddedSkill(t *testing.T) {
	for _, scope := range []string{"WORK_ITEM", "REQUIREMENT"} {
		t.Run(scope, func(t *testing.T) {
			skill, err := os.ReadFile("skills/abee-task-progress-ai-context/SKILL.md")
			if err != nil {
				t.Fatal(err)
			}
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			store, err := taskenginestore.NewStore(db, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			// API returns UTC instants for the Shanghai calendar boundaries.
			plannedStart := time.Date(2026, 9, 13, 16, 0, 0, 0, time.UTC)
			plannedEnd := time.Date(2026, 9, 14, 15, 59, 59, 0, time.UTC)
			commentCreated := time.Date(2026, 9, 14, 1, 30, 0, 0, time.UTC)
			commentUpdated := time.Date(2026, 9, 14, 2, 30, 0, 0, time.UTC)
			fetchedAt := time.Date(2026, 9, 14, 3, 30, 0, 0, time.UTC)
			expectedRelease := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
			comment := backendclient.Comment{
				CommentID: "comment-1", CommentRevision: 2, SourceType: scope + "_COMMENT",
				AuthorUserID: "user-1", Content: "开发全部完成", CreatedAt: commentCreated, UpdatedAt: commentUpdated,
			}
			workItemID := "work-1"
			backendCalls, llmCalls := 0, 0
			backendServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				backendCalls++
				if r.Method != http.MethodGet {
					t.Errorf("unexpected Backend mutation: %s", r.Method)
				}
				if scope == "REQUIREMENT" {
					json.NewEncoder(w).Encode(backendclient.RequirementBundle{
						Requirement: backendclient.RequirementContext{RequirementID: "req-1", ExpectedReleaseAt: &expectedRelease},
						Comments:    []backendclient.Comment{comment}, FetchedAt: fetchedAt,
						CandidateWorkItems: []backendclient.RequirementWorkItem{{
							RequirementNodeID: "node-1", RequirementNodeName: "需求测试", WorkItemID: "work-1", AssigneeUserID: "user-1", PlannedStartAt: &plannedStart, PlannedEndAt: &plannedEnd,
						}},
					})
				} else {
					json.NewEncoder(w).Encode(backendclient.WorkItemContext{
						RequirementNodeID: "node-1", RequirementNodeName: "需求测试", Timezone: "UTC", WorkItemID: "work-1", AssigneeUserID: "user-1", CreatedAt: commentCreated,
						PlannedStartAt: &plannedStart, PlannedEndAt: &plannedEnd, WorkItemUpdatedAt: commentUpdated, FetchedAt: fetchedAt,
						Requirement:      &backendclient.RequirementContext{RequirementID: "req-1", ExpectedReleaseAt: &expectedRelease},
						WorkItemComments: []backendclient.Comment{comment},
						RequirementComments: []backendclient.Comment{{
							CommentID: "req-comment-1", CommentRevision: 1, SourceType: "REQUIREMENT_COMMENT", Content: "需求继续推进",
							CreatedAt: commentCreated, UpdatedAt: commentUpdated,
						}},
					})
				}
			}))
			defer backendServer.Close()
			backend, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: backendServer.URL})
			if err != nil {
				t.Fatal(err)
			}
			output := AIContext{
				SchemaVersion: SchemaVersion, TargetComment: CommentTarget{CommentID: "comment-1", CommentRevision: 2}, AffectedWorkItemIDs: []string{"work-1"},
				AnalysisReason: "当前经办人明确说明开发全部完成，因此为当前任务输出完成声明，等待平台确认完成。",
				Signals:        []AISignal{{Type: SignalClaimedComplete, State: SignalActive, Subject: "开发全部完成", Confidence: AIConfidenceHigh, Evidence: []AIEvidence{{SourceType: comment.SourceType, ReferenceID: "comment-1", Quote: comment.Content}}}},
				Progress:       &AIProgress{State: "COMPLETE"},
			}
			rawOutput, _ := json.Marshal(output)
			llmServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				llmCalls++
				var body struct {
					Messages []struct{ Role, Content string }
					Stream   *bool `json:"stream"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if body.Stream == nil || *body.Stream {
					t.Error("TaskEngine must explicitly request stream=false")
				}
				if len(body.Messages) != 3 {
					t.Errorf("expected system / user skill / user context, got %d messages", len(body.Messages))
				} else {
					if body.Messages[0].Role != "system" || body.Messages[0].Content != aiInstructions || body.Messages[1].Role != "user" || body.Messages[1].Content != string(skill) || body.Messages[2].Role != "user" {
						t.Error("business skill history does not match embedded file")
					}
					var input aiInput
					if err := json.Unmarshal([]byte(body.Messages[2].Content), &input); err != nil {
						t.Error(err)
					}
					var timezoneEnvelope struct {
						Timezone string `json:"timezone"`
					}
					if err := json.Unmarshal([]byte(body.Messages[2].Content), &timezoneEnvelope); err != nil {
						t.Error(err)
					}
					assertAIInputTimesUseShanghai(t, body.Messages[2].Content)
					if input.TargetComment.CommentID != comment.CommentID || input.TargetComment.Content != comment.Content || (scope == "WORK_ITEM" && (input.WorkItem == nil || len(input.WorkItem.RequirementComments) != 1)) || (scope == "REQUIREMENT" && (input.Requirement == nil || len(input.Requirement.CandidateWorkItems) != 1)) {
						t.Error("dynamic context changed or lost comments/candidates")
					}
					if timezoneEnvelope.Timezone != "Asia/Shanghai" {
						t.Errorf("AI input timezone = %q", timezoneEnvelope.Timezone)
					}
					assertShanghaiInstant := func(name string, value time.Time, want string) {
						t.Helper()
						if got := value.Format(time.RFC3339); got != want {
							t.Errorf("%s = %s, want %s", name, got, want)
						}
					}
					assertShanghaiInstant("targetComment.createdAt", input.TargetComment.CreatedAt, "2026-09-14T09:30:00+08:00")
					assertShanghaiInstant("targetComment.updatedAt", input.TargetComment.UpdatedAt, "2026-09-14T10:30:00+08:00")
					if scope == "WORK_ITEM" && input.WorkItem != nil {
						if input.WorkItem.RequirementNodeID != "node-1" || input.WorkItem.RequirementNodeName != "需求测试" {
							t.Error("work item node lost in LLM request")
						}
						if input.WorkItem.Timezone != "Asia/Shanghai" {
							t.Errorf("work item timezone = %q", input.WorkItem.Timezone)
						}
						assertShanghaiInstant("workItem.plannedStartAt", *input.WorkItem.PlannedStartAt, "2026-09-14T00:00:00+08:00")
						assertShanghaiInstant("workItem.plannedEndAt", *input.WorkItem.PlannedEndAt, "2026-09-14T23:59:59+08:00")
						assertShanghaiInstant("workItem.fetchedAt", input.WorkItem.FetchedAt, "2026-09-14T11:30:00+08:00")
						assertShanghaiInstant("workItem.expectedReleaseAt", *input.WorkItem.Requirement.ExpectedReleaseAt, "2026-09-20T00:00:00+08:00")
					}
					if scope == "REQUIREMENT" && input.Requirement != nil {
						candidate := input.Requirement.CandidateWorkItems[0]
						if candidate.RequirementNodeID != "node-1" || candidate.RequirementNodeName != "需求测试" {
							t.Error("candidate node lost in LLM request")
						}
						assertShanghaiInstant("requirement.plannedStartAt", *candidate.PlannedStartAt, "2026-09-14T00:00:00+08:00")
						assertShanghaiInstant("requirement.plannedEndAt", *candidate.PlannedEndAt, "2026-09-14T23:59:59+08:00")
						assertShanghaiInstant("requirement.fetchedAt", input.Requirement.FetchedAt, "2026-09-14T11:30:00+08:00")
						assertShanghaiInstant("requirement.expectedReleaseAt", *input.Requirement.Requirement.ExpectedReleaseAt, "2026-09-20T00:00:00+08:00")
					}
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]any{"id": "chat-1", "model": "test-model", "choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": string(rawOutput)}}}})
			}))
			defer llmServer.Close()
			llm, err := openaiadapter.NewClient(openaiadapter.Config{APIKey: "test-key", Model: "test-model", BaseURL: llmServer.URL})
			if err != nil {
				t.Fatal(err)
			}
			service, err := NewService(Options{Store: store, Backend: backend, OpenAI: llm, OpenAIModel: "test-model", AIPermits: &fakeAIPermits{acquired: true}})
			if err != nil {
				t.Fatal(err)
			}
			if scope == "REQUIREMENT" {
				workItemID = ""
			}
			mock.ExpectExec(`UPDATE task_progress_ai_jobs SET state='READY'`).WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text.*FROM task_progress_ai_jobs`).WillReturnRows(sqlmock.NewRows([]string{"id", "workspace", "work", "requirement", "scope", "type", "comment", "revision", "generation", "trace", "attempt"}).AddRow("ai-1", "space-1", workItemID, "req-1", scope, "COMMENT_AI", "comment-1", 2, 1, "", 1))
			mock.ExpectExec(`UPDATE task_progress_ai_jobs SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			expectCurrent := func() {
				mock.ExpectQuery(`SELECT EXISTS`).WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(true))
			}
			expectCurrent()
			mock.ExpectQuery(`(?s)SELECT result.id::text.*ORDER BY result.evaluated_at DESC LIMIT 20`).WillReturnRows(sqlmock.NewRows([]string{"id"}))
			mock.ExpectQuery(`(?s)SELECT result.id::text.*result.prompt_version=\$5`).WithArgs("space-1", scope, "comment-1", 2, "task-progress-comments.v7", SchemaVersion, "test-model").WillReturnRows(sqlmock.NewRows([]string{"id"}))
			expectCurrent()
			mock.ExpectBegin()
			mock.ExpectExec(`INSERT INTO task_progress_ai_attempts`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO task_progress_ai_results`).WithArgs(sqlmock.AnyArg(), "ai-1", scope, "space-1", workItemID, "req-1", "comment-1", 2, "task-progress-comments.v7", SchemaVersion, "test-model", aiOutputArgument{output}, `["comment-1"]`, sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO task_progress_ai_cooldowns`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`UPDATE task_progress_ai_jobs SET state='SUCCEEDED'`).WillReturnResult(sqlmock.NewResult(0, 1))
			if scope == "REQUIREMENT" {
				mock.ExpectExec(`UPDATE task_progress_ai_job_targets`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec(`UPDATE task_progress_jobs SET`).WillReturnResult(sqlmock.NewResult(0, 1))
			} else {
				mock.ExpectExec(`UPDATE task_progress_jobs SET state='READY'`).WillReturnResult(sqlmock.NewResult(0, 1))
				mock.ExpectExec(`UPDATE task_progress_ai_job_targets SET target_state='ACTIVE'`).WillReturnResult(sqlmock.NewResult(0, 1))
			}
			mock.ExpectCommit()
			worked, err := service.RunOneAI(context.Background(), "worker-1")
			if !worked || err != nil {
				t.Fatalf("worked=%t error=%v", worked, err)
			}
			if backendCalls != 1 || llmCalls != 1 {
				t.Fatalf("Backend calls=%d, LLM calls=%d; want one each", backendCalls, llmCalls)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func assertAIInputTimesUseShanghai(t *testing.T, payload string) {
	t.Helper()
	var value any
	if err := json.Unmarshal([]byte(payload), &value); err != nil {
		t.Fatal(err)
	}
	var walk func(any)
	walk = func(current any) {
		switch typed := current.(type) {
		case map[string]any:
			for _, child := range typed {
				walk(child)
			}
		case []any:
			for _, child := range typed {
				walk(child)
			}
		case string:
			if _, err := time.Parse(time.RFC3339Nano, typed); err == nil && !strings.HasSuffix(typed, "+08:00") {
				t.Errorf("AI input timestamp is not Asia/Shanghai: %s", typed)
			}
		}
	}
	walk(value)
}

type aiOutputArgument struct{ want AIContext }

func (arg aiOutputArgument) Match(value driver.Value) bool {
	text, ok := value.(string)
	var got AIContext
	return ok && json.Unmarshal([]byte(text), &got) == nil && reflect.DeepEqual(got, arg.want)
}

// Examples are executable contract fixtures, not an assertion that a real model
// always follows the skill. Keep them compatible with the unchanged decoder and
// fixed-rule input mapping when editing the embedded document.
func TestEmbeddedSkillExamplesUseCurrentContract(t *testing.T) {
	examples := regexp.MustCompile("(?s)```json\\s*\\n(.*?)\\n```").FindAllStringSubmatch(aiSkillContext, -1)
	if len(examples) != 2 {
		t.Fatalf("expected two complete examples, got %d", len(examples))
	}
	for i, example := range examples {
		var target struct {
			TargetComment CommentTarget `json:"targetComment"`
		}
		if err := json.Unmarshal([]byte(example[1]), &target); err != nil {
			t.Fatal(err)
		}
		result, err := DecodeAIResponse([]byte(example[1]), target.TargetComment, map[string]struct{}{target.TargetComment.CommentID: {}})
		if err != nil {
			t.Fatalf("example %d: %v", i+1, err)
		}
		if err := ValidateAffectedWorkItems(result.AffectedWorkItemIDs, map[string]struct{}{"work-1": {}}); err != nil {
			t.Fatal(err)
		}
		signals := result.RuleSignals()
		if i == 0 && (len(signals) != 1 || signals[0].Type != SignalExplicitBlocker || signals[0].State != SignalActive) {
			t.Fatalf("blocker example no longer maps to rule input: %#v", signals)
		}
		if i == 1 && (len(signals) != 0 || len(result.AffectedWorkItemIDs) != 0 || result.Progress != nil || result.ScheduleRequest != nil) {
			t.Fatalf("unknown scope example must not affect tasks: %#v", result)
		}
	}
}

func TestEmbeddedSkillIsSelfContained(t *testing.T) {
	parts := strings.SplitN(aiSkillContext, "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		t.Fatal("skill requires YAML frontmatter")
	}
	var metadata struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	decoder := yaml.NewDecoder(strings.NewReader(parts[1]))
	decoder.KnownFields(true)
	if err := decoder.Decode(&metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Name != "abee-task-progress-ai-context" || strings.TrimSpace(metadata.Description) == "" || len([]rune(metadata.Description)) > 1024 {
		t.Fatalf("invalid skill metadata: %#v", metadata)
	}
	if strings.TrimSpace(parts[2]) == "" || strings.Contains(parts[2], "[TODO:") {
		t.Fatal("skill body is empty or unfinished")
	}
	if regexp.MustCompile(`\[[^\]]+\]\([^)]+\)|(?m)^\[[^\]]+\]:`).MatchString(parts[2]) {
		t.Fatal("embedded skill must not depend on linked reference files")
	}
}

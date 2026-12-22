package taskengine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	taskenginestore "gateai_aicp/apps/data-platform/internal/database/postgres/repository/taskengine"
	backendclient "gateai_aicp/apps/data-platform/internal/platform/backend"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestRunOneCalculationReevaluatesLatestContextWithValidAnalysis(t *testing.T) {
	zone := time.FixedZone("Asia/Shanghai", 8*60*60)
	now := time.Date(2026, 9, 15, 10, 0, 0, 0, zone)

	for _, testCase := range []struct {
		name             string
		status           string
		taskKind         string
		plannedStart     time.Time
		plannedEnd       time.Time
		wantUrgency      string
		jobType          string
		wantRule         string
		wantResult       string
		wantAction       string
		scheduleRequest  bool
		baselineAnalysis bool
		noAnalysis       bool
		wantAbee         bool
	}{
		{
			name:   "operation field calculation uses only deadline",
			status: "pending", taskKind: "operation", plannedEnd: now,
			jobType: "FIELD_CALCULATION", wantUrgency: "YELLOW", wantRule: "R13",
			wantResult: "ACTION_REQUIRED", wantAction: "FINISH_TODAY",
		},
		{
			name:   "operation daily calculation uses deadline for signal urgency",
			status: "pending", taskKind: "operation", plannedEnd: now.AddDate(0, 0, -1),
			jobType: "DAILY_CALCULATION", wantUrgency: "RED", wantRule: "R03",
		},
		{
			name:   "operation daily yellow signal does not write Abee",
			status: "pending", taskKind: "operation", plannedEnd: now.AddDate(0, 0, 1),
			jobType: "DAILY_CALCULATION", wantUrgency: "YELLOW", wantRule: "R03",
		},
		{
			name:   "operation daily without AI still calculates deadline",
			status: "pending", taskKind: "operation", plannedEnd: now,
			jobType: "DAILY_CALCULATION", wantUrgency: "YELLOW", wantRule: "R13", noAnalysis: true,
			wantResult: "ACTION_REQUIRED", wantAction: "FINISH_TODAY",
		},
		{
			name:   "operation with historical start keeps rules but not Abee",
			status: "pending", taskKind: "operation", plannedStart: now.AddDate(0, 0, -1), plannedEnd: now.AddDate(0, 0, 2),
			jobType: "DAILY_CALCULATION", wantUrgency: "RED", wantRule: "R10", noAnalysis: true,
			wantResult: "ACTION_REQUIRED", wantAction: "START_OR_RESCHEDULE",
		},
		{
			name:   "operation daily green result does not write Abee",
			status: "pending", taskKind: "operation", plannedEnd: now.AddDate(0, 0, 2),
			jobType: "DAILY_CALCULATION", wantUrgency: "GREEN", wantRule: "R11", noAnalysis: true,
		},
		{
			name:   "operation comment calculation retains AI but not Abee",
			status: "pending", taskKind: "operation", plannedEnd: now,
			wantUrgency: "YELLOW", wantRule: "R03",
		},
		{
			name:   "operation manual replay retains AI but not Abee",
			status: "pending", taskKind: "operation", plannedEnd: now,
			jobType: "MANUAL_REPLAY_CALCULATION", wantUrgency: "YELLOW", wantRule: "R03",
		},
		{
			name:   "delivery daily actionable result still writes Abee",
			status: "in_progress", taskKind: "delivery", plannedStart: now.AddDate(0, 0, -1), plannedEnd: now,
			jobType: "DAILY_CALCULATION", wantUrgency: "YELLOW", wantRule: "R03", wantAbee: true,
		},
		{
			name:   "requested schedule has been updated and no longer prompts R06",
			status: "in_progress", plannedStart: now.AddDate(0, 0, -1), plannedEnd: now.AddDate(0, 0, 8),
			jobType: "FIELD_CALCULATION", wantUrgency: "GREEN", wantRule: "R11", scheduleRequest: true,
		},
		{
			name:   "field update ignores old blocker and uses latest schedule",
			status: "in_progress", plannedStart: now.AddDate(0, 0, -1), plannedEnd: now.AddDate(0, 0, 8),
			jobType: "FIELD_CALCULATION", wantUrgency: "GREEN", wantRule: "R11",
		},
		{
			name:   "daily recalculation reuses analysis but recalculates urgency for today",
			status: "in_progress", plannedStart: now.AddDate(0, 0, -4), plannedEnd: now.AddDate(0, 0, -1),
			jobType: "DAILY_CALCULATION", wantUrgency: "RED", wantRule: "R03", wantAbee: true,
		},
		{
			name:   "first daily calculation uses newly analyzed comments",
			status: "in_progress", plannedStart: now.AddDate(0, 0, -4), plannedEnd: now.AddDate(0, 0, -1),
			jobType: "DAILY_CALCULATION", wantUrgency: "RED", wantRule: "R03", baselineAnalysis: true, wantAbee: true,
		},
		{
			name:   "manual recalculation also uses latest fields and current date",
			status: "in_progress", plannedStart: now.AddDate(0, 0, -4), plannedEnd: now.AddDate(0, 0, -1),
			jobType: "MANUAL_REPLAY_CALCULATION", wantUrgency: "RED", wantRule: "R03",
		},
		{
			name:         "not overdue is yellow",
			status:       "pending",
			plannedStart: time.Date(2026, 9, 16, 0, 0, 0, 0, zone),
			plannedEnd:   time.Date(2026, 9, 18, 0, 0, 0, 0, zone),
			wantUrgency:  "YELLOW",
		},
		{
			name:         "overdue is red",
			status:       "in_progress",
			plannedStart: time.Date(2026, 9, 10, 0, 0, 0, 0, zone),
			plannedEnd:   time.Date(2026, 9, 14, 0, 0, 0, 0, zone),
			wantUrgency:  "RED",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			jobType, triggerType, operation := testCase.jobType, "WORK_ITEM_COMMENT_CHANGED", "CREATED"
			ownAIJobID := "55555555-5555-4555-8555-555555555555"
			if jobType == "" {
				jobType = "COMMENT_CALCULATION"
			}
			switch jobType {
			case "FIELD_CALCULATION":
				triggerType, ownAIJobID = "WORK_ITEM_FIELD_CHANGED", ""
			case "DAILY_CALCULATION":
				triggerType, ownAIJobID = "DAILY_SCAN", ""
			case "MANUAL_REPLAY_CALCULATION":
				triggerType, ownAIJobID = "MANUAL_REPLAY", ""
			}
			if jobType != "COMMENT_CALCULATION" {
				operation = "NONE"
			}
			wantRule := testCase.wantRule
			if wantRule == "" {
				wantRule = "R03"
			}
			const (
				workspaceID   = "11111111-1111-4111-8111-111111111111"
				workItemID    = "22222222-2222-4222-8222-222222222222"
				requirementID = "33333333-3333-4333-8333-333333333333"
				jobID         = "44444444-4444-4444-8444-444444444444"
				aiJobID       = "55555555-5555-4555-8555-555555555555"
				assigneeID    = "66666666-6666-4666-8666-666666666666"
				aiResultID    = "77777777-7777-4777-8777-777777777777"
				attemptID     = "88888888-8888-4888-8888-888888888888"
				resultID      = "99999999-9999-4999-8999-999999999999"
				commentID     = "comment-1"
			)
			generation := int64(7)
			if testCase.baselineAnalysis {
				generation, ownAIJobID = 1, aiJobID
			}

			analysis := AIContext{
				SchemaVersion:       SchemaVersion,
				TargetComment:       CommentTarget{CommentID: commentID, CommentRevision: 1},
				AffectedWorkItemIDs: []string{workItemID},
				Signals: []AISignal{{
					Type: SignalPossibleBlocker, State: SignalActive, Subject: "验收可能延期",
					Confidence: AIConfidenceMedium,
					Evidence:   []AIEvidence{{SourceType: "WORK_ITEM_COMMENT", ReferenceID: commentID, Quote: "验收可能延期"}},
				}},
			}
			if testCase.scheduleRequest {
				endDate := testCase.plannedEnd.Format("2006-01-02")
				analysis.Signals = nil
				analysis.ScheduleRequest = &AIScheduleRequest{
					RequestedEndAt: &endDate, Reason: "申请延期", Confidence: AIConfidenceHigh,
					Evidence: []AIEvidence{{SourceType: "WORK_ITEM_COMMENT", ReferenceID: commentID, Quote: "延期至 " + endDate}},
				}
			}
			indicators, err := json.Marshal(analysis)
			if err != nil {
				t.Fatal(err)
			}

			var received backendclient.ResultRequest
			var plannedStart *time.Time
			if !testCase.plannedStart.IsZero() {
				plannedStart = &testCase.plannedStart
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/internal/v1/task-progress/work-items/"+workItemID+"/context":
					_ = json.NewEncoder(w).Encode(backendclient.WorkItemContext{
						WorkspaceID: workspaceID, WorkItemID: workItemID, RequirementID: requirementID,
						AssigneeUserID: assigneeID, Status: testCase.status, TaskKind: testCase.taskKind,
						PlannedStartAt: plannedStart, PlannedEndAt: &testCase.plannedEnd,
						EvidenceCommentIDs: []string{commentID}, FetchedAt: now,
					})
				case r.Method == http.MethodPut && r.URL.Path == "/internal/v1/task-progress/work-items/"+workItemID+"/result":
					if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
						t.Errorf("decode result request: %v", err)
					}
					_ = json.NewEncoder(w).Encode(backendclient.ResultResponse{ResultID: resultID, EngineGeneration: generation})
				default:
					t.Errorf("unexpected downstream call %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected request", http.StatusBadRequest)
				}
			}))
			defer server.Close()
			backend, err := backendclient.NewTaskProgressClient(backendclient.Config{BaseURL: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			store, err := taskenginestore.NewStore(database, 30*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			service := &Service{
				store: store, backend: backend, rules: NewRuleEngine("task-progress-rules.v1"),
				leaseDuration: time.Minute, maxAttempts: 8, now: func() time.Time { return now },
			}

			mock.ExpectExec(`(?s)UPDATE task_progress_jobs SET state='READY'`).WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT id::text, workspace_id::text, work_item_id::text.*FROM task_progress_jobs`).
				WillReturnRows(sqlmock.NewRows([]string{"id", "workspace_id", "work_item_id", "requirement_id", "job_type", "event_id", "trigger_type", "trigger_operation", "comment_id", "comment_revision", "ai_job_id", "engine_generation", "trigger_local_date", "context_completeness", "traceparent", "attempt_count"}).
					AddRow(jobID, workspaceID, workItemID, requirementID, jobType, "", triggerType, operation, commentID, 1, ownAIJobID, generation, nil, "COMPLETE", "", 0))
			mock.ExpectExec(`UPDATE task_progress_jobs SET state='RUNNING'`).WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()
			mock.ExpectQuery(`SELECT latest_generation FROM task_progress_subjects`).
				WithArgs(workspaceID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"latest_generation"}).AddRow(generation))
			if ownAIJobID == "" {
				mock.ExpectQuery(`SELECT job.created_at FROM task_progress_executions`).
					WithArgs(workspaceID, workItemID).
					WillReturnRows(sqlmock.NewRows([]string{"created_at"}).AddRow(now.Add(-time.Hour)))
			}
			if ownAIJobID == "" && (jobType == "DAILY_CALCULATION" || jobType == "MANUAL_REPLAY_CALCULATION") {
				rows := sqlmock.NewRows([]string{"ai_job_id"})
				if !testCase.noAnalysis {
					rows.AddRow(aiJobID)
				}
				mock.ExpectQuery(`(?s)SELECT ai_job_id::text FROM \(`).WithArgs(workspaceID, workItemID, generation).
					WillReturnRows(rows)
			}
			if jobType != "FIELD_CALCULATION" && !testCase.noAnalysis {
				mock.ExpectQuery(`(?s)SELECT result.id::text, result.ai_job_id::text.*FROM task_progress_ai_results`).
					WithArgs(aiJobID, workItemID, workItemID).
					WillReturnRows(sqlmock.NewRows([]string{"id", "ai_job_id", "last_attempt_id", "analysis_scope", "work_item_id", "requirement_id", "target_comment_id", "target_comment_revision", "indicators_json", "evaluated_at"}).
						AddRow(aiResultID, aiJobID, attemptID, "WORK_ITEM", workItemID, requirementID, commentID, 1, indicators, now.AddDate(0, 0, -2)))
			}
			mock.ExpectQuery(`SELECT semantic_hash FROM task_progress_executions`).
				WithArgs(workspaceID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"semantic_hash"}))
			mock.ExpectBegin()
			mock.ExpectExec(`UPDATE task_progress_jobs SET state='SUCCEEDED'`).
				WithArgs(jobID).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectExec(`INSERT INTO task_progress_executions`).
				WithArgs(jobID, workspaceID, workItemID, generation, sqlmock.AnyArg(), resultID).
				WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectCommit()

			worked, err := service.RunOneCalculation(context.Background(), "worker-1")
			if !worked || err != nil {
				t.Fatalf("worked=%t error=%v", worked, err)
			}
			if received.Result.RuleID != wantRule || received.Result.Urgency != testCase.wantUrgency || !received.EvaluatedAt.Equal(now) {
				t.Fatalf("result from mocked AI indicators = %+v", received.Result)
			}
			if jobType == "FIELD_CALCULATION" || testCase.noAnalysis {
				wantResult, wantAction := testCase.wantResult, testCase.wantAction
				if wantResult == "" {
					wantResult, wantAction = "ON_TRACK", "NONE"
				}
				if received.Result.ResultType != wantResult || received.Result.ActionCode != wantAction || received.ContextCompleteness != "COMPLETE" {
					t.Fatalf("field recalculation = %+v", received)
				}
				if received.AIResultID != "" || received.AIJobID != "" || received.AIAttemptID != "" || received.AIPluginStatus != "NOT_APPLICABLE" || len(received.Result.EvidenceCommentIDs) != 0 {
					t.Fatalf("field change retained AI: %+v", received)
				}
			} else {
				if received.Result.ResultType != "POSSIBLE_BLOCKER" || received.Result.ActionCode != "CONFIRM_BLOCKER" {
					t.Fatalf("recalculated AI-backed result = %+v", received.Result)
				}
				if received.AIResultID != aiResultID || received.AIJobID != aiJobID || received.AIAttemptID != attemptID || received.AIPluginStatus != "SUCCEEDED" {
					t.Fatalf("selected AI result references = result %q job %q attempt %q status %q", received.AIResultID, received.AIJobID, received.AIAttemptID, received.AIPluginStatus)
				}
				if len(received.Result.EvidenceCommentIDs) != 1 || received.Result.EvidenceCommentIDs[0] != commentID {
					t.Fatalf("AI evidence IDs = %#v", received.Result.EvidenceCommentIDs)
				}
			}
			if received.AbeeComment.ShouldWrite != testCase.wantAbee {
				t.Fatalf("Abee intent = %+v, want shouldWrite=%t", received.AbeeComment, testCase.wantAbee)
			}
			if testCase.taskKind == "operation" && received.AbeeComment.Reason != "OPERATION_TASK_NOT_REQUIRED" {
				t.Fatalf("operation Abee reason = %q", received.AbeeComment.Reason)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDailyCalculationKeepsBlockersWithActiveCommentEvidence(t *testing.T) {
	const (
		workspaceID = "11111111-1111-4111-8111-111111111111"
		workItemID  = "22222222-2222-4222-8222-222222222222"
		aiJobID     = "55555555-5555-4555-8555-555555555555"
		aiResultID  = "77777777-7777-4777-8777-777777777777"
		attemptID   = "88888888-8888-4888-8888-888888888888"
		commentA    = "comment-a"
		commentB    = "comment-b"
	)
	now := time.Date(2026, 9, 16, 10, 0, 0, 0, time.FixedZone("Asia/Shanghai", 8*60*60))
	end := now.AddDate(0, 0, 8)
	analysis := AIContext{
		SchemaVersion:       SchemaVersion,
		TargetComment:       CommentTarget{CommentID: commentB, CommentRevision: 1},
		AffectedWorkItemIDs: []string{workItemID},
		Signals: []AISignal{
			{Type: SignalExplicitBlocker, State: SignalActive, Subject: "上游权限未开通", Confidence: AIConfidenceHigh,
				Evidence: []AIEvidence{{SourceType: "WORK_ITEM_COMMENT", ReferenceID: commentA, Quote: "上游权限未开通"}}},
			{Type: SignalExplicitBlocker, State: SignalActive, Subject: "联调环境挂了", Confidence: AIConfidenceHigh,
				Evidence: []AIEvidence{{SourceType: "WORK_ITEM_COMMENT", ReferenceID: commentB, Quote: "联调环境挂了"}}},
		},
		ScheduleRequest: &AIScheduleRequest{Reason: "申请调整排期", Confidence: AIConfidenceHigh,
			Evidence: []AIEvidence{{SourceType: "WORK_ITEM_COMMENT", ReferenceID: commentA, Quote: "申请调整排期"}}},
	}
	indicators, err := json.Marshal(analysis)
	if err != nil {
		t.Fatal(err)
	}
	for _, testCase := range []struct {
		name       string
		activeIDs  []string
		wantRule   string
		wantID     string
		wantSignal int
	}{
		{name: "delete A keeps B blocked", activeIDs: []string{commentB}, wantRule: "R02", wantID: commentB, wantSignal: 1},
		{name: "delete B keeps A blocked", activeIDs: []string{commentA}, wantRule: "R02", wantID: commentA, wantSignal: 2},
		{name: "delete both falls back to schedule", activeIDs: nil, wantRule: "R11", wantSignal: 0},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			database, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			store, err := taskenginestore.NewStore(database, 30*time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			service := &Service{store: store}
			mock.ExpectQuery(`(?s)SELECT ai_job_id::text FROM \(`).
				WithArgs(workspaceID, workItemID, int64(5)).
				WillReturnRows(sqlmock.NewRows([]string{"ai_job_id"}).AddRow(aiJobID))
			mock.ExpectQuery(`(?s)SELECT result.id::text, result.ai_job_id::text.*FROM task_progress_ai_results`).
				WithArgs(aiJobID, workItemID, workItemID).
				WillReturnRows(sqlmock.NewRows([]string{"id", "ai_job_id", "last_attempt_id", "analysis_scope", "work_item_id", "requirement_id", "target_comment_id", "target_comment_revision", "indicators_json", "evaluated_at"}).
					AddRow(aiResultID, aiJobID, attemptID, "WORK_ITEM", workItemID, "", commentB, 1, indicators, now.Add(-time.Hour)))
			job := taskenginestore.CalculationJob{
				WorkspaceID: workspaceID, WorkItemID: workItemID, JobType: "DAILY_CALCULATION", EngineGeneration: 5,
				ContextCompleteness: "COMPLETE",
			}
			latest := backendclient.WorkItemContext{EvidenceCommentIDs: testCase.activeIDs}
			signals, snapshots, selectedResultID, selectedAIJobID, selectedAttemptID, err := service.calculationSignals(context.Background(), job, latest)
			if err != nil {
				t.Fatal(err)
			}
			if len(signals) != testCase.wantSignal {
				t.Fatalf("remaining signals = %+v, want %d", signals, testCase.wantSignal)
			}
			result, err := NewRuleEngine("").Evaluate(RuleInput{
				WorkItemID: workItemID, AssigneeUserID: "assignee", Status: StatusInProgress,
				PlannedStartAt: &now, PlannedEndAt: &end, Signals: signals,
			}, now)
			if err != nil {
				t.Fatal(err)
			}
			if result.RuleID != testCase.wantRule {
				t.Fatalf("rule = %s, want %s (signals = %+v)", result.RuleID, testCase.wantRule, signals)
			}
			if testCase.wantID != "" {
				if result.Urgency != UrgencyRed || result.ActionCode != ActionResolveBlocker {
					t.Fatalf("blocker output = %+v", result)
				}
				if len(result.EvidenceIDs) != 1 || result.EvidenceIDs[0] != testCase.wantID {
					t.Fatalf("rule evidence IDs = %v, want %s", result.EvidenceIDs, testCase.wantID)
				}
				if selectedResultID != aiResultID || selectedAIJobID != aiJobID || selectedAttemptID != attemptID {
					t.Fatalf("selected AI provenance = %s / %s / %s", selectedResultID, selectedAIJobID, selectedAttemptID)
				}
			} else if len(snapshots) != 0 || selectedResultID != "" || selectedAIJobID != "" || selectedAttemptID != "" {
				t.Fatalf("deleted-only AI result remains selected: snapshots=%+v provenance=%s / %s / %s", snapshots, selectedResultID, selectedAIJobID, selectedAttemptID)
			}
			for _, snapshot := range snapshots {
				for _, signal := range snapshot.Signals {
					for _, evidence := range signal.Evidence {
						if evidence.ReferenceID != testCase.wantID {
							t.Fatalf("stale evidence in reported AI snapshot: %s", evidence.ReferenceID)
						}
					}
				}
				if snapshot.ScheduleRequest != nil {
					if testCase.wantID != commentA || len(snapshot.ScheduleRequest.Evidence) != 1 || snapshot.ScheduleRequest.Evidence[0].ReferenceID != commentA {
						t.Fatalf("stale schedule request in reported AI snapshot: %+v", snapshot.ScheduleRequest)
					}
				}
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

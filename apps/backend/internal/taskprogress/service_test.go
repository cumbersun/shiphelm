package taskprogress

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func validResultRequest() ResultRequest {
	return ResultRequest{
		WorkspaceID: "space-1", WorkItemID: "work-1", CalculationID: "calc-1", EngineGeneration: 2,
		ContextFetchedAt: time.Now().UTC(), TriggerType: TriggerWorkItemCommentChanged,
		Result:         ProgressResult{RuleID: "R02", RuleVersion: "v1", ResultType: "BLOCKED", Urgency: "RED", NextHandlerUserID: "user-1", ActionRequired: true, ActionCode: "RESOLVE_BLOCKER", ActionText: "处理阻塞", ReasonText: "存在阻塞", SemanticHash: "hash-1"},
		AIPluginStatus: "SUCCEEDED", ContextCompleteness: "COMPLETE", AbeeComment: AbeeCommentIntent{ShouldWrite: true, Reason: "COMMENT_CHANGED"}, EvaluatedAt: time.Now().UTC(),
	}
}

func TestValidateResultRequestRejectsInvalidAbeeSources(t *testing.T) {
	t.Parallel()
	request := validResultRequest()
	request.TriggerType = TriggerWorkItemFieldChanged
	if err := ValidateResultRequest("work-1", request); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("field trigger error = %v", err)
	}
	request.TriggerType = TriggerManualReplay
	if err := ValidateResultRequest("work-1", request); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("manual replay error = %v", err)
	}
	request.TriggerType = TriggerDailyScan
	request.TriggerLocalDate = ""
	if err := ValidateResultRequest("work-1", request); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("daily date error = %v", err)
	}
}

func TestValidateResultRequestAcceptsCommentAndDailyIntent(t *testing.T) {
	t.Parallel()
	request := validResultRequest()
	contextValue := &WorkItemContext{WorkspaceID: "space-1", WorkItemID: "work-1", Status: "in_progress", IsCurrentAssignee: true}
	if err := ValidateResultRequest("work-1", request); err != nil {
		t.Fatalf("comment request error = %v", err)
	}
	request.TriggerType = TriggerDailyScan
	request.TriggerLocalDate = "2026-09-04"
	request.Result = ProgressResult{RuleID: "R11", RuleVersion: "v1", ResultType: "ON_TRACK", Urgency: "GREEN", NextHandlerUserID: "user-1", ActionCode: "NONE", ActionText: "按计划推进", ReasonText: "正常", SemanticHash: "hash-2"}
	request.AbeeComment = AbeeCommentIntent{ShouldWrite: false, Reason: "DAILY_SCAN_GREEN_NOT_REQUIRED"}
	if err := ValidateResultRequest("work-1", request); err != nil {
		t.Fatalf("daily request error = %v", err)
	}
	request.AbeeComment.ShouldWrite = true
	if err := validateResultTarget(contextValue, request); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("green daily comment error = %v", err)
	}
	request.Result = validResultRequest().Result
	request.AbeeComment = AbeeCommentIntent{ShouldWrite: false, Reason: "DAILY_SCAN_GREEN_NOT_REQUIRED"}
	if err := validateResultTarget(contextValue, request); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("actionable daily without comment error = %v", err)
	}
}

func TestValidateResultRequestDoesNotValidateRuleSemantics(t *testing.T) {
	t.Parallel()
	request := validResultRequest()
	request.Result.RuleID = "R03"
	request.Result.ResultType = "POSSIBLE_BLOCKER"
	request.Result.Urgency = "YELLOW"
	request.Result.ActionRequired = true
	request.Result.ActionCode = "CONFIRM_BLOCKER"
	if err := ValidateResultRequest("work-1", request); err != nil {
		t.Fatalf("Data Platform-owned rule result error = %v", err)
	}
}

func TestGenerationDecisionOnlyAllowsIdempotentReplay(t *testing.T) {
	t.Parallel()
	if decision := decideGeneration(3, "calc-current", "hash-current", 2, "calc-old", "hash-old"); decision != generationConflict {
		t.Fatalf("older decision = %v", decision)
	}
	if decision := decideGeneration(3, "calc-current", "hash-current", 3, "calc-current", "hash-current"); decision != generationReplay {
		t.Fatalf("replay decision = %v", decision)
	}
	if decision := decideGeneration(3, "calc-current", "hash-current", 3, "calc-other", "hash-other"); decision != generationConflict {
		t.Fatalf("same generation conflict decision = %v", decision)
	}
	if decision := decideGeneration(3, "calc-current", "hash-current", 4, "calc-new", "hash-new"); decision != generationAdvance {
		t.Fatalf("advance decision = %v", decision)
	}
}

func TestValidateEvidenceIDsRejectsCommentsOutsideLatestContext(t *testing.T) {
	t.Parallel()

	if err := validateEvidenceIDs([]string{"comment-1"}, []string{"comment-1", "comment-2"}); err != nil {
		t.Fatalf("valid evidence error = %v", err)
	}
	if err := validateEvidenceIDs([]string{"deleted-comment"}, []string{"comment-1"}); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("invalid evidence error = %v", err)
	}
}

func TestResultRequestHashIgnoresFetchAndEvaluationClockDrift(t *testing.T) {
	t.Parallel()

	first := validResultRequest()
	second := first
	second.ContextFetchedAt = first.ContextFetchedAt.Add(time.Minute)
	second.EvaluatedAt = first.EvaluatedAt.Add(time.Minute)
	firstHash, err := resultRequestHash(first)
	if err != nil {
		t.Fatal(err)
	}
	secondHash, err := resultRequestHash(second)
	if err != nil {
		t.Fatal(err)
	}
	if firstHash != secondHash {
		t.Fatalf("retry hashes differ: %q != %q", firstHash, secondHash)
	}
	second.Result.SemanticHash = "changed"
	changedHash, err := resultRequestHash(second)
	if err != nil {
		t.Fatal(err)
	}
	if changedHash == firstHash {
		t.Fatal("semantic result change must change request hash")
	}
}

func TestValidateResultTargetRejectsActionForCompletedWorkItem(t *testing.T) {
	t.Parallel()
	request := validResultRequest()
	contextValue := &WorkItemContext{
		WorkspaceID: "space-1", WorkItemID: "work-1", AssigneeUserID: "user-1",
		Status: "completed", IsCurrentAssignee: true, EvidenceCommentIDs: []string{},
	}
	if err := validateResultTarget(contextValue, request); !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("completed action error = %v", err)
	}
}

func TestGetRequirementContextIncludesUnfinishedCandidateWorkItems(t *testing.T) {
	t.Parallel()
	sqlDB, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(sqlmock.QueryMatcherRegexp))
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB, PreferSimpleProtocol: true}), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`(?s)FROM requirements r LEFT JOIN projects p ON p\.id = r\.project_id AND p\.deleted_at IS NULL.*WHERE r\.id::text = \$1 AND r\.deleted_at IS NULL AND r\.status = 'ACTIVE'`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"requirement_id", "requirement_title", "requirement_description", "requirement_status", "requirement_priority", "expected_release_at", "project_id", "project_name"}).
			AddRow("req-1", "需求", "描述", "ACTIVE", "P1", nil, "project-1", "项目"))
	mock.ExpectQuery(`(?s)FROM work_items wi.*JOIN requirements r ON r\.id::text = wi\.requirement_id AND r\.deleted_at IS NULL AND r\.status = 'ACTIVE'.*wi\.requirement_id::text = \$1.*wi\.work_item_type = 'requirement'.*wi\.work_item_type = 'review'.*REQUIREMENT_INFO_REVIEW.*REQUIREMENT_QUALITY_REVIEW.*wi\.status NOT IN \('completed', 'skipped'\)`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{"work_item_id", "title", "description", "status", "priority", "assignee_user_id", "requirement_node_id", "requirement_node_name", "planned_start_at", "planned_end_at"}).
			AddRow("work-1", "联调", "完成接口联调", "in_progress", "P1", "user-1", "node-1", "需求测试", nil, nil))

	result, err := NewService(db, nil).GetRequirementContext(context.Background(), "req-1")
	if err != nil {
		t.Fatalf("GetRequirementContext() error = %v", err)
	}
	if len(result.CandidateWorkItems) != 1 || result.CandidateWorkItems[0].WorkItemID != "work-1" || result.CandidateWorkItems[0].RequirementNodeName != "需求测试" {
		t.Fatalf("candidate work items = %#v", result.CandidateWorkItems)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

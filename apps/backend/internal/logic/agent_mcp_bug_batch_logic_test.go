package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestDecodeAgentBugBatchCreateArgumentsTrimsAndNormalizes(t *testing.T) {
	arguments, err := decodeAgentBugBatchCreateArguments(json.RawMessage(`{
		"import_batch_id": " 3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071 ",
		"batch_defaults": {"primary_business_id": " biz-1 ", "discovery_method": " qc_test ", "discovery_phase": " test "},
		"rows": [{"title": " Login fails ", "description": " Cannot sign in ", "severity": "CRITICAL", "bug_type": "functional"}]
	}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if arguments.ImportBatchID != "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071" || arguments.BatchDefaults.PrimaryBusinessID != "biz-1" ||
		arguments.BatchDefaults.DiscoveryMethod != "qc_test" || arguments.BatchDefaults.DiscoveryPhase != "test" {
		t.Fatalf("arguments=%+v", arguments)
	}
	if arguments.Rows[0].Title != "Login fails" || arguments.Rows[0].Description != "Cannot sign in" ||
		arguments.Rows[0].Severity != "critical" {
		t.Fatalf("row=%+v", arguments.Rows[0])
	}
}

// T50.2（修 BUG-1783）：requirement_id 是新加的批级字段，跟 primary_business_id 一样要 trim，
// 不传时保持空字符串（不关联需求，行为与改动前一致）。
func TestDecodeAgentBugBatchCreateArgumentsTrimsRequirementID(t *testing.T) {
	arguments, err := decodeAgentBugBatchCreateArguments(json.RawMessage(`{
		"import_batch_id": "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071",
		"batch_defaults": {"primary_business_id": "biz-1", "requirement_id": " req-42 "},
		"rows": [{"title": "x", "description": "d", "severity": "major", "bug_type": "functional"}]
	}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if arguments.BatchDefaults.RequirementID != "req-42" {
		t.Fatalf("requirement_id=%q", arguments.BatchDefaults.RequirementID)
	}
}

func TestDecodeAgentBugBatchCreateArgumentsRequirementIDDefaultsEmpty(t *testing.T) {
	arguments, err := decodeAgentBugBatchCreateArguments(json.RawMessage(`{
		"import_batch_id": "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071",
		"batch_defaults": {"primary_business_id": "biz-1"},
		"rows": [{"title": "x", "description": "d", "severity": "major", "bug_type": "functional"}]
	}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if arguments.BatchDefaults.RequirementID != "" {
		t.Fatalf("expected empty requirement_id, got %q", arguments.BatchDefaults.RequirementID)
	}
}

func TestDecodeAgentBugBatchCreateArgumentsRejectsStructuralIssues(t *testing.T) {
	validRow := `"title":"x","description":"d","severity":"major","bug_type":"functional"`
	tests := []struct {
		name string
		raw  string
	}{
		{name: "missing import_batch_id", raw: `{"batch_defaults":{"primary_business_id":"biz-1"},"rows":[{` + validRow + `}]}`},
		{name: "empty rows", raw: `{"import_batch_id":"b1","batch_defaults":{"primary_business_id":"biz-1"},"rows":[]}`},
		{name: "missing primary business", raw: `{"import_batch_id":"b1","batch_defaults":{},"rows":[{` + validRow + `}]}`},
		{name: "unknown field", raw: `{"import_batch_id":"b1","batch_defaults":{"primary_business_id":"biz-1"},"rows":[{` + validRow + `}],"force":true}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := decodeAgentBugBatchCreateArguments(json.RawMessage(test.raw)); !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("expected validation error, got %v", err)
			}
		})
	}
}

// import_batch_id 落到 audit_logs.resource_id（uuid 列），非 UUID 值会让读写两条路径都抛
// 22P02。2026-08-17 冒烟实测踩到：sqlmock 不校验类型，所以这个约束必须由入口校验 + 本测试钉住。
func TestDecodeAgentBugBatchCreateArgumentsRequiresUUIDImportBatchID(t *testing.T) {
	validRow := `"title":"x","description":"d","severity":"major","bug_type":"functional"`
	base := func(batchID string) string {
		return `{"import_batch_id":"` + batchID + `","batch_defaults":{"primary_business_id":"biz-1"},"rows":[{` + validRow + `}]}`
	}
	for _, invalid := range []string{"b1", "3f2a1b4c5d6e7f80", "not-a-uuid", "3f2a1b4c-5d6e-7f80-9a1b"} {
		if _, err := decodeAgentBugBatchCreateArguments(json.RawMessage(base(invalid))); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("batch_id=%q expected validation error, got %v", invalid, err)
		}
	}
	arguments, err := decodeAgentBugBatchCreateArguments(json.RawMessage(base("3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071")))
	if err != nil {
		t.Fatalf("valid UUID rejected: %v", err)
	}
	if arguments.ImportBatchID != "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071" {
		t.Fatalf("import_batch_id=%q", arguments.ImportBatchID)
	}
}

func TestDecodeAgentBugBatchCreateArgumentsRejectsTooManyRows(t *testing.T) {
	row := `{"title":"x","description":"d","severity":"major","bug_type":"functional"}`
	rows := make([]string, 21)
	for i := range rows {
		rows[i] = row
	}
	raw := `{"import_batch_id":"3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071","batch_defaults":{"primary_business_id":"biz-1"},"rows":[` + strings.Join(rows, ",") + `]}`
	if _, err := decodeAgentBugBatchCreateArguments(json.RawMessage(raw)); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("expected validation error for 21 rows, got %v", err)
	}
}

func TestMergedAgentBugBatchRowFallsBackToBatchDefaults(t *testing.T) {
	defaults := types.AgentBugBatchCreateDefaults{
		PrimaryBusinessID: "biz-1", DiscoveryMethod: "qc_test", DiscoveryPhase: "test", ClientTypes: []string{"fe"},
	}
	merged := mergedAgentBugBatchRow(types.AgentBugBatchCreateRow{Title: "x"}, defaults)
	if merged.DiscoveryMethod != "qc_test" || merged.DiscoveryPhase != "test" || len(merged.ClientTypes) != 1 || merged.ClientTypes[0] != "fe" {
		t.Fatalf("merged=%+v", merged)
	}
}

func TestMergedAgentBugBatchRowPrefersRowValues(t *testing.T) {
	defaults := types.AgentBugBatchCreateDefaults{DiscoveryMethod: "qc_test", DiscoveryPhase: "test", ClientTypes: []string{"fe"}}
	merged := mergedAgentBugBatchRow(types.AgentBugBatchCreateRow{
		Title: "x", DiscoveryMethod: "user_report", DiscoveryPhase: "grayscale", ClientTypes: []string{"api"},
	}, defaults)
	if merged.DiscoveryMethod != "user_report" || merged.DiscoveryPhase != "grayscale" || merged.ClientTypes[0] != "api" {
		t.Fatalf("merged=%+v", merged)
	}
}

// T64（QC P1："导入的bug描述中，新增了无用的导入批次信息"）：描述正文必须原样落库，
// 不许再被追加"导入批次：<uuid>"这类内部标记。原 TestAppendAgentBugBatchTag 钉的是被
// 删掉的旧行为，这里反过来钉死"不污染"这个新契约，防止哪天又被加回去。
func TestBuildAgentBugBatchCreateReqKeepsDescriptionClean(t *testing.T) {
	arguments := types.AgentBugBatchCreateArguments{
		ImportBatchID: "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071",
		BatchDefaults: types.AgentBugBatchCreateDefaults{PrimaryBusinessID: "biz-1"},
	}

	req := buildAgentBugBatchCreateReq(
		types.AgentBugBatchCreateRow{Title: "标题", Description: "<p>用户自己写的描述</p>"},
		arguments, "actor-1",
	)
	if req.Description != "<p>用户自己写的描述</p>" {
		t.Fatalf("描述被污染了：%q", req.Description)
	}
	if strings.Contains(req.Description, "导入批次") {
		t.Fatalf("描述里仍残留导入批次标记：%q", req.Description)
	}

	// 空描述也不该被塞进一个只有批次号的段落。
	empty := buildAgentBugBatchCreateReq(
		types.AgentBugBatchCreateRow{Title: "标题"}, arguments, "actor-1",
	)
	if empty.Description != "" {
		t.Fatalf("空描述应保持为空，got=%q", empty.Description)
	}

	// 批次归属仍可辨认：auto_source 标记不受影响（这是删掉描述标记后的替代辨认途径）。
	if req.AutoSource != agentBugBatchAutoSourceItemKey {
		t.Fatalf("批量导入来源标记丢失：%q", req.AutoSource)
	}
}

func TestAgentBugBatchRowValidationErrorUnwrapsToValidation(t *testing.T) {
	err := &AgentBugBatchRowValidationError{Problems: []types.AgentBugBatchRowProblem{{Row: 1, Field: "title", Reason: "title is required"}}}
	if !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("expected Unwrap to reach ErrAgentValidation")
	}
	if err.Error() == "" {
		t.Fatal("expected non-empty error message")
	}
	empty := &AgentBugBatchRowValidationError{}
	if empty.Error() != ErrAgentValidation.Error() {
		t.Fatalf("empty problems should fall back to base message, got %q", empty.Error())
	}
}

func TestValidateAgentBugBatchRowsCollectsAllProblemsWithoutFailingFast(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentBugCreateEnumConfigs(mock)

	rows := []types.AgentBugBatchCreateRow{
		{Title: "", Description: "d", Severity: "critical", BugType: "functional", ClientTypes: []string{"fe"}, DiscoveryMethod: "qc_test", DiscoveryPhase: "test"},
		{Title: "ok title", Description: "d", Severity: "not_a_severity", BugType: "functional", ClientTypes: []string{"fe"}, DiscoveryMethod: "qc_test", DiscoveryPhase: "test"},
		{Title: "ok title", Description: "", Severity: "critical", BugType: "functional", ClientTypes: []string{"fe"}, DiscoveryMethod: "qc_test", DiscoveryPhase: "test"},
	}
	problems, err := logic.validateAgentBugBatchRows(rows)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if len(problems) != 3 {
		t.Fatalf("expected 3 problems across 3 distinct rows, got %d: %+v", len(problems), problems)
	}
	rowsSeen := map[int]bool{}
	for _, p := range problems {
		rowsSeen[p.Row] = true
	}
	if !rowsSeen[1] || !rowsSeen[2] || !rowsSeen[3] {
		t.Fatalf("expected problems on rows 1,2,3, got %+v", problems)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateAgentBugBatchRowsAcceptsFullyValidRows(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentBugCreateEnumConfigs(mock)

	rows := []types.AgentBugBatchCreateRow{
		{Title: "a", Description: "d", Severity: "critical", BugType: "functional", ClientTypes: []string{"fe"}, DiscoveryMethod: "qc_test", DiscoveryPhase: "test"},
		{Title: "b", Description: "d", Severity: "critical", BugType: "functional", ClientTypes: []string{"fe", "api"}, DiscoveryMethod: "qc_test", DiscoveryPhase: "test", Reproducible: "consistent"},
	}
	problems, err := logic.validateAgentBugBatchRows(rows)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if len(problems) != 0 {
		t.Fatalf("expected no problems, got %+v", problems)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateAgentBugBatchRowsRejectsInvalidReproducibleValue(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentBugCreateEnumConfigs(mock)

	rows := []types.AgentBugBatchCreateRow{
		{Title: "a", Description: "d", Severity: "critical", BugType: "functional", ClientTypes: []string{"fe"}, DiscoveryMethod: "qc_test", DiscoveryPhase: "test", Reproducible: "sometimes"},
	}
	problems, err := logic.validateAgentBugBatchRows(rows)
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if len(problems) != 1 || problems[0].Field != "reproducible" {
		t.Fatalf("problems=%+v", problems)
	}
}

func TestReplayAgentBugBatchCreateReturnsNilWhenNoPriorAttempt(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*resource_type = \$1.*resource_id = \$2.*action_type = \$3`).
		WithArgs(agentBugBatchAuditResourceType, "batch-new", agentBugBatchAuditActionType).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}))

	result, err := logic.replayAgentBugBatchCreate("batch-new")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result != nil {
		t.Fatalf("expected nil replay result, got %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestGetBugBatchRejectsInvalidUUID(t *testing.T) {
	logic, _, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	if _, err := logic.GetBugBatch(&types.AgentBugBatchGetRequest{ImportBatchID: "not-a-uuid"}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("expected validation error, got %v", err)
	}
}

func TestGetBugBatchReturnsNotFoundWhenBatchMissing(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	batchID := "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071"
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*resource_type = \$1.*resource_id = \$2.*action_type = \$3`).
		WithArgs(agentBugBatchAuditResourceType, batchID, agentBugBatchAuditActionType).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}))

	_, err := logic.GetBugBatch(&types.AgentBugBatchGetRequest{ImportBatchID: batchID})
	if !errors.Is(err, ErrAgentActionNotFound) {
		t.Fatalf("expected ErrAgentActionNotFound, got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 批次存在，但操作者不是本人、也不挂靠任何可读需求（BUG_BATCH 不是 REQUIREMENT/NODE/WORK_ITEM/BUG，
// agentAuditRequirementID 直接落 default 分支返回空）——必须拒绝，不能让人拿别人的批次号探测存在性。
func TestGetBugBatchDeniesWhenActorMismatchAndNoRequirementRelation(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	batchID := "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071"
	storedContext := `{"result":{"import_batch_id":"` + batchID + `","total":1,"created":[{"id":"bug-1","bug_no":"BUG-1","title":"a"}]}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*resource_type = \$1.*resource_id = \$2.*action_type = \$3`).
		WithArgs(agentBugBatchAuditResourceType, batchID, agentBugBatchAuditActionType).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", agentBugBatchAuditResourceType, batchID, agentBugBatchAuditActionType, "someone-else", nil, nil, "{}", storedContext, time.Now()))

	_, err := logic.GetBugBatch(&types.AgentBugBatchGetRequest{ImportBatchID: batchID})
	if !errors.Is(err, ErrAgentActionNotFound) {
		t.Fatalf("expected ErrAgentActionNotFound (permission denied disguised as not-found), got %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// 主路径：批次里 2 条，其中 1 条现在查不到（比如被软删）——应合并返回：仍存在的那条带最新状态，
// 查不到的那条落进 missing_items，而不是让整个调用失败或悄悄漏掉。
func TestGetBugBatchMergesSnapshotWithCurrentStateAndReportsMissing(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	batchID := "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071"
	now := time.Date(2026, 8, 17, 10, 0, 0, 0, time.UTC)
	storedContext := `{"result":{"import_batch_id":"` + batchID + `","total":2,"created":[` +
		`{"id":"bug-1","bug_no":"BUG-1","title":"a"},{"id":"bug-2","bug_no":"BUG-2","title":"b"}]}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*resource_type = \$1.*resource_id = \$2.*action_type = \$3`).
		WithArgs(agentBugBatchAuditResourceType, batchID, agentBugBatchAuditActionType).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", agentBugBatchAuditResourceType, batchID, agentBugBatchAuditActionType, "actor-1", nil, nil, "{}", storedContext, time.Now()))

	bugColumns := []string{
		"id", "bug_no", "bug_seq", "title", "description", "severity", "bug_type", "client_type",
		"discovery_method", "discovery_phase", "reproducible", "auto_source", "expected_result", "actual_result",
		"status", "resolution", "requirement_id", "project_id", "space_id", "primary_business_id", "watchers", "discoverer_id",
		"assignee_user_id", "created_by", "updated_by", "resolved_at", "closed_at", "created_at", "updated_at", "deleted_at", "iteration_id", "note", "retrospective",
	}
	mock.ExpectQuery(`(?is)select .* from "public"\."bugs" where id in \(\$1,\$2\) and deleted_at is null order by created_at desc`).
		WithArgs("bug-1", "bug-2").
		WillReturnRows(sqlmock.NewRows(bugColumns).AddRow(
			"bug-1", "BUG-1", int64(1), "a", "desc", types.BugSeverityMinor, "functional", "fe",
			"qc_test", "test", "consistent", "abee_batch_import", "", "", types.BugStatusNew,
			nil, nil, nil, nil, "", nil, nil, nil, "actor-1", "actor-1", nil, nil, now, now, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`(?is)select bwi\.bug_id, bwi\.work_item_id from "public"\."bug_work_items" bwi.*where bwi\.bug_id in \(\$1\)`).
		WithArgs("bug-1").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "work_item_id"}))

	result, err := logic.GetBugBatch(&types.AgentBugBatchGetRequest{ImportBatchID: batchID})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result.ImportBatchID != batchID || result.CreatedTotal != 2 {
		t.Fatalf("result=%+v", result)
	}
	if len(result.Items) != 1 || result.Items[0].ID != "bug-1" || result.Items[0].BugNo != "BUG-1" {
		t.Fatalf("items=%+v", result.Items)
	}
	if len(result.MissingItems) != 1 || result.MissingItems[0].ID != "bug-2" || result.MissingItems[0].BugNo != "BUG-2" {
		t.Fatalf("missing=%+v", result.MissingItems)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestReplayAgentBugBatchCreateReturnsStoredResultOnRepeatSubmission(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	storedContext := `{"result":{"import_batch_id":"batch-1","total":2,"created":[{"id":"bug-1","bug_no":"BUG-1","title":"a"},{"id":"bug-2","bug_no":"BUG-2","title":"b"}]}}`
	mock.ExpectQuery(`(?is)select .* from "public"\."audit_logs".*resource_type = \$1.*resource_id = \$2.*action_type = \$3`).
		WithArgs(agentBugBatchAuditResourceType, "batch-1", agentBugBatchAuditActionType).
		WillReturnRows(sqlmock.NewRows([]string{"id", "resource_type", "resource_id", "action_type", "actor_id", "actor_name", "actor_ip", "prev_state", "context", "created_at"}).
			AddRow("audit-1", agentBugBatchAuditResourceType, "batch-1", agentBugBatchAuditActionType, "actor-1", nil, nil, "{}", storedContext, time.Now()))

	result, err := logic.replayAgentBugBatchCreate("batch-1")
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if result == nil {
		t.Fatal("expected a replayed result")
	}
	if result.ImportBatchID != "batch-1" || result.Total != 2 || len(result.Created) != 2 || result.Created[0].BugNo != "BUG-1" {
		t.Fatalf("result=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

// T63（PD 口径 2026-08-24）：批量导入的经办人默认=创建人（发起导入的用户），不再建成未分配。
// 这里钉死组装函数的行为——经办人恒为 actorID，且批级字段（业务线/关联需求/导入标记）正确落位。
func TestBuildAgentBugBatchCreateReqDefaultsAssigneeToCreator(t *testing.T) {
	arguments := types.AgentBugBatchCreateArguments{
		ImportBatchID: "3f2a1b4c-5d6e-7f80-9a1b-2c3d4e5f6071",
		BatchDefaults: types.AgentBugBatchCreateDefaults{
			PrimaryBusinessID: "biz-1",
			RequirementID:     "req-1",
		},
	}
	row := types.AgentBugBatchCreateRow{
		Title:    "标题",
		Severity: types.BugSeverityMinor,
		BugType:  "functional",
	}

	req := buildAgentBugBatchCreateReq(row, arguments, "actor-1")

	if len(req.AssigneeUserIds) != 1 || req.AssigneeUserIds[0] != "actor-1" {
		t.Fatalf("经办人应默认为创建人 actor-1，got %v", req.AssigneeUserIds)
	}
	if req.PrimaryBusinessId != "biz-1" || req.RequirementId != "req-1" {
		t.Fatalf("批级字段落位错误：%+v", req)
	}
	if req.AutoSource != agentBugBatchAutoSourceItemKey {
		t.Fatalf("导入标记缺失：%q", req.AutoSource)
	}
}

// T95（BUG-1784 重新打开）：requirement_id 缺失时的疑似拆批自动继承——覆盖"命中继承"
// "查无候选""actor/business 任一为空直接跳过不查库"三条分支。

func TestInheritRecentBugBatchRequirementIDInheritsRecentMatch(t *testing.T) {
	gdb, mock := newGormMock(t)
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: gdb}}

	mock.ExpectQuery(`(?i)select requirement_id from "?bugs"? where`).
		WithArgs("actor-1", "biz-1", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}).AddRow("req-9"))

	requirementID, err := l.inheritRecentBugBatchRequirementID("actor-1", "biz-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if requirementID != "req-9" {
		t.Fatalf("requirementID=%q, want req-9", requirementID)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet expectations: %v", err)
	}
}

func TestInheritRecentBugBatchRequirementIDReturnsEmptyWithoutRecentMatch(t *testing.T) {
	gdb, mock := newGormMock(t)
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: gdb}}

	mock.ExpectQuery(`(?i)select requirement_id from "?bugs"? where`).
		WithArgs("actor-1", "biz-1", sqlmock.AnyArg(), sqlmock.AnyArg()).
		WillReturnRows(sqlmock.NewRows([]string{"requirement_id"}))

	requirementID, err := l.inheritRecentBugBatchRequirementID("actor-1", "biz-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if requirementID != "" {
		t.Fatalf("requirementID=%q, want empty when no recent batch exists (must not force a fake relation)", requirementID)
	}
}

func TestInheritRecentBugBatchRequirementIDSkipsQueryWithoutActorOrBusiness(t *testing.T) {
	gdb, mock := newGormMock(t)
	l := &AgentMCPLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{DefaultDB: gdb}}

	if requirementID, err := l.inheritRecentBugBatchRequirementID("", "biz-1"); err != nil || requirementID != "" {
		t.Fatalf("empty actor should short-circuit: id=%q err=%v", requirementID, err)
	}
	if requirementID, err := l.inheritRecentBugBatchRequirementID("actor-1", ""); err != nil || requirementID != "" {
		t.Fatalf("empty business id should short-circuit: id=%q err=%v", requirementID, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("no DB call should have been made: %v", err)
	}
}

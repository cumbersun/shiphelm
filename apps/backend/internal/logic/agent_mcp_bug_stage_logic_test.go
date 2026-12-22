package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestDecodeAgentBugCreateArgumentsStrictAndNormalized(t *testing.T) {
	arguments, err := decodeAgentBugCreateArguments(json.RawMessage(`{
		"title":" Login fails ","description":" Cannot sign in ","severity":"CRITICAL",
		"bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test",
		"discovery_phase":"test","primary_business_id":" business-1 ",
		"assignee_user_ids":["user-1"],"reproducible":" OCCASIONAL "
	}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if arguments.RequirementID != "" || arguments.Title != "Login fails" || arguments.Description != "Cannot sign in" ||
		arguments.PrimaryBusinessID != "business-1" || arguments.Severity != types.BugSeverityCritical || arguments.Reproducible != "occasional" {
		t.Fatalf("arguments=%+v", arguments)
	}
	if _, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","description":"d","severity":"major","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1","assignee_user_ids":["u"],"reproducible":"consistent","force":true}`)); err == nil {
		t.Fatal("expected unknown field rejection")
	}
	if _, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","description":"d","severity":"major","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1","assignee_user_ids":["u"],"reproducible":"always"}`)); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("expected reproducible validation, got %v", err)
	}
}

// 注意这里只剩"对用户必填"的字段（描述、标题长度）。
// client_types 曾在此断言必填，已随分类字段口径调整移除：它属于"对工具必填"，
// 空值由 applyAgentBugEnumDefaults 补 is_default，解码层拦下会让兜底永远执行不到。
func TestDecodeAgentBugCreateArgumentsRequiresFrontendFields(t *testing.T) {
	tests := []struct {
		name string
		raw  string
	}{
		{name: "description", raw: `{"title":"x","severity":"major","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1","assignee_user_ids":["u"],"reproducible":"consistent"}`},
		{name: "title length", raw: `{"title":"` + strings.Repeat("x", 121) + `","description":"d","severity":"major","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1","assignee_user_ids":["u"],"reproducible":"consistent"}`},
		{name: "title frontend utf16 length", raw: `{"title":"` + strings.Repeat("😀", 61) + `","description":"d","severity":"major","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1","assignee_user_ids":["u"],"reproducible":"consistent"}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := decodeAgentBugCreateArguments(json.RawMessage(test.raw)); !errors.Is(err, ErrAgentValidation) {
				t.Fatalf("expected validation error, got %v", err)
			}
		})
	}
}

// 业务线留空必须放行。沿革：T126 放开 → T131 因跨空间泄漏收紧 → F11 重新放开。
//
// F11 能放开的前提是 T131 时不存在的：Bug 有了自己的 space_id 字段，空间归属不再靠业务线
// 反推，全局共用的占位业务线也已退役——收紧的理由整个消失了。
// 留空后的兜底在 BugLogic.Create：要求 space_id 可解析，否则拒绝创建，
// 不会产生"建了却谁都看不见"的数据。
func TestDecodeAgentBugCreateArgumentsAllowsOmittedPrimaryBusiness(t *testing.T) {
	args, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","description":"d","severity":"major","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","assignee_user_ids":["u"],"reproducible":"consistent"}`))
	if err != nil {
		t.Fatalf("业务线留空应当放行（F11），实际被拒：%v", err)
	}
	if args.PrimaryBusinessID != "" {
		t.Errorf("留空时不应被填上任何值，实际 %q", args.PrimaryBusinessID)
	}
}

// 区分两种"必填"：
//   - 对用户必填：标题、描述。缺了必须报错，因为没有它们就无从建单。
//   - 对工具必填：分类字段。schema 要求带值，值由模型推断或取 is_default，从不问用户；
//     服务端解码层不再重复拦截（兜底在 applyAgentBugEnumDefaults）。
//
// 这两类混为一谈，就会退回"必填→追问用户"的老路——T131 的死循环即源于此。
func TestDecodeAgentBugCreateArgumentsRequiresOnlyTitleAndDescription(t *testing.T) {
	if _, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","description":"d","reproducible":"consistent"}`)); err != nil {
		t.Fatalf("只给标题和描述应当放行，实际被拒：%v", err)
	}
	if _, err := decodeAgentBugCreateArguments(json.RawMessage(`{"description":"d","reproducible":"consistent"}`)); err == nil {
		t.Error("标题缺失必须被拒——没有标题就无从建单")
	}
	if _, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","reproducible":"consistent"}`)); err == nil {
		t.Error("描述缺失必须被拒")
	}
}

// 2026-08-14 拍板：assignee_user_ids 不强制，Agent 建单时不一定能确定经办人，
// 允许留空建成未分配状态，交给人工审核时在页面上补（对齐 Linear save_issue 的 assignee 可选设计）。
// 数组内的空字符串仍被拒，见 TestDecodeAgentBugCreateArgumentsStrictAndNormalized 之外的
// blank-value 分支（decodeAgentBugCreateArguments 中 assignee_user_ids 循环）。
func TestDecodeAgentBugCreateArgumentsAllowsOmittedAssignees(t *testing.T) {
	arguments, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","description":"d","severity":"major","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1","assignee_user_ids":[],"reproducible":"consistent"}`))
	if err != nil {
		t.Fatalf("expected empty assignee_user_ids to be accepted, got %v", err)
	}
	if len(arguments.AssigneeUserIDs) != 0 {
		t.Fatalf("expected empty assignee_user_ids, got %+v", arguments.AssigneeUserIDs)
	}
}

// T113（PD 拍板 2026-08-26，推翻 T71.1 的 minor 拍板）：severity 是唯一取值固定的分类字段，
// 留空时服务端按 major（对应 P2 语义）兜底，让 Bug 创建有机会只用一次 ask_user_input 追问
// 就完成，不必为它单独打断用户。
func TestDecodeAgentBugCreateArgumentsDefaultsOmittedSeverityToMajor(t *testing.T) {
	arguments, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","description":"d","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1"}`))
	if err != nil {
		t.Fatalf("expected omitted severity to be accepted, got %v", err)
	}
	if arguments.Severity != types.BugSeverityMajor {
		t.Fatalf("expected severity to default to major, got %q", arguments.Severity)
	}
}

// 传了具体 severity 值时，服务端不得覆盖——默认值只在留空时生效。
func TestDecodeAgentBugCreateArgumentsPreservesExplicitSeverity(t *testing.T) {
	arguments, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","description":"d","severity":"critical","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1"}`))
	if err != nil {
		t.Fatalf("expected explicit severity to be accepted, got %v", err)
	}
	if arguments.Severity != "critical" {
		t.Fatalf("expected explicit severity to be preserved, got %q", arguments.Severity)
	}
}

// T17-1（2026-08-17）：reproducible 对齐手工建 Bug 表单，不再强制必填，
// 仅在传值时校验取值合法（无效值仍被拒，见 TestDecodeAgentBugCreateArgumentsStrictAndNormalized）。
func TestDecodeAgentBugCreateArgumentsAllowsOmittedReproducible(t *testing.T) {
	arguments, err := decodeAgentBugCreateArguments(json.RawMessage(`{"title":"x","description":"d","severity":"major","bug_type":"functional","client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test","primary_business_id":"business-1","assignee_user_ids":["u"]}`))
	if err != nil {
		t.Fatalf("expected omitted reproducible to be accepted, got %v", err)
	}
	if arguments.Reproducible != "" {
		t.Fatalf("expected empty reproducible, got %q", arguments.Reproducible)
	}
}

func TestDecodeAgentBugCreateArgumentsDefersSeverityToDynamicEnumConfig(t *testing.T) {
	_, err := decodeAgentBugCreateArguments(json.RawMessage(`{
		"title":"x","description":"d","severity":"custom_active","bug_type":"functional",
		"client_types":["fe"],"discovery_method":"qc_test","discovery_phase":"test",
		"primary_business_id":"business-1","assignee_user_ids":["u"],"reproducible":"consistent"
	}`))
	if err != nil {
		t.Fatalf("dynamic severity should be validated against enum_configs later: %v", err)
	}
}

func TestBuildAgentBugCreateRequestPreservesFrontendFieldsWithoutInheritedProject(t *testing.T) {
	request := buildAgentBugCreateRequest(types.AgentBugCreateArguments{
		Title: "Login fails", Description: "Cannot sign in", Severity: "critical",
		BugType: "functional", ClientTypes: []string{"web"}, DiscoveryMethod: "qc_test",
		DiscoveryPhase: "test", PrimaryBusinessID: "business-1",
		CollaborationBusinessIDs: []string{"business-2"}, AssigneeUserIDs: []string{"user-1"},
		Reproducible: "consistent", AutoSource: "manual",
	}, "req-1")

	if request.ProjectId != "" || request.RequirementId != "req-1" ||
		request.PrimaryBusinessId != "business-1" || request.Description != "Cannot sign in" ||
		request.Reproducible != "consistent" || request.AutoSource != "manual" ||
		strings.Join(request.CollaborationBusinessIds, ",") != "business-2" ||
		strings.Join(request.AssigneeUserIds, ",") != "user-1" {
		t.Fatalf("request=%+v", request)
	}
}

func TestAgentBugCreateValidatesDynamicEnumsFromSystemConfig(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentBugCreateEnumConfigs(mock)

	err := logic.validateAgentBugCreateEnumValues(types.AgentBugCreateArguments{
		Severity:        "critical",
		BugType:         "functional",
		ClientTypes:     []string{"fe", "api"},
		DiscoveryMethod: "qc_test",
		DiscoveryPhase:  "test",
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentBugCreateRejectsValuesOutsideActiveSystemConfig(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentBugCreateEnumConfigs(mock)

	err := logic.validateAgentBugCreateEnumValues(types.AgentBugCreateArguments{
		Severity:        "critical",
		BugType:         "legacy_type",
		ClientTypes:     []string{"fe"},
		DiscoveryMethod: "qc_test",
		DiscoveryPhase:  "test",
	})
	if !errors.Is(err, ErrAgentValidation) ||
		!strings.Contains(err.Error(), `unsupported bug_type "legacy_type"`) ||
		!strings.Contains(err.Error(), "functional") {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentBugUpdateAcceptsProvidedActiveEnumValues(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentBugCreateEnumConfigs(mock)

	err := logic.validateAgentBugUpdateEnumValues(types.AgentBugUpdateArguments{
		Patch: types.AgentBugUpdatePatch{
			Severity:        "critical",
			BugType:         "functional",
			ClientTypes:     []string{"fe", "api"},
			DiscoveryMethod: "qc_test",
			DiscoveryPhase:  "test",
			AutoSource:      "api_test",
		},
	})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentBugCreatePreservesEnumConfigDatabaseErrors(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	databaseErr := errors.New("enum config unavailable")
	mock.ExpectQuery(`(?is)select .* from "public"\."enum_configs".*entity_type = \$1.*active = true`).
		WithArgs("bug", "severity", "bugType", "clientType", "discoveryMethod", "discoveryPhase", "autoSource").
		WillReturnError(databaseErr)

	err := logic.validateAgentBugCreateEnumValues(types.AgentBugCreateArguments{})
	if !errors.Is(err, databaseErr) || errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestListAgentEnumsReturnsActiveBugFieldsForExplicitKeys(t *testing.T) {
	logicSvc, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	expectAgentBugCreateEnumConfigs(mock)

	result, err := logicSvc.ListEnums(&types.AgentEnumListRequest{EntityType: "bug", Keys: agentBugEnumFieldKeys})
	if err != nil {
		t.Fatalf("ListEnums() error = %v", err)
	}
	if len(result.Fields) != 6 || result.Fields[0].FieldKey != "severity" || result.Fields[5].FieldKey != "autoSource" ||
		len(result.Fields[0].Items) != 1 || result.Fields[0].Items[0].ItemKey != "critical" ||
		result.Fields[0].Items[0].CnValue != "严重 P1" || result.Fields[0].Items[0].EnValue != "Critical" {
		t.Fatalf("result=%+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func expectAgentBugCreateEnumConfigs(mock sqlmock.Sqlmock) {
	rows := sqlmock.NewRows([]string{
		"entity_type", "field_key", "item_key", "cn_value", "en_value", "sort_order", "active", "is_default",
	}).
		// 末列 is_default 是 F13 加的兜底标记：每个 field_key 下最多一项为 true。
		AddRow("bug", "severity", "critical", "严重 P1", "Critical", 1, true, false).
		AddRow("bug", "bugType", "functional", "功能逻辑问题", "Functional", 0, true, true).
		AddRow("bug", "clientType", "fe", "FE", "FE", 3, true, true).
		AddRow("bug", "clientType", "api", "API", "API", 8, true, false).
		AddRow("bug", "discoveryMethod", "qc_test", "QC测试", "QC Test", 0, true, true).
		AddRow("bug", "discoveryPhase", "test", "测试", "Test", 2, true, true).
		AddRow("bug", "autoSource", "api_test", "接口自动化创建", "API Test Auto", 3, true, false)
	mock.ExpectQuery(`(?is)select .* from "public"\."enum_configs".*entity_type = \$1.*active = true`).
		WithArgs("bug", "severity", "bugType", "clientType", "discoveryMethod", "discoveryPhase", "autoSource").
		WillReturnRows(rows)
}

func TestSearchBugsAllowsVisibleFiltersWithoutRequirementOrProject(t *testing.T) {
	tests := []struct {
		name    string
		request types.AgentBugSearchRequest
	}{
		{name: "current visible scope", request: types.AgentBugSearchRequest{}},
		{name: "assignee scope", request: types.AgentBugSearchRequest{AssigneeID: "user-1"}},
		{name: "closed status", request: types.AgentBugSearchRequest{Statuses: []string{types.BugStatusClosed}}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
			defer closeDB()
			databaseErr := errors.New("stop after search validation")
			mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."bugs"`).
				WillReturnError(databaseErr)

			_, err := logic.SearchBugs(&test.request)
			if !errors.Is(err, databaseErr) {
				t.Fatalf("expected query to reach visible Bug data scope, got %v", err)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSearchBugsUsesDirectBatchPath(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 8, 3, 10, 0, 0, 0, time.UTC)
	bugColumns := []string{
		"id", "bug_no", "bug_seq", "title", "description", "severity", "bug_type", "client_type",
		"discovery_method", "discovery_phase", "reproducible", "auto_source", "expected_result", "actual_result",
		"status", "resolution", "requirement_id", "project_id", "space_id", "primary_business_id", "watchers", "discoverer_id",
		"assignee_user_id", "created_by", "updated_by", "resolved_at", "closed_at", "created_at", "updated_at", "deleted_at", "iteration_id", "note", "retrospective",
	}
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."bugs" b`).
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`(?is)select b\..* from "public"\."bugs" b .*order by b\.updated_at desc limit 2147483647 offset 0`).
		WillReturnRows(sqlmock.NewRows(bugColumns).AddRow(
			"bug-1", "BUG-1", int64(1), "Bug title", "Description", types.BugSeverityCritical, "functional", "web",
			"manual", "uat", "always", "manual", "expected", "actual", types.BugStatusHandling,
			nil, "req-1", "project-1", nil, "business-1", nil, "discoverer-1", nil, "actor-1", "actor-1", nil, nil, now, now, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`(?is)select bwi\.bug_id, bwi\.work_item_id from "public"\."bug_work_items" bwi.*join "public"\."work_items" wi on wi\.id = bwi\.work_item_id.*where bwi\.bug_id in \(\$1\).*wi\.deleted_at IS NULL`).
		WithArgs("bug-1").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "work_item_id"}).AddRow("bug-1", "work-1"))
	mock.ExpectQuery(`(?is)select .* from "public"\."work_items" where id in \(\$1\) and deleted_at is null`).
		WithArgs("work-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_id", "requirement_node_id", "source_work_item_id", "work_item_type", "title", "description", "assignee_user_id", "status", "release_tag",
			"planned_start_at", "planned_end_at", "estimate_days", "started_at", "completed_at", "extra",
			"created_at", "updated_at", "created_by", "updated_by", "deleted_at", "task_kind", "task_sub_type", "review_result", "source_task_rule_key",
		}).AddRow(
			"work-1", "req-1", "node-1", nil, "task", "Handle bug", "", "user-1", "doing", nil,
			nil, nil, nil, nil, nil, `{}`, now, now, "actor-1", "actor-1", nil, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`(?is)select .* from "public"\."requirements" where id in \(\$1\) and deleted_at is null`).
		WithArgs("req-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "requirement_no", "project_id", "pm_user_id", "proposer_user_id", "title", "description", "priority",
			"status", "current_phase_code", "current_visible_node_id", "expected_release_at", "released_date", "released_at",
			"fe_expected_release_date", "app_expected_release_date", "server_expected_release_date",
			"started_at", "completed_at", "terminated_at", "created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra",
			"template_id", "template_name_snapshot", "template_version_snapshot", "business_id", "lead_business_id", "is_urgent", "requires_translation", "requirement_type",
			"source_type", "proposed_at", "parent_requirement_id", "terminate_reason", "iteration_id", "summary",
			"info_review_client_types", "info_review_complexity", "info_review_requirement_type", "info_review_sites",
		}).AddRow(
			"req-1", "REQ-1", "project-1", nil, nil, "Requirement title", "Requirement description", "P1",
			"ACTIVE", "design", nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, now, now, "actor-1", "actor-1", nil, `{}`,
			nil, nil, nil, nil, nil, false, false, "feature", "manual", nil, nil, nil, nil, nil,
			nil, nil, nil, nil,
		))
	mock.ExpectQuery(`(?is)select .* from "public"\."projects" where id in \(\$1\) and deleted_at is null`).
		WithArgs("project-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "project_key", "owner_user_id", "name", "description", "status", "start_date", "end_date", "meta",
			"created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra",
		}).AddRow(
			"project-1", "AICP", nil, "Codrive 项目", nil, "DOING", nil, nil, `{}`,
			now, now, "actor-1", "actor-1", nil, `{}`,
		))
	mock.ExpectQuery(`(?is)select .* from "public"\."users" where id in \(\$1\) and deleted_at is null`).
		WithArgs("user-1").
		WillReturnRows(sqlmock.NewRows([]string{
			"id", "user_key", "username", "avatar_url", "department", "status", "last_login_at", "created_at", "updated_at", "created_by", "updated_by", "deleted_at", "extra",
		}).AddRow(
			"user-1", "user-1", "张三", "https://avatar.example/u1.png", "研发", "ACTIVE", nil, now, now, "actor-1", "actor-1", nil, `{}`,
		))
	mock.ExpectQuery(`(?is)SELECT id, name FROM "business" WHERE id IN \(\$1\) AND deleted_at IS NULL`).
		WithArgs("business-1").
		WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("business-1", "平台业务线"))

	result, err := logic.SearchBugs(&types.AgentBugSearchRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || result.OpenCount != 1 || len(result.Items) != 1 {
		t.Fatalf("result=%+v", result)
	}
	item := result.Items[0]
	if item.ID != "bug-1" || item.RequirementNo != "REQ-1" || item.RequirementTitle != "Requirement title" || item.ProjectName != "Codrive 项目" || item.PrimaryBusiness != "平台业务线" {
		t.Fatalf("item=%+v", item)
	}
	if len(item.Assignees) != 1 || item.Assignees[0].UserId != "user-1" || item.Assignees[0].UserName != "张三" || item.Assignees[0].AvatarURL != "https://avatar.example/u1.png" {
		t.Fatalf("assignees=%+v", item.Assignees)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugLogicListKeepsCurrentUserVisibilityWhenBusinessScopeIsEmpty(t *testing.T) {
	agentLogic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 8, 3, 10, 0, 0, 0, time.UTC)
	agentLogic.ctx = context.WithValue(context.Background(), ctxkey.UserIDKey, "actor-1")
	agentLogic.ctx = context.WithValue(agentLogic.ctx, ctxkey.PermissionDataKey, map[string]interface{}{
		"authorized_business_ids": []string{},
	})

	bugColumns := []string{
		"id", "bug_no", "bug_seq", "title", "description", "severity", "bug_type", "client_type",
		"discovery_method", "discovery_phase", "reproducible", "auto_source", "expected_result", "actual_result",
		"status", "resolution", "requirement_id", "project_id", "space_id", "primary_business_id", "watchers", "discoverer_id",
		"assignee_user_id", "created_by", "updated_by", "resolved_at", "closed_at", "created_at", "updated_at", "deleted_at", "iteration_id", "note", "retrospective",
	}
	mock.ExpectQuery(`(?is)select count\(\*\) from "public"\."bugs" b where .*b\.deleted_at is null.*b\.assignee_user_id = \$1.*bug_work_items bw JOIN work_items wi.*b\.discoverer_id = \$3.*b\.created_by = \$4.*b\.watchers @> to_jsonb\(\$5::text\)`).
		WithArgs("actor-1", "actor-1", "actor-1", "actor-1", "actor-1").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
	mock.ExpectQuery(`(?is)select b\..* from "public"\."bugs" b where .*b\.deleted_at is null.*b\.assignee_user_id = \$1.*bug_work_items bw JOIN work_items wi.*b\.discoverer_id = \$3.*b\.created_by = \$4.*b\.watchers @> to_jsonb\(\$5::text\).*order by b\.updated_at desc limit 20 offset 0`).
		WithArgs("actor-1", "actor-1", "actor-1", "actor-1", "actor-1").
		WillReturnRows(sqlmock.NewRows(bugColumns).AddRow(
			"bug-1", "BUG-1", int64(1), "Visible bug", "Description", types.BugSeverityCritical, "functional", "web",
			"manual", "uat", "always", "manual", "expected", "actual", types.BugStatusHandling,
			nil, nil, nil, nil, "", nil, nil, nil, "actor-1", "actor-1", nil, nil, now, now, nil, nil, nil, nil,
		))
	mock.ExpectQuery(`(?is)select bwi\.bug_id, bwi\.work_item_id from "public"\."bug_work_items" bwi.*where bwi\.bug_id in \(\$1\).*wi\.deleted_at IS NULL`).
		WithArgs("bug-1").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "work_item_id"}))
	mock.ExpectQuery(`(?is)select bug_id, business_id from "public"\."bug_business" where bug_id in \(\$1\) order by bug_id`).
		WithArgs("bug-1").
		WillReturnRows(sqlmock.NewRows([]string{"bug_id", "business_id"}))

	bugLogic := NewBugLogic(agentLogic.ctx, agentLogic.svcCtx)
	result, err := bugLogic.List(&types.BugsQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Total != 1 || len(result.List) != 1 || result.List[0].Id != "bug-1" {
		t.Fatalf("result=%+v", result)
	}
	if result.Page != 1 || result.PageSize != 20 || result.HasMore {
		t.Fatalf("unexpected pagination contract: %+v", result)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentBugAssigneeValidationAllowsNonProjectMember(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	const userID = "00000000-0000-4000-8000-000000000061"
	mock.ExpectQuery(`(?is)select "?id"? from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs(userID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(userID))

	err := validateAgentAssignableUsers(logic.ctx, logic.svcCtx, []string{userID})
	if err != nil {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentBugAssigneeValidationPreservesDatabaseErrors(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	const userID = "00000000-0000-4000-8000-000000000062"
	databaseErr := errors.New("database unavailable")
	mock.ExpectQuery(`(?is)select "?id"? from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs(userID).WillReturnError(databaseErr)

	err := validateAgentAssignableUsers(logic.ctx, logic.svcCtx, []string{userID})
	if !errors.Is(err, databaseErr) {
		t.Fatalf("err=%v", err)
	}
	if errors.Is(err, ErrAgentValidation) {
		t.Fatalf("database error was misclassified as validation: %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentBugAssigneeValidationCanonicalizesUUIDs(t *testing.T) {
	logic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	const canonicalID = "aaaaaaaa-0000-4000-8000-000000000063"
	const uppercaseID = "AAAAAAAA-0000-4000-8000-000000000063"
	mock.ExpectQuery(`(?is)select "?id"? from "users".*id in \(\$1\).*order by id asc.*for share`).
		WithArgs(canonicalID).
		WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(canonicalID))
	if err := validateAgentAssignableUsers(logic.ctx, logic.svcCtx, []string{uppercaseID}); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestApplyAgentBugAssigneeChange(t *testing.T) {
	tests := []struct {
		name    string
		current []string
		change  types.AgentBugAssigneeChange
		want    []string
	}{
		{name: "add", current: []string{"a", "b"}, change: types.AgentBugAssigneeChange{Operation: "add", UserIDs: []string{"b", "c"}}, want: []string{"a", "b", "c"}},
		{name: "remove", current: []string{"a", "b", "c"}, change: types.AgentBugAssigneeChange{Operation: "remove", UserIDs: []string{"b"}}, want: []string{"a", "c"}},
		{name: "replace multiple", current: []string{"a", "b", "x"}, change: types.AgentBugAssigneeChange{Operation: "replace", RemoveUserIDs: []string{"a", "b"}, AddUserIDs: []string{"c", "d", "e"}}, want: []string{"c", "d", "e", "x"}},
		{name: "replace all", current: []string{"a", "b"}, change: types.AgentBugAssigneeChange{Operation: "replace_all", UserIDs: []string{"c", "d"}}, want: []string{"c", "d"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := applyAgentBugAssigneeChange(test.current, &test.change)
			if err != nil || strings.Join(got, ",") != strings.Join(test.want, ",") {
				t.Fatalf("got=%v want=%v err=%v", got, test.want, err)
			}
		})
	}
}

func TestApplyAgentBugAssigneeChangeRejectsEmptyResult(t *testing.T) {
	_, err := applyAgentBugAssigneeChange([]string{"a"}, &types.AgentBugAssigneeChange{
		Operation: "remove",
		UserIDs:   []string{"a"},
	})
	if !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "at least one assignee") {
		t.Fatalf("err=%v", err)
	}
}

func TestAgentBugStatusUpdatePropagatesWorkItemRelationErrors(t *testing.T) {
	agentLogic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	now := time.Date(2026, 7, 20, 10, 0, 0, 0, time.UTC)
	columns := []string{
		"id", "bug_no", "bug_seq", "title", "description", "severity", "bug_type", "client_type",
		"discovery_method", "discovery_phase", "reproducible", "auto_source", "expected_result", "actual_result",
		"status", "resolution", "requirement_id", "project_id", "space_id", "primary_business_id", "watchers", "discoverer_id",
		"assignee_user_id", "created_by", "updated_by", "resolved_at", "closed_at", "created_at", "updated_at", "deleted_at", "iteration_id", "note", "retrospective",
	}
	mock.ExpectQuery(`(?is)select .* from "public"\."bugs" where id = \$1 limit 1`).WithArgs("bug-1").
		WillReturnRows(sqlmock.NewRows(columns).AddRow(
			"bug-1", "BUG-1", int64(1), "Bug", "Description", "major", "functional", "web",
			"manual", "uat", "always", "manual", "expected", "actual", types.BugStatusNew,
			nil, "req-1", "project-1", nil, "business-1", nil, "user-1", nil, "user-1", "user-1", nil, nil, now, now, nil, nil, nil, nil,
		))
	mock.ExpectExec(`(?is)update "public"\."bugs" set .* where id = \$1`).WillReturnResult(sqlmock.NewResult(0, 1))
	databaseErr := errors.New("bug work item relation unavailable")
	mock.ExpectQuery(`(?is)select bwi\.work_item_id from "public"\."bug_work_items" bwi.*where bwi\.bug_id = \$1`).
		WithArgs("bug-1").WillReturnError(databaseErr)

	bugLogic := NewBugLogic(agentLogic.ctx, agentLogic.svcCtx)
	bugLogic.strictRelatedWrites = true
	_, err := bugLogic.UpdateStatus("bug-1", &types.UpdateBugStatusReq{Status: types.BugStatusHandling})
	if !errors.Is(err, databaseErr) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentBugListItemPropagatesRelatedReadErrors(t *testing.T) {
	agentLogic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	databaseErr := errors.New("work item read unavailable")
	mock.ExpectQuery(`(?is)select .* from "public"\."work_items" where id = \$1 limit 1`).
		WithArgs("work-1").WillReturnError(databaseErr)

	bugLogic := NewBugLogic(agentLogic.ctx, agentLogic.svcCtx)
	bugLogic.strictRelatedReads = true
	_, err := bugLogic.toBugListItemStrict(&model.Bugs{
		Id: "bug-1", BugNo: "BUG-1", Title: "Bug", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}, []string{"work-1"}, nil)
	if !errors.Is(err, databaseErr) {
		t.Fatalf("err=%v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestAgentBugListItemIgnoresMissingOptionalRelations(t *testing.T) {
	agentLogic, mock, closeDB := newAgentNodeSQLTestLogic(t)
	defer closeDB()
	for range 2 {
		mock.ExpectQuery(`(?is)select .* from "public"\."work_items" where id = \$1 limit 1`).
			WithArgs("work-1").WillReturnError(model.ErrNotFound)
	}

	bugLogic := NewBugLogic(agentLogic.ctx, agentLogic.svcCtx)
	bugLogic.strictRelatedReads = true
	item, err := bugLogic.toBugListItemStrict(&model.Bugs{
		Id: "bug-1", BugNo: "BUG-1", Title: "Bug", CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}, []string{"work-1"}, nil)
	if err != nil || item.Id != "bug-1" {
		t.Fatalf("item=%+v err=%v", item, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeAgentBugFilter(t *testing.T) {
	got, err := normalizeAgentBugFilter([]string{"critical", "blocker", "critical"}, agentBugSeverities, "severity")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "blocker" || got[1] != "critical" {
		t.Fatalf("got=%v", got)
	}
	if _, err := normalizeAgentBugFilter([]string{"fatal"}, agentBugSeverities, "severity"); err == nil {
		t.Fatal("expected unsupported severity")
	}
}

func TestDecodeAgentBugUpdateRequiresResolutionOnlyForTerminalFixStates(t *testing.T) {
	if _, err := decodeAgentBugUpdateArguments(json.RawMessage(`{"bug_id":"bug-1","patch":{"status":"in_progress"}}`)); !errors.Is(err, ErrAgentValidation) || !strings.Contains(err.Error(), "handling, resolved, closed, reopened, suspended") {
		t.Fatalf("unsupported status err=%v", err)
	}
	if _, err := decodeAgentBugUpdateArguments(json.RawMessage(`{"bug_id":"bug-1","patch":{"status":"resolved"}}`)); err == nil {
		t.Fatal("resolved bug must include resolution")
	}
	if _, err := decodeAgentBugUpdateArguments(json.RawMessage(`{"bug_id":"bug-1","patch":{"status":"handling","resolution":{"reason":"fixed"}}}`)); err == nil {
		t.Fatal("non-terminal bug status must not include resolution")
	}
	if _, err := decodeAgentBugUpdateArguments(json.RawMessage(`{"bug_id":"bug-1","patch":{"status":"closed"}}`)); err != nil {
		t.Fatalf("closed bug follows the public API and may omit resolution: %v", err)
	}
	got, err := decodeAgentBugUpdateArguments(json.RawMessage(`{"bug_id":"bug-1","patch":{"status":"closed","resolution":{"reason":"verified"}}}`))
	if err != nil || got.Patch.Resolution == nil || got.Patch.Resolution.Reason != "verified" {
		t.Fatalf("arguments=%+v err=%v", got, err)
	}
}

func TestDecodeAgentBugUpdateAcceptsAssigneeOperationsWithoutStatus(t *testing.T) {
	const userA = "00000000-0000-4000-8000-000000000071"
	const userB = "00000000-0000-4000-8000-000000000072"
	tests := []string{
		`{"bug_id":"bug-1","patch":{"assignee_change":{"operation":"add","user_ids":["` + userA + `"]}}}`,
		`{"bug_id":"bug-1","patch":{"assignee_change":{"operation":"remove","user_ids":["` + userA + `"]}}}`,
		`{"bug_id":"bug-1","patch":{"assignee_change":{"operation":"replace","remove_user_ids":["` + userA + `"],"add_user_ids":["` + userB + `"]}}}`,
		`{"bug_id":"bug-1","patch":{"assignee_change":{"operation":"replace_all","user_ids":["` + userB + `"]}}}`,
	}
	for _, raw := range tests {
		if _, err := decodeAgentBugUpdateArguments(json.RawMessage(raw)); err != nil {
			t.Fatalf("decode %s: %v", raw, err)
		}
	}
}

func TestDecodeAgentBugUpdateAcceptsOrdinaryMetadataAndWatcherFields(t *testing.T) {
	const watcherID = "00000000-0000-4000-8000-000000000091"
	arguments, err := decodeAgentBugUpdateArguments(json.RawMessage(`{
		"bug_id":"bug-1",
		"patch":{
			"title":" 你好bug ",
			"description":"<p>新描述</p>",
			"severity":"CRITICAL",
			"bug_type":"functional",
			"client_types":["fe","api"],
			"discovery_method":"qc_test",
			"discovery_phase":"test",
			"reproducible":"CONSISTENT",
			"auto_source":"api_test",
			"expected_result":"期望成功",
			"actual_result":"实际失败",
			"requirement_id":"",
			"primary_business_id":"business-1",
			"collaboration_business_ids":[],
			"watcher_change":{"operation":"add","user_ids":["` + watcherID + `"]}
		}
	}`))
	if err != nil {
		t.Fatalf("decode ordinary Bug patch: %v", err)
	}
	encoded, err := json.Marshal(arguments.Patch)
	if err != nil {
		t.Fatal(err)
	}
	var patch map[string]any
	if err := json.Unmarshal(encoded, &patch); err != nil {
		t.Fatal(err)
	}
	watcherChange, _ := patch["watcher_change"].(map[string]any)
	watcherIDs, _ := watcherChange["user_ids"].([]any)
	if patch["title"] != "你好bug" || patch["severity"] != "critical" ||
		patch["reproducible"] != "consistent" || patch["requirement_id"] != "" ||
		patch["collaboration_business_ids"] == nil || len(watcherIDs) != 1 {
		t.Fatalf("patch=%s", encoded)
	}
}

func TestAgentBugWatcherReplaceAllMayClearEveryWatcher(t *testing.T) {
	arguments, err := decodeAgentBugUpdateArguments(json.RawMessage(`{
		"bug_id":"bug-1",
		"patch":{"watcher_change":{"operation":"replace_all","user_ids":[]}}
	}`))
	if err != nil {
		t.Fatalf("decode watcher clear: %v", err)
	}
	watchers, err := applyAgentBugWatcherChange(
		[]string{"00000000-0000-4000-8000-000000000091"},
		arguments.Patch.WatcherChange,
	)
	if err != nil {
		t.Fatalf("apply watcher clear: %v", err)
	}
	if len(watchers) != 0 {
		t.Fatalf("watchers=%v, want empty", watchers)
	}
}

func TestBuildAgentBugUpdateRequestCarriesOrdinaryFields(t *testing.T) {
	requirementID := ""
	collaborationBusinessIDs := []string{"business-2"}
	request := buildAgentBugUpdateRequest(types.AgentBugUpdatePatch{
		Title:                    "你好bug",
		Description:              "<p>新描述</p>",
		Severity:                 "critical",
		BugType:                  "functional",
		ClientTypes:              []string{"fe", "api"},
		DiscoveryMethod:          "qc_test",
		DiscoveryPhase:           "test",
		Reproducible:             "consistent",
		AutoSource:               "api_test",
		ExpectedResult:           "期望成功",
		ActualResult:             "实际失败",
		RequirementID:            &requirementID,
		PrimaryBusinessID:        "business-1",
		CollaborationBusinessIDs: &collaborationBusinessIDs,
	})

	if request.Title != "你好bug" || request.Description != "<p>新描述</p>" ||
		request.Severity != "critical" || request.BugType != "functional" ||
		len(request.ClientType) != 2 || request.DiscoveryMethod != "qc_test" ||
		request.DiscoveryPhase != "test" || request.Reproducible != "consistent" ||
		request.AutoSource != "api_test" || request.ExpectedResult != "期望成功" ||
		request.ActualResult != "实际失败" || request.RequirementId == nil ||
		*request.RequirementId != "" || request.PrimaryBusinessId != "business-1" ||
		request.CollaborationBusinessIds == nil || len(*request.CollaborationBusinessIds) != 1 {
		t.Fatalf("request=%+v", request)
	}
}

func TestDecodeAgentBugUpdateRejectsInvalidAssigneeOperations(t *testing.T) {
	tests := []string{
		`{"bug_id":"bug-1","patch":{}}`,
		`{"bug_id":"bug-1","patch":{"assignee_change":{"operation":"add","user_ids":[]}}}`,
		`{"bug_id":"bug-1","patch":{"assignee_change":{"operation":"replace","remove_user_ids":[],"add_user_ids":[]}}}`,
		`{"bug_id":"bug-1","patch":{"assignee_change":{"operation":"replace_all","user_ids":["not-a-uuid"]}}}`,
	}
	for _, raw := range tests {
		if _, err := decodeAgentBugUpdateArguments(json.RawMessage(raw)); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("decode %s err=%v", raw, err)
		}
	}
}

func TestAgentGateLikeNode(t *testing.T) {
	phase := &model.RequirementPhases{PhaseCode: "ACCEPTANCE", PhaseName: "验收"}
	if !agentGateLikeNode(&model.RequirementNodes{NodeCode: "acceptance_1", Title: "需求验收", NodeType: "WORKFLOW_CARD"}, phase) {
		t.Fatal("acceptance node should be recognized as a gate")
	}
	if agentGateLikeNode(&model.RequirementNodes{NodeCode: "V3", Title: "代码实现", NodeType: "WORKFLOW_CARD"}, &model.RequirementPhases{PhaseCode: "IMPLEMENT"}) {
		t.Fatal("ordinary implementation node must not be recognized as a gate")
	}
}

func TestDecodeStageAdvanceAndGatePass(t *testing.T) {
	stage, err := decodeAgentStageAdvanceArguments(json.RawMessage(`{"requirement_id":"req-1","phase_code":"implement","node_id":"node-1"}`))
	if err != nil || stage.PhaseCode != "IMPLEMENT" {
		t.Fatalf("stage=%+v err=%v", stage, err)
	}
	if _, err := decodeAgentGatePassArguments(json.RawMessage(`{"requirement_id":"req-1","node_id":"node-1","decision":"reject"}`)); err == nil {
		t.Fatal("only pass decision should be accepted")
	}
}

func TestValidateAgentGateCurrentPhaseRejectsFutureGate(t *testing.T) {
	requirement := &model.Requirements{CurrentPhaseCode: "RESEARCH"}
	node := &model.RequirementNodes{Id: "gate-1", Title: "PD 验收"}
	phase := &model.RequirementPhases{PhaseCode: "IMPLEMENT"}

	err := validateAgentGateCurrentPhase(requirement, node, phase)
	if !errors.Is(err, ErrAgentBusinessRule) {
		t.Fatalf("validateAgentGateCurrentPhase() error = %v, want business rule blocker", err)
	}
	var blocked *AgentBusinessRuleBlockedError
	if !errors.As(err, &blocked) || len(blocked.Blockers) != 1 || blocked.Blockers[0].ID != node.Id {
		t.Fatalf("unexpected blockers: %#v", blocked)
	}
}

func TestValidateAgentGateCurrentPhaseAllowsCurrentGate(t *testing.T) {
	err := validateAgentGateCurrentPhase(
		&model.Requirements{CurrentPhaseCode: "IMPLEMENT"},
		&model.RequirementNodes{Id: "gate-1"},
		&model.RequirementPhases{PhaseCode: "implement"},
	)
	if err != nil {
		t.Fatalf("validateAgentGateCurrentPhase() error = %v", err)
	}
}

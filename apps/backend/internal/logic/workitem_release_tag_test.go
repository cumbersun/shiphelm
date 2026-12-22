package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/templaterules"
	"gateai_aicp/apps/backend/internal/types"
)

func testReleaseTagConfig() *config.Config {
	return &config.Config{
		ReleaseTag: config.ReleaseTagConf{
			RoleKeyMapping: config.ReleaseTagRoleKeyMappingConf{
				FE:     []string{"FE"},
				APP:    []string{"APP", "ANDROID", "IOS", "FLUTTER"},
				SERVER: []string{"ADMIN", "BE", "WBE", "DEV"},
			},
		},
	}
}

func TestIsReleaseNodeTitle(t *testing.T) {
	tests := []struct {
		title string
		want  bool
	}{
		{title: "需求发布", want: true},
		{title: " 需求发布 ", want: true},
		{title: "需求开发", want: false},
		{title: "", want: false},
		{title: "   ", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			if got := isReleaseNodeTitle(tt.title); got != tt.want {
				t.Fatalf("isReleaseNodeTitle(%q) = %v, want %v", tt.title, got, tt.want)
			}
		})
	}
}

func TestResolveWorkItemReleaseTag(t *testing.T) {
	cfg := testReleaseTagConfig()
	tests := []struct {
		name      string
		nodeTitle string
		roleKey   string
		cfg       *config.Config
		wantTag   string
		wantValid bool
	}{
		{name: "release node fe", nodeTitle: "需求发布", roleKey: "FE", cfg: cfg, wantTag: "FE", wantValid: true},
		{name: "release node app", nodeTitle: "需求发布", roleKey: "ANDROID", cfg: cfg, wantTag: "APP", wantValid: true},
		{name: "release node server", nodeTitle: "需求发布", roleKey: "WBE", cfg: cfg, wantTag: "SERVER", wantValid: true},
		{name: "release node ignore case", nodeTitle: " 需求发布 ", roleKey: "  fe ", cfg: cfg, wantTag: "FE", wantValid: true},
		{name: "release node non-release role", nodeTitle: "需求发布", roleKey: "PM", cfg: cfg, wantTag: "", wantValid: false},
		{name: "non-release node", nodeTitle: "需求开发", roleKey: "FE", cfg: cfg, wantTag: "", wantValid: false},
		{name: "nil config", nodeTitle: "需求发布", roleKey: "FE", cfg: nil, wantTag: "", wantValid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveWorkItemReleaseTag(tt.nodeTitle, tt.roleKey, tt.cfg)
			if got.Valid != tt.wantValid {
				t.Fatalf("valid = %v, want %v (tag=%q)", got.Valid, tt.wantValid, got.String)
			}
			if got.String != tt.wantTag {
				t.Fatalf("tag = %q, want %q", got.String, tt.wantTag)
			}
		})
	}
}

type stubUserRolesModel struct {
	rows []model.UserActiveRoleRow
	err  error
}

func (s stubUserRolesModel) Insert(context.Context, *model.UserRoles) (sql.Result, error) {
	return nil, nil
}

func (s stubUserRolesModel) FindActiveRoleIDsByUserID(context.Context, string) ([]string, error) {
	return nil, s.err
}

func (s stubUserRolesModel) FindActiveRoleListByUserID(context.Context, string) ([]model.UserActiveRoleRow, error) {
	return s.rows, s.err
}

func (s stubUserRolesModel) ReplaceActiveRoleByUserID(context.Context, string, string) error {
	return nil
}

func TestResolveWorkItemReleaseTagForAssigneeUsesUserRolesNotMemberSlot(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: *testReleaseTagConfig()}
	svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{
		{RoleKey: "PD"},
		{RoleKey: "FE"},
	}}

	got := resolveWorkItemReleaseTagForAssignee(context.Background(), svcCtx, "需求发布", "user-fe")
	if !got.Valid || got.String != "FE" {
		t.Fatalf("DEV 成员槽位下应按 user_roles 推荐 FE，got %+v", got)
	}
}

func TestResolveWorkItemReleaseTagForAssigneePrefersFEOverServer(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: *testReleaseTagConfig()}
	svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{
		{RoleKey: "Admin"},
		{RoleKey: "FE"},
	}}

	got := resolveWorkItemReleaseTagForAssignee(context.Background(), svcCtx, "需求发布", "black")
	if !got.Valid || got.String != "FE" {
		t.Fatalf("Admin+FE 应按优先级推荐 FE，got %+v", got)
	}
}

func TestResolveWorkItemReleaseTagForAssigneeIgnoresNonReleaseRole(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: *testReleaseTagConfig()}
	svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{
		{RoleKey: "PMO"},
		{RoleKey: "BE"},
	}}

	got := resolveWorkItemReleaseTagForAssignee(context.Background(), svcCtx, "需求发布", "hankin")
	if !got.Valid || got.String != "SERVER" {
		t.Fatalf("PMO+BE 应按优先级推荐 SERVER，got %+v", got)
	}
}

func TestResolveWorkItemReleaseTagForAssigneeLeavesNullWhenUserHasNoMappedRole(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: *testReleaseTagConfig()}
	svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{
		{RoleKey: "PD"},
		{RoleKey: "QC"},
	}}

	got := resolveWorkItemReleaseTagForAssignee(context.Background(), svcCtx, "需求发布", "user-pd")
	if got.Valid {
		t.Fatalf("非发布角色应保持空 tag，got %+v", got)
	}
}

func TestApplyWorkItemReleaseTagOnCreateRecommendsFromAssignee(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: *testReleaseTagConfig()}
	svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{{RoleKey: "FE"}}}
	wi := &model.WorkItems{}
	err := applyWorkItemReleaseTagOnCreate(context.Background(), svcCtx, wi, "需求发布", &types.CreateWorkItemRequest{
		AssigneeUserId: "user-fe",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !wi.ReleaseTag.Valid || wi.ReleaseTag.String != "FE" {
		t.Fatalf("未指定 tag 时应按人员推荐 FE，got %+v", wi.ReleaseTag)
	}
}

func TestApplyWorkItemReleaseTagOnCreateKeepsExplicitTag(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: *testReleaseTagConfig()}
	svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{{RoleKey: "FE"}}}
	wi := &model.WorkItems{}
	err := applyWorkItemReleaseTagOnCreate(context.Background(), svcCtx, wi, "需求发布", &types.CreateWorkItemRequest{
		AssigneeUserId: "user-fe",
		ReleaseTag:     types.NullableString{Set: true, Value: "SERVER"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !wi.ReleaseTag.Valid || wi.ReleaseTag.String != "SERVER" {
		t.Fatalf("显式 tag 不应被人员角色覆盖，got %+v", wi.ReleaseTag)
	}
}

func TestApplyWorkItemReleaseTagOnCreateSkipsNonReleaseNode(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: *testReleaseTagConfig()}
	svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{{RoleKey: "FE"}}}
	wi := &model.WorkItems{}
	err := applyWorkItemReleaseTagOnCreate(context.Background(), svcCtx, wi, "需求开发", &types.CreateWorkItemRequest{
		AssigneeUserId: "user-fe",
	})
	if err != nil {
		t.Fatal(err)
	}
	if wi.ReleaseTag.Valid {
		t.Fatalf("非发布节点不应写 tag，got %+v", wi.ReleaseTag)
	}
}

func TestRefreshWorkItemReleaseTagFromAssigneeRecalculatesOnPersonChange(t *testing.T) {
	svcCtx := &svc.ServiceContext{Config: *testReleaseTagConfig()}
	svcCtx.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{{RoleKey: "BE"}}}
	wi := &model.WorkItems{ReleaseTag: sql.NullString{String: "FE", Valid: true}}

	refreshWorkItemReleaseTagFromAssignee(context.Background(), svcCtx, wi, "需求发布", "user-be")
	if !wi.ReleaseTag.Valid || wi.ReleaseTag.String != "SERVER" {
		t.Fatalf("调整人员后应按新角色重算为 SERVER，got %+v", wi.ReleaseTag)
	}

	keep := &model.WorkItems{ReleaseTag: sql.NullString{String: "FE", Valid: true}}
	refreshWorkItemReleaseTagFromAssignee(context.Background(), svcCtx, keep, "需求开发", "user-be")
	if !keep.ReleaseTag.Valid || keep.ReleaseTag.String != "FE" {
		t.Fatalf("非发布节点调整人员不应改 tag，got %+v", keep.ReleaseTag)
	}
}

func TestRefreshWorkItemReleaseTagFromAssigneeSkipsWhenExplicitTagPatched(t *testing.T) {
	req := &types.PatchWorkItemRequest{
		ReleaseTag: types.NullableString{Set: true, Value: "APP"},
	}
	if shouldRefreshReleaseTagFromAssignee(req, "user-be") {
		t.Fatal("同时指定 release_tag 时不应按人员重算")
	}
	assignee := "user-be"
	if !shouldRefreshReleaseTagFromAssignee(&types.PatchWorkItemRequest{AssigneeUserId: &assignee}, assignee) {
		t.Fatal("只改经办人时应按人员重算")
	}
}

func TestApplyWorkItemReleaseTagPatch(t *testing.T) {
	wi := &model.WorkItems{ReleaseTag: sql.NullString{String: "FE", Valid: true}}

	if err := applyWorkItemReleaseTagPatch(wi, &types.PatchWorkItemRequest{}); err != nil {
		t.Fatal(err)
	}
	if !wi.ReleaseTag.Valid || wi.ReleaseTag.String != "FE" {
		t.Fatalf("unset patch should keep existing tag, got %+v", wi.ReleaseTag)
	}

	if err := applyWorkItemReleaseTagPatch(wi, &types.PatchWorkItemRequest{
		ReleaseTag: types.NullableString{Set: true, Value: " app "},
	}); err != nil {
		t.Fatal(err)
	}
	if !wi.ReleaseTag.Valid || wi.ReleaseTag.String != "APP" {
		t.Fatalf("got %+v, want APP", wi.ReleaseTag)
	}

	if err := applyWorkItemReleaseTagPatch(wi, &types.PatchWorkItemRequest{
		ReleaseTag: types.NullableString{Set: true, Null: true},
	}); err != nil {
		t.Fatal(err)
	}
	if wi.ReleaseTag.Valid {
		t.Fatalf("explicit null should clear tag, got %+v", wi.ReleaseTag)
	}

	err := applyWorkItemReleaseTagPatch(wi, &types.PatchWorkItemRequest{
		ReleaseTag: types.NullableString{Set: true, Value: "WEB"},
	})
	if err == nil {
		t.Fatal("invalid tag should fail")
	}
}

func TestPatchWorkItemRequestReleaseTagJSON(t *testing.T) {
	var setReq types.PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"release_tag":"server"}`), &setReq); err != nil {
		t.Fatal(err)
	}
	if !setReq.ReleaseTag.Set || setReq.ReleaseTag.Null || setReq.ReleaseTag.Value != "server" {
		t.Fatalf("set request = %+v", setReq.ReleaseTag)
	}

	var clearReq types.PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"release_tag":null}`), &clearReq); err != nil {
		t.Fatal(err)
	}
	if !clearReq.ReleaseTag.Set || !clearReq.ReleaseTag.Null {
		t.Fatalf("null request = %+v", clearReq.ReleaseTag)
	}

	var omitted types.PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"status":"pending"}`), &omitted); err != nil {
		t.Fatal(err)
	}
	if omitted.ReleaseTag.Set {
		t.Fatalf("omitted field should not be set, got %+v", omitted.ReleaseTag)
	}
}

func TestAutoCreateWorkItemsRecommendsReleaseTagFromNodeTitle(t *testing.T) {
	roleID := "11111111-1111-4111-8111-111111111111"
	userID := "user-fe"
	raw, err := json.Marshal([]templaterules.Rule{{
		RuleKey: "release", Title: "发布", RoleID: roleID, TaskKind: "operation", TaskSubType: "release",
	}})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		nodeTitle string
		wantTag   string
		wantValid bool
	}{
		{name: "release node uses node title even if rule title is 发布", nodeTitle: "生产发布", wantTag: "FE", wantValid: true},
		{name: "non-release node does not recommend from rule title", nodeTitle: "需求开发", wantTag: "", wantValid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			node := &model.RequirementNodes{
				Id:               "node-release",
				RoleId:           roleID,
				NodeCode:         "acceptance_1",
				Title:            tt.nodeTitle,
				DefaultTaskRules: sql.NullString{String: string(raw), Valid: true},
			}
			items := &ruleItemsFake{rows: map[string]*model.WorkItems{}}
			sc := &svc.ServiceContext{Config: *testReleaseTagConfig()}
			sc.RequirementNodesModel = ruleNodesFake{nodes: []*model.RequirementNodes{node}}
			sc.RolesModel = ruleRolesFake{}
			sc.WorkItemsModel = items
			sc.UserRolesModel = stubUserRolesModel{rows: []model.UserActiveRoleRow{{RoleKey: "FE"}}}

			made, err := NewLifecycleAPILogic(context.Background(), sc).autoCreateWorkItems("req", []types.CreateLifecycleProjectMemberRoleGroup{{
				RoleKey: "DEV",
				Users:   []string{userID},
			}})
			if err != nil {
				t.Fatalf("autoCreateWorkItems: %v", err)
			}
			if len(made) != 1 {
				t.Fatalf("created %d work items, want 1", len(made))
			}
			if made[0].Title != "发布" {
				t.Fatalf("work item title = %q, want 发布", made[0].Title)
			}
			if made[0].ReleaseTag.Valid != tt.wantValid || made[0].ReleaseTag.String != tt.wantTag {
				t.Fatalf("release_tag = %+v, want valid=%v tag=%q", made[0].ReleaseTag, tt.wantValid, tt.wantTag)
			}
		})
	}
}

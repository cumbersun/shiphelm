package logic

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/types"
)

func TestMapAgentRequirementContextTrimsInternalFields(t *testing.T) {
	input := &types.LifecycleRequirement{
		ID:               "req-1",
		RequirementNo:    "REQ-1",
		Title:            "Title",
		Description:      "Desc",
		Priority:         "P1",
		Status:           types.LifecycleRequirementStatusInProgress,
		CurrentPhaseCode: "DESIGN",
		TemplateID:       "secret-template-detail",
		ProjectID:        "project-1",
		ProjectName:      "Project",
		SpaceID:          "space-1",
		SpaceName:        "Space",
		BusinessID:       "business-1",
		BusinessName:     "Business",
		CreatorID:        "user-1",
		CreatorName:      "Creator",
		OwnerUserID:      "user-2",
		UpdatedAt:        100,
		Cards: map[string]types.LifecycleCardState{
			"D2": {NodeID: "node-d2", RequirementNodeID: "node-d2", Status: types.LifecycleCardStatusPending},
		},
		Phases: []types.LifecyclePhase{{
			ID: "phase-design", PhaseCode: "DESIGN", PhaseName: "Design", Status: "active",
			Cards: []types.LifecyclePhaseCard{{
				NodeID: "node-d2", RequirementNodeID: "node-d2", NodeCode: "D2", Title: "High fidelity", Status: types.LifecycleCardStatusActive,
			}},
		}},
		CardDefinitions: []types.LifecycleTemplateNodeDefinition{{
			PromptTemplate: "internal prompt",
		}},
	}

	got := mapAgentRequirementContext(input)
	if got.Requirement.ID != "req-1" || got.Requirement.Title != "Title" {
		t.Fatalf("got=%+v", got)
	}
	if got.Requirement.Project.ID != "project-1" || got.Requirement.Space.Name != "Space" {
		t.Fatalf("refs=%+v", got.Requirement)
	}
	if got.Requirement.CurrentPhaseCode != "DESIGN" || got.Requirement.UpdatedAt != "1970-01-01T00:01:40Z" {
		t.Fatalf("requirement contract=%+v", got.Requirement)
	}
	if len(got.Phases) != 1 || got.Phases[0].ID != "phase-design" || len(got.Phases[0].Cards) != 1 {
		t.Fatalf("phases=%+v", got.Phases)
	}
	if card := got.Phases[0].Cards[0]; card.ID != "node-d2" || card.Status != "pending" {
		t.Fatalf("card=%+v, want persisted node id and status", card)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range [][]byte{[]byte("templateId"), []byte("extra"), []byte("internal prompt")} {
		if bytes.Contains(raw, forbidden) {
			t.Fatalf("leaked internal field %q: %s", forbidden, raw)
		}
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"members", "phases", "nodes", "work_items", "blockers", "recent_changes"} {
		items, ok := payload[section].([]any)
		if !ok || items == nil {
			t.Fatalf("section %q must be a stable non-null array: %s", section, raw)
		}
	}
}

func TestAgentRequirementURLUsesFrontendRequirementRoute(t *testing.T) {
	if got := agentRequirementURL(" req-1 ", ""); got != "/project-space/requirements/req-1" {
		t.Fatalf("url=%q", got)
	}
	if got := agentRequirementURL("req-1", " space-1 "); got != "/project-space/requirements/req-1?spaceId=space-1" {
		t.Fatalf("url with spaceId=%q", got)
	}
}

func TestValidateAgentWriteRequestRejectsInvalidActionID(t *testing.T) {
	priority := "P1"
	arguments, err := json.Marshal(map[string]any{
		"requirement_id": "req-1",
		"patch":          types.AgentRequirementPatch{Priority: &priority},
	})
	if err != nil {
		t.Fatal(err)
	}
	req := &types.AgentWriteRequest{
		Arguments: arguments,
		MCPContext: types.AgentMCPContext{
			ActionID:    "not-queryable",
			MCPTool:     "codrive.requirement.update",
			SourceApp:   "agent-mcp",
			MCPClientID: "agent-orchestrator",
			RequestID:   "request-1",
		},
	}
	if err := validateAgentWriteRequest(req, "codrive.requirement.update"); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
}

func TestValidateAgentMCPContextAllowsOmittedClientID(t *testing.T) {
	context := types.AgentMCPContext{
		ActionID:  "act_1720000000000_00000000-0000-4000-8000-000000000001",
		SourceApp: "agent-mcp",
		RequestID: "request-1",
	}
	if err := validateAgentMCPContext(context, true); err != nil {
		t.Fatalf("optional client id rejected: %v", err)
	}

	context.RequestID = ""
	if err := validateAgentMCPContext(context, true); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("missing request id err=%v", err)
	}
}

func TestDecodeAgentRequirementCreateArgumentsRejectsSpoofedIdentity(t *testing.T) {
	for _, field := range []string{"created_by", "creator", "actor"} {
		raw, err := json.Marshal(map[string]any{
			"project_id":  "project-1",
			"template_id": "template-1",
			"title":       "Title",
			"description": "Description",
			"priority":    "P1",
			field:         "forged-user",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := decodeAgentRequirementCreateArguments(raw); !errors.Is(err, ErrAgentValidation) {
			t.Fatalf("field=%s err=%v", field, err)
		}
	}
}

func TestValidateAgentRequirementCreateArgumentsRequiresExactFields(t *testing.T) {
	valid := types.AgentRequirementCreateArguments{
		ProjectID:   "project-1",
		TemplateID:  "template-1",
		Title:       "Title",
		Description: "Description",
		Priority:    "P1",
		BusinessID:  "business-1",
		Members: []types.AgentRequirementMember{{
			RoleKey: "PM", MemberType: "PARTICIPANT", Users: []string{"user-1"},
		}, {
			RoleKey: "DEV", MemberType: "PARTICIPANT", Users: []string{},
		}},
	}
	if err := validateAgentRequirementCreateArguments(valid); err != nil {
		t.Fatalf("valid arguments rejected: %v", err)
	}

	invalidPriority := valid
	invalidPriority.Priority = "P4"
	if err := validateAgentRequirementCreateArguments(invalidPriority); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("priority err=%v", err)
	}

	invalidDate := valid
	invalidDate.ExpectedGoLive = "2026-02-30"
	if err := validateAgentRequirementCreateArguments(invalidDate); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("date err=%v", err)
	}

	// T131（2026-08-28 口径反转，推翻 T123 的业务线放开）：business_id 回归必填——占位业务线
	// 因跨空间可见性泄漏（P0）退役。project_id 维持可留空（占位项目每空间独立，需求按项目
	// 过滤天然隔离）。
	{
		omitted := valid
		omitted.ProjectID = ""
		if err := validateAgentRequirementCreateArguments(omitted); err != nil {
			t.Fatalf("missing project must be accepted (server fills placeholder project), got %v", err)
		}
	}
	// F17（2026-08-30）推翻 T131 的"business_id 回归必填"：业务线留空必须放行。
	//
	// 这条断言此前写的是"missing business 必须被拒(T131)"。占位业务线已永久废除、
	// 业务线缺省改为留 NULL，旧断言等于把 PD 要消灭的追问行为钉死在测试里——
	// 真机实测中模型正是被这条服务端校验拒掉后，才退回去追问用户选业务线的。
	//
	// 归属保障不靠业务线：project_id 缺省补成该空间「无归属」占位项目
	// （requirements.project_id NOT NULL，不会出现无人可见的孤儿需求）；
	// 补选业务线前不许推进流程，由 requirement_placeholder_guard 拦。
	for name, mutate := range map[string]func(*types.AgentRequirementCreateArguments){
		"missing business": func(a *types.AgentRequirementCreateArguments) { a.BusinessID = "" },
		"missing both":     func(a *types.AgentRequirementCreateArguments) { a.ProjectID = ""; a.BusinessID = "" },
	} {
		omitted := valid
		mutate(&omitted)
		if err := validateAgentRequirementCreateArguments(omitted); err != nil {
			t.Fatalf("%s 必须放行（F17：业务线选填，项目缺省落占位项目），却被拒: %v", name, err)
		}
	}

	// 放开业务线不等于放开一切：对用户必填的字段必须继续拦住，否则会建出没法用的需求。
	for name, mutate := range map[string]func(*types.AgentRequirementCreateArguments){
		"missing title": func(a *types.AgentRequirementCreateArguments) { a.Title = "" },
	} {
		omitted := valid
		mutate(&omitted)
		if err := validateAgentRequirementCreateArguments(omitted); err == nil {
			t.Fatalf("%s 必须被拒——标题与描述是「对用户必填」，不能跟着业务线一起放开", name)
		}
	}

	// T66：members 留空必须放行——由 CreateRequirement 在执行期补默认角色组。此前这里断言
	// 留空要报错，那正是把模型逼到反复猜结构、连续校验失败卡死的源头（QC 2026-08-24 实测）。
	for name, members := range map[string][]types.AgentRequirementMember{
		"missing members": nil,
		"empty members":   {},
	} {
		omitted := valid
		omitted.Members = members
		if err := validateAgentRequirementCreateArguments(omitted); err != nil {
			t.Fatalf("%s must be accepted (server fills defaults), got %v", name, err)
		}
	}

	// 但传了就仍要逐条校验，放开必填不等于放开结构约束。
	badRoleKey := valid
	badRoleKey.Members = []types.AgentRequirementMember{{RoleKey: " ", MemberType: "PARTICIPANT"}}
	if err := validateAgentRequirementCreateArguments(badRoleKey); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("empty role_key must still be rejected, got %v", err)
	}

	badMemberType := valid
	badMemberType.Members = []types.AgentRequirementMember{{RoleKey: "DEV", MemberType: "OWNER_X"}}
	if err := validateAgentRequirementCreateArguments(badMemberType); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("invalid member_type must still be rejected, got %v", err)
	}

	// 2026-08-14 拍板：角色组结构必填，但组内一个人都不选也合法——建成未分配状态，
	// 交给人工审核时在页面上补（跟 codrive.bug.create 同一次改动）。
	noSelectedUser := valid
	noSelectedUser.Members = []types.AgentRequirementMember{
		{RoleKey: "PM", MemberType: "PARTICIPANT", Users: []string{}},
		{RoleKey: "PD", MemberType: "PARTICIPANT", Users: []string{}},
	}
	if err := validateAgentRequirementCreateArguments(noSelectedUser); err != nil {
		t.Fatalf("members with zero selected users should be valid: %v", err)
	}
}

func TestNormalizeAgentRequirementCreateArgumentsPreservesBusinessOrderAndOptionalFields(t *testing.T) {
	arguments := normalizeAgentRequirementCreateArguments(types.AgentRequirementCreateArguments{
		BusinessID:     "legacy-business",
		BusinessIDs:    []string{" business-b ", "business-a", "business-b"},
		ActualProposer: " 业务运营部 ",
		WatcherUserIDs: []string{" watcher-b ", "watcher-a", "watcher-b"},
	})
	if !reflect.DeepEqual(arguments.BusinessIDs, []string{"business-b", "business-a"}) {
		t.Fatalf("business ids=%v", arguments.BusinessIDs)
	}
	if arguments.BusinessID != "business-b" {
		t.Fatalf("primary business=%q", arguments.BusinessID)
	}
	if arguments.ActualProposer != "业务运营部" {
		t.Fatalf("actual proposer=%q", arguments.ActualProposer)
	}
	if !reflect.DeepEqual(arguments.WatcherUserIDs, []string{"watcher-b", "watcher-a"}) {
		t.Fatalf("watchers=%v", arguments.WatcherUserIDs)
	}
}

func TestFinishAgentRequirementWatchersReturnsPartialSuccessWithoutRepeatingCreate(t *testing.T) {
	logic := &AgentMCPLogic{
		requirementWatchersSaver: func(requirementID string, userIDs []string) error {
			if requirementID != "req-1" || !reflect.DeepEqual(userIDs, []string{"watcher-1"}) {
				t.Fatalf("unexpected watcher save target=%s users=%v", requirementID, userIDs)
			}
			return errors.New("watcher storage unavailable")
		},
		agentActionAuditRefresher: func(*types.AgentActionResponse) error { return nil },
	}
	response, err := logic.finishAgentRequirementWatchers(&types.AgentActionResponse{
		OK:       true,
		Status:   "succeeded",
		ActionID: "act-1",
		Result: map[string]any{
			"id":             "req-1",
			"requirement_no": "REQ-1",
			"title":          "测试回归",
		},
	}, []string{"watcher-1"})
	if err != nil {
		t.Fatal(err)
	}
	result := response.Result.(map[string]any)
	if result["partial_success"] != true || result["watchers_saved"] != false {
		t.Fatalf("result=%v", result)
	}
	warnings, ok := result["warnings"].([]map[string]any)
	if !ok || len(warnings) != 1 || warnings[0]["code"] != "WATCHERS_SAVE_FAILED" {
		t.Fatalf("warnings=%#v", result["warnings"])
	}
}

func TestDecodeAgentRequirementCreateArgumentsAcceptsSnakeCaseMembers(t *testing.T) {
	raw := json.RawMessage(`{
		"project_id":"project-1","template_id":"template-1","title":"Title",
		"description":"Description","priority":"P1","business_id":"business-1",
		"members":[{"role_key":"PM","member_type":"OWNER","users":["user-1"]}]
	}`)
	arguments, err := decodeAgentRequirementCreateArguments(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(arguments.Members) != 1 || arguments.Members[0].RoleKey != "PM" || arguments.Members[0].MemberType != "OWNER" {
		t.Fatalf("members=%+v", arguments.Members)
	}
}

// REQ-9756：省略 priority 时缺省 P2；角色组一个人都不选也能建成需求
// （未分配状态，人工审核时补，这条 2026-08-14 的拍板不变）。
func TestDecodeAgentRequirementCreateArgumentsDefaultsPriorityAndAllowsUnassignedMembers(t *testing.T) {
	raw := json.RawMessage(`{
		"project_id":"project-1","template_id":"template-1","title":"Title",
		"description":"Description","business_id":"business-1",
		"members":[{"role_key":"PM","member_type":"OWNER","users":[]}]
	}`)
	arguments, err := decodeAgentRequirementCreateArguments(raw)
	if err != nil {
		t.Fatalf("expected no assignee/priority to succeed: %v", err)
	}
	if arguments.Priority != "P2" {
		t.Fatalf("priority=%q, want default P2", arguments.Priority)
	}
	if len(arguments.Members) != 1 || len(arguments.Members[0].Users) != 0 {
		t.Fatalf("members=%+v", arguments.Members)
	}
}

func TestAgentRequirementMembersPreserveEnabledRolesForLifecycleVisibility(t *testing.T) {
	members := []types.AgentRequirementMember{
		{RoleKey: "PM", MemberType: "PARTICIPANT", Users: []string{"user-pm"}},
		{RoleKey: "PD", MemberType: "PARTICIPANT", Users: []string{"user-pd"}},
		{RoleKey: "DEV", MemberType: "PARTICIPANT", Users: []string{}},
	}

	lifecycleMembers := agentRequirementMembersToLifecycle(members)
	if len(lifecycleMembers) != 3 || len(lifecycleMembers[2].Users) != 0 {
		t.Fatalf("lifecycle members=%+v", lifecycleMembers)
	}
	roleKeys := extractRoleKeysFromMembers(lifecycleMembers)
	if strings.Join(roleKeys, ",") != "PM,PD,DEV" {
		t.Fatalf("enabled role keys=%v", roleKeys)
	}
}

func TestDecodeAgentRequirementCreateArgumentsRejectsCamelCaseMembers(t *testing.T) {
	raw := json.RawMessage(`{
		"project_id":"project-1","template_id":"template-1","title":"Title",
		"description":"Description","priority":"P1",
		"members":[{"roleKey":"PM","memberType":"OWNER","users":["user-1"]}]
	}`)
	if _, err := decodeAgentRequirementCreateArguments(raw); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
}

func TestMergeAgentRequirementMemberChangesAddsCurrentUserWithoutReplacingOtherRoles(t *testing.T) {
	existing := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PM", MemberType: "PARTICIPANT", Users: []string{"user-pm"}},
		{RoleKey: "DEV", MemberType: "PARTICIPANT", Users: []string{}},
	}
	changes := []types.AgentRequirementMemberChange{{
		Operation: "add", RoleKey: "DEV", UseCurrentUser: true,
	}}

	merged, err := mergeAgentRequirementMemberChanges(existing, changes, "user-dev")
	if err != nil {
		t.Fatal(err)
	}
	if len(merged) != 2 || strings.Join(merged[0].Users, ",") != "user-pm" {
		t.Fatalf("other roles were replaced: %+v", merged)
	}
	if strings.Join(merged[1].Users, ",") != "user-dev" {
		t.Fatalf("DEV users=%v", merged[1].Users)
	}

	mergedAgain, err := mergeAgentRequirementMemberChanges(merged, changes, "user-dev")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(mergedAgain[1].Users, ",") != "user-dev" {
		t.Fatalf("current user should not be duplicated: %+v", mergedAgain[1].Users)
	}
}

func TestMergeAgentRequirementMemberChangesRemovesOnlyTargetUser(t *testing.T) {
	existing := []types.CreateLifecycleProjectMemberRoleGroup{{
		RoleKey: "DEV", MemberType: "PARTICIPANT", Users: []string{"user-a", "user-b"},
	}}
	changes := []types.AgentRequirementMemberChange{{
		Operation: "remove", RoleKey: "DEV", UserIDs: []string{"user-a"},
	}}

	merged, err := mergeAgentRequirementMemberChanges(existing, changes, "actor")
	if err != nil {
		t.Fatal(err)
	}
	if len(merged) != 1 || strings.Join(merged[0].Users, ",") != "user-b" {
		t.Fatalf("merged=%+v", merged)
	}
}

func TestAlignRequirementOwnerWithPMMembersPromotesAndPreservesMembers(t *testing.T) {
	members := []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PM", MemberType: "OWNER", Users: []string{"user-old", "user-new", "user-other"}},
		{RoleKey: "DEV", MemberType: "PARTICIPANT", Users: []string{"dev-1"}},
	}

	aligned := alignRequirementOwnerWithPMMembers(members, "user-new")
	if got := strings.Join(aligned[0].Users, ","); got != "user-new,user-old,user-other" {
		t.Fatalf("PM order=%s", got)
	}
	if got := strings.Join(aligned[1].Users, ","); got != "dev-1" {
		t.Fatalf("DEV changed unexpectedly: %s", got)
	}

	aligned = alignRequirementOwnerWithPMMembers(aligned, "user-added")
	if got := strings.Join(aligned[0].Users, ","); got != "user-added,user-new,user-old,user-other" {
		t.Fatalf("PM insertion=%s", got)
	}
}

func TestDecodeAgentRequirementUpdateArgumentsNormalizesMemberChanges(t *testing.T) {
	raw := json.RawMessage(`{
		"requirement_id":" req-1 ",
		"patch":{"member_changes":[{
			"operation":" ADD ","role_key":" dev ","use_current_user":true
		}]}
	}`)

	arguments, err := decodeAgentRequirementUpdateArguments(raw)
	if err != nil {
		t.Fatal(err)
	}
	if arguments.RequirementID != "req-1" || arguments.Patch.MemberChanges == nil {
		t.Fatalf("arguments=%+v", arguments)
	}
	change := (*arguments.Patch.MemberChanges)[0]
	if change.Operation != "add" || change.RoleKey != "DEV" {
		t.Fatalf("change=%+v", change)
	}
	if err := validateAgentRequirementPatch(arguments.Patch); err != nil {
		t.Fatalf("valid member change rejected: %v", err)
	}
}

func TestDecodeAgentRequirementUpdateArgumentsNormalizesStatus(t *testing.T) {
	raw := json.RawMessage(`{
		"requirement_id":" req-1 ",
		"patch":{"status":" TERMINATED "}
	}`)

	arguments, err := decodeAgentRequirementUpdateArguments(raw)
	if err != nil {
		t.Fatal(err)
	}
	if arguments.Patch.Status == nil || *arguments.Patch.Status != "terminated" {
		t.Fatalf("status=%v", arguments.Patch.Status)
	}
}

func TestDecodeAgentRequirementUpdateArgumentsNormalizesExpectedVersion(t *testing.T) {
	raw := json.RawMessage(`{"requirement_id":" req-1 ","expected_version":" 2026-07-28T01:02:03Z ","patch":{"priority":"P1"}}`)

	arguments, err := decodeAgentRequirementUpdateArguments(raw)
	if err != nil {
		t.Fatalf("decode update arguments: %v", err)
	}
	if arguments.ExpectedVersion != "2026-07-28T01:02:03Z" {
		t.Fatalf("expected normalized version, got %q", arguments.ExpectedVersion)
	}
}

func TestValidateAgentRequirementPatchAcceptsLifecycleStatusTransitions(t *testing.T) {
	for _, value := range []string{"terminated", "in_progress"} {
		status := value
		if err := validateAgentRequirementPatch(types.AgentRequirementPatch{Status: &status}); err != nil {
			t.Fatalf("status %q rejected: %v", value, err)
		}
	}
}

func TestValidateAgentRequirementPatchRejectsUnsupportedOrMixedStatus(t *testing.T) {
	completed := "completed"
	if err := validateAgentRequirementPatch(types.AgentRequirementPatch{Status: &completed}); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("unsupported status err=%v", err)
	}

	terminated := "terminated"
	priority := "P1"
	patch := types.AgentRequirementPatch{Status: &terminated, Priority: &priority}
	if err := validateAgentRequirementPatch(patch); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("mixed status patch err=%v", err)
	}
}

func TestValidateAgentUpdateRejectsBusinessNumberAsRequirementID(t *testing.T) {
	requirementID := "REQ-20260723-000001"
	priority := "P0"
	req := &types.AgentRequirementUpdateRequest{}
	arguments := agentRequirementUpdateArguments{RequirementID: requirementID, Patch: types.AgentRequirementPatch{Priority: &priority}}

	err := validateAgentUpdate(requirementID, req, arguments)
	if err == nil || !strings.Contains(err.Error(), "requirement_id must be an internal UUID") {
		t.Fatalf("err=%v", err)
	}
}

func TestValidateAgentRequirementPatchRejectsMemberChangeWithoutUserTarget(t *testing.T) {
	changes := []types.AgentRequirementMemberChange{{Operation: "add", RoleKey: "DEV"}}
	patch := types.AgentRequirementPatch{MemberChanges: &changes}
	if err := validateAgentRequirementPatch(patch); !errors.Is(err, ErrAgentValidation) {
		t.Fatalf("err=%v", err)
	}
}

// T66：members 留空时补出的默认角色组，必须覆盖手动创建页的同一套角色——只补一个角色会
// 让其余角色的节点被 alignNodesWithEnabledRolesOnCreate 置为 skipped，建出流程残缺的需求。
func TestBuildAgentRequirementDefaultMembersMatchesManualCreateRoleSet(t *testing.T) {
	members := buildAgentRequirementDefaultMembers("")

	got := make(map[string]types.AgentRequirementMember, len(members))
	for _, m := range members {
		got[m.RoleKey] = m
	}
	// 与 apps/frontend/src/constants/roleConfig.ts 的 BASE_REQUIREMENT_PARTICIPANT_ROLES 去掉 UI 对齐。
	for _, roleKey := range []string{"PMO", "PD", "DEV", "QC", "OPS", "TS"} {
		m, ok := got[roleKey]
		if !ok {
			t.Fatalf("default members must include role %q (manual create sends it), got %+v", roleKey, members)
		}
		if m.MemberType != "PARTICIPANT" {
			t.Fatalf("role %q member_type = %q, want PARTICIPANT", roleKey, m.MemberType)
		}
		if len(m.Users) != 0 {
			t.Fatalf("role %q must default to nobody assigned, got %v", roleKey, m.Users)
		}
	}
	if len(members) != 6 {
		t.Fatalf("unexpected default role count %d: %+v", len(members), members)
	}

	// 补出来的默认值必须能通过自己的校验，否则等于换个地方卡住。
	if err := validateAgentRequirementCreateArguments(types.AgentRequirementCreateArguments{
		ProjectID: "project-1", Title: "T", Description: "D", Priority: "P1",
		BusinessID: "business-1", Members: members,
	}); err != nil {
		t.Fatalf("server-filled default members must pass validation, got %v", err)
	}
}

// T66c：PD 组必须默认填创建人，与手动创建页（PD 预填当前用户）和批量建需求
// （buildAgentRequirementBatchMembers 把 PD 填 actorID）一致。全空会让
// autoCreateWorkItems 一条工作项都不建，进而丢掉「需求质量审查」AI 节点。
func TestBuildAgentRequirementDefaultMembersPutsCreatorInPDGroup(t *testing.T) {
	const actorID = "user-actor-1"
	members := buildAgentRequirementDefaultMembers(actorID)

	for _, m := range members {
		switch m.RoleKey {
		case "PD":
			if len(m.Users) != 1 || m.Users[0] != actorID {
				t.Fatalf("PD group must default to the creator %q, got %v", actorID, m.Users)
			}
		default:
			if len(m.Users) != 0 {
				t.Fatalf("role %q must stay unassigned, got %v", m.RoleKey, m.Users)
			}
		}
	}
	if err := validateAgentRequirementCreateArguments(types.AgentRequirementCreateArguments{
		ProjectID: "project-1", Title: "T", Description: "D", Priority: "P1",
		BusinessID: "business-1", Members: members,
	}); err != nil {
		t.Fatalf("server-filled default members must pass validation, got %v", err)
	}
}

func TestAgentRequirementTitleOnlyPassesCreateValidation(t *testing.T) {
	for _, raw := range []string{
		`{"title":"仅标题需求","space_id":"space-1"}`,
		`{"title":"仅标题需求","space_id":"space-1","description":"   "}`,
	} {
		arguments, err := decodeAgentRequirementCreateArguments(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		if err := validateAgentRequirementCreateArguments(arguments); err != nil {
			t.Fatalf("title-only requirement must reach existing lifecycle description fallback: %v", err)
		}
	}
}

func TestRequirementCreatePriorityOmittedBlankAndExplicit(t *testing.T) {
	for _, tc := range []struct{ input, want string }{{"", "P2"}, {"  ", "P2"}, {"P0", "P0"}, {" P1 ", "P1"}, {"P2", "P2"}, {"P3", "P3"}, {"P4", "P4"}} {
		t.Run(tc.input, func(t *testing.T) {
			got := normalizeAgentRequirementCreateArguments(types.AgentRequirementCreateArguments{Priority: tc.input})
			if got.Priority != tc.want {
				t.Fatalf("priority=%q, want %q", got.Priority, tc.want)
			}
		})
	}
}

func TestAgentRequirementCreateFormFields(t *testing.T) {
	const payload = `{"title":"分站需求","info_review_sites":["AU","EU"],"business_id":"lead","collaboration_business_ids":["7130f85c-61b0-4873-bdad-03a086e77f11"],"regional_operations":"否","regional_publicity":"暂定","regional_source":"合规","regional_collaboration_team":"主站（外部团队）","related_requirement_ids":["REQ-1234"]}`
	args, err := decodeAgentRequirementCreateArguments([]byte(payload))
	if err != nil {
		t.Fatal(err)
	}
	native := agentRequirementLifecycleCreate(args, "actor")
	if native.LeadBusinessID != "lead" || !reflect.DeepEqual(native.BusinessIDs, []string{"7130f85c-61b0-4873-bdad-03a086e77f11"}) ||
		!reflect.DeepEqual(native.InfoReviewSites, []string{"AU", "EU"}) || !reflect.DeepEqual(native.RelatedRequirementIDs, []string{"REQ-1234"}) {
		t.Fatalf("wrong form mapping: %+v", native)
	}
	extended := shapeAgentRequirementExtended(&types.LifecycleRequirement{BusinessIDs: native.BusinessIDs, InfoReviewSites: native.InfoReviewSites, RegionalInfo: native.RegionalInfo})
	if extended.RegionalPublicity != "暂定" || extended.RegionalOperations != "否" || extended.RegionalSource != "合规" || extended.RegionalCollaborationTeam != "主站（外部团队）" ||
		!reflect.DeepEqual(extended.InfoReviewSites, native.InfoReviewSites) || !reflect.DeepEqual(extended.CollaborationBusinessIDs, native.BusinessIDs) {
		t.Fatalf("wrong extended fields: %+v", extended)
	}
	for _, tc := range []struct {
		payload, lead string
		collaborators []string
	}{
		{`{"title":"旧格式","business_ids":["a","b"]}`, "a", []string{"b"}},
		{`{"title":"仅协作","collaboration_business_ids":["7130f85c-61b0-4873-bdad-03a086e77f11"]}`, "", []string{"7130f85c-61b0-4873-bdad-03a086e77f11"}},
		{`{"title":"最简"}`, "", []string{}},
	} {
		args, err := decodeAgentRequirementCreateArguments([]byte(tc.payload))
		if err != nil {
			t.Fatal(err)
		}
		native := agentRequirementLifecycleCreate(args, "actor")
		if native.RegionalInfo != nil || native.LeadBusinessID != tc.lead || !reflect.DeepEqual(native.BusinessIDs, tc.collaborators) {
			t.Errorf("payload %s: %+v", tc.payload, native)
		}
	}
	for _, invalid := range []string{
		`{"title":"重复","business_id":"7130f85c-61b0-4873-bdad-03a086e77f11","collaboration_business_ids":["7130f85c-61b0-4873-bdad-03a086e77f11"]}`,
		`{"title":"无效协作 ID","collaboration_business_ids":["bogus"]}`,
		`{"title":"混用","business_ids":["a"],"collaboration_business_ids":["b"]}`,
	} {
		if _, err := decodeAgentRequirementCreateArguments([]byte(invalid)); !errors.Is(err, ErrAgentValidation) {
			t.Errorf("expected validation error: %v", err)
		}
	}
}

func TestAgentFormChangesUsePersistedValuesAndIgnoreUnchangedFields(t *testing.T) {
	no, yes := "否", "是"
	sites := []string{"EU", "AU"}
	patch := types.AgentRequirementPatch{InfoReviewSites: &sites, RegionalPublicity: &yes}
	req := agentPatchToLifecycle(patch)
	logic := &AgentMCPLogic{}
	before, after := map[string]any{}, map[string]any{}
	initial := &types.LifecycleRequirement{InfoReviewSites: []string{"AU", "EU"}, RegionalInfo: &types.RegionalRequirementFields{Publicity: &no}}
	updated := &types.LifecycleRequirement{InfoReviewSites: sites, RegionalInfo: &types.RegionalRequirementFields{Publicity: &yes}}
	if err := logic.snapshotAgentRequirementForm(before, initial, req); err != nil {
		t.Fatal(err)
	}
	if err := logic.snapshotAgentRequirementForm(after, updated, req); err != nil {
		t.Fatal(err)
	}
	got := buildAgentChangeRecords(patch, before, after)
	want := []types.AgentChangeRecord{{Field: "regional_publicity", Before: no, After: yes}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("change records = %+v, want %+v", got, want)
	}
}

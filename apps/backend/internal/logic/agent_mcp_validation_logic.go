package logic

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

type agentRequirementUpdateArguments struct {
	RequirementID   string                      `json:"requirement_id"`
	ExpectedVersion string                      `json:"expected_version,omitempty"`
	Patch           types.AgentRequirementPatch `json:"patch"`
}

func decodeAgentRequirementUpdateArguments(raw json.RawMessage) (agentRequirementUpdateArguments, error) {
	var arguments agentRequirementUpdateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments = normalizeAgentRequirementUpdateArguments(arguments)
	if strings.TrimSpace(arguments.RequirementID) == "" {
		return arguments, fmt.Errorf("%w: requirement_id is required", ErrAgentValidation)
	}
	return arguments, nil
}

func normalizeAgentRequirementUpdateArguments(arguments agentRequirementUpdateArguments) agentRequirementUpdateArguments {
	arguments.RequirementID = strings.TrimSpace(arguments.RequirementID)
	arguments.ExpectedVersion = strings.TrimSpace(arguments.ExpectedVersion)
	if arguments.Patch.Status != nil {
		status := strings.ToLower(strings.TrimSpace(*arguments.Patch.Status))
		arguments.Patch.Status = &status
	}
	if arguments.Patch.MemberChanges == nil {
		return arguments
	}
	changes := append([]types.AgentRequirementMemberChange(nil), (*arguments.Patch.MemberChanges)...)
	for index := range changes {
		changes[index].Operation = strings.ToLower(strings.TrimSpace(changes[index].Operation))
		changes[index].RoleKey = strings.ToUpper(strings.TrimSpace(changes[index].RoleKey))
		changes[index].MemberType = strings.ToUpper(strings.TrimSpace(changes[index].MemberType))
		for userIndex := range changes[index].UserIDs {
			changes[index].UserIDs[userIndex] = strings.TrimSpace(changes[index].UserIDs[userIndex])
		}
	}
	arguments.Patch.MemberChanges = &changes
	return arguments
}

func decodeAgentRequirementCreateArguments(raw json.RawMessage) (types.AgentRequirementCreateArguments, error) {
	var arguments types.AgentRequirementCreateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	if arguments.BusinessIDs != nil && arguments.CollaborationBusinessIDs != nil {
		return arguments, fmt.Errorf("%w: use either business_ids or collaboration_business_ids", ErrAgentValidation)
	}
	for i, raw := range arguments.CollaborationBusinessIDs {
		id, err := uuid.Parse(strings.TrimSpace(raw))
		if err != nil {
			return arguments, fmt.Errorf("%w: collaboration_business_ids[%d] requires a business UUID", ErrAgentValidation, i)
		}
		arguments.CollaborationBusinessIDs[i] = id.String()
	}
	arguments = normalizeAgentRequirementCreateArguments(arguments)
	if err := validateAgentRequirementCreateArguments(arguments); err != nil {
		return arguments, err
	}
	return arguments, nil
}

func normalizeAgentRequirementCreateArguments(arguments types.AgentRequirementCreateArguments) types.AgentRequirementCreateArguments {
	arguments.ProjectID = strings.TrimSpace(arguments.ProjectID)
	arguments.TemplateID = strings.TrimSpace(arguments.TemplateID)
	arguments.Title = strings.TrimSpace(arguments.Title)
	arguments.Description = strings.TrimSpace(arguments.Description)
	arguments.SpaceID = strings.TrimSpace(arguments.SpaceID)
	arguments.BusinessID = strings.TrimSpace(arguments.BusinessID)
	arguments.BusinessIDs = uniqueTrimmedStrings(arguments.BusinessIDs)
	if len(arguments.BusinessIDs) > 0 {
		arguments.BusinessID = arguments.BusinessIDs[0]
	} else if arguments.BusinessID != "" {
		arguments.BusinessIDs = []string{arguments.BusinessID}
	}
	arguments.Priority = strings.TrimSpace(arguments.Priority)
	if arguments.Priority == "" {
		arguments.Priority = requirementDefaultPriority
	}
	arguments.OwnerUserID = strings.TrimSpace(arguments.OwnerUserID)
	arguments.ActualProposer = strings.TrimSpace(arguments.ActualProposer)
	arguments.WatcherUserIDs = uniqueTrimmedStrings(arguments.WatcherUserIDs)
	for index := range arguments.Members {
		arguments.Members[index].RoleKey = strings.ToUpper(strings.TrimSpace(arguments.Members[index].RoleKey))
		arguments.Members[index].MemberType = strings.ToUpper(strings.TrimSpace(arguments.Members[index].MemberType))
		for userIndex := range arguments.Members[index].Users {
			arguments.Members[index].Users[userIndex] = strings.TrimSpace(arguments.Members[index].Users[userIndex])
		}
	}
	return arguments
}

func validateAgentRequirementCreateArguments(arguments types.AgentRequirementCreateArguments) error {
	// project_id 允许留空（T123，对齐批量创建的 T30 口径）：留空由 CreateRequirement 在
	// 校验之后、依赖锁之前补成该空间的"无归属"占位项目（resolvePlaceholderOwnership，
	// 与批量创建同一套占位机制）。此前这里的必填是单条建需求反复追问项目的两道拦截之一
	//（另一道在 agent-mcp 的 legacyCreateSchema），模型留空调用被拒后只能转头再问用户。
	// template_id 允许留空（T44，T64 改为透传）：PD 口径是模板不需要用户二次选择，留空
	// 一路透传到 createRequirementInTx，回落到平台默认模板（is_default=true），与手动
	// 创建同一条路径，不再逼模型自选模板。
	if strings.TrimSpace(arguments.Title) == "" {
		return fmt.Errorf("%w: title is required", ErrAgentValidation)
	}
	if len([]rune(arguments.Title)) > 100 {
		return fmt.Errorf("%w: title must not exceed 100 characters", ErrAgentValidation)
	}
	// 创建描述可空，由共同落库入口 createRequirementInTx 使用标题兜底；更新规则独立校验。
	if !isValidPriority(arguments.Priority) {
		return fmt.Errorf("%w: priority must be one of P0, P1, P2, P3", ErrAgentValidation)
	}
	// business_id 选填（F17，2026-08-30）。沿革：T123 放开 → T131 因占位业务线跨空间
	// 泄漏收紧回必填 → F17 随占位业务线永久废除重新放开，这次是留 NULL 而不是补占位。
	//
	// 这一处是**单条建需求**的必填拦截点，和批量路径（agent_mcp_requirement_batch_logic）
	// 是两套代码。F17 第一轮只改了批量那处，单条这处漏了——因为当时按文件名
	// grep 了 *requirement*，而本文件叫 agent_mcp_validation_logic.go，不含 requirement。
	// 真机实测才暴露：模型已按新 describe 留空调用，服务端返回
	//   backend_validation: "agent request validation failed: business_id is required"
	// 教训：按**语义**（business.*required）全仓扫，不要按文件名圈定范围。
	//
	// 留空后的归属保障：project_id 缺省会补成该空间的「无归属」占位项目
	// （见下方 resolvePlaceholderOwnership），requirements.project_id 是 NOT NULL，
	// 所以需求不会变成无人可见的孤儿；补选业务线前不许推进流程，由
	// requirement_placeholder_guard 拦住（F19 已把判据改成"业务线为空"）。
	if err := validateRequirementCollaborationBusinessIDs(arguments.CollaborationBusinessIDs, arguments.BusinessID); err != nil {
		return fmt.Errorf("%w: %v", ErrAgentValidation, err)
	}
	if len([]rune(arguments.ActualProposer)) > 64 {
		return fmt.Errorf("%w: actual_proposer must not exceed 64 characters", ErrAgentValidation)
	}
	// T66：members 允许留空——留空由 CreateRequirement 在执行期补成与手动创建一致的默认
	// 角色组（见 buildAgentRequirementDefaultMembers）。此前必填且结构严格，模型只能靠猜，
	// 实测会连续触发校验失败重试把整轮对话卡死（QC 2026-08-24 卡 10 分钟）。
	// 传了就仍按下面的规则逐条校验，不放松已有约束。
	if arguments.ExpectedGoLive != "" {
		parsed, err := time.Parse("2006-01-02", arguments.ExpectedGoLive)
		if err != nil || parsed.Format("2006-01-02") != arguments.ExpectedGoLive {
			return fmt.Errorf("%w: expected_go_live must be a valid ISO date", ErrAgentValidation)
		}
	}
	// 角色组结构必填（等价 Linear 的 team 概念），但组内具体的人允许一个都不选——
	// Agent 建需求时不一定能确定每个角色该派给谁，留空建成未分配状态，交给人工审核
	// 时在页面上补（跟 codrive.bug.create 同一次拍板，2026-08-14）。
	seenRoleUsers := make(map[string]struct{})
	for index, group := range arguments.Members {
		roleKey := strings.TrimSpace(group.RoleKey)
		if roleKey == "" {
			return fmt.Errorf("%w: members[%d].role_key is required", ErrAgentValidation, index)
		}
		memberType := group.MemberType
		if memberType != "OWNER" && memberType != "PARTICIPANT" && memberType != "WATCHER" {
			return fmt.Errorf("%w: members[%d].member_type must be OWNER, PARTICIPANT or WATCHER", ErrAgentValidation, index)
		}
		for userIndex, rawUserID := range group.Users {
			userID := strings.TrimSpace(rawUserID)
			if userID == "" {
				return fmt.Errorf("%w: members[%d].users[%d] cannot be empty", ErrAgentValidation, index, userIndex)
			}
			key := strings.ToUpper(roleKey) + "\x00" + userID
			if _, exists := seenRoleUsers[key]; exists {
				return fmt.Errorf("%w: duplicate member role and user", ErrAgentValidation)
			}
			seenRoleUsers[key] = struct{}{}
		}
	}
	return nil
}

func decodeAgentArguments(raw json.RawMessage, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("%w: invalid arguments: %v", ErrAgentValidation, err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("%w: invalid arguments: trailing content", ErrAgentValidation)
	}
	return nil
}

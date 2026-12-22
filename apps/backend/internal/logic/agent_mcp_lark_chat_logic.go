package logic

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/types"
)

// 协作群的 Agent 侧读写。业务逻辑一律复用人工链的 LarkChatLogic——
// 建群会真的在飞书建群拉人、解绑不可逆，这种有外部副作用的动作**绝不在 agent 层
// 另起一套**，否则两条路的行为迟早不一致，而不一致的那一侧是真的会发消息给人的。

const agentLarkChatSearchLimit = 10

// agentLarkChatActions 是写侧认得的全部动作。
var agentLarkChatActions = map[string]struct{}{
	"create": {}, "bind": {}, "rebind": {}, "unbind": {},
}

// resolveAgentLarkChatObject 把 object_type + object_id 解析成稳定 ID。
// 需求收 REQ- 编号、项目收 PRJ- 编号，与各自的 get 工具同一口径——
// 读写两侧认的写法不一致，模型会在同一个对象上一会儿能改一会儿不能。
func (l *AgentMCPLogic) resolveAgentLarkChatObject(objectType, objectID string) (string, string, error) {
	normalized := strings.ToLower(strings.TrimSpace(objectType))
	switch normalized {
	case larkChatObjectRequirement:
		resolved, err := l.resolveAgentRequirementRef(objectID)
		if err != nil {
			return "", "", err
		}
		return normalized, resolved, nil
	case larkChatObjectProject:
		resolved, err := l.resolveAgentProjectRef(objectID)
		if err != nil {
			return "", "", err
		}
		return normalized, resolved, nil
	default:
		return "", "", fmt.Errorf("%w: object_type must be requirement or project", ErrAgentValidation)
	}
}

// GetLarkChatBinding 读「这个对象绑了哪个群」。
// **没绑不是错误**：返回 bound=false，而不是 404 让调用方去猜是没绑还是没权限。
func (l *AgentMCPLogic) GetLarkChatBinding(objectType, objectID string) (*types.AgentLarkChatBinding, error) {
	normalizedType, resolvedID, err := l.resolveAgentLarkChatObject(objectType, objectID)
	if err != nil {
		return nil, err
	}
	binding := &types.AgentLarkChatBinding{ObjectType: normalizedType, ObjectID: resolvedID}
	chat, err := NewLarkChatLogic(l.ctx, l.svcCtx).Get(normalizedType, resolvedID)
	if err != nil {
		if errors.Is(err, ErrLarkChatNotBound) {
			return binding, nil
		}
		return nil, err
	}
	if chat == nil || strings.TrimSpace(chat.ChatID) == "" {
		return binding, nil
	}
	binding.Bound = true
	binding.ChatID = chat.ChatID
	binding.Name = chat.Name
	binding.ChatURL = chat.ChatURL
	binding.MemberCount = chat.MemberCount
	binding.BindSource = chat.BindSource
	binding.AbeeJoined = chat.AbeeJoined
	return binding, nil
}

// resolveAgentLarkChatID 把「群名或 chat_id」解析成 chat_id。
//
// 让模型去抄一串 oc_xxx 是 AI 不友好的典型，所以这里也收群名。名字用人工链同一个
// 搜索解析：唯一命中直接用；多个同名**如实回候选**，不替用户挑第一个——挑错了
// 是把一条需求绑到别人的群里，事后没人看得出来。
func (l *AgentMCPLogic) resolveAgentLarkChatID(chat string) (string, []types.AgentLarkChatCandidate, error) {
	value := strings.TrimSpace(chat)
	if value == "" {
		return "", nil, fmt.Errorf("%w: chat is required for bind and rebind", ErrAgentValidation)
	}
	// Lark 的群 ID 形如 oc_xxx，不会和群名混淆。
	if strings.HasPrefix(value, "oc_") {
		return value, nil, nil
	}
	found, err := NewLarkChatLogic(l.ctx, l.svcCtx).Search(value, agentLarkChatSearchLimit)
	if err != nil {
		return "", nil, err
	}
	items := []types.LarkChatSearchItem{}
	if found != nil {
		items = found.Items
	}
	// 只认**完全同名**的：模糊命中拿来当唯一解，等于替用户拍板绑错群。
	exact := make([]types.LarkChatSearchItem, 0, len(items))
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(item.Name), value) {
			exact = append(exact, item)
		}
	}
	if len(exact) == 1 {
		return exact[0].ChatID, nil, nil
	}
	candidates := make([]types.AgentLarkChatCandidate, 0, len(items))
	for _, item := range items {
		candidates = append(candidates, types.AgentLarkChatCandidate{
			ChatID: item.ChatID, Name: item.Name, Description: item.Description,
		})
	}
	if len(exact) == 0 && len(candidates) == 0 {
		return "", nil, fmt.Errorf("%w: chat %q not found", ErrAgentValidation, value)
	}
	return "", candidates, nil
}

// SaveLarkChat 是写侧唯一入口：create | bind | rebind | unbind 四个动作。
//
// 四个动作都有**外部副作用**（真的在飞书建群、拉人、改绑、解绑），所以：
//   - 全部走确认门禁（由 validateAgentWriteRequest 统一拦）；
//   - 业务实现一律转调人工链，agent 层只做解析与形状转换；
//   - unbind 不可逆，确认卡上要标出来（在工具 describe 里写明）。
func (l *AgentMCPLogic) SaveLarkChat(req *types.AgentLarkChatSaveRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentLarkChatSaveArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// 解析排在审计 meta 之前：ResourceID 那一列存的是稳定 ID，不是 REQ-188。
	normalizedType, resolvedID, err := l.resolveAgentLarkChatObject(arguments.ObjectType, arguments.ObjectID)
	if err != nil {
		return nil, err
	}
	arguments.ObjectType, arguments.ObjectID = normalizedType, resolvedID
	if _, err := l.validateAgentWrite(req, "codrive.lark_chat.save"); err != nil {
		return nil, err
	}

	resourceType := "REQUIREMENT"
	if normalizedType == larkChatObjectProject {
		resourceType = "PROJECT"
	}
	meta := AgentAuditMeta{
		ActionID: req.MCPContext.ActionID, Tool: "codrive.lark_chat.save", Intent: "lark_chat." + arguments.Action,
		ResourceType: resourceType, ResourceID: resolvedID, ActionType: "AGENT_LARK_CHAT_SAVE",
		SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey: req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		lark := NewLarkChatLogic(tx.ctx, tx.svcCtx)
		// 先读改动前绑的是哪个群：change_records 要靠它显示"从哪换到哪"，
		// 换绑和解绑尤其需要——只说"现在绑的是 B"，用户看不出原来绑的是 A。
		beforeChatID := ""
		if before, err := tx.GetLarkChatBinding(normalizedType, resolvedID); err == nil && before != nil {
			beforeChatID = before.ChatID
		}
		result := map[string]any{
			"object_type": normalizedType, "object_id": resolvedID, "action": arguments.Action,
		}
		switch arguments.Action {
		case "unbind":
			if err := lark.Unbind(normalizedType, resolvedID); err != nil {
				return nil, err
			}
			result["bound"] = false
		case "create":
			chat, err := lark.Create(types.CreateLarkChatReq{
				ObjectType: normalizedType, ObjectID: resolvedID, Name: arguments.Name,
			})
			if err != nil {
				return nil, err
			}
			applyAgentLarkChatResult(result, chat)
		case "bind", "rebind":
			chatID, candidates, err := tx.resolveAgentLarkChatID(arguments.Chat)
			if err != nil {
				return nil, err
			}
			if chatID == "" {
				// 多个同名：如实把候选回给用户挑，不替他拍板。
				return nil, newAgentLarkChatAmbiguousError(arguments.Chat, candidates)
			}
			payload := types.BindLarkChatReq{ObjectType: normalizedType, ObjectID: resolvedID, ChatID: chatID}
			var chat *types.LarkChatResp
			if arguments.Action == "bind" {
				chat, err = lark.Bind(payload)
			} else {
				chat, err = lark.Rebind(payload)
			}
			if err != nil {
				return nil, err
			}
			applyAgentLarkChatResult(result, chat)
		}
		// **change_records 必须是数组，不能是 nil。** 它的 json tag 没有 omitempty，
		// 不设就序列化成 null，而 agent-mcp 的 toBackendWriteToolResult 要求它是数组，
		// 否则整个信封判为 malformed → 调用方收到 DELIVERY_STATUS_UNKNOWN，
		// 而写入其实已经生效。2026-09-22 test 写侧 e2e：四个动作全成功却条条回报失败。
		afterChatID, _ := result["chat_id"].(string)
		changeRecords := []types.AgentChangeRecord{}
		if beforeChatID != afterChatID {
			changeRecords = append(changeRecords, types.AgentChangeRecord{
				Field: "lark_chat.chat_id", Before: beforeChatID, After: afterChatID,
			})
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID,
			Result:        result,
			ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", req.MCPContext.ActionID),
			ChangeRecords: changeRecords,
		}, nil
	})
}

func applyAgentLarkChatResult(result map[string]any, chat *types.LarkChatResp) {
	if chat == nil {
		result["bound"] = false
		return
	}
	result["bound"] = strings.TrimSpace(chat.ChatID) != ""
	result["chat_id"] = chat.ChatID
	result["name"] = chat.Name
	result["chat_url"] = chat.ChatURL
	result["member_count"] = chat.MemberCount
	result["bind_source"] = chat.BindSource
	result["abee_joined"] = chat.AbeeJoined
	// Skipped 是"这些人没拉进群、以及为什么"。丢掉它会让用户以为全员都进群了。
	skipped := make([]map[string]any, 0, len(chat.Skipped))
	for _, item := range chat.Skipped {
		skipped = append(skipped, map[string]any{
			"user_id": item.UserID, "user_name": item.UserName, "reason": item.Reason,
		})
	}
	result["skipped"] = skipped
}

func newAgentLarkChatAmbiguousError(chat string, candidates []types.AgentLarkChatCandidate) error {
	names := make([]string, 0, len(candidates))
	for _, item := range candidates {
		names = append(names, fmt.Sprintf("%s(%s)", item.Name, item.ChatID))
	}
	return fmt.Errorf("%w: chat %q matched %d groups, ask the user which one: %s",
		ErrAgentValidation, chat, len(candidates), strings.Join(names, ", "))
}

// decodeAgentLarkChatSaveArguments 解码并校验写侧入参。
//
// 校验放在这里而不是散在动作分支里：四个动作各自缺什么参数是**模型最容易搞错**的地方，
// 集中一处才说得清，也才不会出现"action=bind 但没给 chat，走到一半才报错"这种
// 半途失败（那时候确认票已经发过了）。
func decodeAgentLarkChatSaveArguments(raw json.RawMessage) (types.AgentLarkChatSaveArguments, error) {
	var arguments types.AgentLarkChatSaveArguments
	if len(raw) == 0 {
		return arguments, fmt.Errorf("%w: arguments are required", ErrAgentValidation)
	}
	if err := json.Unmarshal(raw, &arguments); err != nil {
		return arguments, fmt.Errorf("%w: arguments must be a JSON object", ErrAgentValidation)
	}
	arguments.ObjectType = strings.ToLower(strings.TrimSpace(arguments.ObjectType))
	arguments.ObjectID = strings.TrimSpace(arguments.ObjectID)
	arguments.Action = strings.ToLower(strings.TrimSpace(arguments.Action))
	arguments.Chat = strings.TrimSpace(arguments.Chat)
	arguments.Name = strings.TrimSpace(arguments.Name)
	if arguments.ObjectID == "" {
		return arguments, fmt.Errorf("%w: object_id is required", ErrAgentValidation)
	}
	if _, ok := agentLarkChatActions[arguments.Action]; !ok {
		return arguments, fmt.Errorf("%w: action must be create, bind, rebind or unbind", ErrAgentValidation)
	}
	if (arguments.Action == "bind" || arguments.Action == "rebind") && arguments.Chat == "" {
		return arguments, fmt.Errorf("%w: chat is required for %s", ErrAgentValidation, arguments.Action)
	}
	// 反过来也要拦：给了 chat 却是 create/unbind，说明模型把动作选错了，
	// 静默忽略会让它以为自己绑成功了。
	if (arguments.Action == "create" || arguments.Action == "unbind") && arguments.Chat != "" {
		return arguments, fmt.Errorf("%w: chat is only accepted for bind and rebind", ErrAgentValidation)
	}
	if arguments.Name != "" && arguments.Action != "create" {
		return arguments, fmt.Errorf("%w: name is only accepted for create", ErrAgentValidation)
	}
	return arguments, nil
}

// @owner Jory — Agent MCP query and audited action contracts.
package logic

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"gateai_aicp/apps/backend/internal/mcpstats"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

var ErrAgentActionNotFound = errors.New("agent action not found")
var ErrAgentAuditWrite = errors.New("agent action audit write failed")
var ErrAgentActionContract = errors.New("agent action response violates final result contract")
var ErrAgentBusinessRule = errors.New("agent business rule blocked")

const agentRequirementChangeProjectionAction = "AGENT_REQUIREMENT_CHANGE"

type AgentAuditMeta struct {
	statsEffects      []mcpstats.Effect // Domain evidence already available in this transaction.
	ConfirmationMode  string
	AuthorizationNote string
	ActionID          string
	Tool              string
	Intent            string
	ResourceType      string
	ResourceID        string
	RequirementID     string
	ActionType        string
	SourceApp         string
	MCPClientID       string
	// IdempotencyKey T57（P0-2）：agent-mcp 对 {tool, arguments} 算出的内容哈希，单条写工具专用
	// （批量工具已有 import_batch_id，不需要也不使用这个字段）。非空时 withAgentActionTransaction
	// 会在真正执行前先查一遍：命中同一 actor 之前的成功记录就原样重放，不重新执行。
	// 命中条件按 ActionType 分两族，见 agentIdempotencyReplayPolicy。
	IdempotencyKey string
	// BatchToken F28：本次单条写调用隶属于哪张批次授权票。写进审计后，
	// 整批收口时才能按它把前面几条回捞出来，凑出汇总通知的清单。
	BatchToken string
	// TurnID 本轮 Lark 对话锚点，随审计落库供回捞（REQ-5209 / 2.4）。
	TurnID string
	// IdempotentReplay F27：本次是幂等命中重放，不是真正新建。
	//
	// 之前重放和新建在响应/审计上**完全无法区分**（都是 status=succeeded、
	// resultSummary="bug.create succeeded"）。2026-09-01 实测后果：同一份 20 行表格重复导入，
	// 模型据此回报「批量导入完成，成功 20 条」，而库里一条没新增、列表纹丝不动，用户以为坏了；
	// 审计上也像真创建了 20 次，事后追溯会失真。
	//
	// 只影响"如实标注"，不改变要不要重放的判断本身。
	IdempotentReplay bool
}

func (l *AgentMCPLogic) withAgentActionTransaction(
	meta AgentAuditMeta,
	execute func(*AgentMCPLogic) (*types.AgentActionResponse, error),
) (*types.AgentActionResponse, error) {
	if l == nil || l.lifecycle == nil || execute == nil {
		return nil, fmt.Errorf("%w: transaction is not configured", ErrAgentAuditWrite)
	}
	if key := strings.TrimSpace(meta.IdempotencyKey); key != "" {
		replayed, err := l.replayAgentActionByIdempotencyKey(key, meta.ActionType)
		if err != nil {
			return nil, err
		}
		if replayed != nil {
			// 命中：不重新跑 execute（不重复写库、不产生第二条业务记录），但把这次调用的
			// action_id 顶替进去、补一条新的审计记录指向同一份结果——
			// (1) toBackendWriteToolResult 校验"响应 action_id 必须等于本次请求 action_id"，
			//     原样返回旧 action_id 会被它误判成"响应对不上号"，报 DELIVERY_STATUS_UNKNOWN；
			// (2) 不补审计记录的话，模型拿着这次的 action_id 去查 codrive.action.result
			//     会查不到（旧记录挂的是旧 action_id）。
			// 唯一没做的是重新执行业务逻辑本身——这正是要堵的那个"重复创建"口子。
			replayedForThisCall := *replayed
			replayedForThisCall.ActionID = meta.ActionID
			replayedForThisCall.ResultRef = fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID)
			// F27：如实标注"这条是既有记录、本次没有新建"。
			// 必须注入 result **内部**：agent-mcp 的 mcpOutputSchemaForTool 只对 result 做
			// allowAdditiveObjectFields（递归 passthrough，明确允许后端加字段），而信封顶层是
			// 默认的 z.object——加在顶层会被 zod 静默 strip，模型根本看不到。
			replayedForThisCall.Result = withIdempotentReplayMark(replayedForThisCall.Result)
			meta.IdempotentReplay = true
			if strings.TrimSpace(meta.ResourceID) == "" {
				meta.ResourceID = agentActionResponseResourceID(&replayedForThisCall)
			}
			if err := l.insertAgentActionAudit(meta, &replayedForThisCall); err != nil {
				return nil, err
			}
			return &replayedForThisCall, nil
		}
	}
	var response *types.AgentActionResponse
	transactionErr := l.lifecycle.withSharedWebhookTransaction(func(txLifecycle *LifecycleAPILogic) error {
		// Agent 写动作中的映射和评论必须与最终审计共用事务；只替换当前动作的仓储，
		// 不改变普通 lifecycle 接口原有的事务行为。
		if txLifecycle != nil && txLifecycle.svcCtx != nil && txLifecycle.svcCtx.DefaultDB != nil {
			txSvc := txLifecycle.svcCtx.Clone()
			txSvc.KnowledgeMappingRepo = newAgentProjectKnowledgeMappingRepository(txLifecycle.svcCtx.DefaultDB)
			txSvc.CommentRepo = repo.NewCommentRepository(txLifecycle.svcCtx.DefaultDB)
			txLifecycle.svcCtx = txSvc
		}
		txLogic := *l
		txLogic.lifecycle = txLifecycle
		if txLifecycle != nil {
			txLogic.svcCtx = txLifecycle.svcCtx
		}
		var err error
		response, err = execute(&txLogic)
		if err != nil {
			return err
		}
		if response == nil {
			return fmt.Errorf("%w: response is required", ErrAgentActionContract)
		}
		if err := validateAgentActionResponse(meta, response); err != nil {
			return err
		}
		if response.Status != "succeeded" {
			return fmt.Errorf("%w: successful execute must return succeeded", ErrAgentActionContract)
		}
		if strings.TrimSpace(meta.ResourceID) == "" {
			meta.ResourceID = agentActionResponseResourceID(response)
		}
		return txLogic.insertAgentActionAudit(meta, response)
	})
	if transactionErr == nil {
		return response, nil
	}
	failedResponse := failedAgentActionResponse(meta.ActionID, transactionErr)
	failedMeta := sanitizeFailedAgentAuditMeta(meta, transactionErr)
	if auditErr := l.insertAgentActionAudit(failedMeta, failedResponse); auditErr != nil {
		return nil, errors.Join(transactionErr, fmt.Errorf("%w: %v", ErrAgentAuditWrite, auditErr))
	}
	return nil, transactionErr
}

// agentIdempotencyReplayPolicy 幂等重放按写动作的语义分两族。
//
// 内容哈希只说明"这次请求和上次长得一样"，说明不了"上次的结果还代表现在的状态"。
// 对创建类动作两者等价：同样的内容再建一次只会多出一条一模一样的记录，重放是对的
// （F27 已拍板：如实标注 idempotent_replay，但照样重放）。对改状态/转换/通知类动作
// 两者不等价：指派 A → 清空 → 再指派 A，第二次指派和第一次内容完全一样，却是一次
// 必须真执行的新意图。2026-09-10 前的实现对两族一视同仁、且没有任何时间界，test 库里
// 已经出过两起真事故：node.assign 隔 6 小时被重放、requirement.update「终止」隔 7 天被
// 重放（中间已恢复为进行中），需求至今仍是 ACTIVE 而模型回报"已终止"。
type agentIdempotencyReplayPolicy int

const (
	// agentIdempotencyReplayGuarded 改状态/转换/通知族：命中须同时满足
	// ① 原记录落在重放窗口内（AgentMCP.IdempotencyReplayWindowSeconds，默认 10 分钟）；
	// ② 原记录之后该资源没有任何后续审计（UI 写入、Agent 写入、失败尝试都算）。
	// ② 直接消灭"改成 B 再改回 A"这类窗口内误伤，① 兜底把扫描范围钉死。
	// 未登记的 ActionType 一律归这一族：漏登记只会少重放一次（改状态类重复执行本身无害），
	// 不会把一次真实意图静默吞掉。
	agentIdempotencyReplayGuarded agentIdempotencyReplayPolicy = iota
	// agentIdempotencyReplayAlways 创建族：维持 T57 原语义，不限时间、不看后续变更。
	agentIdempotencyReplayAlways
)

// agentIdempotencyCreateActionTypes 创建族的 ActionType 全集。新增创建类写工具时在这里登记；
// 不登记不会出错，只是它会按收紧族处理。
var agentIdempotencyCreateActionTypes = map[string]struct{}{
	"AGENT_ITERATION_CREATE": {}, "AGENT_ITERATION_BATCH": {},
	"AGENT_WORK_ITEM_ARTIFACT_CREATE_TEXT": {},
	"AGENT_WORK_ITEM_ARTIFACT_CREATE_LINK": {},
	"AGENT_MISSION_ARTIFACT_CREATE_TEXT":   {},
	"AGENT_MISSION_ARTIFACT_CREATE_LINK":   {},
	"AGENT_BUG_ARTIFACT_CREATE_LINK":       {},

	"AGENT_MISSION_CREATE":          {},
	"AGENT_BUG_CREATE":              {},
	"AGENT_REQUIREMENT_CREATE":      {},
	"AGENT_WORK_ITEM_CREATE":        {},
	"AGENT_PROJECT_CREATE":          {},
	"AGENT_COMMENT_SAVE":            {},
	"AGENT_ACTIVITY_CREATE":         {},
	"AGENT_ARTIFACT_UPLOAD":         {},
	"AGENT_MISSION_DOCUMENT_UPLOAD": {},
	"AGENT_BUG_DOCUMENT_UPLOAD":     {},
	"AGENT_PROJECT_MATERIAL_UPLOAD": {},
}

func agentIdempotencyReplayPolicyFor(actionType string) agentIdempotencyReplayPolicy {
	if _, ok := agentIdempotencyCreateActionTypes[strings.TrimSpace(actionType)]; ok {
		return agentIdempotencyReplayAlways
	}
	return agentIdempotencyReplayGuarded
}

func (l *AgentMCPLogic) agentIdempotencyReplayWindow() time.Duration {
	if l == nil || l.svcCtx == nil {
		return 10 * time.Minute
	}
	return l.svcCtx.ConfPtr().AgentMCPIdempotencyReplayWindow()
}

// replayAgentActionByIdempotencyKey T57（P0-2）：单条写工具的幂等重放，与批量工具的
// replayAgentBugBatchCreate 同一条纪律——命中且是成功记录就原样返回，不重新执行、不重复写库；
// 没命中返回 (nil, nil) 让调用方按正常流程继续；命中了但上次是失败状态不算命中，同样放行重跑
// （失败没有产生真实副作用，没有可重放的理由拦它）。真的查询/解码出错就原样把 error 抛出去
// （不是静默放过重新执行——这条查重逻辑本身出问题应该被看见，而不是悄悄失效）。
// 命中的判定条件按 actionType 分族，见 agentIdempotencyReplayPolicy。
func (l *AgentMCPLogic) replayAgentActionByIdempotencyKey(idempotencyKey, actionType string) (*types.AgentActionResponse, error) {
	// Versioned Mission commands must reauthorize under their domain lock;
	// the generic audit receipt is not a current-authority decision.
	if actionType == "AGENT_MISSION_RESULT" || actionType == "AGENT_MISSION_ACTION" {
		return nil, nil
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	policy := agentIdempotencyReplayPolicyFor(actionType)
	var since time.Time
	if policy == agentIdempotencyReplayGuarded {
		since = l.nowFunc().Add(-l.agentIdempotencyReplayWindow())
	}
	row, err := l.findAgentActionByIdempotencyKey(idempotencyKey, actorID, since)
	if err != nil || row == nil {
		return nil, err
	}
	if policy == agentIdempotencyReplayGuarded {
		// 原记录的 resource_type/resource_id 是当时写审计时定下的（创建类由响应回填，
		// 改状态类一开始就有），比本次 meta 里的更可靠——本次 meta 的 ResourceID 在
		// 执行前可能还是空的。
		touched, err := l.svcCtx.AuditLogsModel.HasResourceAuditAfter(l.ctx, row.ResourceType, row.ResourceId.String, row.CreatedAt)
		if err != nil {
			return nil, err
		}
		if touched {
			return nil, nil
		}
	}
	// 复用 GetActionResult 已经在用的同一个解码器（agentActionResponseFromAudit，
	// agent_mcp_requirement_logic.go）——它比自己重写一遍更值得信任：处理了历史时间戳格式
	// 归一化、changeRecords 新旧字段名兼容这些细节，没有理由另起一份、另担一份维护成本。
	// 它需要外部传入 actionID（自己不从 context 里抠），这里先取出这条记录当初存的那个。
	storedActionID, err := agentAuditContextActionID(row)
	if err != nil {
		return nil, err
	}
	replayed, err := agentActionResponseFromAudit(row, storedActionID)
	if err != nil {
		return nil, err
	}
	if replayed == nil || replayed.Status != "succeeded" {
		return nil, nil
	}
	return replayed, nil
}

// agentAuditContextActionID 只抠出 context JSON 里的 actionId 一个字段，供
// replayAgentActionByIdempotencyKey 喂给 agentActionResponseFromAudit——按 actionId
// 查找时（GetActionResult）调用方本来就手握这个值，不需要从 context 里现挖；
// 但按 idempotencyKey 查找时恰恰相反，只有 context 里存的这份是权威来源。
func agentAuditContextActionID(row *model.AuditLogs) (string, error) {
	if row == nil {
		return "", fmt.Errorf("%w: audit row is required", ErrAgentAuditWrite)
	}
	var stored struct {
		ActionID string `json:"actionId"`
	}
	if err := json.Unmarshal([]byte(row.Context), &stored); err != nil {
		return "", fmt.Errorf("%w: decode idempotent replay context: %v", ErrAgentAuditWrite, err)
	}
	return strings.TrimSpace(stored.ActionID), nil
}

func (l *AgentMCPLogic) findAgentActionByIdempotencyKey(idempotencyKey, actorID string, since time.Time) (*model.AuditLogs, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil {
		return nil, nil
	}
	row, err := l.svcCtx.AuditLogsModel.FindByAgentIdempotencyKey(l.ctx, idempotencyKey, actorID, since)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return row, nil
}

func sanitizeFailedAgentAuditMeta(meta AgentAuditMeta, actionErr error) AgentAuditMeta {
	resourceID := strings.TrimSpace(meta.ResourceID)
	if resourceID == "" {
		return meta
	}
	if _, err := uuid.Parse(resourceID); err == nil {
		return meta
	}
	message := strings.ToLower(actionErr.Error())
	if errors.Is(actionErr, model.ErrNotFound) || errors.Is(actionErr, ErrProjectNotFound) ||
		errors.Is(actionErr, ErrAgentValidation) || errors.Is(actionErr, ErrProjectValidation) ||
		strings.Contains(message, "sqlstate 22p02") || strings.Contains(message, "invalid input syntax for type uuid") {
		meta.ResourceID = ""
	}
	return meta
}

// EnsureFailedActionAudit makes a rejected final write queryable by action_id.
// Transactional failures are already recorded by withAgentActionTransaction;
// validation or authorization failures that happen before the transaction get
// a minimal actor-scoped audit without linking an unverified resource target.
func (l *AgentMCPLogic) EnsureFailedActionAudit(mcpContext types.AgentMCPContext, actionErr error) error {
	if actionErr == nil || errors.Is(actionErr, ErrAgentAuditWrite) {
		return nil
	}
	if err := validateAgentMCPContext(mcpContext, true); err != nil {
		return nil
	}
	if _, err := agentmcp.ParseActionIDIssuedAt(mcpContext.ActionID); err != nil {
		return nil
	}
	meta, ok := agentFailedActionAuditMeta(mcpContext)
	if !ok {
		return nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil {
		return fmt.Errorf("%w: audit model is not configured", ErrAgentAuditWrite)
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if _, err := l.svcCtx.AuditLogsModel.FindByAgentActionID(l.ctx, mcpContext.ActionID, actorID); err == nil {
		return nil
	} else if !errors.Is(err, model.ErrNotFound) {
		return fmt.Errorf("%w: lookup failed action audit: %v", ErrAgentAuditWrite, err)
	}
	return l.insertAgentActionAudit(meta, failedAgentActionResponse(mcpContext.ActionID, actionErr))
}

func agentFailedActionAuditMeta(mcpContext types.AgentMCPContext) (AgentAuditMeta, bool) {
	type metadata struct {
		intent       string
		resourceType string
		actionType   string
	}
	byTool := map[string]metadata{
		"codrive.topic.save":                {"topic.save", "TOPIC", "AGENT_TOPIC_SAVE_FAILED"},
		"codrive.discussion.save":           {"discussion.save", "TOPIC", "AGENT_DISCUSSION_SAVE"},
		"codrive.knowledge.material.save":   {"knowledge.material.save", "KNOWLEDGE", "AGENT_KNOWLEDGE_MATERIAL_SAVE"},
		"codrive.feedback.save":             {"feedback.save", "FEEDBACK", "AGENT_FEEDBACK_SAVE"},
		"codrive.feedback.act":              {"feedback.act", "FEEDBACK", "AGENT_FEEDBACK_ACT"},
		"codrive.iteration.save":            {"iteration.save", "ITERATION", "AGENT_ITERATION_UPDATE"},
		"codrive.artifact.delete":           {"artifact.delete", "ARTIFACT", "AGENT_ARTIFACT_REMOVE_FAILED"},
		"codrive.artifact.save":             {"artifact.save", "ARTIFACT", "AGENT_ARTIFACT_SAVE_FAILED"},
		"codrive.mission.create":            {"mission.create", "MISSION", "AGENT_MISSION_CREATE"},
		"codrive.mission.update":            {"mission.update", "MISSION", "AGENT_MISSION_UPDATE"},
		"codrive.mission.delete":            {"mission.delete", "MISSION", "AGENT_MISSION_DELETE"},
		"codrive.mission.act":               {"mission.act", "MISSION", "AGENT_MISSION_ACTION"},
		"codrive.project.create":            {"project.create", "PROJECT", "AGENT_PROJECT_CREATE"},
		"codrive.project.update":            {"project.update", "PROJECT", "AGENT_PROJECT_UPDATE"},
		"codrive.project.requirements.link": {"project.requirements.link", "PROJECT", "AGENT_PROJECT_REQUIREMENTS_LINK"},
		"codrive.requirement.create":        {"requirement.create", "REQUIREMENT", "AGENT_REQUIREMENT_CREATE"},
		"codrive.requirement.update":        {"requirement.update", "REQUIREMENT", "AGENT_REQUIREMENT_UPDATE"},
		"codrive.project.delete":            {"project.delete", "PROJECT", "AGENT_PROJECT_DELETE"},
		"codrive.bug.delete":                {"bug.delete", "BUG", "AGENT_BUG_DELETE"},
		"codrive.requirement.delete":        {"requirement.delete", "REQUIREMENT", "AGENT_REQUIREMENT_DELETE"},
		"codrive.requirement.switch_type":   {"requirement.switch_type", "REQUIREMENT", "AGENT_REQUIREMENT_SWITCH_TYPE"},
		"codrive.node.assign":               {"node.assign", "REQUIREMENT", "AGENT_NODE_ASSIGN"},
		"codrive.work_item.create":          {"work_item.create", "WORK_ITEM", "AGENT_WORK_ITEM_CREATE"},
		"codrive.work_item.delete":          {"work_item.delete", "WORK_ITEM", "AGENT_WORK_ITEM_DELETE"},
		"codrive.work_item.update":          {"work_item.update", "WORK_ITEM", "AGENT_WORK_ITEM_UPDATE"},
		"codrive.node.transition":           {"node.transition", "NODE", "AGENT_NODE_COMPLETE"},
		"codrive.stage.advance":             {"stage.advance", "NODE", "AGENT_STAGE_ADVANCE"},
		"codrive.gate.pass":                 {"gate.pass", "NODE", "AGENT_GATE_PASS"},
		"codrive.bug.create":                {"bug.create", "BUG", "AGENT_BUG_CREATE"},
		"codrive.comment.save":              {"comment.save", "COMMENT", "AGENT_COMMENT_SAVE"},
		"codrive.bug.update":                {"bug.update", "BUG", "AGENT_BUG_UPDATE"},
		"codrive.bug.remind":                {"bug.remind", "BUG", "AGENT_BUG_REMIND"},
	}
	value, ok := byTool[strings.TrimSpace(mcpContext.MCPTool)]
	if !ok {
		return AgentAuditMeta{}, false
	}
	return AgentAuditMeta{
		ActionID: mcpContext.ActionID, Tool: mcpContext.MCPTool, Intent: value.intent,
		ResourceType: value.resourceType, ActionType: value.actionType,
		SourceApp: mcpContext.SourceApp, MCPClientID: mcpContext.MCPClientID, ConfirmationMode: mcpContext.ConfirmationMode, AuthorizationNote: mcpContext.AuthorizationNote,
	}, true
}

func agentActionResponseResourceID(response *types.AgentActionResponse) string {
	if response == nil {
		return ""
	}
	result, ok := response.Result.(map[string]any)
	if !ok {
		return ""
	}
	return strings.TrimSpace(agentAuditStringValue(result["id"]))
}

func (l *AgentMCPLogic) insertAgentActionAudit(meta AgentAuditMeta, response *types.AgentActionResponse) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil {
		return fmt.Errorf("%w: audit model is not configured", ErrAgentAuditWrite)
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	if response == nil {
		return fmt.Errorf("%w: response is required", ErrAgentAuditWrite)
	}
	if err := validateAgentActionResponse(meta, response); err != nil {
		return err
	}
	changeRecords := response.ChangeRecords
	if changeRecords == nil {
		changeRecords = []types.AgentChangeRecord{}
	}
	changeRecordSummaries := l.agentChangeRecordSummaries(changeRecords)
	resultRef := strings.TrimSpace(response.ResultRef)
	if resultRef == "" {
		resultRef = fmt.Sprintf("/api/agent/actions/%s/result", meta.ActionID)
	}
	sourceApp := strings.TrimSpace(meta.SourceApp)
	if sourceApp == "" {
		sourceApp = "agent-mcp"
	}
	requirementID := l.resolveAgentAuditRequirementID(meta, response)
	// Existing change-record pages render list items as strings. Keep that
	// display contract in changeRecords while retaining the typed MCP result
	// contract separately for action.result and audit.search.
	auditContext := map[string]any{
		"via":                 "agent",
		"sourceApp":           sourceApp,
		"resultSchemaVersion": 1,
		"actionId":            strings.TrimSpace(meta.ActionID),
		"intent":              strings.TrimSpace(meta.Intent),
		"mcpTool":             strings.TrimSpace(meta.Tool),
		"executionStatus":     response.Status,
		"resultSummary":       agentActionResultSummary(meta, response),
		"resultRef":           resultRef,
		"result":              response.Result,
		"changeRecords":       changeRecordSummaries,
		"agentChangeRecords":  changeRecords,
	}
	if callID := mcpstats.CallID(l.ctx); callID != "" && response.OK {
		auditContext["mcpCallId"] = callID
		auditContext["mcpOrigin"] = "external"
		auditContext["effectSchemaVersion"] = 1
		if meta.IdempotentReplay {
			auditContext["objectEffects"] = []mcpstats.Effect{}
		} else if meta.statsEffects != nil {
			auditContext["objectEffects"] = meta.statsEffects
		} else if effects, known := mcpstats.Effects(meta.ResourceType, meta.ResourceID, meta.Intent, meta.ActionType, response); known {
			auditContext["objectEffects"] = effects
		}
	}
	if meta.ConfirmationMode == "preauthorized" {
		auditContext["confirmationMode"] = meta.ConfirmationMode
		auditContext["authorizationNote"] = meta.AuthorizationNote
	}
	if requirementID != "" {
		auditContext["requirementId"] = requirementID
	}
	if mcpClientID := strings.TrimSpace(meta.MCPClientID); mcpClientID != "" {
		auditContext["mcpClientId"] = mcpClientID
	}
	if idempotencyKey := strings.TrimSpace(meta.IdempotencyKey); idempotencyKey != "" {
		auditContext["idempotencyKey"] = idempotencyKey
	}
	// F27：幂等命中的审计要能和真正的新建区分开，否则事后追溯会把 N 次重放算成 N 次创建。
	if meta.IdempotentReplay {
		auditContext["idempotentReplay"] = true
	}
	// F28：批次归属。整批收口发汇总通知时按它回捞前面几条，也让事后能看出
	// "这 20 条是同一批导入的"而不是 20 次孤立创建。
	if batchToken := strings.TrimSpace(meta.BatchToken); batchToken != "" {
		auditContext["batchToken"] = batchToken
	}
	// 本轮锚点：Lark worker 按它回捞这一轮写了哪些对象（REQ-5209 / 2.4）。
	// 只在有值时写——通用 MCP 客户端不经过 limen，不该给它们凭空造一个字段。
	if turnID := strings.TrimSpace(meta.TurnID); turnID != "" {
		auditContext["turnId"] = turnID
	}
	if response.Error != nil {
		auditContext["error"] = response.Error
	}
	resourceID := strings.TrimSpace(meta.ResourceID)
	if resourceID != "" && (meta.ResourceType == "TOPIC" || meta.ResourceType == "KNOWLEDGE") {
		if _, err := uuid.Parse(resourceID); err != nil {
			// Mongo/Nexus IDs are not PostgreSQL UUIDs. Preserve the original
			// reference in the audit context without changing the UUID column.
			auditContext["externalResourceId"] = resourceID
			resourceID = ""
		}
	}
	payload, err := json.Marshal(auditContext)
	if err != nil {
		return fmt.Errorf("%w: encode context: %v", ErrAgentAuditWrite, err)
	}
	now := time.Now()
	if l.now != nil {
		now = l.now()
	}
	if err := l.insertAgentAuditRow(meta.ResourceType, resourceID, meta.ActionType, actorID, string(payload), now); err != nil {
		return err
	}
	if !shouldProjectAgentRequirementChange(meta, requirementID) {
		return nil
	}
	return l.insertAgentRequirementChangeProjection(meta, requirementID, actorID, auditContext, now)
}

func (l *AgentMCPLogic) insertAgentAuditRow(resourceType, resourceID, actionType, actorID, contextPayload string, createdAt time.Time) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil {
		return fmt.Errorf("%w: audit model is not configured", ErrAgentAuditWrite)
	}
	_, err := l.svcCtx.AuditLogsModel.Insert(l.ctx, &model.AuditLogs{
		ResourceType: strings.TrimSpace(resourceType),
		ResourceId:   nullableAgentAuditString(resourceID),
		ActionType:   strings.TrimSpace(actionType),
		ActorId:      nullableAgentAuditString(actorID),
		PrevState:    "{}",
		Context:      contextPayload,
		CreatedAt:    createdAt,
	})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrAgentAuditWrite, err)
	}
	return nil
}

func shouldProjectAgentRequirementChange(meta AgentAuditMeta, requirementID string) bool {
	requirementID = strings.TrimSpace(requirementID)
	if requirementID == "" || strings.EqualFold(strings.TrimSpace(meta.ActionType), agentRequirementChangeProjectionAction) {
		return false
	}
	return !strings.EqualFold(strings.TrimSpace(meta.ResourceType), "REQUIREMENT") ||
		strings.TrimSpace(meta.ResourceID) != requirementID
}

// insertAgentRequirementChangeProjection makes a child-resource MCP write
// visible in the existing requirement change-record tab without changing its
// resource-scoped query. The canonical action audit remains on the child.
func (l *AgentMCPLogic) insertAgentRequirementChangeProjection(
	meta AgentAuditMeta,
	requirementID string,
	actorID string,
	auditContext map[string]any,
	createdAt time.Time,
) error {
	projection := map[string]any{
		"via":                         "agent",
		"sourceApp":                   auditContext["sourceApp"],
		"sourceActionId":              strings.TrimSpace(meta.ActionID),
		"intent":                      auditContext["intent"],
		"mcpTool":                     auditContext["mcpTool"],
		"executionStatus":             auditContext["executionStatus"],
		"resultSummary":               auditContext["resultSummary"],
		"changeRecords":               auditContext["changeRecords"],
		"requirementChangeProjection": true,
		"sourceResourceType":          strings.TrimSpace(meta.ResourceType),
		"sourceResourceId":            strings.TrimSpace(meta.ResourceID),
	}
	if value, ok := auditContext["mcpClientId"]; ok {
		projection["mcpClientId"] = value
	}
	payload, err := json.Marshal(projection)
	if err != nil {
		return fmt.Errorf("%w: encode requirement change projection: %v", ErrAgentAuditWrite, err)
	}
	return l.insertAgentAuditRow(
		"REQUIREMENT",
		requirementID,
		agentRequirementChangeProjectionAction,
		actorID,
		string(payload),
		createdAt,
	)
}

func (l *AgentMCPLogic) resolveAgentAuditRequirementID(meta AgentAuditMeta, response *types.AgentActionResponse) string {
	if requirementID := strings.TrimSpace(meta.RequirementID); requirementID != "" {
		return requirementID
	}
	if requirementID := agentActionResponseRequirementID(response); requirementID != "" {
		return requirementID
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return ""
	}
	resourceID := strings.TrimSpace(meta.ResourceID)
	if resourceID == "" {
		return ""
	}
	var relation struct {
		RequirementID string `gorm:"column:requirement_id"`
	}
	var table string
	switch strings.ToUpper(strings.TrimSpace(meta.ResourceType)) {
	case "NODE":
		table = "requirement_nodes"
	case "WORK_ITEM":
		table = "work_items"
	case "BUG":
		table = "bugs"
	default:
		return ""
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).
		Select("requirement_id").
		Where("id = ? AND deleted_at IS NULL", resourceID).
		Take(&relation).Error; err != nil {
		return ""
	}
	return strings.TrimSpace(relation.RequirementID)
}

func (l *AgentMCPLogic) agentChangeRecordSummaries(records []types.AgentChangeRecord) []string {
	userNames := map[string]string{}
	userIDs := make(map[string]struct{})
	for _, record := range records {
		if !isAgentAuditUserField(record.Field) {
			continue
		}
		collectAgentAuditUserIDs(record.Before, userIDs)
		collectAgentAuditUserIDs(record.After, userIDs)
	}
	if len(userIDs) > 0 && l != nil && l.svcCtx != nil && l.svcCtx.UsersModel != nil {
		ids := make([]string, 0, len(userIDs))
		for id := range userIDs {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		if users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, ids); err == nil {
			for _, user := range users {
				if user != nil && strings.TrimSpace(user.Id) != "" && strings.TrimSpace(user.Username) != "" {
					userNames[strings.TrimSpace(user.Id)] = strings.TrimSpace(user.Username)
				}
			}
		}
	}
	return formatAgentChangeRecordSummaries(records, userNames)
}

func collectAgentAuditUserIDs(value any, result map[string]struct{}) {
	switch typed := normalizeAgentAuditDisplayValue(value).(type) {
	case string:
		if id := strings.TrimSpace(typed); id != "" {
			result[id] = struct{}{}
		}
	case []any:
		for _, item := range typed {
			collectAgentAuditUserIDs(item, result)
		}
	case map[string]any:
		for _, key := range []string{"users", "user_id", "userId"} {
			if nested, exists := typed[key]; exists {
				collectAgentAuditUserIDs(nested, result)
			}
		}
	}
}

func formatAgentChangeRecordSummaries(records []types.AgentChangeRecord, userNames map[string]string) []string {
	summaries := make([]string, 0, len(records))
	for _, record := range records {
		field := strings.TrimSpace(record.Field)
		label := agentAuditChangeFieldLabel(field)
		after := formatAgentAuditChangeValue(field, record.After, userNames)
		if strings.HasSuffix(strings.ToLower(field), ".created") {
			summaries = append(summaries, fmt.Sprintf("%s：%s", label, after))
			continue
		}
		before := formatAgentAuditChangeValue(field, record.Before, userNames)
		summaries = append(summaries, fmt.Sprintf("%s：%s → %s", label, before, after))
	}
	return summaries
}

func agentAuditChangeFieldLabel(field string) string {
	normalized := strings.ToLower(strings.TrimSpace(field))
	switch normalized {
	case "project.created":
		return "创建项目"
	case "requirement.created":
		return "创建需求"
	case "work_item.created":
		return "创建任务"
	case "name":
		return "名称"
	case "title":
		return "标题"
	case "description":
		return "描述"
	case "priority":
		return "优先级"
	case "assignee_user_id", "owner_user_id", "owner_user_ids":
		return "负责人"
	case "status":
		return "状态"
	case "planned_start_at":
		return "计划开始时间"
	case "planned_end_at":
		return "计划结束时间"
	case "estimate_days":
		return "预估工期"
	case "expected_go_live":
		return "预计上线时间"
	case "members":
		return "需求成员"
	case "space_id":
		return "空间"
	case "lead_business_id":
		return "主业务线"
	case "business_id", "business_ids":
		return "业务线"
	case "project_source":
		return "项目来源"
	case "fiscal_quarter":
		return "财季"
	case "background":
		return "项目背景"
	case "include_scope":
		return "包含范围"
	case "exclude_scope":
		return "排除范围"
	case "business_goal":
		return "业务目标"
	case "positioning":
		return "项目定位"
	case "benefit_achievement":
		return "收益达成"
	case "project_type":
		return "项目类型"
	case "project_level":
		return "项目等级"
	case "project_closed":
		return "项目关闭状态"
	case "planned_delivery_date":
		return "计划交付日期"
	case "planned_closed_date":
		return "计划关闭日期"
	case "approval_date":
		return "审批日期"
	case "closed_date":
		return "关闭日期"
	case "node.status":
		return "节点状态"
	case "requirement.status":
		return "需求状态"
	case "requirement.current_phase_code":
		return "当前阶段"
	case "bug.status":
		return "Bug 状态"
	case "bug.assignee_user_ids":
		return "Bug 负责人"
	case "bug.resolution":
		return "Bug 解决信息"
	case "bug.remind":
		return "Bug 催办"
	}
	if strings.HasPrefix(normalized, "nodes.") && strings.HasSuffix(normalized, ".members") {
		return "节点成员"
	}
	if strings.HasPrefix(normalized, "work_items.") && strings.HasSuffix(normalized, ".status") {
		return "关联任务状态"
	}
	if field == "" {
		return "变更"
	}
	return field
}

func isAgentAuditUserField(field string) bool {
	normalized := strings.ToLower(strings.TrimSpace(field))
	return strings.Contains(normalized, "assignee_user_id") ||
		strings.Contains(normalized, "owner_user_id") ||
		strings.Contains(normalized, "member_user_id") ||
		normalized == "members" ||
		(strings.HasPrefix(normalized, "nodes.") && strings.HasSuffix(normalized, ".members"))
}

func formatAgentAuditChangeValue(field string, value any, userNames map[string]string) string {
	normalized := normalizeAgentAuditDisplayValue(value)
	if normalized == nil {
		return "未设置"
	}
	switch typed := normalized.(type) {
	case string:
		text := strings.TrimSpace(typed)
		if text == "" {
			if isAgentAuditUserField(field) {
				return "未分配"
			}
			return "未设置"
		}
		if isAgentAuditUserField(field) {
			if name := strings.TrimSpace(userNames[text]); name != "" {
				return name
			}
		}
		if strings.Contains(strings.ToLower(field), "status") {
			return agentAuditStatusLabel(text)
		}
		return text
	case []any:
		if len(typed) == 0 {
			if isAgentAuditUserField(field) {
				return "未分配"
			}
			return "未设置"
		}
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			values = append(values, formatAgentAuditChangeValue(field, item, userNames))
		}
		return strings.Join(values, "、")
	case map[string]any:
		if strings.EqualFold(strings.TrimSpace(field), "bug.remind") {
			if name := strings.TrimSpace(agentAuditStringValue(typed["target_user_name"])); name != "" {
				return "已发送给 " + name
			}
			return agentAuditStringValue(typed["sent"])
		}
		if strings.EqualFold(strings.TrimSpace(field), "members") {
			role := strings.TrimSpace(agentAuditStringValue(typed["roleKey"]))
			users := formatAgentAuditChangeValue(field, typed["users"], userNames)
			if role != "" {
				return fmt.Sprintf("%s：%s", role, users)
			}
			return users
		}
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(field)), ".created") {
			for _, key := range []string{"title", "name", "bug_no", "id"} {
				if text := strings.TrimSpace(agentAuditStringValue(typed[key])); text != "" {
					return text
				}
			}
		}
		payload, err := json.Marshal(typed)
		if err == nil {
			return string(payload)
		}
	default:
		return fmt.Sprintf("%v", typed)
	}
	return "未设置"
}

func normalizeAgentAuditDisplayValue(value any) any {
	if value == nil {
		return nil
	}
	payload, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var normalized any
	if json.Unmarshal(payload, &normalized) != nil {
		return value
	}
	return normalized
}

func agentAuditStatusLabel(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "pending", "todo":
		return "待处理"
	case "in_progress", "processing", "active":
		return "进行中"
	case "done", "completed", "closed":
		return "已完成"
	case "skipped":
		return "已跳过"
	case "terminated", "cancelled", "canceled":
		return "已终止"
	default:
		return value
	}
}

// ensureAgentActionResultReadable keeps action existence private while allowing
// the actor and users who can read the related requirement audit trail to
// recover the final result.
func (l *AgentMCPLogic) ensureAgentActionResultReadable(row *model.AuditLogs, actorID string) error {
	if row == nil {
		return ErrAgentActionNotFound
	}
	if nullableString(row.ActorId) == strings.TrimSpace(actorID) {
		return nil
	}
	requirementID, err := l.agentAuditRequirementID(row)
	if err != nil {
		if errors.Is(err, model.ErrNotFound) {
			return ErrAgentActionNotFound
		}
		return err
	}
	if requirementID == "" {
		return ErrAgentActionNotFound
	}
	if err := l.lifecycle.EnsureRequirementReadable(requirementID); err != nil {
		if errors.Is(err, ErrAgentRequirementPermissionDenied) || errors.Is(err, model.ErrNotFound) {
			return ErrAgentActionNotFound
		}
		return err
	}
	return nil
}

func (l *AgentMCPLogic) agentAuditRequirementID(row *model.AuditLogs) (string, error) {
	if row == nil {
		return "", nil
	}
	if strings.EqualFold(strings.TrimSpace(row.ResourceType), "REQUIREMENT") {
		return strings.TrimSpace(nullableString(row.ResourceId)), nil
	}
	if requirementID := agentAuditResultRequirementID(row.Context); requirementID != "" {
		return requirementID, nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || !row.ResourceId.Valid {
		return "", nil
	}
	var relation struct {
		RequirementID string `gorm:"column:requirement_id"`
	}
	resourceID := strings.TrimSpace(row.ResourceId.String)
	switch strings.ToUpper(strings.TrimSpace(row.ResourceType)) {
	case "NODE":
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").
			Select("requirement_id").Where("id = ? AND deleted_at IS NULL", resourceID).
			Scan(&relation).Error; err != nil {
			return "", err
		}
	case "WORK_ITEM":
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("work_items").
			Select("requirement_id").Where("id = ? AND deleted_at IS NULL", resourceID).
			Scan(&relation).Error; err != nil {
			return "", err
		}
	case "BUG":
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bugs").
			Select("requirement_id").Where("id = ? AND deleted_at IS NULL", resourceID).
			Scan(&relation).Error; err != nil {
			return "", err
		}
	default:
		return "", nil
	}
	return strings.TrimSpace(relation.RequirementID), nil
}

func agentAuditResultRequirementID(rawContext string) string {
	var payload struct {
		RequirementID string          `json:"requirementId"`
		Result        json.RawMessage `json:"result"`
	}
	if json.Unmarshal([]byte(rawContext), &payload) != nil {
		return ""
	}
	if requirementID := strings.TrimSpace(payload.RequirementID); requirementID != "" {
		return requirementID
	}
	if len(payload.Result) == 0 {
		return ""
	}
	var result struct {
		RequirementID string `json:"requirement_id"`
		Target        struct {
			RequirementID string `json:"requirement_id"`
		} `json:"target"`
	}
	if json.Unmarshal(payload.Result, &result) != nil {
		return ""
	}
	if requirementID := strings.TrimSpace(result.RequirementID); requirementID != "" {
		return requirementID
	}
	return strings.TrimSpace(result.Target.RequirementID)
}

func agentActionResponseRequirementID(response *types.AgentActionResponse) string {
	if response == nil || response.Result == nil {
		return ""
	}
	payload, err := json.Marshal(map[string]any{"result": response.Result})
	if err != nil {
		return ""
	}
	return agentAuditResultRequirementID(string(payload))
}

func validateAgentActionResponse(meta AgentAuditMeta, response *types.AgentActionResponse) error {
	if response == nil {
		return fmt.Errorf("%w: response is required", ErrAgentActionContract)
	}
	metaActionID := strings.TrimSpace(meta.ActionID)
	responseActionID := strings.TrimSpace(response.ActionID)
	if metaActionID == "" || responseActionID == "" || responseActionID != metaActionID {
		return fmt.Errorf("%w: response action_id must match audit action_id", ErrAgentActionContract)
	}
	switch response.Status {
	case "succeeded":
		if !response.OK {
			return fmt.Errorf("%w: succeeded response must set ok=true", ErrAgentActionContract)
		}
	case "failed":
		if response.OK {
			return fmt.Errorf("%w: failed response must set ok=false", ErrAgentActionContract)
		}
	default:
		return fmt.Errorf("%w: execution status must be succeeded or failed", ErrAgentActionContract)
	}
	return nil
}

func nullableAgentAuditString(value string) sql.NullString {
	value = strings.TrimSpace(value)
	return sql.NullString{String: value, Valid: value != ""}
}

// withIdempotentReplayMark F27：给幂等重放的结果打上"这是既有记录、本次未新建"的标记。
//
// 只在 result 本身是 JSON 对象时注入（重放结果由 audit context 反序列化而来，正常就是
// map[string]any）；不是对象就原样返回——标注是锦上添花，绝不能因为它让重放本身失败。
// 不修改传入的 map，返回浅拷贝，避免影响调用方持有的同一份引用。
func withIdempotentReplayMark(result any) any {
	source, ok := result.(map[string]any)
	if !ok {
		return result
	}
	marked := make(map[string]any, len(source)+2)
	for key, value := range source {
		marked[key] = value
	}
	marked["idempotent_replay"] = true
	marked["created"] = false
	return marked
}

func agentActionResultSummary(meta AgentAuditMeta, response *types.AgentActionResponse) string {
	if response != nil && response.Status == "failed" && response.Error != nil {
		if message := strings.TrimSpace(response.Error.Message); message != "" {
			return message
		}
	}
	intent := strings.TrimSpace(meta.Intent)
	if intent == "" {
		intent = strings.TrimSpace(meta.Tool)
	}
	if intent == "" {
		intent = "agent action"
	}
	if meta.IdempotentReplay {
		// F27：模型读这句来判断该怎么写回执。措辞要让"没有新建"这件事无法被误读成"创建成功"。
		return fmt.Sprintf("%s idempotent-replay: existing record returned, nothing was created", intent)
	}
	return fmt.Sprintf("%s %s", intent, response.Status)
}

func failedAgentActionResponse(actionID string, err error) *types.AgentActionResponse {
	return &types.AgentActionResponse{
		OK:            false,
		Status:        "failed",
		ActionID:      strings.TrimSpace(actionID),
		Result:        nil,
		ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", strings.TrimSpace(actionID)),
		Error:         agentActionErrorFromError(err),
		ChangeRecords: []types.AgentChangeRecord{},
	}
}

func agentActionErrorFromError(err error) *types.AgentActionError {
	classification := ClassifyAgentMCPError(err)
	return &types.AgentActionError{
		Code:    classification.Code,
		Message: err.Error(),
		Details: classification.Details,
	}
}

// agentBatchCreatedRow 是从审计里回捞出来的一条"批次内已建成的单据"，
// 需求/Bug 两侧的汇总通知清单都由它转换而来（字段同构：id + 单号 + 标题）。
type agentBatchCreatedRow struct {
	ID    string
	No    string
	Title string
}

// agentBatchSummaryLookupLimit 回捞上限。批次票 size 受批量上限约束（当前 20），
// 取 100 留足余量，又不至于在异常数据下把整表拖出来。
const agentBatchSummaryLookupLimit = 100

// collectAgentBatchCreatedRowsByToken F28：按批次票把这一批**已落库**的写动作捞回来。
//
// 为什么要回捞：F25 把批量建单改成 subagent 逐条调单条工具，后端一次只看得到一条，
// 拿不到整批。前面几条各自的事务早已提交、审计也已落库，按批次票查得到；
// **当前这条还在调用方的事务里，查不到，由调用方手工补在清单末尾**。
//
// 任何失败都只返回已拿到的部分而不报错——汇总通知是锦上添花，
// 绝不能因为它让建单本身失败。
func (l *AgentMCPLogic) collectAgentBatchCreatedRowsByToken(batchToken, intent string) []agentBatchCreatedRow {
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil {
		return nil
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil
	}
	logs, err := l.svcCtx.AuditLogsModel.FindAgentActionsByBatchToken(l.ctx, batchToken, actorID, agentBatchSummaryLookupLimit)
	if err != nil {
		logx.Errorf("F28 汇总通知回捞批次失败（不阻断建单）batchToken=%s: %v", batchToken, err)
		return nil
	}
	return parseAgentBatchCreatedRows(logs, intent)
}

// parseAgentBatchCreatedRows 从审计行还原批次清单：只认同一意图的新建、跳过 F27 幂等重放、
// 按资源 ID 去重。拆成纯函数是为了能不依赖数据库直接用例覆盖这几条过滤规则。
func parseAgentBatchCreatedRows(logs []*model.AuditLogs, intent string) []agentBatchCreatedRow {
	rows := make([]agentBatchCreatedRow, 0, len(logs))
	seen := make(map[string]struct{}, len(logs))
	for _, log := range logs {
		if log == nil {
			continue
		}
		var stored struct {
			Intent           string `json:"intent"`
			IdempotentReplay bool   `json:"idempotentReplay"`
			Result           struct {
				ID            string `json:"id"`
				BugNo         string `json:"bug_no"`
				RequirementNo string `json:"requirement_no"`
				Title         string `json:"title"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(log.Context), &stored); err != nil {
			continue
		}
		// 只认同一意图的新建：同一批次票理论上只覆盖一种写动作，但票是通用的，
		// 混进别的工具（或以后扩展）时不能让汇总清单串味。
		if stored.Intent != intent {
			continue
		}
		// F27 的幂等重放不是新建，算进汇总会把重发的批次报成双倍。
		if stored.IdempotentReplay {
			continue
		}
		id := strings.TrimSpace(stored.Result.ID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		no := stored.Result.BugNo
		if strings.TrimSpace(no) == "" {
			no = stored.Result.RequirementNo
		}
		rows = append(rows, agentBatchCreatedRow{ID: id, No: no, Title: stored.Result.Title})
	}
	return rows
}

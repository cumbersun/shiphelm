package logic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/agentmcp"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

// requirementDefaultPriority is the REQ-9756 default for new requirements.
// Explicit priorities and work-item defaults remain independent.
const requirementDefaultPriority = model.DefaultRequirementPriority

var ErrAgentRequirementPermissionDenied = errors.New("current user cannot access this requirement")

// ErrAgentBugPermissionDenied / ErrAgentProjectPermissionDenied mirror ErrAgentRequirementPermissionDenied
// for LifecycleAPILogic.EnsureBugReadable / EnsureProjectReadable.
var ErrAgentBugPermissionDenied = errors.New("current user cannot access this bug")
var ErrAgentProjectPermissionDenied = errors.New("current user cannot access this project")
var ErrAgentValidation = errors.New("agent request validation failed")

type AgentMCPLogic struct {
	ctx                               context.Context
	svcCtx                            *svc.ServiceContext
	lifecycle                         *LifecycleAPILogic
	requirementMemberIDsLoader        func(*model.Requirements) (map[string]struct{}, error)
	requirementCreateDependencyLocker func(types.AgentRequirementCreateArguments) error
	requirementWatchersSaver          func(string, []string) error
	agentActionAuditRefresher         func(*types.AgentActionResponse) error
	commentSaveOverride               func(*types.CreateCommentRequest) (*types.Comment, error)
	bugRemindOverride                 func(string, *types.RemindBugReq) (*types.RemindBugData, error)
	now                               func() time.Time
}

func NewAgentMCPLogic(ctx context.Context, svcCtx *svc.ServiceContext) *AgentMCPLogic {
	ctx = withActivitySource(ctx, "mcp")
	return &AgentMCPLogic{
		ctx:       ctx,
		svcCtx:    svcCtx,
		lifecycle: NewLifecycleAPILogic(ctx, svcCtx),
		now:       time.Now,
	}
}

func (l *AgentMCPLogic) GetActionResult(actionID string) (*types.AgentActionResponse, error) {
	issuedAt, err := agentmcp.ParseActionIDIssuedAt(actionID)
	if err != nil {
		return nil, err
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	createdAtStart, createdAtEnd := agentActionLookupWindow(issuedAt)
	row, err := l.svcCtx.AuditLogsModel.FindByAgentActionID(l.ctx, actionID, actorID)
	if err != nil {
		if !errors.Is(err, model.ErrNotFound) {
			return nil, err
		}
		rows, findErr := l.svcCtx.AuditLogsModel.FindList(l.ctx, model.AuditLogsFilter{
			ActionID: actionID, CreatedAtStart: createdAtStart, CreatedAtEnd: createdAtEnd,
		}, 0, 1)
		if findErr != nil {
			return nil, findErr
		}
		if len(rows) == 0 || rows[0] == nil {
			return nil, ErrAgentActionNotFound
		}
		row = rows[0]
	}
	if err := l.ensureAgentActionResultReadable(row, actorID); err != nil {
		return nil, err
	}
	return agentActionResponseFromAudit(row, actionID)
}

func agentActionLookupWindow(issuedAt time.Time) (int64, int64) {
	const clockSkew = time.Hour
	return issuedAt.Add(-clockSkew).Unix(), issuedAt.Add(clockSkew).Unix()
}

func agentActionResponseFromAudit(row *model.AuditLogs, actionID string) (*types.AgentActionResponse, error) {
	var auditContext map[string]interface{}
	if row == nil || json.Unmarshal([]byte(row.Context), &auditContext) != nil {
		return nil, fmt.Errorf("invalid agent audit context")
	}
	status, ok := auditContext["executionStatus"].(string)
	if !ok || (status != "succeeded" && status != "failed") {
		return nil, fmt.Errorf("%w: stored execution status must be succeeded or failed", ErrAgentActionContract)
	}
	response := &types.AgentActionResponse{
		OK:            status == "succeeded",
		Status:        status,
		ActionID:      actionID,
		Result:        normalizeStoredAgentActionResult(auditContext["result"]),
		ResultRef:     agentAuditStringValue(auditContext["resultRef"]),
		Error:         nil,
		ChangeRecords: decodeStoredAgentChangeRecords(auditContext),
	}
	if response.ResultRef == "" {
		response.ResultRef = fmt.Sprintf("/api/agent/actions/%s/result", actionID)
	}
	if status == "failed" {
		errorData, _ := auditContext["error"].(map[string]interface{})
		response.Error = &types.AgentActionError{
			Code:    agentAuditStringValue(errorData["code"]),
			Message: agentAuditStringValue(errorData["message"]),
			Details: errorData["details"],
		}
	}
	return response, nil
}

func decodeStoredAgentChangeRecords(auditContext map[string]interface{}) []types.AgentChangeRecord {
	if auditContext == nil {
		return []types.AgentChangeRecord{}
	}
	if records, exists := auditContext["agentChangeRecords"]; exists {
		return decodeAgentChangeRecords(records)
	}
	return decodeAgentChangeRecords(auditContext["changeRecords"])
}

var storedAgentTimestampFields = map[string]struct{}{
	"created_at":       {},
	"updated_at":       {},
	"completed_at":     {},
	"planned_start_at": {},
	"planned_end_at":   {},
	"next_allowed_at":  {},
}

// normalizeStoredAgentActionResult keeps action.result readable for audits
// written before exact timestamps were standardized on UTC RFC3339. New audit
// records carry resultSchemaVersion, while this compatibility path is safe to
// apply to all versions because already-normalized strings are unchanged.
func normalizeStoredAgentActionResult(value any) any {
	switch current := value.(type) {
	case map[string]any:
		for key, item := range current {
			if _, timestamp := storedAgentTimestampFields[key]; timestamp {
				if normalized, ok := storedAgentTimestamp(item); ok {
					current[key] = normalized
					continue
				}
			}
			current[key] = normalizeStoredAgentActionResult(item)
		}
		return current
	case []any:
		for index, item := range current {
			current[index] = normalizeStoredAgentActionResult(item)
		}
		return current
	default:
		return value
	}
}

func storedAgentTimestamp(value any) (string, bool) {
	var raw float64
	switch number := value.(type) {
	case float64:
		raw = number
	case float32:
		raw = float64(number)
	case int:
		raw = float64(number)
	case int64:
		raw = float64(number)
	case int32:
		raw = float64(number)
	default:
		return "", false
	}
	if math.IsNaN(raw) || math.IsInf(raw, 0) || math.Trunc(raw) != raw {
		return "", false
	}
	var timestamp time.Time
	if math.Abs(raw) >= 1_000_000_000_000 {
		timestamp = time.UnixMilli(int64(raw))
	} else {
		timestamp = time.Unix(int64(raw), 0)
	}
	if timestamp.Year() < 1 || timestamp.Year() > 9999 {
		return "", false
	}
	return timestamp.UTC().Format(time.RFC3339Nano), true
}

func decodeAgentChangeRecords(value interface{}) []types.AgentChangeRecord {
	result := []types.AgentChangeRecord{}
	payload, err := json.Marshal(value)
	if err != nil || json.Unmarshal(payload, &result) != nil {
		return []types.AgentChangeRecord{}
	}
	return result
}

func agentAuditStringValue(value interface{}) string {
	if value == nil {
		return ""
	}
	if stringValue, ok := value.(string); ok {
		return stringValue
	}
	return fmt.Sprint(value)
}

func (l *AgentMCPLogic) GetRequirementContext(requirementID string, sections []string) (*types.AgentRequirementContextResponse, error) {
	selected, err := normalizeAgentRequirementContextSections(sections)
	if err != nil {
		return nil, err
	}
	// 允许调用方直接传 REQ-XXXX 编号；UUID 与其他输入在此原样透传，行为不变。
	requirementID, err = l.resolveAgentRequirementRef(requirementID)
	if err != nil {
		return nil, err
	}
	if err := l.lifecycle.EnsureRequirementReadable(requirementID); err != nil {
		return nil, err
	}
	result, used, err := l.directRequirementContextBase(requirementID)
	if err != nil {
		return nil, err
	}
	if !used {
		requirement, err := l.lifecycle.getRequirementWithOptions(requirementID, lifecycleRequirementDetailOptions{
			includeMembers: false,
		})
		if err != nil {
			return nil, err
		}
		result = mapAgentRequirementContext(requirement)
	}
	// 放在这里而不是两条组装路径里各写一遍：direct 快路径与 mapAgentRequirementContext
	// 回退路径都会流到这一行，标签才不会「有时有、有时没有」。
	result.Tags = l.agentRequirementTags(requirementID)
	if selected[agentRequirementContextSectionExtended] {
		extended, err := l.loadAgentRequirementExtended(requirementID)
		if err != nil {
			return nil, err
		}
		result.Extended = extended
	}
	if selected[agentRequirementContextSectionMembers] {
		if members, used, err := l.directRequirementContextMembers(requirementID); err != nil {
			return nil, err
		} else if used {
			result.Members = members
		} else {
			requirementWithMembers, err := l.lifecycle.getRequirementWithOptions(requirementID, lifecycleRequirementDetailOptions{includeMembers: true})
			if err != nil {
				return nil, err
			}
			result.Members = mapAgentRequirementContext(requirementWithMembers).Members
		}
	} else {
		result.Members = []types.AgentRoleMembers{}
	}
	if err := l.loadRequirementContextSections(requirementID, sections, result); err != nil {
		return nil, err
	}
	result.Requirement.CurrentNodeTitle, result.Requirement.CurrentNodeStatus, result.Requirement.FlowNodes =
		resolveAgentCurrentFlowNode(l.ctx, l.svcCtx, requirementID, result.Phases)
	result.Requirement.CurrentNodeStatusLabel = agentNodeStatusLabel(result.Requirement.CurrentNodeStatus)
	result.Requirement.CurrentNode = l.buildAgentCurrentNodeDetail(
		result.Requirement.CurrentNodeTitle,
		result.Requirement.CurrentNodeStatus,
		result.Phases,
		result.Requirement.FlowNodes,
	)
	// nodes[] 里标出当前节点，模型不必自己在序列里找"第一个非 done"。
	// 审查虚拟节点没有对应的 requirement_nodes 行，这时没有任何一行会被标上。
	if result.Requirement.CurrentNode != nil {
		if currentNodeID := strings.TrimSpace(result.Requirement.CurrentNode.NodeID); currentNodeID != "" {
			for index := range result.Nodes {
				if strings.TrimSpace(result.Nodes[index].ID) == currentNodeID {
					result.Nodes[index].IsCurrent = true
					break
				}
			}
		}
	}
	return result, nil
}

// agentRequirementLifecycleCreate adapts both the ordered legacy business list and the form's
// separate collaborators to the shared transactional creation path.
func agentRequirementLifecycleCreate(arguments types.AgentRequirementCreateArguments, actorID string) *types.LifecycleCreateRequirementRequest {
	collaborators := arguments.CollaborationBusinessIDs
	if collaborators == nil {
		collaborators = normalizeRequirementCollaborationBusinessIDs(arguments.BusinessIDs, arguments.BusinessID)
	}
	var regional *types.RegionalRequirementFields
	if arguments.RegionalCollaborationTeam != nil || arguments.RegionalOperations != nil || arguments.RegionalSource != nil || arguments.RegionalPublicity != nil {
		regional = &types.RegionalRequirementFields{CollaborationTeam: arguments.RegionalCollaborationTeam,
			Operations: arguments.RegionalOperations, Source: arguments.RegionalSource, Publicity: arguments.RegionalPublicity,
		}
	}
	return &types.LifecycleCreateRequirementRequest{
		ProjectID: arguments.ProjectID, TemplateID: arguments.TemplateID, SpaceID: arguments.SpaceID,
		Title: arguments.Title, Description: arguments.Description, Priority: arguments.Priority,
		BusinessID: arguments.BusinessID, LeadBusinessID: arguments.BusinessID, BusinessIDs: collaborators,
		InfoReviewSites: arguments.InfoReviewSites, RegionalInfo: regional, RelatedRequirementIDs: arguments.RelatedRequirementIDs,
		OwnerUserID: arguments.OwnerUserID, ActualProposer: optionalString(arguments.ActualProposer), CreatorID: actorID,
		ExpectedGoLive: optionalString(arguments.ExpectedGoLive), Members: agentRequirementMembersToLifecycle(arguments.Members),
	}
}

func (l *AgentMCPLogic) CreateRequirement(req *types.AgentRequirementCreateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: body is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentRequirementCreateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// P1a：管道注入的当前空间优先于模型入参。值本来就在会话上下文信封里
	// （page_context.space.id），让模型抄 36 位 UUID 只会引入抄错的机会。
	if piped := ctxkey.GetCallerSpaceID(l.ctx); piped != "" {
		arguments.SpaceID = piped
	}
	if err := validateAgentRequirementCreate(req, arguments); err != nil {
		return nil, err
	}
	// T123：项目/业务线留空时补成该空间的"无归属"占位实体（与批量创建 T30 同一套机制），
	// 必须在依赖锁之前——锁按 project_id 查行，空值会直接 ErrNotFound。
	if err := l.applyAgentRequirementCreateDefaults(&arguments); err != nil {
		return nil, err
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{
		ActionID: actionID, Tool: "codrive.requirement.create", Intent: "requirement.create",
		ResourceType: "REQUIREMENT", ActionType: "AGENT_REQUIREMENT_CREATE",
		SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey: req.MCPContext.IdempotencyKey,
		BatchToken:     req.MCPContext.BatchToken, TurnID: req.MCPContext.TurnID}
	response, err := l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		// T64：template_id 留空时不再单独解析，直接透传给下面的 createRequirementInTx——
		// 那里的 resolvePublishedTemplate("") 会回落到平台默认模板（is_default=true），
		// 与手动创建同一条路径。
		// T66：members 留空同理补成与手动创建一致的默认角色组——模型没有依据去猜该派哪些
		// 角色，逼它猜只会连续校验失败把对话卡死；且角色组还驱动节点启停，猜少了会建出
		// 流程残缺的需求（详见 buildAgentRequirementDefaultMembers 的注释）。
		if len(arguments.Members) == 0 {
			arguments.Members = buildAgentRequirementDefaultMembers(actorID)
		}
		if err := tx.prepareAgentRequirementCreateExecution(arguments); err != nil {
			return nil, err
		}
		// F28：批次内的逐条建单不各发一条飞书——整批只在最后一条上发一条汇总（见下方）。
		// 判据是 agent-mcp 透传过来的批次票（subagent 逐条建单时本来就带着它当 confirm_token），
		// 不依赖任何提示词约定。批次外的单条创建 batchToken 为空，行为与改动前完全一致。
		// 只压飞书通知；通用出站 webhook（requirement.created）不受影响，逐条照常发。
		batchToken := strings.TrimSpace(req.MCPContext.BatchToken)
		inBatch := batchToken != ""
		input := agentRequirementLifecycleCreate(arguments, actorID)
		related, err := tx.lockReadableRelatedRequirements(input.RelatedRequirementIDs)
		if err != nil {
			return nil, err
		}
		input.RelatedRequirementIDs = related
		created, err := tx.lifecycle.createRequirementInTx(input, inBatch)
		if err != nil {
			return nil, err
		}
		if inBatch && req.MCPContext.BatchFinal {
			// 复用批量工具那条已验证的汇总通知，不另起一套。
			// 前面几条从审计里回捞（它们各自的事务已提交），当前这条手工补在末尾。
			batchCreated := tx.collectAgentRequirementBatchCreatedByToken(batchToken)
			batchCreated = append(batchCreated, types.AgentRequirementBatchCreatedItem{
				ID: created.ID, RequirementNo: created.RequirementNo, Title: created.Title,
			})
			tx.lifecycle.afterCommitOrRun(func(run *LifecycleAPILogic) {
				sendAgentRequirementBatchSummaryNotification(run.svcCtx, run.ctx, actorID, batchCreated)
			})
		}
		createdSummary := map[string]any{
			"id": created.ID, "requirement_no": created.RequirementNo, "title": created.Title,
			"status": created.Status, "project_id": created.ProjectID,
		}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: actionID,
			Result: map[string]any{
				"id": created.ID, "requirement_no": created.RequirementNo, "title": created.Title,
				"status":     created.Status,
				"project":    map[string]any{"id": created.ProjectID, "name": created.ProjectName},
				"created_at": formatAgentUnixTime(created.CreatedAt), "url": agentRequirementURL(created.ID, created.SpaceID),
			},
			ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", actionID), Error: nil,
			ChangeRecords: []types.AgentChangeRecord{{Field: "requirement.created", Before: nil, After: createdSummary}},
		}, nil
	})
	if err != nil || response == nil || len(arguments.WatcherUserIDs) == 0 {
		return response, err
	}
	return l.finishAgentRequirementWatchers(response, arguments.WatcherUserIDs)
}

// collectAgentRequirementBatchCreatedByToken F28：按批次票把这一批**已落库**的需求捞回来，
// 供整批收口时凑汇总通知的清单（当前这条还在事务里，由调用方补在末尾）。
func (l *AgentMCPLogic) collectAgentRequirementBatchCreatedByToken(batchToken string) []types.AgentRequirementBatchCreatedItem {
	rows := l.collectAgentBatchCreatedRowsByToken(batchToken, "requirement.create")
	items := make([]types.AgentRequirementBatchCreatedItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, types.AgentRequirementBatchCreatedItem{ID: row.ID, RequirementNo: row.No, Title: row.Title})
	}
	return items
}

// agentRequirementURL 构造需求详情页跳转 URL。
// 格式对齐 Bug 通知卡约定：/project-space/requirements/{id}?spaceId={spaceId}；
// spaceId 为空时退化为纯路径形式，保证卡片始终可渲染。
func agentRequirementURL(requirementID, spaceID string) string {
	id := strings.TrimSpace(requirementID)
	if spaceID = strings.TrimSpace(spaceID); spaceID != "" {
		return fmt.Sprintf("/project-space/requirements/%s?spaceId=%s", id, url.QueryEscape(spaceID))
	}
	return fmt.Sprintf("/project-space/requirements/%s", id)
}

// finishAgentRequirementWatchers mirrors the page's post-create watcher save.
// A watcher failure must not roll back or repeat the already committed requirement.
func (l *AgentMCPLogic) finishAgentRequirementWatchers(response *types.AgentActionResponse, watcherUserIDs []string) (*types.AgentActionResponse, error) {
	result, ok := response.Result.(map[string]any)
	if !ok {
		return response, nil
	}
	requirementID := strings.TrimSpace(agentAuditStringValue(result["id"]))
	if requirementID == "" {
		return response, nil
	}
	var watcherErr error
	if l.requirementWatchersSaver != nil {
		watcherErr = l.requirementWatchersSaver(requirementID, watcherUserIDs)
	} else {
		_, watcherErr = l.lifecycle.AddRequirementMember(requirementID, &types.AddLifecycleRequirementMemberRequest{
			MemberType: "WATCHER",
			Users:      watcherUserIDs,
		})
	}
	result["watcher_count"] = len(watcherUserIDs)
	if watcherErr != nil {
		result["watchers_saved"] = false
		result["partial_success"] = true
		result["warnings"] = []map[string]any{{
			"code":        "WATCHERS_SAVE_FAILED",
			"message":     "需求已创建，但关注人保存失败",
			"retryable":   true,
			"next_action": "open_requirement_and_add_watchers",
		}}
	} else {
		result["watchers_saved"] = true
		response.ChangeRecords = append(response.ChangeRecords, types.AgentChangeRecord{
			Field:  "requirement.watchers",
			Before: []string{},
			After:  map[string]any{"count": len(watcherUserIDs)},
		})
	}
	response.Result = result
	// 主事务已经提交；审计刷新失败不能把已创建需求伪装成整体失败。
	if l.agentActionAuditRefresher != nil {
		_ = l.agentActionAuditRefresher(response)
	} else {
		_ = l.refreshAgentActionAuditResponse(response)
	}
	return response, nil
}

// refreshAgentActionAuditResponse updates the same action row after a post-create step.
func (l *AgentMCPLogic) refreshAgentActionAuditResponse(response *types.AgentActionResponse) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil || response == nil {
		return nil
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return err
	}
	row, err := l.svcCtx.AuditLogsModel.FindByAgentActionID(l.ctx, response.ActionID, actorID)
	if err != nil {
		return err
	}
	contextPayload := map[string]any{}
	if err := json.Unmarshal([]byte(row.Context), &contextPayload); err != nil {
		return err
	}
	contextPayload["result"] = response.Result
	contextPayload["agentChangeRecords"] = response.ChangeRecords
	contextPayload["changeRecords"] = l.agentChangeRecordSummaries(response.ChangeRecords)
	payload, err := json.Marshal(contextPayload)
	if err != nil {
		return err
	}
	row.Context = string(payload)
	return l.svcCtx.AuditLogsModel.Update(l.ctx, row)
}

func agentRequirementMembersToLifecycle(members []types.AgentRequirementMember) []types.CreateLifecycleProjectMemberRoleGroup {
	mapped := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(members))
	for _, member := range members {
		mapped = append(mapped, types.CreateLifecycleProjectMemberRoleGroup{
			RoleKey: member.RoleKey, MemberType: member.MemberType, Users: append([]string(nil), member.Users...),
		})
	}
	return mapped
}

func (l *AgentMCPLogic) UpdateRequirement(requirementID string, req *types.AgentRequirementUpdateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: requirement id and body are required", ErrAgentValidation)
	}
	arguments, err := decodeAgentRequirementUpdateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// 与读工具同口径：path 与 arguments 两侧的需求引用都接受 REQ-XXXX 与纯数字。
	// 必须在 validateAgentUpdate 之前完成——它会比对两侧是否一致，
	// 先比后解会把"path 给 UUID、arguments 给编号"这种合理组合判成不一致。
	if resolved, resolveErr := l.resolveAgentRequirementRef(requirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		requirementID = resolved
	}
	if resolved, resolveErr := l.resolveAgentRequirementRef(arguments.RequirementID); resolveErr != nil {
		return nil, resolveErr
	} else {
		arguments.RequirementID = resolved
	}
	if err := validateAgentUpdate(requirementID, req, arguments); err != nil {
		return nil, err
	}
	actionID := strings.TrimSpace(req.MCPContext.ActionID)
	meta := AgentAuditMeta{
		ActionID:          actionID,
		Tool:              "codrive.requirement.update",
		Intent:            "requirement.update",
		ResourceType:      "REQUIREMENT",
		ResourceID:        strings.TrimSpace(requirementID),
		RequirementID:     strings.TrimSpace(requirementID),
		ActionType:        "AGENT_REQUIREMENT_UPDATE",
		SourceApp:         req.MCPContext.SourceApp,
		MCPClientID:       req.MCPContext.MCPClientID,
		ConfirmationMode:  req.MCPContext.ConfirmationMode,
		AuthorizationNote: req.MCPContext.AuthorizationNote,
		IdempotencyKey:    req.MCPContext.IdempotencyKey, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		if arguments.Patch.Status != nil {
			return tx.updateAgentRequirementLifecycleStatus(arguments.RequirementID, *arguments.Patch.Status, arguments.ExpectedVersion, actionID)
		}
		lockedRequirement, err := tx.prepareAgentRequirementUpdateExecution(arguments)
		if err != nil {
			return nil, err
		}
		if err := ensureAgentRequirementExpectedVersion(lockedRequirement.UpdatedAt, arguments.ExpectedVersion); err != nil {
			return nil, err
		}
		lifecyclePatch := agentPatchToLifecycle(arguments.Patch)
		if arguments.Patch.RelatedRequirementIDs != nil {
			ids, err := tx.lockReadableRelatedRequirements(*arguments.Patch.RelatedRequirementIDs)
			if err != nil {
				return nil, err
			}
			lifecyclePatch.RelatedRequirementIDs = &ids
		}
		if arguments.Patch.MemberChanges != nil ||
			(arguments.Patch.OwnerUserID != nil && strings.TrimSpace(*arguments.Patch.OwnerUserID) != "") {
			var extra lifecycleRequirementExtra
			if _, err := parseExtraBucket(lockedRequirement.Extra, &extra); err != nil {
				return nil, err
			}
			members := extra.Members
			if arguments.Patch.MemberChanges != nil {
				actorID, err := GetUserIDFromCtx(tx.ctx)
				if err != nil {
					return nil, err
				}
				members, err = mergeAgentRequirementMemberChanges(
					members,
					*arguments.Patch.MemberChanges,
					actorID,
				)
				if err != nil {
					return nil, err
				}
			}
			if arguments.Patch.OwnerUserID != nil {
				members = alignRequirementOwnerWithPMMembers(members, *arguments.Patch.OwnerUserID)
			}
			lifecyclePatch.Members = &members
		}
		updated, before, after, err := tx.patchLockedRequirementInAgentTransaction(
			lockedRequirement,
			lifecyclePatch,
		)
		if err != nil {
			return nil, err
		}
		result := map[string]any{
			"id":             updated.ID,
			"requirement_no": updated.RequirementNo,
			"title":          updated.Title,
			"description":    updated.Description,
			"summary":        updated.Summary,
			"priority":       updated.Priority,
			"owner_user_id":  updated.OwnerUserID,
			"status":         updated.Status,
			"updated_at":     formatAgentUnixTime(updated.UpdatedAt),
		}
		// 标签走独立的 requirement_tags 表，人工接口本身也是单独一次 PUT（见
		// tagApi.ts 的 replaceRequirementTags），不在需求主记录的事务里。这里保持同样的
		// 边界：先改需求，再改标签，标签失败照常报错，调用方能从 change_records 看出
		// 哪一半生效了。
		if arguments.Patch.TagChanges != nil {
			tags, tagsBefore, err := tx.applyAgentRequirementTagChanges(arguments.RequirementID, *arguments.Patch.TagChanges)
			if err != nil {
				return nil, err
			}
			// 用 agent 侧的形状，不要把 types.Tag 直接吐出去：那个结构带 `spaceId`
			// 驼峰键（MCP 契约全是蛇形）且这里恒为空串，还多一个对调用方无用的 id。
			// 与 requirement.context 的 tags 保持同一形状，模型两边对得上。
			result["tags"] = agentTagsOf(tags)
			before["tags"] = tagsBefore
			after["tags"] = tagNamesOf(tags)
		}
		return &types.AgentActionResponse{
			OK:            true,
			Status:        "succeeded",
			ActionID:      actionID,
			Result:        result,
			ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", actionID),
			Error:         nil,
			ChangeRecords: buildAgentChangeRecords(arguments.Patch, before, after),
		}, nil
	})
}

func (l *AgentMCPLogic) updateAgentRequirementLifecycleStatus(requirementID, status, expectedVersion, actionID string) (*types.AgentActionResponse, error) {
	if l == nil || l.lifecycle == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	lockedRequirement, err := findRequirementForUpdate(l.ctx, l.svcCtx, requirementID)
	if err != nil {
		return nil, err
	}
	if err := ensureAgentRequirementExpectedVersion(lockedRequirement.UpdatedAt, expectedVersion); err != nil {
		return nil, err
	}
	beforeStatus := requirementStatusToLifecycle(lockedRequirement.Status)

	var updated *types.LifecycleRequirement
	switch status {
	case string(types.LifecycleRequirementStatusTerminated):
		updated, err = l.lifecycle.terminateRequirementInTx(requirementID)
	case string(types.LifecycleRequirementStatusInProgress):
		updated, err = l.lifecycle.startRequirementInTx(requirementID)
	default:
		return nil, fmt.Errorf("%w: status must be terminated or in_progress", ErrAgentValidation)
	}
	if err != nil {
		return nil, err
	}

	changes := []types.AgentChangeRecord{}
	if beforeStatus != updated.Status {
		changes = append(changes, types.AgentChangeRecord{
			Field: "status", Before: beforeStatus, After: updated.Status,
		})
	}
	return &types.AgentActionResponse{
		OK:       true,
		Status:   "succeeded",
		ActionID: actionID,
		Result: map[string]any{
			"id":             updated.ID,
			"requirement_no": updated.RequirementNo,
			"title":          updated.Title,
			"description":    updated.Description,
			"summary":        updated.Summary,
			"priority":       updated.Priority,
			"owner_user_id":  updated.OwnerUserID,
			"status":         updated.Status,
			"updated_at":     formatAgentUnixTime(updated.UpdatedAt),
		},
		ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", actionID),
		Error:         nil,
		ChangeRecords: changes,
	}, nil
}

func ensureAgentRequirementExpectedVersion(updatedAt time.Time, expectedVersion string) error {
	expectedVersion = strings.TrimSpace(expectedVersion)
	if expectedVersion == "" {
		return nil
	}
	if updatedAt.UTC().Format(time.RFC3339Nano) != expectedVersion {
		return ErrObjectVersionConflict
	}
	return nil
}

func (l *AgentMCPLogic) patchLockedRequirementInAgentTransaction(
	lockedRequirement *model.Requirements,
	req *types.LifecyclePatchRequirementRequest,
) (*types.LifecycleRequirement, map[string]any, map[string]any, error) {
	if l == nil || l.lifecycle == nil || lockedRequirement == nil {
		return nil, nil, nil, fmt.Errorf("database not configured")
	}
	before := requirementPatchSnapshotFromRow(lockedRequirement, req)
	formPatch := req.InfoReviewSites != nil || req.BusinessIDs != nil || req.RegionalInfo != nil || req.RelatedRequirementIDs != nil
	if formPatch {
		current, err := l.lifecycle.buildRequirementFromID(lockedRequirement.Id)
		if err != nil {
			return nil, nil, nil, err
		}
		if err := l.snapshotAgentRequirementForm(before, current, req); err != nil {
			return nil, nil, nil, err
		}
	}
	updated, err := l.lifecycle.patchRequirementInTx(lockedRequirement.Id, req)
	if err != nil {
		return nil, nil, nil, err
	}
	after := requirementPatchSnapshotFromLifecycle(updated, req)
	if formPatch {
		if err := l.snapshotAgentRequirementForm(after, updated, req); err != nil {
			return nil, nil, nil, err
		}
		if req.RelatedRequirementIDs != nil && !slices.Equal(after["related_requirement_ids"].([]string), sortedAgentFormIDs(*req.RelatedRequirementIDs)) {
			return nil, nil, nil, fmt.Errorf("关联需求写入后与确认目标不一致")
		}
	}
	return updated, before, after, nil
}

func sortedAgentFormIDs(ids []string) []string {
	result := append([]string{}, ids...)
	slices.Sort(result)
	return slices.Compact(result)
}

func (l *AgentMCPLogic) snapshotAgentRequirementForm(snapshot map[string]any, row *types.LifecycleRequirement, req *types.LifecyclePatchRequirementRequest) error {
	if req.InfoReviewSites != nil {
		snapshot["info_review_sites"] = sortedAgentFormIDs(row.InfoReviewSites)
	}
	if req.BusinessIDs != nil {
		if l.svcCtx.BusinessLinkRepo == nil {
			return fmt.Errorf("业务线关系服务未配置")
		}
		snapshot["collaboration_business_ids"] = sortedAgentFormIDs(row.BusinessIDs)
	}
	if req.RelatedRequirementIDs != nil {
		if l.svcCtx.RequirementRelationsModel == nil {
			return fmt.Errorf("需求关系服务未配置")
		}
		ids, err := l.svcCtx.RequirementRelationsModel.FindRelatedIDs(l.ctx, row.ID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := l.lifecycle.EnsureRequirementReadable(id); err != nil {
				return err
			}
		}
		snapshot["related_requirement_ids"] = sortedAgentFormIDs(ids)
	}
	if patch := req.RegionalInfo; patch != nil {
		info := row.RegionalInfo
		if info == nil {
			return fmt.Errorf("只有分站需求可以编辑分站信息")
		}
		if patch.CollaborationTeam != nil {
			snapshot["regional_collaboration_team"] = agentStringValue(info.CollaborationTeam)
		}
		if patch.Operations != nil {
			snapshot["regional_operations"] = agentStringValue(info.Operations)
		}
		if patch.Source != nil {
			snapshot["regional_source"] = agentStringValue(info.Source)
		}
		if patch.Publicity != nil {
			snapshot["regional_publicity"] = agentStringValue(info.Publicity)
		}
	}
	return nil
}

func validateAgentUpdate(requirementID string, req *types.AgentRequirementUpdateRequest, arguments agentRequirementUpdateArguments) error {
	if strings.TrimSpace(requirementID) == "" || req == nil {
		return fmt.Errorf("%w: requirement id and body are required", ErrAgentValidation)
	}
	if strings.TrimSpace(arguments.RequirementID) != strings.TrimSpace(requirementID) {
		return fmt.Errorf("%w: requirement_id must match path id", ErrAgentValidation)
	}
	if _, err := uuid.Parse(strings.TrimSpace(requirementID)); err != nil {
		return fmt.Errorf("%w: requirement_id must be an internal UUID", ErrAgentValidation)
	}
	if err := validateAgentWriteRequest(req, "codrive.requirement.update"); err != nil {
		return err
	}
	return validateAgentRequirementPatch(arguments.Patch)
}

func validateAgentRequirementCreate(req *types.AgentRequirementCreateRequest, arguments types.AgentRequirementCreateArguments) error {
	if req == nil {
		return fmt.Errorf("%w: body is required", ErrAgentValidation)
	}
	if err := validateAgentRequirementCreateArguments(arguments); err != nil {
		return err
	}
	return validateAgentWriteRequest(req, "codrive.requirement.create")
}

func validateAgentWriteRequest(req *types.AgentWriteRequest, tool string) error {
	if req == nil || strings.TrimSpace(req.MCPContext.ActionID) == "" || req.MCPContext.MCPTool != tool {
		return fmt.Errorf("%w: mcp action context is required", ErrAgentValidation)
	}
	if _, err := agentmcp.ParseActionIDIssuedAt(req.MCPContext.ActionID); err != nil {
		return fmt.Errorf("%w: action_id is invalid", ErrAgentValidation)
	}
	return validateAgentMCPContext(req.MCPContext, true)
}

func validateAgentMCPContext(mcpContext types.AgentMCPContext, requireAction bool) error {
	if mcpContext.ConfirmationMode != "" && mcpContext.ConfirmationMode != "required" && mcpContext.ConfirmationMode != "preauthorized" {
		return fmt.Errorf("%w: confirmation_mode is invalid", ErrAgentValidation)
	}
	if mcpContext.ConfirmationMode == "preauthorized" {
		if strings.TrimSpace(mcpContext.AuthorizationNote) == "" || len([]rune(mcpContext.AuthorizationNote)) > 1000 {
			return fmt.Errorf("%w: preauthorized writes require a bounded authorization_note", ErrAgentValidation)
		}
	} else if mcpContext.AuthorizationNote != "" {
		return fmt.Errorf("%w: authorization_note requires preauthorized mode", ErrAgentValidation)
	}
	if mcpContext.SourceApp != "agent-mcp" || strings.TrimSpace(mcpContext.RequestID) == "" {
		return fmt.Errorf("%w: source_app and request_id are required", ErrAgentValidation)
	}
	if requireAction && strings.TrimSpace(mcpContext.ActionID) == "" {
		return fmt.Errorf("%w: action_id is required", ErrAgentValidation)
	}
	return nil
}

func validateAgentRequirementPatch(patch types.AgentRequirementPatch) error {
	hasFormFields := patch.CollaborationBusinessIDs != nil || patch.InfoReviewSites != nil || patch.RelatedRequirementIDs != nil || patch.RegionalCollaborationTeam != nil || patch.RegionalOperations != nil || patch.RegionalSource != nil || patch.RegionalPublicity != nil
	if !hasFormFields && patch.Title == nil && patch.Summary == nil && patch.Description == nil && patch.Priority == nil && patch.OwnerUserID == nil && patch.ExpectedGoLive == nil && patch.MemberChanges == nil && patch.TagChanges == nil && patch.Status == nil {
		return fmt.Errorf("%w: patch must contain at least one field", ErrAgentValidation)
	}
	if patch.Status != nil {
		if *patch.Status != string(types.LifecycleRequirementStatusTerminated) && *patch.Status != string(types.LifecycleRequirementStatusInProgress) {
			return fmt.Errorf("%w: status must be terminated or in_progress", ErrAgentValidation)
		}
		if hasFormFields || patch.Title != nil || patch.Summary != nil || patch.Description != nil || patch.Priority != nil || patch.OwnerUserID != nil || patch.ExpectedGoLive != nil || patch.MemberChanges != nil || patch.TagChanges != nil {
			return fmt.Errorf("%w: status cannot be combined with other patch fields", ErrAgentValidation)
		}
	}
	if patch.Title != nil && strings.TrimSpace(*patch.Title) == "" {
		return fmt.Errorf("%w: title cannot be empty", ErrAgentValidation)
	}
	if patch.Description != nil && strings.TrimSpace(*patch.Description) == "" {
		return fmt.Errorf("%w: description cannot be empty", ErrAgentValidation)
	}
	if patch.Priority != nil && !isValidPriority(*patch.Priority) {
		return fmt.Errorf("%w: priority must be one of P0, P1, P2, P3", ErrAgentValidation)
	}
	if patch.ExpectedGoLive != nil && strings.TrimSpace(*patch.ExpectedGoLive) != "" {
		if _, err := parseExpectedGoLive(*patch.ExpectedGoLive); err != nil {
			return fmt.Errorf("%w: %v", ErrAgentValidation, err)
		}
	}
	if patch.MemberChanges != nil {
		if len(*patch.MemberChanges) == 0 || len(*patch.MemberChanges) > 50 {
			return fmt.Errorf("%w: member_changes must contain between 1 and 50 items", ErrAgentValidation)
		}
		for index, change := range *patch.MemberChanges {
			if change.Operation != "add" && change.Operation != "remove" {
				return fmt.Errorf("%w: member_changes[%d].operation must be add or remove", ErrAgentValidation, index)
			}
			if strings.TrimSpace(change.RoleKey) == "" {
				return fmt.Errorf("%w: member_changes[%d].role_key is required", ErrAgentValidation, index)
			}
			if change.MemberType != "" && change.MemberType != "OWNER" && change.MemberType != "PARTICIPANT" && change.MemberType != "WATCHER" {
				return fmt.Errorf("%w: member_changes[%d].member_type must be OWNER, PARTICIPANT or WATCHER", ErrAgentValidation, index)
			}
			if !change.UseCurrentUser && len(change.UserIDs) == 0 {
				return fmt.Errorf("%w: member_changes[%d] requires user_ids or use_current_user", ErrAgentValidation, index)
			}
			for userIndex, userID := range change.UserIDs {
				if strings.TrimSpace(userID) == "" {
					return fmt.Errorf("%w: member_changes[%d].user_ids[%d] cannot be empty", ErrAgentValidation, index, userIndex)
				}
			}
		}
	}
	if err := validateAgentTagChanges(patch.TagChanges); err != nil {
		return err
	}
	return nil
}

func mergeAgentRequirementMemberChanges(
	existing []types.CreateLifecycleProjectMemberRoleGroup,
	changes []types.AgentRequirementMemberChange,
	currentUserID string,
) ([]types.CreateLifecycleProjectMemberRoleGroup, error) {
	merged := make([]types.CreateLifecycleProjectMemberRoleGroup, len(existing))
	roleIndexes := make(map[string]int, len(existing))
	for index, group := range existing {
		merged[index] = group
		merged[index].Users = append([]string(nil), group.Users...)
		roleIndexes[strings.ToUpper(strings.TrimSpace(group.RoleKey))] = index
	}

	for _, change := range changes {
		roleKey := strings.ToUpper(strings.TrimSpace(change.RoleKey))
		userIDs := append([]string(nil), change.UserIDs...)
		if change.UseCurrentUser {
			actorID := strings.TrimSpace(currentUserID)
			if actorID == "" {
				return nil, fmt.Errorf("%w: current user is required for member change", ErrAgentValidation)
			}
			userIDs = append(userIDs, actorID)
		}
		userIDs = uniqueTrimmedStrings(userIDs)

		index, exists := roleIndexes[roleKey]
		if !exists {
			if change.Operation == "remove" {
				continue
			}
			memberType := strings.ToUpper(strings.TrimSpace(change.MemberType))
			if memberType == "" {
				memberType = "PARTICIPANT"
			}
			merged = append(merged, types.CreateLifecycleProjectMemberRoleGroup{
				RoleKey: roleKey, MemberType: memberType, Users: userIDs,
			})
			roleIndexes[roleKey] = len(merged) - 1
			continue
		}

		if change.Operation == "add" {
			merged[index].Users = uniqueTrimmedStrings(append(merged[index].Users, userIDs...))
			if strings.TrimSpace(merged[index].MemberType) == "" {
				memberType := strings.ToUpper(strings.TrimSpace(change.MemberType))
				if memberType == "" {
					memberType = "PARTICIPANT"
				}
				merged[index].MemberType = memberType
			}
			continue
		}

		removed := make(map[string]struct{}, len(userIDs))
		for _, userID := range userIDs {
			removed[userID] = struct{}{}
		}
		kept := make([]string, 0, len(merged[index].Users))
		for _, userID := range merged[index].Users {
			if _, shouldRemove := removed[strings.TrimSpace(userID)]; !shouldRemove {
				kept = append(kept, userID)
			}
		}
		merged[index].Users = kept
	}
	return merged, nil
}

func alignRequirementOwnerWithPMMembers(
	existing []types.CreateLifecycleProjectMemberRoleGroup,
	rawOwnerUserID string,
) []types.CreateLifecycleProjectMemberRoleGroup {
	ownerUserID := strings.TrimSpace(rawOwnerUserID)
	merged := make([]types.CreateLifecycleProjectMemberRoleGroup, len(existing))
	pmIndex := -1
	for index, group := range existing {
		merged[index] = group
		merged[index].Users = append([]string(nil), group.Users...)
		if strings.EqualFold(strings.TrimSpace(group.RoleKey), "PM") {
			pmIndex = index
		}
	}
	if ownerUserID == "" {
		return merged
	}
	if pmIndex < 0 {
		return append(merged, types.CreateLifecycleProjectMemberRoleGroup{
			RoleKey: "PM", MemberType: "OWNER", Users: []string{ownerUserID},
		})
	}
	users := []string{ownerUserID}
	for _, userID := range merged[pmIndex].Users {
		userID = strings.TrimSpace(userID)
		if userID != "" && userID != ownerUserID {
			users = append(users, userID)
		}
	}
	merged[pmIndex].Users = users
	if strings.TrimSpace(merged[pmIndex].MemberType) == "" {
		merged[pmIndex].MemberType = "OWNER"
	}
	return merged
}

func uniqueTrimmedStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if _, exists := seen[trimmed]; exists {
			continue
		}
		seen[trimmed] = struct{}{}
		result = append(result, trimmed)
	}
	return result
}

func agentPatchToLifecycle(patch types.AgentRequirementPatch) *types.LifecyclePatchRequirementRequest {
	req := &types.LifecyclePatchRequirementRequest{
		BusinessIDs: patch.CollaborationBusinessIDs, InfoReviewSites: patch.InfoReviewSites,
		Title:       patch.Title,
		Description: patch.Description,
		Summary:     patch.Summary,
		Priority:    patch.Priority,
		OwnerUserID: patch.OwnerUserID,
	}
	if patch.RegionalCollaborationTeam != nil || patch.RegionalOperations != nil || patch.RegionalSource != nil || patch.RegionalPublicity != nil {
		req.RegionalInfo = &types.RegionalRequirementFields{CollaborationTeam: patch.RegionalCollaborationTeam, Operations: patch.RegionalOperations, Source: patch.RegionalSource, Publicity: patch.RegionalPublicity}
	}
	if patch.ExpectedGoLive != nil {
		req.ExpectedGoLive = types.NullableString{Set: true, Value: *patch.ExpectedGoLive}
	}
	return req
}

func buildAgentChangeRecords(patch types.AgentRequirementPatch, before, after map[string]any) []types.AgentChangeRecord {
	fields := []struct {
		name    string
		present bool
	}{
		{name: "title", present: patch.Title != nil},
		{name: "description", present: patch.Description != nil},
		{name: "summary", present: patch.Summary != nil},
		{name: "priority", present: patch.Priority != nil},
		{name: "owner_user_id", present: patch.OwnerUserID != nil},
		{name: "expected_go_live", present: patch.ExpectedGoLive != nil},
		{name: "members", present: patch.MemberChanges != nil || (patch.OwnerUserID != nil && strings.TrimSpace(*patch.OwnerUserID) != "")},
		{name: "tags", present: patch.TagChanges != nil},
		{name: "info_review_sites", present: patch.InfoReviewSites != nil},
		{name: "collaboration_business_ids", present: patch.CollaborationBusinessIDs != nil},
		{name: "related_requirement_ids", present: patch.RelatedRequirementIDs != nil},
		{name: "regional_collaboration_team", present: patch.RegionalCollaborationTeam != nil},
		{name: "regional_operations", present: patch.RegionalOperations != nil},
		{name: "regional_source", present: patch.RegionalSource != nil},
		{name: "regional_publicity", present: patch.RegionalPublicity != nil},
	}
	changes := make([]types.AgentChangeRecord, 0, len(fields))
	for _, field := range fields {
		if !field.present || reflect.DeepEqual(before[field.name], after[field.name]) {
			continue
		}
		changes = append(changes, types.AgentChangeRecord{
			Field: field.name, Before: before[field.name], After: after[field.name],
		})
	}
	return changes
}

func mapAgentRequirementContext(input *types.LifecycleRequirement) *types.AgentRequirementContextResponse {
	if input == nil {
		return &types.AgentRequirementContextResponse{
			Members:       []types.AgentRoleMembers{},
			Phases:        []types.AgentPhaseSummary{},
			Nodes:         []types.AgentNodeSummary{},
			WorkItems:     []types.AgentWorkItemSummary{},
			Blockers:      []types.AgentBlocker{},
			RecentChanges: []types.AgentAuditSummary{},
		}
	}
	out := &types.AgentRequirementContextResponse{
		Requirement: types.AgentRequirementSummary{
			ID:               input.ID,
			RequirementNo:    input.RequirementNo,
			Title:            input.Title,
			Description:      input.Description,
			Summary:          input.Summary,
			Priority:         input.Priority,
			Status:           string(input.Status),
			CurrentPhaseCode: input.CurrentPhaseCode,
			Project:          types.AgentObjectRef{ID: input.ProjectID, Name: input.ProjectName},
			Space:            types.AgentObjectRef{ID: input.SpaceID, Name: input.SpaceName},
			Business:         types.AgentObjectRef{ID: input.BusinessID, Name: input.BusinessName},
			OwnerUserID:      input.OwnerUserID,
			ExpectedGoLive:   formatAgentOptionalDate(input.ExpectedGoLive),
			Creator:          types.AgentObjectRef{ID: input.CreatorID, Name: input.CreatorName},
			UpdatedAt:        formatAgentUnixTime(input.UpdatedAt),
			Version:          input.Version,
		},
		Members:       make([]types.AgentRoleMembers, 0, len(input.Members)),
		Phases:        make([]types.AgentPhaseSummary, 0, len(input.Phases)),
		Nodes:         []types.AgentNodeSummary{},
		WorkItems:     []types.AgentWorkItemSummary{},
		Blockers:      []types.AgentBlocker{},
		RecentChanges: []types.AgentAuditSummary{},
	}
	for _, group := range input.Members {
		mapped := types.AgentRoleMembers{
			RoleID:   group.RoleID,
			RoleKey:  group.RoleKey,
			RoleName: group.RoleName,
			Users:    make([]types.AgentUserSummary, 0, len(group.Users)),
		}
		for _, user := range group.Users {
			userID := user.UserID
			if userID == "" {
				userID = user.ID
			}
			mapped.Users = append(mapped.Users, types.AgentUserSummary{
				ID:         userID,
				Name:       user.Username,
				Department: user.Department,
			})
		}
		out.Members = append(out.Members, mapped)
	}
	for _, phase := range input.Phases {
		mapped := types.AgentPhaseSummary{
			ID:              phase.ID,
			Code:            phase.PhaseCode,
			Name:            phase.PhaseName,
			Status:          phase.Status,
			ProgressPercent: phase.ProgressPercent,
			Cards:           make([]types.AgentCardSummary, 0, len(phase.Cards)),
		}
		for _, card := range phase.Cards {
			code := card.NodeCode
			if code == "" {
				code = card.CardID
			}
			nodeID := firstNonEmpty(strings.TrimSpace(card.NodeID), strings.TrimSpace(card.RequirementNodeID))
			status := card.Status
			// Lifecycle phase cards may contain a UI-only projected active state.
			// MCP exposes the persisted node state so phases[].cards and nodes[] agree.
			if persisted, ok := input.Cards[code]; ok {
				status = persisted.Status
				nodeID = firstNonEmpty(strings.TrimSpace(persisted.NodeID), strings.TrimSpace(persisted.RequirementNodeID), nodeID)
			}
			mapped.Cards = append(mapped.Cards, types.AgentCardSummary{
				ID:     nodeID,
				Code:   code,
				Name:   card.Title,
				Status: string(status),
			})
		}
		out.Phases = append(out.Phases, mapped)
	}
	return out
}

func formatAgentUnixTime(seconds int64) string {
	if seconds <= 0 {
		return ""
	}
	return types.FormatTime(time.Unix(seconds, 0))
}

func formatAgentOptionalDate(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

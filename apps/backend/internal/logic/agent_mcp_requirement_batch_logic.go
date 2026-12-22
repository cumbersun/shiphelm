package logic

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

const (
	// agentRequirementBatchMaxRows 单批上限。T109（2026-08-26 拍板）与 Bug 批量统一为 20——
	// 数字不写死在文档里，实现期先用这个值，后续如需调整只改这一个常量，不动校验/分批逻辑。
	agentRequirementBatchMaxRows           = 20
	agentRequirementBatchAuditResourceType = "REQUIREMENT_BATCH"
	agentRequirementBatchAuditActionType   = "AGENT_REQUIREMENT_BATCH_CREATE"
	// agentRequirementBatchDefaultPriority 与单条建需求共用 REQ-9756 缺省值。
	// 配置中心可覆盖，见 RequirementBatchDefaultsConf.Priority。
	agentRequirementBatchDefaultPriority = requirementDefaultPriority
)

// AgentRequirementBatchRowValidationError 携带逐行校验失败的详情，供 ClassifyAgentMCPError 展开成
// HTTP 响应的 data.problems（镜像 AgentBugBatchRowValidationError，见 agent_mcp_bug_batch_logic.go）。
type AgentRequirementBatchRowValidationError struct {
	Problems []types.AgentRequirementBatchRowProblem
}

func (e *AgentRequirementBatchRowValidationError) Error() string {
	if e == nil || len(e.Problems) == 0 {
		return ErrAgentValidation.Error()
	}
	return fmt.Sprintf("%s: %d row(s) failed validation", ErrAgentValidation.Error(), len(e.Problems))
}

func (e *AgentRequirementBatchRowValidationError) Unwrap() error { return ErrAgentValidation }

func decodeAgentRequirementBatchCreateArguments(raw []byte) (types.AgentRequirementBatchCreateArguments, error) {
	var arguments types.AgentRequirementBatchCreateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.ImportBatchID = strings.TrimSpace(arguments.ImportBatchID)
	if arguments.ImportBatchID == "" {
		return arguments, fmt.Errorf("%w: import_batch_id is required", ErrAgentValidation)
	}
	// import_batch_id 落库为 audit_logs.resource_id（uuid 类型列），非 UUID 值会在读写两条路径都
	// 抛 22P02（沿用 T17 Bug 批量踩过的坑，见 agent_mcp_bug_batch_logic.go 同名校验的注释）。
	if _, err := uuid.Parse(arguments.ImportBatchID); err != nil {
		return arguments, fmt.Errorf("%w: import_batch_id must be a UUID", ErrAgentValidation)
	}
	if len(arguments.Rows) == 0 {
		return arguments, fmt.Errorf("%w: rows must not be empty", ErrAgentValidation)
	}
	if len(arguments.Rows) > agentRequirementBatchMaxRows {
		return arguments, fmt.Errorf("%w: rows must not exceed %d (got %d); split into multiple batches", ErrAgentValidation, agentRequirementBatchMaxRows, len(arguments.Rows))
	}
	// T30（PD 拍板）：项目/模板/业务线不再要求调用方给全——留空时由服务端填缺省值
	// （项目与业务线落"无"占位、模板取配置的 templateKey）。缺省值的解析放在
	// BatchCreateRequirements 里做（要查库），这里只做去空格，真正的必填兜底在那之后。
	arguments.BatchDefaults.ProjectID = strings.TrimSpace(arguments.BatchDefaults.ProjectID)
	arguments.BatchDefaults.TemplateID = strings.TrimSpace(arguments.BatchDefaults.TemplateID)
	arguments.BatchDefaults.BusinessID = strings.TrimSpace(arguments.BatchDefaults.BusinessID)
	// business_id 回归必填（T131，PD 2026-08-28 口径反转，推翻 T30 的业务线留空落占位）：
	// 占位业务线因跨空间可见性泄漏（P0）退役；project_id 维持可留空（占位项目每空间独立）。
	// F17：业务线选填。此前这里是硬必填（T131），而工具 schema
	// requirement-batch-create.tool.ts 现已改为 optional——「TS 说选填、Go 说必填」的层间
	// 不一致会让模型照 schema 省略业务线、请求却在解码层被拒。
	// Bug 侧 F11 正是栽在这个坑上（当时还因为 grep 漏了大小写又多绕一轮），四层必须一次改齐。
	//
	// 不设"业务线与 space_id 不能同时为空"的守卫：需求不像 Bug 有自己的 space_id 列，
	// 它的归属由 project_id（NOT NULL，缺省落该空间占位项目）保证，不会变成孤儿数据。
	arguments.BatchDefaults.Priority = strings.TrimSpace(arguments.BatchDefaults.Priority)
	for i := range arguments.Rows {
		row := &arguments.Rows[i]
		row.Title = strings.TrimSpace(row.Title)
		row.Description = strings.TrimSpace(row.Description)
		row.Priority = strings.TrimSpace(row.Priority)
	}
	return arguments, nil
}

// mergedAgentRequirementBatchRow 把行内值与批级默认值/服务端兜底合并：优先级行内非空优先，否则
// 回落批级默认，两者都空缺省 P2（与单条创建同一口径）；描述留空自动用标题兜底（T22 PRD 评审
// 保留 PRD 原设计——描述缺失不阻断创建）。
// T31：PD 不再参与合并——它恒等于发起人，在写入处直接取 actorID，调用方无从覆盖。
func mergedAgentRequirementBatchRow(row types.AgentRequirementBatchCreateRow, defaults types.AgentRequirementBatchCreateDefaults, defaultPriority string) types.AgentRequirementBatchCreateRow {
	merged := row
	if merged.Priority == "" {
		merged.Priority = defaults.Priority
	}
	if merged.Priority == "" {
		merged.Priority = defaultPriority
	}
	if merged.Description == "" {
		merged.Description = merged.Title
	}
	return merged
}

// buildAgentRequirementBatchMembers 构造单行的 members 角色组：PD 和 PMO 恒为发起人（T31 + T69.2）。
//
// T69.2（2026-08-25 拍板，撤销 T55.2 的"owner_user_id 逐行可指定"）：批量场景不再接受调用方指定
// 归属人——"批量就算指定人了也不给改，都用默认填上创建人"。PMO 角色组不再依赖入参 owner_user_id，
// 恒与 PD 组同一个 actorID，和 T31 对 PD 组的强制逻辑保持一致。
//
// PMO 角色组本身的必要性沿用 T55.2 的结论：需求列表/详情页的"PM"列是查询引擎按
// requirement_participants 里 role_key ∈ {PMO, PM} 解出来的（见 queryengine/sources/requirement/
// fields.go 的 pmo 字段 JsonPath: "$.members[roleKey=PMO|PM].users[*].userId"），只写
// requirements.pm_user_id 标量列不够，必须同步落一条 participants 记录。
// agentRequirementDefaultRoleKeys 是单条建需求时 members 留空的兜底角色组，与手动创建页
// 默认展示的角色集合保持一致（apps/frontend/src/constants/roleConfig.ts 的
// BASE_REQUIREMENT_PARTICIPANT_ROLES 去掉 UI，UI 由用户按需手动添加）。
//
// 为什么必须发全套而不是只发一个：members 的 role_key 列表不只是"参与人"，它同时驱动
// alignNodesWithEnabledRolesOnCreate → syncNodeStatusByEnabledRoles 的节点启停——只发 PD
// 会把 DEV/QC/OPS/TS 相关节点全部置为 skipped，建出一条流程残缺、没人能推进的需求。
// 手动创建之所以流程完整，正是因为前端固定发全套角色组（用户没选人时 users 为空数组）。
var agentRequirementDefaultRoleKeys = []string{"PMO", "PD", "DEV", "QC", "OPS", "TS"}

// buildAgentRequirementDefaultMembers 给单条建需求补默认角色组（T66）。
//
// 背景（QC 2026-08-24 实测卡死）：members 此前是 agent 侧必填且结构严格（role_key +
// member_type 枚举 + users 三个字段一个都不能少），模型只能靠猜——实测反复触发
// "members is required" → "member_type must be OWNER, PARTICIPANT or WATCHER" 的连续
// 校验失败重试，用户界面上表现为"创建需求"卡住十几分钟不动。而这个参数对模型来说根本没有
// 判断依据可言：平台不校验角色组与模板的对应关系，用户也极少在建需求时就点名每个角色的人。
//
// 修法与 T65 同一条原则：AI 不再自己拼一套，留空就走手动创建的同一份默认角色集合。
//
// T66c：PD 组默认填创建人，其余角色留空——这不是额外发明，而是补齐与手动创建的最后一处
// 差异。手动创建页会把当前用户预填进 PD 组（CreateRequirementPage.tsx 的
// form.setFieldValue(['participants','PD'], [creatorId])），批量建需求也一直是
// buildAgentRequirementBatchMembers(actorID, ...) 把 PD 填 actorID。只有单条 AI 建需求
// 在 T66 里补成了全空，后果不只是 PD 列显示"-"：autoCreateWorkItems 只给 users 非空的
// 角色组建工作项，全空就一条工作项都不建，于是 research_1（需求方案设计）下没有源工作项，
// ensureQualityReviewWorkItemForSourceInTx 也就投影不出「需求质量审查」AI 节点——
// 实测对照（REQ-2045 AI 建 vs REQ-2046 手动建，同项目、零手工任务）差的正是这个节点。
func buildAgentRequirementDefaultMembers(actorID string) []types.AgentRequirementMember {
	actorID = strings.TrimSpace(actorID)
	members := make([]types.AgentRequirementMember, 0, len(agentRequirementDefaultRoleKeys))
	for _, roleKey := range agentRequirementDefaultRoleKeys {
		users := []string{}
		if roleKey == "PD" && actorID != "" {
			users = []string{actorID}
		}
		members = append(members, types.AgentRequirementMember{
			RoleKey:    roleKey,
			MemberType: "PARTICIPANT",
			Users:      users,
		})
	}
	return members
}

func buildAgentRequirementBatchMembers(actorID string) []types.CreateLifecycleProjectMemberRoleGroup {
	return []types.CreateLifecycleProjectMemberRoleGroup{
		{RoleKey: "PD", MemberType: "PARTICIPANT", Users: []string{actorID}},
		{RoleKey: "PMO", MemberType: "PARTICIPANT", Users: []string{actorID}},
	}
}

// validateAgentRequirementBatchRows 做零 DB 开销的结构校验，一次性收集全部问题行（不 fail-fast）。
// 项目/模板/主导业务线存在性、owner_user_id 用户存在性等需要 DB 查询的校验，交给
// createRequirementInTx 在真正写入时统一做——同一批只有一个项目/模板/业务线，无效时所有行都会
// 失败，没必要逐行重复校验同一个东西（与 T17 Bug 批量 primary_business_id 的处理方式一致）。
func validateAgentRequirementBatchRows(merged []types.AgentRequirementBatchCreateRow) []types.AgentRequirementBatchRowProblem {
	var problems []types.AgentRequirementBatchRowProblem
	for i, row := range merged {
		rowNo := i + 1
		if row.Title == "" {
			problems = append(problems, types.AgentRequirementBatchRowProblem{Row: rowNo, Field: "title", Reason: "title is required"})
		} else if len([]rune(row.Title)) > 100 {
			problems = append(problems, types.AgentRequirementBatchRowProblem{Row: rowNo, Field: "title", Reason: "title must not exceed 100 characters"})
		}
		if !isValidPriority(row.Priority) {
			problems = append(problems, types.AgentRequirementBatchRowProblem{Row: rowNo, Field: "priority", Reason: "priority must be one of P0, P1, P2, P3"})
		}
	}
	return problems
}

// T64/T99（BUG-1980）：曾经这里会把 <p>导入批次：<uuid></p> 追加进描述正文尾部（T22 评审当时的
// 可追溯落点）。实际使用中它是纯噪音——用户在需求详情页看到自己写的描述后面挂了一串 UUID，
// 还会被富文本编辑器当成正文的一部分编辑掉，与 Bug 侧同一问题（T64 已删）。删掉不影响按批次号
// 召回：GetRequirementBatch（本文件下方）读的是审计表 audit_logs.resource_id 的快照，从不解析
// description 正文。

// findAgentRequirementBatchAuditRow 按批次号查那条 BatchCreateRequirements 落的审计记录，供幂等重放使用。
func (l *AgentMCPLogic) findAgentRequirementBatchAuditRow(batchID string) (*model.AuditLogs, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil {
		return nil, nil
	}
	rows, err := l.svcCtx.AuditLogsModel.FindList(l.ctx, model.AuditLogsFilter{
		ResourceType: agentRequirementBatchAuditResourceType,
		ResourceID:   batchID,
		ActionType:   agentRequirementBatchAuditActionType,
	}, 0, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0] == nil {
		return nil, nil
	}
	return rows[0], nil
}

// decodeAgentRequirementBatchAuditResult 从审计记录的 context.result 里解出批次创建时的快照。
func decodeAgentRequirementBatchAuditResult(row *model.AuditLogs) (*types.AgentRequirementBatchCreateResult, error) {
	var stored struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal([]byte(row.Context), &stored); err != nil {
		return nil, fmt.Errorf("%w: decode batch result: %v", ErrAgentAuditWrite, err)
	}
	var result types.AgentRequirementBatchCreateResult
	if err := json.Unmarshal(stored.Result, &result); err != nil {
		return nil, fmt.Errorf("%w: decode batch result payload: %v", ErrAgentAuditWrite, err)
	}
	return &result, nil
}

// replayAgentRequirementBatchCreate 幂等重放：同一个 import_batch_id 之前已经成功执行过，就从审计
// 上下文里原样取出首次结果返回，不重新写库、不重复发通知。找不到就返回 (nil, nil)，调用方据此
// 继续走正常创建流程（与 T17 replayAgentBugBatchCreate 同一套模式）。
func (l *AgentMCPLogic) replayAgentRequirementBatchCreate(batchID string) (*types.AgentRequirementBatchCreateResult, error) {
	row, err := l.findAgentRequirementBatchAuditRow(batchID)
	if err != nil || row == nil {
		return nil, err
	}
	return decodeAgentRequirementBatchAuditResult(row)
}

// BatchCreateRequirements 一次调用创建整批需求：数组入参、一次事务全成或全不成、一个 import_batch_id
// 幂等、批量场景只发一条汇总通知（T22 硬原则，与 T17 Bug 批量同一套：批量意图必须走批量工具，
// 禁止循环单条 codrive.requirement.save）。
func (l *AgentMCPLogic) BatchCreateRequirements(req *types.AgentRequirementBatchCreateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentRequirementBatchCreateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	actorID, err := l.validateAgentWrite(req, "codrive.requirement.batch_create")
	if err != nil {
		return nil, err
	}

	if replay, err := l.replayAgentRequirementBatchCreate(arguments.ImportBatchID); err != nil {
		return nil, err
	} else if replay != nil {
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID,
			Result:        *replay,
			ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", req.MCPContext.ActionID),
			ChangeRecords: []types.AgentChangeRecord{},
		}, nil
	}

	// T30：把留空的项目/模板/业务线补成服务端缺省值。放在幂等重放之后——重放命中时
	// 直接返回首次结果，不必再查一遍库。
	if err := l.applyAgentRequirementBatchDefaults(&arguments.BatchDefaults); err != nil {
		return nil, err
	}

	merged := make([]types.AgentRequirementBatchCreateRow, len(arguments.Rows))
	for i, row := range arguments.Rows {
		merged[i] = mergedAgentRequirementBatchRow(row, arguments.BatchDefaults, l.requirementBatchDefaultPriority())
	}
	problems := validateAgentRequirementBatchRows(merged)
	if len(problems) > 0 {
		return nil, &AgentRequirementBatchRowValidationError{Problems: problems}
	}

	meta := AgentAuditMeta{
		ActionID: req.MCPContext.ActionID, Tool: "codrive.requirement.batch_create", Intent: "requirement.batch_create",
		ResourceType: agentRequirementBatchAuditResourceType, ResourceID: arguments.ImportBatchID,
		ActionType: agentRequirementBatchAuditActionType, SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		created := make([]types.AgentRequirementBatchCreatedItem, 0, len(merged))
		for i, row := range merged {
			createReq := buildAgentRequirementBatchCreateReq(row, arguments, actorID)
			// suppressNotification=true：逐条飞书通知（webhook 广播频道 + DM）会炸群，整批汇总一条见下方；
			// 通用出站 webhook（requirement.created，下游系统集成用）不受影响，逐条照常发。
			out, err := tx.lifecycle.createRequirementInTx(createReq, true)
			if err != nil {
				return nil, fmt.Errorf("row %d: %w", i+1, err)
			}
			created = append(created, types.AgentRequirementBatchCreatedItem{ID: out.ID, RequirementNo: out.RequirementNo, Title: out.Title})
		}

		tx.lifecycle.afterCommitOrRun(func(run *LifecycleAPILogic) {
			sendAgentRequirementBatchSummaryNotification(run.svcCtx, run.ctx, actorID, created)
		})

		result := types.AgentRequirementBatchCreateResult{ImportBatchID: arguments.ImportBatchID, Total: len(created), Created: created}
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID,
			Result:    result,
			ResultRef: fmt.Sprintf("/api/agent/actions/%s/result", req.MCPContext.ActionID),
			ChangeRecords: []types.AgentChangeRecord{
				{Field: "requirement_batch.created_count", Before: nil, After: len(created)},
			},
		}, nil
	})
}

// buildAgentRequirementBatchCreateReq 把合并后的批量行组装成单条创建请求。
// T99（BUG-1980）：Description 直接透传 row.Description，不再追加"导入批次：<uuid>"标记——
// 那段文本纯粹是用户可见的噪音，删掉不影响 GetRequirementBatch 按批次号召回（数据源是审计快照，
// 从不解析描述正文），与 Bug 侧 T64 buildAgentBugBatchCreateReq 同一处理方式。
func buildAgentRequirementBatchCreateReq(row types.AgentRequirementBatchCreateRow, arguments types.AgentRequirementBatchCreateArguments, actorID string) *types.LifecycleCreateRequirementRequest {
	// T31 + T69.2（PD 拍板）：PD 和 PMO 恒等于发起人，这里直接取 actorID，不读任何入参——
	// 调用方即使塞了 pd_user_ids/owner_user_id 也无处生效。实际提出人一并作废，不再写入。
	members := buildAgentRequirementBatchMembers(actorID)
	return &types.LifecycleCreateRequirementRequest{
		ProjectID: arguments.BatchDefaults.ProjectID, TemplateID: arguments.BatchDefaults.TemplateID,
		Title:       row.Title,
		Description: row.Description,
		Priority:    row.Priority,
		BusinessID:  arguments.BatchDefaults.BusinessID, LeadBusinessID: arguments.BatchDefaults.BusinessID,
		OwnerUserID: actorID,
		CreatorID:   actorID, Members: members,
	}
}

// sendAgentRequirementBatchSummaryNotification 整批只发一条汇总飞书通知给发起操作的人，不是给每条
// 需求的 PD/负责人/关注人——批量导入统一未分配到具体节点负责人，批级也没有"关注人"概念
// （与 T17 sendAgentBugBatchSummaryNotification 同一套设计）。复用 requirement_status 模板但填合成
// 内容，webhook 广播频道 + DM 私信各发一条，覆盖 D3 通知抑制拍板。
func sendAgentRequirementBatchSummaryNotification(svcCtx *svc.ServiceContext, ctx context.Context, actorID string, created []types.AgentRequirementBatchCreatedItem) {
	if svcCtx == nil || len(created) == 0 {
		return
	}
	dmTargets := larknotify.ExtractUserLarkOpenIDs(ctx, []string{actorID}, svcCtx.UsersModel)
	titleCount := len(created)
	if titleCount > 3 {
		titleCount = 3
	}
	titles := make([]string, 0, titleCount)
	for _, item := range created[:titleCount] {
		titles = append(titles, item.Title)
	}
	suffix := ""
	if len(created) > 3 {
		suffix = " 等"
	}
	larknotify.SendLifecyclePushAsync(ctx, svcCtx.ConfPtr(), larknotify.LifecyclePush{
		TemplateType:     "requirement_status",
		PostTitle:        fmt.Sprintf("📋 批量导入 %d 条需求", len(created)),
		RequirementTitle: fmt.Sprintf("%s%s", strings.Join(titles, "、"), suffix),
		ShowStatus:       false,
		DMTargets:        dmTargets,
		DMClient:         svcCtx.LarkOpenAPIClient,
	}, svcCtx.UsersModel)
}

// GetRequirementBatch 按批次号召回整批需求（T28，与 Bug 侧 T21 的 GetBugBatch 对称）：
// 以那条批次审计记录为数据源解出创建时快照，再按快照里的 ID 回 requirements 表捞当前状态合并返回。
// 需求表没有 Bug 那样的 auto_source 列，批次号仅落在 audit_logs 审计表（T99 已删除描述正文尾部
// 的批次标记，见 buildAgentRequirementBatchCreateReq），所以召回只能走审计快照这条路——
// 这也正是不允许用标题相似度自行拼凑批次的原因（4-10 就是那样拿错成员的）。
// 可见性沿用 ensureAgentActionResultReadable：不允许拿别人的批次号探测存在性。
func (l *AgentMCPLogic) GetRequirementBatch(req *types.AgentRequirementBatchGetRequest) (*types.AgentRequirementBatchGetResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	lookup, err := parseAgentBatchIDLookup(req.ImportBatchID)
	if err != nil {
		return nil, err
	}
	batchID := strings.TrimSpace(req.ImportBatchID)
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementsModel == nil {
		return nil, fmt.Errorf("requirement model is not configured")
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	row, err := l.findAgentBatchAuditRowByLookup(lookup, agentRequirementBatchAuditResourceType, agentRequirementBatchAuditActionType)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, fmt.Errorf("%w: import batch %s not found", ErrAgentActionNotFound, batchID)
	}
	if err := l.ensureAgentActionResultReadable(row, actorID); err != nil {
		return nil, err
	}
	snapshot, err := decodeAgentRequirementBatchAuditResult(row)
	if err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(snapshot.Created))
	for _, item := range snapshot.Created {
		ids = append(ids, item.ID)
	}
	currentRows, err := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]types.AgentRequirementBatchItem, 0, len(currentRows))
	foundIDs := make(map[string]struct{}, len(currentRows))
	for _, current := range currentRows {
		if current == nil {
			continue
		}
		foundIDs[current.Id] = struct{}{}
		items = append(items, types.AgentRequirementBatchItem{
			ID:               current.Id,
			RequirementNo:    current.RequirementNo,
			Title:            current.Title,
			Status:           current.Status,
			Priority:         current.Priority,
			CurrentPhaseCode: current.CurrentPhaseCode,
			UpdatedAt:        types.FormatTime(current.UpdatedAt),
		})
	}
	missing := make([]types.AgentRequirementBatchSnapshotItem, 0)
	for _, snapItem := range snapshot.Created {
		if _, ok := foundIDs[snapItem.ID]; !ok {
			missing = append(missing, types.AgentRequirementBatchSnapshotItem{
				ID: snapItem.ID, RequirementNo: snapItem.RequirementNo, Title: snapItem.Title,
			})
		}
	}
	// 按前缀命中时回完整批次号，让调用方拿到可复用的完整 UUID。
	resolvedBatchID := batchID
	if row.ResourceId.Valid && row.ResourceId.String != "" {
		resolvedBatchID = row.ResourceId.String
	}
	return &types.AgentRequirementBatchGetResponse{
		ImportBatchID: resolvedBatchID,
		CreatedTotal:  snapshot.Total,
		Items:         items,
		MissingItems:  missing,
	}, nil
}

// requirementBatchDefaultPriority 保留配置中心显式覆盖，否则使用统一缺省值。
// 不复用 agentDefaultWorkItemPriority——那个常量工作项也在用，动它会把工作项一起改掉。
func (l *AgentMCPLogic) requirementBatchDefaultPriority() string {
	if l != nil && l.svcCtx != nil {
		if configured := strings.TrimSpace(l.svcCtx.Conf().RequirementBatchDefaults.Priority); configured != "" {
			return configured
		}
	}
	return agentRequirementBatchDefaultPriority
}

// applyAgentRequirementBatchDefaults 把留空的批级字段补成服务端缺省值（T30 立，T37 改解析方式）。
//
// PD 拍板批量建需求不再追问项目/模板/业务线：项目与业务线落该空间的"无归属"占位实体。
//
// 模板不在这里补：T64 起 defaults.TemplateID 留空就保持留空，一路透传给
// createRequirementInTx，那里已经会按 resolvePublishedTemplate("") 回落到平台默认模板
// （is_default=true），跟手动创建同一条路径、同一个结果——不需要在 agent-mcp 这层单独解析。
//
// T37 起占位实体**按空间解析**，不再读 Nacos 里的一对固定 ID——旧做法在多空间下会把
// 需求落到别人空间的占位项目上，而且不报任何错（详见 requirement_placeholder.go 文件头）。
func (l *AgentMCPLogic) applyAgentRequirementBatchDefaults(defaults *types.AgentRequirementBatchCreateDefaults) error {
	if defaults == nil || l == nil || l.svcCtx == nil {
		return nil
	}
	// 两个归属都给全了就不需要占位，也就不需要知道空间——这条要放在空间推断之前，
	// 否则用户明明指定了项目和业务线，却因为拿不到空间被拒，纯属添乱。
	if defaults.ProjectID != "" && defaults.BusinessID != "" {
		return nil
	}

	spaceID, err := l.resolveRequirementBatchSpaceID(defaults.SpaceID)
	if err != nil {
		return err
	}
	placeholder, found, err := resolveOrCreatePlaceholderOwnership(l.ctx, l.svcCtx.DefaultDB, spaceID)
	if err != nil {
		return err
	}
	if !found {
		return errUnknownSpaceOrPlaceholderMissing(l.ctx, l.svcCtx.DefaultDB, spaceID)
	}
	if defaults.ProjectID == "" {
		defaults.ProjectID = placeholder.ProjectID
	}
	// F17：业务线缺省时**留 NULL**，不再补占位业务线。
	//
	// 原逻辑是「业务线为空 → 取占位项目绑定的业务线；没绑就报错」。占位业务线因一期 P0
	// 跨空间可见性泄漏已于 2026-08-29 永久废除，占位项目也不再绑业务线，这段只剩抛错。
	//
	// 留 NULL 是安全的：requirements.business_id / lead_business_id 本就可空，
	// test 库现存 277 条需求的 business_id 就是 NULL——这不是新形态。
	// 归属由 project_id（NOT NULL）保证：缺省会落到该空间的「无归属」占位项目，
	// 占位项目按空间隔离（projects.space_id 单值），不存在业务线那种跨空间泄漏。
	//
	// 补选业务线之前不允许推进流程，由 requirement_placeholder_guard 拦（F19 改判据）。
	return nil
}

// resolveRequirementBatchSpaceID 定位这批需求属于哪个空间。
//
// 三层，缺一不可：调用方显式给的 > 用户只有一个授权空间就用它 > 报错请用户指明。
// 第二三层不能省——前端的上下文信封在超长时**会把 space 字段第一个裁掉**
// （apps/frontend/src/utils/pageContext.ts），且只在需要时才发，
// 所以不能假设模型一定拿得到 space_id。
//
// 多个授权空间时**绝不随便挑一个**：挑错了需求会建到别人的空间里，且没有任何报错。
// applyAgentRequirementCreateDefaults 单条建需求版的占位归属补全（T123）。
//
// PD 口径（2026-08-27，用户实测拍板）：单条建需求与批量创建（T30）同口径——用户没指定
// 项目/业务线时不追问，直接落该空间的"无归属"占位实体。此前单条路径从未跟上 T30：
// agent-mcp 的 legacyCreateSchema 与本包的 validateAgentRequirementCreateArguments 两层
// 都把 project_id/business_id 设成必填，模型留空调用被拒后只能反复转头追问用户
// （实测连确认卡都过了还再问一轮项目）。
//
// 复用批量的空间推断（resolveRequirementBatchSpaceID）与占位解析
// （resolvePlaceholderOwnership），不另起一套。必须在 prepareAgentRequirementCreateExecution
// 之前调用——依赖锁按 project_id 查行，空值会直接 ErrNotFound。
func (l *AgentMCPLogic) applyAgentRequirementCreateDefaults(arguments *types.AgentRequirementCreateArguments) error {
	if arguments == nil || l == nil || l.svcCtx == nil {
		return nil
	}
	hasBusiness := strings.TrimSpace(arguments.BusinessID) != "" || len(arguments.BusinessIDs) > 0 || len(arguments.CollaborationBusinessIDs) > 0
	if strings.TrimSpace(arguments.ProjectID) != "" && hasBusiness {
		return nil
	}
	spaceID, err := l.resolveRequirementBatchSpaceID(arguments.SpaceID)
	if err != nil {
		return err
	}
	placeholder, found, err := resolveOrCreatePlaceholderOwnership(l.ctx, l.svcCtx.DefaultDB, spaceID)
	if err != nil {
		return err
	}
	if !found {
		return errUnknownSpaceOrPlaceholderMissing(l.ctx, l.svcCtx.DefaultDB, spaceID)
	}
	if strings.TrimSpace(arguments.ProjectID) == "" {
		arguments.ProjectID = placeholder.ProjectID
	}
	// F17：业务线缺省时**留 NULL**，不再补占位业务线。
	//
	// 原逻辑是「业务线为空 → 取占位项目绑定的业务线；没绑就报错」。占位业务线因一期 P0
	// 跨空间可见性泄漏已于 2026-08-29 永久废除，占位项目也不再绑业务线，这段只剩抛错。
	//
	// 留 NULL 是安全的：requirements.business_id / lead_business_id 本就可空，
	// test 库现存 277 条需求的 business_id 就是 NULL——这不是新形态。
	// 归属由 project_id（NOT NULL）保证：缺省会落到该空间的「无归属」占位项目，
	// 占位项目按空间隔离（projects.space_id 单值），不存在业务线那种跨空间泄漏。
	//
	// 补选业务线之前不允许推进流程，由 requirement_placeholder_guard 拦（F19 改判据）。
	return nil
}

// 【已删除】applyAgentBugCreateBusinessDefault —— 建 Bug 版的占位业务线补全（T126/T129）。
// F11「Bug 业务线真正可留空、靠 space_id 定位空间」落地后，它同时失去必要性并变成故障源：
// 占位业务线是一期 P0 跨空间泄漏的根源，已于 2026-08-29 清理，函数只会稳定抛出
// errPlaceholderNotPreparedForSpace——一条指向需求侧占位脚本的错误出现在建 Bug 路径上。
// 建需求侧的 applyAgentRequirementCreateDefaults 仍在用占位机制（占位项目按空间隔离，
// 与被清理的全局占位业务线不是一回事），不要顺手一起删；需求侧的改造见批次二 F17-F21。

func (l *AgentMCPLogic) resolveRequirementBatchSpaceID(explicit string) (string, error) {
	// P1a：管道注入的当前空间优先于模型入参。
	//
	// 值本来就在会话上下文信封里（page_context.space.id），模型只是把它读出来再抄一遍，
	// 36 位 UUID 抄错一位肉眼看不出来（2026-08-30 实测：6c6c376f… → 6c6f376f…，整轮 E2E 白跑）。
	// 现在由前端 → limen 调用上下文 → agent-mcp → X-Codrive-Space-Id 一路带过来，
	// 模型经不经手都不影响正确性。
	//
	// **仍然要校验授权范围**：这个值来自请求头，不是权限凭据。
	// 取不到就回退到模型入参——limen 缺变量时会静默跳过该出站键，
	// 前端/limen 未上线时必须与改造前行为一致（P1a 的"加通道不拆旧路"）。
	if piped := ctxkey.GetCallerSpaceID(l.ctx); piped != "" {
		explicit = piped
	}
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		// 显式传来的 space_id 必须落在用户的授权空间内才采信。
		//
		// 原来这里拿到什么就用什么。2026-08-30 真机实测：模型把 space_id 第 4 位
		// c 写成了 f（6c6c376f… → 6c6f376f…），这个不存在的 ID 一路走到占位解析，
		// 报出"该空间还没启用占位项目，请管理员执行 manual__t32…sql"——
		// 把排查方向带到"给一个不存在的空间跑初始化脚本"，整轮 E2E 白跑。
		// 36 位 UUID 错一位，肉眼几乎看不出来，必须由系统点名。
		//
		// 这里只报错、**不替模型改成别的空间**：用户可能有多个空间，猜错就会把需求
		// 建到错误的空间里，比报错严重得多。错误里列出有效 ID，模型可据此自行纠正。
		// 授权范围为空时（例如系统管理员跳过了业务线隔离校验）不做这层判断，保持原行为。
		if scope, hasScope := ctxkey.GetListScope(l.ctx); hasScope && len(scope.SpaceIDs) > 0 {
			authorized := false
			for _, id := range scope.SpaceIDs {
				if strings.TrimSpace(id) == trimmed {
					authorized = true
					break
				}
			}
			if !authorized {
				return "", fmt.Errorf("%w: space_id=%s 不在当前用户可访问的空间范围内。"+
					"最常见的原因是这个 ID 抄错了一位——请从会话上下文信封的 space.id 重新取值。"+
					"当前可用的空间 ID：%s",
					ErrAgentValidation, trimmed, strings.Join(scope.SpaceIDs, ", "))
			}
		}
		return trimmed, nil
	}
	scope, _ := ctxkey.GetListScope(l.ctx)
	var candidates []string
	seen := map[string]bool{}
	for _, id := range scope.SpaceIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		candidates = append(candidates, id)
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("%w: 无法确定这批需求属于哪个空间（当前用户没有可用空间）。"+
			"请在 batch_defaults 里传 space_id，或直接指定 project_id 和 business_id", ErrAgentValidation)
	}
	if len(candidates) == 1 {
		return candidates[0], nil
	}

	// 多空间再收敛一次：只看**真正启用了占位机制**的空间。线上多空间用户是常态
	// （实测有用户 space_count=2），若到这里就直接报错，PD 拍板的"不再追问归属"
	// 会变成"改追问空间"，等于没改善。绝大多数情况下只有一个空间跑过脚本，歧义自然消失。
	prepared, err := spacesWithPlaceholderPrepared(l.ctx, l.svcCtx.DefaultDB, candidates)
	if err != nil {
		return "", err
	}
	if len(prepared) == 1 {
		return prepared[0], nil
	}
	if len(prepared) == 0 {
		// 一个都没准备。占位项目改成按需自建之后（resolveOrCreatePlaceholderOwnership），
		// "没准备"不再等于"功能没启用"，只说明这些空间还没建过无归属的需求，
		// 所以不能再报"请管理员执行脚本"——那条指引会把人带偏。
		// 这里剩下的仍是真歧义：多个空间都能建，**绝不随便挑**。
		return "", fmt.Errorf("%w: 当前用户有多个空间（%s），无法确定这批需求建在哪个。"+
			"请让用户明确说明是哪个空间后，在 space_id 里传入；或者直接指定 project_id",
			ErrAgentValidation, strings.Join(candidates, ", "))
	}
	// 确实有多个空间都启用了：**绝不随便挑**——挑错了需求会静默建到别人空间里。
	return "", fmt.Errorf("%w: 当前用户有多个已启用的空间（%s），无法确定这批需求建在哪个。"+
		"请让用户明确说明是哪个空间后，在 batch_defaults.space_id 里传入；"+
		"或者直接指定 project_id 和 business_id", ErrAgentValidation, strings.Join(prepared, ", "))
}

// T64（PD 2026-08-24 改口径）：单条与批量都不再单独解析缺省模板。此前这里维护一套独立的
// resolveRequirementDefaultTemplateID()（按配置的 TemplateKey 在 PUBLISHED 模板里精确匹配，
// 刻意绕开 is_default），初衷是"is_default 是运营随手会拨的开关，不可靠"；但代价是 AI 建的
// 需求和手动建的需求用了两个不同的默认模板，且配置的 key 在目标环境对不上时 AI 建需求直接
// 报错。PD 拍板：线上本来就只有一个默认模板，两条路径必须共用同一个——不需要第二套配置，
// 也不需要在这里做任何解析。template_id 留空时直接透传，createRequirementInTx 早已有
// resolvePublishedTemplate("") → FindDefaultPublished()（is_default=true）这条回落，
// 跟手动创建走的是同一行代码。
//
// 附带修复：requirement_review_integration.go 的 ensureRequirementReviewWorkItemsInTx 只在
// template.IsDefault 为真时才生成"需求信息评审"系统工作项——此前 AI 建的需求用的模板
// is_default=false，这个评审任务从未生成过；对齐 is_default 后自动补上，不需要额外改动。

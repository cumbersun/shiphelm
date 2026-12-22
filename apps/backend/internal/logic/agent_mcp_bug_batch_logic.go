package logic

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
)

const (
	agentBugBatchMaxRows = 20
	// agentBugBatchAutoSourceItemKey 标记批量导入创建的 Bug，供按 auto_source 筛选/清理（T17 D-4 拍板）。
	// 这个 item_key 需要在空间的 autoSource 枚举配置里手工加一条（PRD评审 P-1 待办），
	// 否则前端展示这个值时可能显示为未知选项，但不影响写入本身——系统强制写入的常量不是需要防御的
	// 用户输入，这里不对它做枚举校验（校验现有 autoSource 枚举是给用户传值场景用的，见
	// validateAgentBugCreateEnumValues 对 arguments.AutoSource 的处理）。
	agentBugBatchAutoSourceItemKey = "abee_batch_import"
	agentBugBatchAuditResourceType = "BUG_BATCH"
	agentBugBatchAuditActionType   = "AGENT_BUG_BATCH_CREATE"
	// agentBugBatchDefaultsInheritanceWindow 见 inheritRecentBugBatchRequirementID。
	agentBugBatchDefaultsInheritanceWindow = 3 * time.Minute
)

// AgentBugBatchRowValidationError 携带逐行校验失败的详情，供 ClassifyAgentMCPError 展开成
// HTTP 响应的 data.problems（镜像既有的 AgentBusinessRuleBlockedError 模式，见 agent_mcp_node_logic.go）。
type AgentBugBatchRowValidationError struct {
	Problems []types.AgentBugBatchRowProblem
}

func (e *AgentBugBatchRowValidationError) Error() string {
	if e == nil || len(e.Problems) == 0 {
		return ErrAgentValidation.Error()
	}
	return fmt.Sprintf("%s: %d row(s) failed validation", ErrAgentValidation.Error(), len(e.Problems))
}

func (e *AgentBugBatchRowValidationError) Unwrap() error { return ErrAgentValidation }

func decodeAgentBugBatchCreateArguments(raw []byte) (types.AgentBugBatchCreateArguments, error) {
	var arguments types.AgentBugBatchCreateArguments
	if err := decodeAgentArguments(raw, &arguments); err != nil {
		return arguments, err
	}
	arguments.ImportBatchID = strings.TrimSpace(arguments.ImportBatchID)
	if arguments.ImportBatchID == "" {
		return arguments, fmt.Errorf("%w: import_batch_id is required", ErrAgentValidation)
	}
	// import_batch_id 会作为 audit_logs.resource_id 落库，而这一列在库里是 uuid 类型，
	// 非 UUID 值会让读写两条路径都抛 22P02（invalid input syntax for type uuid）。
	// 在入口挡住，换成明确的参数错误；sqlmock 不做类型校验，指望单测发现不了这类问题
	// （2026-08-17 冒烟实测踩到）。
	if _, err := uuid.Parse(arguments.ImportBatchID); err != nil {
		return arguments, fmt.Errorf("%w: import_batch_id must be a UUID", ErrAgentValidation)
	}
	if len(arguments.Rows) == 0 {
		return arguments, fmt.Errorf("%w: rows must not be empty", ErrAgentValidation)
	}
	if len(arguments.Rows) > agentBugBatchMaxRows {
		return arguments, fmt.Errorf("%w: rows must not exceed %d (got %d); split into multiple batches", ErrAgentValidation, agentBugBatchMaxRows, len(arguments.Rows))
	}
	// batch_defaults.primary_business_id 选填（F11）。沿革：T126 放开 → T131 因跨空间泄漏
	// 收紧回必填 → F11 随 bugs.space_id 落地重新放开。
	//
	// 这里此前还留着 T131 的硬必填，而工具 schema（batch-create-bugs.tool.ts）早已改成
	// optional —— 「TS 说选填、Go 说必填」的层间不一致，和 F11 单条路径那次漏网同一种。
	// 模型照 schema 省略业务线，请求却在 Go 解码层被拒。
	arguments.BatchDefaults.SpaceID = strings.TrimSpace(arguments.BatchDefaults.SpaceID)
	arguments.BatchDefaults.PrimaryBusinessID = strings.TrimSpace(arguments.BatchDefaults.PrimaryBusinessID)
	// 「业务线与 space_id 不能同时为空」这道孤儿守卫**不在这里**，在 BatchCreateBugs 里、
	// 管道注入之后——decode 是纯函数拿不到 ctx，在这里判会先于 P1a 的空间注入执行，
	// 把本来能自动补上空间的正常调用误杀（2026-08-31 真机实测：第一次调用被 agent-mcp
	// 的确认门拦下没到后端，用户点确认后才在这里被拒，表现为"确认了却建不出来"）。
	arguments.BatchDefaults.RequirementID = strings.TrimSpace(arguments.BatchDefaults.RequirementID)
	arguments.BatchDefaults.DiscoveryMethod = strings.TrimSpace(arguments.BatchDefaults.DiscoveryMethod)
	arguments.BatchDefaults.DiscoveryPhase = strings.TrimSpace(arguments.BatchDefaults.DiscoveryPhase)
	for i := range arguments.Rows {
		row := &arguments.Rows[i]
		row.Title = strings.TrimSpace(row.Title)
		row.Description = strings.TrimSpace(row.Description)
		row.Severity = strings.ToLower(strings.TrimSpace(row.Severity))
		row.BugType = strings.TrimSpace(row.BugType)
		row.DiscoveryMethod = strings.TrimSpace(row.DiscoveryMethod)
		row.DiscoveryPhase = strings.TrimSpace(row.DiscoveryPhase)
		row.Reproducible = strings.ToLower(strings.TrimSpace(row.Reproducible))
	}
	return arguments, nil
}

// mergedAgentBugBatchRow 把行内值与批级默认值合并：行内非空优先，否则回落批级默认（PRD评审 C1
// 字段三分法：业务线/发现手段/发现阶段是批级公共字段，一张卡收齐，行内可覆盖）。
func mergedAgentBugBatchRow(row types.AgentBugBatchCreateRow, defaults types.AgentBugBatchCreateDefaults) types.AgentBugBatchCreateRow {
	merged := row
	if merged.DiscoveryMethod == "" {
		merged.DiscoveryMethod = defaults.DiscoveryMethod
	}
	if merged.DiscoveryPhase == "" {
		merged.DiscoveryPhase = defaults.DiscoveryPhase
	}
	if len(merged.ClientTypes) == 0 {
		merged.ClientTypes = defaults.ClientTypes
	}
	return merged
}

// validateAgentBugBatchRows 对合并后的每一行做结构+枚举校验，收集全部问题（不 fail-fast，
// 一次性把所有问题行都报出来，而不是改一行报一次）。primary_business_id 是批级字段，不在这里
// 逐行校验——它的存在性/权限校验交给 BugLogic.Create 在写入第一行时统一做（同一批只有一条
// 业务线，无效时所有行都会失败，没必要逐行重复报同一个错误）。
func (l *AgentMCPLogic) validateAgentBugBatchRows(merged []types.AgentBugBatchCreateRow) ([]types.AgentBugBatchRowProblem, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.EnumConfigsModel == nil {
		return nil, fmt.Errorf("bug enum config model is not configured")
	}
	rows, err := l.svcCtx.EnumConfigsModel.FindByEntityTypeAndKeys(l.ctx, "bug", agentBugEnumFieldKeys, false)
	if err != nil {
		return nil, err
	}
	allowedByField := make(map[string]map[string]struct{}, len(agentBugEnumFieldKeys))
	// F13：每个字段的兜底值（is_default=true）。留空时用它补齐，而不是报 required——
	// 见 defaultByField 在 checkEnum 里的用法。
	defaultByField := make(map[string]string, len(agentBugEnumFieldKeys))
	for _, row := range rows {
		if row == nil {
			continue
		}
		if _, ok := allowedByField[row.FieldKey]; !ok {
			allowedByField[row.FieldKey] = make(map[string]struct{})
		}
		allowedByField[row.FieldKey][row.ItemKey] = struct{}{}
		if row.IsDefault {
			defaultByField[row.FieldKey] = row.ItemKey
		}
	}
	// checkEnum 返回 (问题, 补齐后的值)。留空时优先用该字段的兜底值补齐（F13），
	// 只有该字段压根没配兜底值才报 required。
	//
	// 为什么必须这样：这些字段语义上"有默认值"（system_prompt 让模型「推不出就取
	// is_default=true 的那项」），契约上却是必填——两件事不能并存。模型读到有默认值
	// 就会省略，工具却拒收，于是每次批量建 Bug 都要先撞一次 VALIDATION_FAILED 再重试。
	// 2026-08-31 真机连测四轮坐实：先补参数说明、再补 is_default 数据、再把 is_default
	// 透出给模型，都只是让模型省略得更彻底，因为矛盾在契约本身。
	checkEnum := func(rowNo int, field, configKey, value string) (*types.AgentBugBatchRowProblem, string) {
		if value == "" {
			if fallback, ok := defaultByField[configKey]; ok {
				return nil, fallback
			}
			return &types.AgentBugBatchRowProblem{
				Row: rowNo, Field: field,
				Reason: fmt.Sprintf("%s is required and no default is configured for it", field),
			}, ""
		}
		allowed := allowedByField[configKey]
		if _, ok := allowed[value]; ok {
			return nil, value
		}
		supported := make([]string, 0, len(allowed))
		for itemKey := range allowed {
			supported = append(supported, itemKey)
		}
		sort.Strings(supported)
		return &types.AgentBugBatchRowProblem{
			Row: rowNo, Field: field,
			Reason: fmt.Sprintf("unsupported %s %q; supported active values: %s", field, value, strings.Join(supported, ", ")),
		}, ""
	}

	var problems []types.AgentBugBatchRowProblem
	for i, row := range merged {
		rowNo := i + 1
		if row.Title == "" {
			problems = append(problems, types.AgentBugBatchRowProblem{Row: rowNo, Field: "title", Reason: "title is required"})
		} else if len(utf16.Encode([]rune(row.Title))) > 120 {
			problems = append(problems, types.AgentBugBatchRowProblem{Row: rowNo, Field: "title", Reason: "title must not exceed 120 characters"})
		}
		if row.Description == "" {
			problems = append(problems, types.AgentBugBatchRowProblem{Row: rowNo, Field: "description", Reason: "description is required"})
		}
		// 补齐后的值写回 merged[i]——merged 是切片，调用方拿到的就是补齐后的行。
		if p, v := checkEnum(rowNo, "severity", "severity", row.Severity); p != nil {
			problems = append(problems, *p)
		} else {
			merged[i].Severity = v
		}
		if p, v := checkEnum(rowNo, "bug_type", "bugType", row.BugType); p != nil {
			problems = append(problems, *p)
		} else {
			merged[i].BugType = v
		}
		if len(row.ClientTypes) == 0 {
			// 与其它枚举同口径：留空取兜底值，没配兜底值才报 required。
			if p, v := checkEnum(rowNo, "client_types", "clientType", ""); p != nil {
				problems = append(problems, *p)
			} else {
				merged[i].ClientTypes = []string{v}
			}
		} else {
			normalized := make([]string, 0, len(row.ClientTypes))
			for _, ct := range row.ClientTypes {
				if p, v := checkEnum(rowNo, "client_types", "clientType", strings.TrimSpace(ct)); p != nil {
					problems = append(problems, *p)
				} else {
					normalized = append(normalized, v)
				}
			}
			if len(normalized) == len(row.ClientTypes) {
				merged[i].ClientTypes = normalized
			}
		}
		if p, v := checkEnum(rowNo, "discovery_method", "discoveryMethod", row.DiscoveryMethod); p != nil {
			problems = append(problems, *p)
		} else {
			merged[i].DiscoveryMethod = v
		}
		if p, v := checkEnum(rowNo, "discovery_phase", "discoveryPhase", row.DiscoveryPhase); p != nil {
			problems = append(problems, *p)
		} else {
			merged[i].DiscoveryPhase = v
		}
		if row.Reproducible != "" && row.Reproducible != "consistent" && row.Reproducible != "occasional" {
			problems = append(problems, types.AgentBugBatchRowProblem{Row: rowNo, Field: "reproducible", Reason: "reproducible must be consistent or occasional"})
		}
	}
	return problems, nil
}

// T64（QC 报"导入的bug描述中，新增了无用的导入批次信息"，P1）：原先这里会把
// `<p>导入批次：<uuid></p>` 追加进描述正文尾部（T17 D-4 的"给人工核对用"那一半）。
// 实际使用中它是纯噪音——用户打开 Bug 详情看到的是自己写的内容后面挂了一串 UUID，
// 还会被富文本编辑器当成正文的一部分编辑掉。
//
// 删掉它不影响任何程序化能力：按批次号召回（GetBugBatch / codrive.bug.batch_get）读的是
// **审计表**（见 agent_mcp_batch_id_lookup.go 的 findAgentBatchAuditRowByLookup，查的是
// audit_logs.resource_id），从来不解析这段文本；bug_search 的 keyword 也只匹配
// id/title/bug_no，本来就搜不到描述正文。批次归属在界面上仍可辨认——auto_source 会标成
// "Abee批量导入"（agentBugBatchAutoSourceItemKey），只是不再展示具体是哪一批的 UUID。

// findAgentBugBatchAuditRow 按批次号查那条 BatchCreateBugs 落的审计记录，供幂等重放（写路径）和
// GetBugBatch（读路径，T21）共用。找不到返回 (nil, nil)。
func (l *AgentMCPLogic) findAgentBugBatchAuditRow(batchID string) (*model.AuditLogs, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.AuditLogsModel == nil {
		return nil, nil
	}
	rows, err := l.svcCtx.AuditLogsModel.FindList(l.ctx, model.AuditLogsFilter{
		ResourceType: agentBugBatchAuditResourceType,
		ResourceID:   batchID,
		ActionType:   agentBugBatchAuditActionType,
	}, 0, 1)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || rows[0] == nil {
		return nil, nil
	}
	return rows[0], nil
}

// decodeAgentBugBatchAuditResult 从审计记录的 context.result 里解出批次创建时的快照。
func decodeAgentBugBatchAuditResult(row *model.AuditLogs) (*types.AgentBugBatchCreateResult, error) {
	var stored struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal([]byte(row.Context), &stored); err != nil {
		return nil, fmt.Errorf("%w: decode batch result: %v", ErrAgentAuditWrite, err)
	}
	var result types.AgentBugBatchCreateResult
	if err := json.Unmarshal(stored.Result, &result); err != nil {
		return nil, fmt.Errorf("%w: decode batch result payload: %v", ErrAgentAuditWrite, err)
	}
	return &result, nil
}

// replayAgentBugBatchCreate 幂等重放：同一个 import_batch_id 之前已经成功执行过，就从审计
// 上下文里原样取出首次结果返回，不重新写库、不重复发通知（T17 D-a）。找不到就返回
// (nil, nil)，调用方据此继续走正常创建流程。
func (l *AgentMCPLogic) replayAgentBugBatchCreate(batchID string) (*types.AgentBugBatchCreateResult, error) {
	row, err := l.findAgentBugBatchAuditRow(batchID)
	if err != nil || row == nil {
		return nil, err
	}
	return decodeAgentBugBatchAuditResult(row)
}

// GetBugBatch 按批次号召回整批 Bug（T21，方案 A）：以幂等重放同一条审计记录为数据源解出创建时
// 快照，再按快照里的 ID 回 bugs 表捞当前实时状态合并返回。只有批次的操作者本人（或能读取关联需求
// 审计轨迹的人，走 ensureAgentActionResultReadable 同一套可见性规则）才能查——不允许拿别人的批次号
// 探测存在性。
func (l *AgentMCPLogic) GetBugBatch(req *types.AgentBugBatchGetRequest) (*types.AgentBugBatchGetResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	// T28：允许传完整 UUID 或 ≥8 位前缀（界面上批次号被截断成 8 位，用户手里常常只有这段）。
	lookup, err := parseAgentBatchIDLookup(req.ImportBatchID)
	if err != nil {
		return nil, err
	}
	batchID := strings.TrimSpace(req.ImportBatchID)
	if l == nil || l.svcCtx == nil || l.svcCtx.BugsModel == nil {
		return nil, fmt.Errorf("bug model is not configured")
	}
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	row, err := l.findAgentBatchAuditRowByLookup(lookup, agentBugBatchAuditResourceType, agentBugBatchAuditActionType)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, fmt.Errorf("%w: import batch %s not found", ErrAgentActionNotFound, batchID)
	}
	if err := l.ensureAgentActionResultReadable(row, actorID); err != nil {
		return nil, err
	}
	snapshot, err := decodeAgentBugBatchAuditResult(row)
	if err != nil {
		return nil, err
	}

	ids := make([]string, 0, len(snapshot.Created))
	for _, item := range snapshot.Created {
		ids = append(ids, item.ID)
	}
	currentRows, err := l.svcCtx.BugsModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	items, _, err := l.buildAgentBugListItems(currentRows)
	if err != nil {
		return nil, err
	}
	foundIDs := make(map[string]struct{}, len(items))
	for _, item := range items {
		foundIDs[item.ID] = struct{}{}
	}
	missing := make([]types.AgentBugBatchSnapshotItem, 0)
	for _, snapItem := range snapshot.Created {
		if _, ok := foundIDs[snapItem.ID]; !ok {
			missing = append(missing, types.AgentBugBatchSnapshotItem{ID: snapItem.ID, BugNo: snapItem.BugNo, Title: snapItem.Title})
		}
	}
	// T28：按前缀命中时回完整批次号（取自审计记录），让调用方拿到可复用的完整 UUID，
	// 而不是把它自己传进来的那段前缀原样回显。
	resolvedBatchID := batchID
	if row.ResourceId.Valid && row.ResourceId.String != "" {
		resolvedBatchID = row.ResourceId.String
	}
	return &types.AgentBugBatchGetResponse{
		ImportBatchID: resolvedBatchID,
		CreatedTotal:  snapshot.Total,
		Items:         items,
		MissingItems:  missing,
	}, nil
}

// inheritRecentBugBatchRequirementID 检测"疑似同一份数据被拆成多次 batch_create 调用"：
// requirement_id 在设计上是批级可选字段（不关联需求是合法状态），所以不能简单地"缺失就整批拒绝"，
// 那会误伤用户确实只是想建一批不关联需求的 Bug。真正要堵的是 BUG-1784 的实测病灶——模型把一份
// excel 拆成多次调用，前一次带了 requirement_id，后一次却漏传，导致同一份原始数据里出现前后不一致
// 的关联结果。T53.2、T68 F1 两轮提示词层约束都已被证实无法保证模型遵守（commit message 里各自
// 记录过复测仍会拆批），所以这层判断落在服务端：若本次 batch_defaults.requirement_id 为空，但
// 同一发起人、同一业务线在短时间窗口内刚成功创建过带 requirement_id 的 Bug，大概率是拆批的后续
// 调用丢了字段，自动继承上一次的值，而不是静默建成缺关联的残次品。
// 查不到候选（超出时间窗口/换了业务线/换了人/本来就没有历史）时返回空字符串、不报错，不影响
// 首次调用或确实要建立不关联需求批次的合法场景。
func (l *AgentMCPLogic) inheritRecentBugBatchRequirementID(actorID, primaryBusinessID string) (string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || actorID == "" || primaryBusinessID == "" {
		return "", nil
	}
	var requirementID sql.NullString
	// T95（实测 SQLSTATE 22P02 复现坐实）：requirement_id 在库里是原生 uuid 类型列，
	// `requirement_id != ''` 这个字面量比较在 Postgres 里必须先把 '' 转成 uuid 才能求值，
	// 转换本身就会报 22P02——不管命中不命中任何一行都会炸，是本函数触发时必现的死路，
	// 不是"某一行脏数据"导致的偶发问题。IS NOT NULL 已经保证列有值；uuid 列不存在
	// "非空但是空字符串"这个中间状态，`!= ''` 这一层判断从设计上就是多余的，直接删掉。
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bugs").
		Select("requirement_id").
		Where(
			"created_by = ? AND primary_business_id = ? AND requirement_id IS NOT NULL AND deleted_at IS NULL AND created_at >= ?",
			actorID, primaryBusinessID, time.Now().Add(-agentBugBatchDefaultsInheritanceWindow),
		).
		Order("created_at DESC").
		Limit(1).
		Scan(&requirementID).Error
	if err != nil {
		return "", err
	}
	if !requirementID.Valid {
		return "", nil
	}
	return strings.TrimSpace(requirementID.String), nil
}

// BatchCreateBugs 一次调用创建整批 Bug：数组入参、一次事务全成或全不成、一个 import_batch_id
// 幂等、批量场景只发一条汇总通知（T17 硬原则：批量不允许循环单条工具，见 T17-4 prompt 纪律）。
func (l *AgentMCPLogic) BatchCreateBugs(req *types.AgentBugBatchCreateRequest) (*types.AgentActionResponse, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	arguments, err := decodeAgentBugBatchCreateArguments(req.Arguments)
	if err != nil {
		return nil, err
	}
	// P1a：管道注入的当前空间优先于模型入参。
	// 值本来就在会话上下文信封里（page_context.space.id），让模型抄 36 位 UUID
	// 只会引入抄错的机会（2026-08-30 实测抄错过一位，整轮 E2E 白跑）。
	// 放在解码之后、校验之前：取不到管道值就沿用模型入参，前端未生效时行为不变。
	if piped := ctxkey.GetCallerSpaceID(l.ctx); piped != "" {
		arguments.BatchDefaults.SpaceID = piped
	}
	// 孤儿守卫：业务线留空时整批只能靠 space_id 被列表查到，两者都没有就会建出一批
	// 谁都找不到的数据。必须在管道注入**之后**判——有页面上下文时空间是自动带上的，
	// 放在 decode 里判等于要求模型自己传，正是 P1a 要消灭的事。
	if strings.TrimSpace(arguments.BatchDefaults.PrimaryBusinessID) == "" &&
		strings.TrimSpace(arguments.BatchDefaults.SpaceID) == "" {
		return nil, fmt.Errorf("%w: 业务线留空时必须提供 batch_defaults.space_id，"+
			"否则这批 Bug 无法归属到任何空间、在所有列表里都查不到。"+
			"有页面上下文时系统会自动带上，无需你传；没有页面上下文（第三方 MCP 客户端）"+
			"时用 codrive.space.list 取一个空间 ID 传进来", ErrAgentValidation)
	}
	actorID, err := l.validateAgentWrite(req, "codrive.bug.batch_create")
	if err != nil {
		return nil, err
	}
	// 这里曾调用 applyAgentBugCreateBusinessDefault 补占位业务线（T126）。F11 之后已删除，
	// 原因见单条建 Bug 路径（agent_mcp_bug_logic.go）里的同款注释：占位业务线已随一期 P0
	// 跨空间泄漏一并清理，这一步只会抛出一条指向需求侧占位脚本的误导性错误。
	// 批量的业务线为空时同样保持为空，各行靠 space_id 定位空间。

	if replay, err := l.replayAgentBugBatchCreate(arguments.ImportBatchID); err != nil {
		return nil, err
	} else if replay != nil {
		return &types.AgentActionResponse{
			OK: true, Status: "succeeded", ActionID: req.MCPContext.ActionID,
			Result:        *replay,
			ResultRef:     fmt.Sprintf("/api/agent/actions/%s/result", req.MCPContext.ActionID),
			ChangeRecords: []types.AgentChangeRecord{},
		}, nil
	}

	merged := make([]types.AgentBugBatchCreateRow, len(arguments.Rows))
	for i, row := range arguments.Rows {
		merged[i] = mergedAgentBugBatchRow(row, arguments.BatchDefaults)
	}
	problems, err := l.validateAgentBugBatchRows(merged)
	if err != nil {
		return nil, err
	}
	if len(problems) > 0 {
		return nil, &AgentBugBatchRowValidationError{Problems: problems}
	}

	inheritedRequirementID := ""
	if arguments.BatchDefaults.RequirementID == "" {
		inherited, err := l.inheritRecentBugBatchRequirementID(actorID, arguments.BatchDefaults.PrimaryBusinessID)
		if err != nil {
			return nil, err
		}
		if inherited != "" {
			arguments.BatchDefaults.RequirementID = inherited
			inheritedRequirementID = inherited
		}
	}

	meta := AgentAuditMeta{
		ActionID: req.MCPContext.ActionID, Tool: "codrive.bug.batch_create", Intent: "bug.batch_create",
		ResourceType: agentBugBatchAuditResourceType, ResourceID: arguments.ImportBatchID,
		ActionType: agentBugBatchAuditActionType, SourceApp: req.MCPContext.SourceApp, MCPClientID: req.MCPContext.MCPClientID, ConfirmationMode: req.MCPContext.ConfirmationMode, AuthorizationNote: req.MCPContext.AuthorizationNote, TurnID: req.MCPContext.TurnID}
	return l.withAgentActionTransaction(meta, func(tx *AgentMCPLogic) (*types.AgentActionResponse, error) {
		bugLogic := NewBugLogic(tx.ctx, tx.svcCtx)
		bugLogic.afterCommit = tx.lifecycle.afterCommit

		created := make([]types.AgentBugBatchCreatedItem, 0, len(merged))
		for i, row := range merged {
			createReq := buildAgentBugBatchCreateReq(row, arguments, actorID)
			// requireAssignee=false 的语义保持"不因缺经办人拒单"（经办人已由组装函数默认填入）。
			// suppressNotification=true：逐条飞书通知会炸群，整批汇总一条见下方。
			bug, err := bugLogic.Create(createReq, false, true)
			if err != nil {
				return nil, fmt.Errorf("row %d: %w", i+1, err)
			}
			created = append(created, types.AgentBugBatchCreatedItem{ID: bug.Id, BugNo: bug.BugNo, Title: bug.Title})
		}

		sendAgentBugBatchSummaryNotification(tx.svcCtx, bugLogic, actorID, created)

		result := types.AgentBugBatchCreateResult{ImportBatchID: arguments.ImportBatchID, Total: len(created), Created: created}
		changeRecords := []types.AgentChangeRecord{
			{Field: "bug_batch.created_count", Before: nil, After: len(created)},
		}
		if inheritedRequirementID != "" {
			// 留痕而非静默：疑似拆批自动继承发生过，必须在返回结果和审计里可见，
			// 不能让"服务端悄悄替你把字段补上了"变成又一层看不见的黑箱行为。
			changeRecords = append(changeRecords, types.AgentChangeRecord{
				Field: "bug_batch.inherited_requirement_id", Before: nil, After: inheritedRequirementID,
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

// buildAgentBugBatchCreateReq 把合并后的批量行组装成单条创建请求。
// T63（PD 口径 2026-08-24）：批量导入未指定经办人时，经办人默认=创建人（发起导入的用户），
// 与单条创建的默认口径一致，取代原 PRD 评审 D-e 的"统一未分配交人工指派"。
// 批量工具本身没有经办人参数，所以这里恒为创建人。
func buildAgentBugBatchCreateReq(row types.AgentBugBatchCreateRow, arguments types.AgentBugBatchCreateArguments, actorID string) *types.CreateBugReq {
	return &types.CreateBugReq{
		Title: row.Title,
		// T64：不再往描述正文里追加"导入批次"标记，理由见上方注释。
		Description:       row.Description,
		Severity:          row.Severity,
		BugType:           row.BugType,
		ClientType:        row.ClientTypes,
		DiscoveryMethod:   row.DiscoveryMethod,
		DiscoveryPhase:    row.DiscoveryPhase,
		Reproducible:      row.Reproducible,
		AutoSource:        agentBugBatchAutoSourceItemKey,
		PrimaryBusinessId: arguments.BatchDefaults.PrimaryBusinessID,
		RequirementId:     arguments.BatchDefaults.RequirementID,
		AssigneeUserIds:   []string{actorID},
		// F8：整批共用批级 space_id，理由同单条路径。
		SpaceId: arguments.BatchDefaults.SpaceID,
	}
}

// sendAgentBugBatchSummaryNotification 整批只发一条汇总飞书通知给发起操作的人（T17 D-3），
// 不逐条通知——T63 起批量导入的经办人默认就是发起人本人（PD 口径），逐条通知等于给同一个
// 人连发 N 条，汇总一条已覆盖；批级也没有"关注人"概念。
// 复用 bugLogic 已经挂好的 afterCommit 队列，确保和逐条 webhook 一样等事务真正提交后才投递。
func sendAgentBugBatchSummaryNotification(svcCtx *svc.ServiceContext, bugLogic *BugLogic, actorID string, created []types.AgentBugBatchCreatedItem) {
	if svcCtx == nil || bugLogic == nil || len(created) == 0 {
		return
	}
	dmTargets := larknotify.ExtractUserLarkOpenIDs(bugLogic.ctx, []string{actorID}, svcCtx.UsersModel)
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
	bugLogic.sendBugNotificationAfterCommit(larknotify.BugNotificationPush{
		BugID:       created[0].ID,
		BugTitle:    fmt.Sprintf("批量导入 %d 条 Bug", len(created)),
		CreatorName: bugLogic.getUserName(actorID),
		StatusLabel: "批量新建",
		Note:        fmt.Sprintf("%s%s", strings.Join(titles, "、"), suffix),
		SpaceID:     bugLogic.notificationSpaceIDByBugID(created[0].ID),
		DMClient:    svcCtx.LarkOpenAPIClient,
		DMTargets:   dmTargets,
	})
}

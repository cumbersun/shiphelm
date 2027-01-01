package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/core/logx"
)

// BugLogic Bug 业务逻辑
type BugLogic struct {
	ctx                 context.Context
	svcCtx              *svc.ServiceContext
	afterCommit         *[]func(*LifecycleAPILogic)
	strictRelatedReads  bool
	strictRelatedWrites bool
}

func NewBugLogic(ctx context.Context, svcCtx *svc.ServiceContext) *BugLogic {
	return &BugLogic{
		ctx:    bindActivityOperation(ctx),
		svcCtx: svcCtx,
	}
}

func (l *BugLogic) sendBugNotificationAfterCommit(push larknotify.BugNotificationPush) {
	if l == nil || l.svcCtx == nil {
		return
	}
	if l.afterCommit != nil {
		queue := l.afterCommit
		ctx := l.ctx
		*queue = append(*queue, func(committed *LifecycleAPILogic) {
			if committed == nil || committed.svcCtx == nil {
				return
			}
			push.DMClient = committed.svcCtx.LarkOpenAPIClient
			larknotify.SendBugNotificationAsync(ctx, committed.svcCtx.ConfPtr(), push)
		})
		return
	}
	larknotify.SendBugNotificationAsync(l.ctx, l.svcCtx.ConfPtr(), push)
}

// notificationSpaceID 返回通知链接 ?spaceId= 使用的 Bug 所属空间；推不出时返回空串，链接不带 spaceId。
func (l *BugLogic) notificationSpaceID(bug *model.Bugs) string {
	spaceID, err := resolveCanonicalBugSpaceForBug(l.ctx, l.svcCtx, bug)
	if err != nil {
		logx.WithContext(l.ctx).Infof("[bug-notify] resolve bug space failed, link omits spaceId: %v", err)
		return ""
	}
	return spaceID
}

func (l *BugLogic) notificationSpaceIDByBugID(bugID string) string {
	if l.svcCtx.BugsModel == nil {
		return ""
	}
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, bugID)
	if err != nil {
		logx.WithContext(l.ctx).Infof("[bug-notify] load bug %s failed, link omits spaceId: %v", bugID, err)
		return ""
	}
	return l.notificationSpaceID(bug)
}

// currentUserID 从上下文获取当前登录用户 ID
func (l *BugLogic) currentUserID() string {
	v := l.ctx.Value(ctxkey.UserIDKey)
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func (l *BugLogic) insertWorkItemWithCreatedWebhookEvent(wi *model.WorkItems, webhookCtx workItemWebhookContext) error {
	if l == nil || l.svcCtx == nil || wi == nil {
		return fmt.Errorf("bug work item transaction is not configured")
	}
	// Agent/lifecycle callers already provide a transaction-bound service
	// context. Keep the insert and outbox write in that outer transaction.
	if l.afterCommit != nil {
		if _, err := l.svcCtx.WorkItemsModel.Insert(l.ctx, wi); err != nil {
			return err
		}
		return publishWorkItemWebhookEvent(l.ctx, l.svcCtx, wi, webhookCtx)
	}
	return insertWorkItemWithCreatedWebhookEvent(l.ctx, l.svcCtx, wi, webhookCtx)
}

// spaceInAuthorizedScope 判断某空间是否在当前用户的授权空间范围内。
//
// req.SpaceId 是请求参数，调用方能随便传；把它当授权凭据用会变成越权。
// 「未分配业务线的 Bug 同空间可见」这条放行必须先过这一关。
func spaceInAuthorizedScope(scope ctxkey.ListScope, spaceID string) bool {
	spaceID = strings.TrimSpace(spaceID)
	if spaceID == "" {
		return false
	}
	for _, allowed := range scope.SpaceIDs {
		if strings.TrimSpace(allowed) == spaceID {
			return true
		}
	}
	return false
}

// bugSpaceFilterEnabled 恒为 true：按 space_id 判定 Bug 归属已是唯一正确语义。
//
// 原本做成 Nacos 开关（BugSpaceFilter.Enabled），是想"先上线、观察无差异后再打开"。
// 实测下来这个开关只带来麻烦：配置漏配或未重启就表现为"业务线留空建单被拒"，
// 而报错指向的是业务线，排查要绕一大圈（2026-08-30 就在 test 上耗了一轮）。
//
// 可以写死的依据（test 库真实数据实测）：
//   - 新旧两套语义对同一空间的可见 Bug 集合做双向差集，结果均为 0，存量零差异；
//   - 存量 Bug 的 space_id 全为 NULL，一律走回退分支，行为与改造前逐字节一致；
//   - 新建 Bug 已确认正确写入 space_id（BUG-2305/2306 实测）。
//
// 即"打开"与"关闭"在存量数据上等价，留着开关只剩下配置出错的风险。
// 配置项 BugSpaceFilter 暂时保留在 config 结构里（不删以免影响已下发的 Nacos 配置），
// 但不再被读取。
func (l *BugLogic) bugSpaceFilterEnabled() bool {
	return true
}

// ensureBusinessResolvedBeforeAdvance 是 F12 的流转守卫：业务线为空时挡住向前推进。
//
// "向前"的定义：进入处理中 / 判定已解决 / 重新打开。这些状态意味着这条 Bug 进入了
// 排期与交付口径，而那些口径都按业务线聚合。
// 挂起（suspended）与关闭（closed）不拦——它们是搁置或终结，不进入交付口径。
//
// 错误文案会被 Abee 原样转述给用户，所以要说清楚"缺什么、去哪补、补完能干什么"，
// 含糊的报错会让模型自己编一套猜测的解决办法（T131 的教训）。
func (l *BugLogic) ensureBusinessResolvedBeforeAdvance(bug *model.Bugs, target string) error {
	if bug == nil {
		return nil
	}
	if strings.TrimSpace(bug.PrimaryBusinessId) != "" {
		return nil
	}
	switch target {
	case types.BugStatusHandling, types.BugStatusResolved, types.BugStatusReopened:
		return fmt.Errorf(
			"%w: 这条 Bug 还没有业务线，补全后才能推进流程。"+
				"请在 Bug 详情页把「主导业务线」改成真实值，再重试本次操作",
			ErrAgentBusinessRule)
	default:
		// 挂起 / 关闭等收尾动作不受限制。
		return nil
	}
}

func bugProjectIDFromRequest(req *types.CreateBugReq) sql.NullString {
	if req == nil || req.ProjectId == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: req.ProjectId, Valid: true}
}

// resolveBugSpaceID 解析 Bug 的空间归属（F7/F8）。
//
// 为什么 Bug 需要独立的空间列：Bug 此前没有空间字段，可见性只能靠"业务线挂在哪些空间"
// 间接推断。业务线是多对多挂到空间的——一条业务线挂在 N 个空间上，这条 Bug 就在
// N 个空间里都可见，一期 P0 的跨空间泄漏正源于此。有了直接的空间归属，
// 可见性才能像需求那样锚在真实空间 ID 上。
//
// 解析优先级（依次尝试，先命中先用）：
//  1. 请求显式传入——AI 路径从会话上下文信封的 space.id 取（T129 起），手动表单可由前端带上；
//  2. 关联需求 → 项目 → 空间——Bug 挂在需求下时，跟需求同空间是唯一合理解释；
//  3. 项目 → 空间——直接挂项目的 Bug 同理；
//  4. 主业务线 → 空间，**仅当该业务线只挂在一个空间**。挂多个空间时无法判定，
//     绝不能随便挑一个：挑错就是把 Bug 放进别人的空间，正是本次要根治的问题。
//
// 全部推不出时返回 NULL，由读路径回退到旧的业务线过滤逻辑（见 F9）。
// 这里只做推断，不做校验——传入空间是否合法由上层权限校验负责。
func (l *BugLogic) resolveBugSpaceID(req *types.CreateBugReq) sql.NullString {
	if l == nil || l.svcCtx == nil || req == nil {
		return sql.NullString{}
	}
	// P1a：管道注入的当前空间优先于模型入参（与需求侧 resolveRequirementBatchSpaceID 同款）。
	//
	// space_id 一直都在会话上下文信封里（page_context.space.id），模型只是把它读出来
	// 再抄一遍——36 位 UUID 抄错一位肉眼看不出来。现在由
	// 前端 → limen 调用上下文 → agent-mcp → X-Codrive-Space-Id 一路带过来。
	//
	// **注意**：此前只有需求侧接了管道值，Bug 侧漏了。P1b 要从工具 schema 删掉
	// space_id，删之前必须先把这里补上，否则 Bug 侧会失去唯一的空间来源
	// （业务线留空时 bugs.space_id 是它被列表查到的唯一线索，见 F8/F11 孤儿守卫）。
	//
	// 取不到管道值就回退模型入参，前端/limen 未生效时行为与改造前一致。
	if piped := ctxkey.GetCallerSpaceID(l.ctx); piped != "" {
		return sql.NullString{String: piped, Valid: true}
	}
	if spaceID := strings.TrimSpace(req.SpaceId); spaceID != "" {
		return sql.NullString{String: spaceID, Valid: true}
	}
	db := l.svcCtx.DefaultDB
	if db == nil {
		return sql.NullString{}
	}

	// 2) 需求 → 项目 → 空间
	if reqID := strings.TrimSpace(req.RequirementId); reqID != "" {
		var spaceID string
		err := db.WithContext(l.ctx).
			Table("requirements r").
			Select("COALESCE(p.space_id::text, '')").
			Joins("JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL").
			Where("r.id = ? AND r.deleted_at IS NULL", reqID).
			Limit(1).Scan(&spaceID).Error
		if err == nil && strings.TrimSpace(spaceID) != "" {
			return sql.NullString{String: spaceID, Valid: true}
		}
	}

	// 3) 项目 → 空间
	if projectID := strings.TrimSpace(req.ProjectId); projectID != "" {
		var spaceID string
		err := db.WithContext(l.ctx).
			Table("projects").
			Select("COALESCE(space_id::text, '')").
			Where("id = ? AND deleted_at IS NULL", projectID).
			Limit(1).Scan(&spaceID).Error
		if err == nil && strings.TrimSpace(spaceID) != "" {
			return sql.NullString{String: spaceID, Valid: true}
		}
	}

	// 4) 业务线 → 空间（唯一时才用）
	if businessID := strings.TrimSpace(req.PrimaryBusinessId); businessID != "" {
		var spaceIDs []string
		err := db.WithContext(l.ctx).
			Table("space_business").
			Where("business_id = ? AND deleted_at IS NULL", businessID).
			Distinct().
			Pluck("space_id::text", &spaceIDs).Error
		if err == nil && len(spaceIDs) == 1 && strings.TrimSpace(spaceIDs[0]) != "" {
			return sql.NullString{String: spaceIDs[0], Valid: true}
		}
	}

	return sql.NullString{}
}

// Create 创建 Bug
// requireAssignee=false 跳过"必须选经办人"校验，供 Agent/MCP 自动化建单场景使用——
// 自动化建单当下不一定知道该派给谁，先建成未分配状态，交给人工审核时在页面上补经办人；
// 人工前端表单调用处固定传 true，行为不变（校验历史见 bug_logic_test 与 2026-08-14 讨论）。
// suppressNotification=true 跳过单条飞书通知，供批量创建场景使用——100 条各发一条会炸群，
// 批量场景改为调用方在整批提交后单独发一条汇总通知（T17 D-3 拍板）；webhook 不受影响，
// 仍逐条发布（下游数据同步消费者需要逐实体事件，D-3 明确保留）。
func (l *BugLogic) create(req *types.CreateBugReq, requireAssignee bool, suppressNotification bool) (*types.BugData, error) {
	// 必填校验
	if req.Title == "" {
		return nil, fmt.Errorf("title is required")
	}
	if req.Severity == "" {
		return nil, fmt.Errorf("severity is required")
	}
	if req.BugType == "" {
		return nil, fmt.Errorf("bugType is required")
	}
	if len(req.ClientType) == 0 {
		return nil, fmt.Errorf("clientType is required")
	}
	if req.DiscoveryMethod == "" {
		return nil, fmt.Errorf("discoveryMethod is required")
	}
	if req.DiscoveryPhase == "" {
		return nil, fmt.Errorf("discoveryPhase is required")
	}
	// 业务线不再强制必填（F11，PD 拍板"只给标题和描述就能建单"）。
	// 留空时下面两个校验函数都会放行，Bug 以空业务线建成，界面显示为「无」。
	//
	// 空值一律存**空串，不存 NULL**：model 里这个字段是 string 不是 sql.NullString，
	// 读到 NULL 会报 "converting NULL to string is unsupported"，而且一行读失败
	// 会让整个列表查询失败——一条 NULL 数据就能让 BUG 列表页整个打不开。
	// 消费侧全都按 `strings.TrimSpace(...) != ""` 判空，空串天然兼容，无需改动。

	// 主业务线存在性校验
	if err := l.validateBusinessSelectable(req.PrimaryBusinessId); err != nil {
		return nil, err
	}
	if requireAssignee && len(req.AssigneeUserIds) == 0 {
		return nil, fmt.Errorf("请选择经办人")
	}

	// 校验 requirement_id 存在性
	if req.RequirementId != "" {
		if _, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, req.RequirementId); err != nil {
			if err == model.ErrNotFound {
				return nil, fmt.Errorf("requirement not found")
			}
			return nil, err
		}
	}

	// F8：空间归属。三条建单路径（AI 单条 / AI 批量 / 手动表单）都汇聚到这里，
	// 解析一次即可全覆盖，不必各改一遍。推不出时留 NULL，读路径回退旧逻辑。
	// 成员校验放在取号之前，未授权请求不消耗 bug_seq。
	spaceID := l.resolveBugSpaceID(req)
	if spaceID.Valid {
		if err := ensureCallerMayCreateInSpace(l.ctx, l.svcCtx, spaceID.String); err != nil {
			return nil, err
		}
	}

	now := time.Now()
	bugID := uuid.New().String()

	// 生成 bug_seq
	var bugSeq int64
	if err := l.svcCtx.DefaultDB.Raw("SELECT nextval('bug_seq')").Scan(&bugSeq).Error; err != nil {
		return nil, fmt.Errorf("failed to generate bug_seq: %w", err)
	}

	bugNo := fmt.Sprintf("BUG-%d", bugSeq)

	//  watchers -> JSON（bugs.watchers 为 NOT NULL JSONB，省略/空列表统一落库为 []）
	watchersJSON := marshalBugWatchers(req.Watchers)

	// requirement_id -> null string
	var reqID sql.NullString
	if req.RequirementId != "" {
		reqID = sql.NullString{String: req.RequirementId, Valid: true}
	}
	var iterationID sql.NullString
	if id := strings.TrimSpace(req.IterationId); id != "" {
		iterationID = sql.NullString{String: id, Valid: true}
	}

	// projectId 可选，只接受创建请求显式提供的值；不能从关联需求补写。
	projectId := bugProjectIDFromRequest(req)

	// F11 配套防护：业务线留空时，必须确保这条 Bug 还能被人看见。
	//
	// Bug 出现在列表里只有两条途径：按 space_id 直接命中，或按业务线反推所属空间。
	// 业务线一旦为空，就只剩前者，而前者成立需要两个条件同时满足：
	//   (a) space_id 推断出来了；
	//   (b) 可见性开关已打开——开关关闭时查询走旧语义，只认业务线，
	//       空业务线匹配不上任何条件，这条 Bug 在所有空间的列表里都不会出现。
	// 少任何一个，都会建出一条**接口返回成功、却谁都找不到**的孤儿数据，
	// 只能靠详情页直链访问。这种问题排查代价极高，宁可在入口挡住并说清缺什么。
	if strings.TrimSpace(req.PrimaryBusinessId) == "" {
		if !spaceID.Valid {
			// 用 ErrAgentValidation 包起来，分类才会落到 VALIDATION_FAILED / 400。
			// 裸 fmt.Errorf 会被归成 PLATFORM_5XX——那是「平台故障」的语义，模型看到 5xx
			// 既不会追问用户、也不会换个参数重试，只会当成系统挂了。
			// 而这实际上是**用户补一个字段就能解决**的输入问题。
			//
			// 2026-09-22 Lark e2e 实测代价：群里让 Abee 一次建 3 条 Bug，`新对话` 之后没有
			// 页面上下文、空间推断不出来，三条全挂，审计里三行 AGENT_BUG_CREATE 的
			// resource_id 都是 NULL，error.code = PLATFORM_5XX。这正是此前被记成
			// 「批量建单在 Lark 全军覆没」的真因。
			return nil, fmt.Errorf("%w: 无法确定这条 Bug 属于哪个空间：业务线留空时，"+
				"需要能从当前页面、关联需求或所属项目推断出空间归属。"+
				"请指定业务线，或在创建时带上所属空间", ErrAgentValidation)
		}
	}

	// discoverer_id
	var discovererID sql.NullString
	if req.DiscovererId != "" {
		discovererID = sql.NullString{String: req.DiscovererId, Valid: true}
	} else if uid := l.currentUserID(); uid != "" {
		discovererID = sql.NullString{String: uid, Valid: true}
	}

	var assigneeID sql.NullString
	if len(req.AssigneeUserIds) > 0 {
		assigneeID = sql.NullString{String: req.AssigneeUserIds[0], Valid: true}
	}

	bug := &model.Bugs{
		Id:                bugID,
		BugNo:             bugNo,
		BugSeq:            bugSeq,
		Title:             req.Title,
		Description:       req.Description,
		Severity:          req.Severity,
		BugType:           req.BugType,
		ClientType:        strings.Join(req.ClientType, ","),
		DiscoveryMethod:   req.DiscoveryMethod,
		DiscoveryPhase:    req.DiscoveryPhase,
		Reproducible:      req.Reproducible,
		AutoSource:        req.AutoSource,
		ExpectedResult:    req.ExpectedResult,
		ActualResult:      req.ActualResult,
		Status:            types.BugStatusNew,
		Resolution:        sql.NullString{},
		RequirementId:     reqID,
		ProjectId:         projectId,
		SpaceId:           spaceID,
		PrimaryBusinessId: req.PrimaryBusinessId,
		Watchers:          watchersJSON,
		DiscovererId:      discovererID,
		AssigneeUserId:    assigneeID,
		IterationId:       iterationID,
		CreatedBy:         nullString(l.currentUserID()),
		UpdatedBy:         nullString(l.currentUserID()),
		CreatedAt:         now,
		UpdatedAt:         now,
	}

	// 绑定迭代时，校验主业务线 iterationMode 与迭代类型一致
	if bug.IterationId.Valid {
		if err := validateIterationAgainstBusiness(l.ctx, l.svcCtx, bug.PrimaryBusinessId, bug.IterationId.String); err != nil {
			return nil, err
		}
	}

	if _, err := l.svcCtx.BugsModel.Insert(l.ctx, bug); err != nil {
		return nil, fmt.Errorf("failed to insert bug: %w", err)
	}

	// 写入协作业务线
	if len(req.CollaborationBusinessIds) > 0 {
		for _, bizID := range req.CollaborationBusinessIds {
			if err := l.svcCtx.BugBusinessModel.Insert(l.ctx, &model.BugBusiness{
				BugId:      bugID,
				BusinessId: bizID,
			}); err != nil {
				return nil, fmt.Errorf("failed to insert bug_business: %w", err)
			}
		}
	}

	// 如果传了 assigneeUserIds，为每个经办人创建 work_item + 关联
	var workItemIds []string
	for _, uid := range req.AssigneeUserIds {
		uid = strings.TrimSpace(uid)
		if uid == "" {
			continue
		}
		wiID := uuid.New().String()
		wi := &model.WorkItems{
			Id:             wiID,
			WorkItemType:   "bug",
			Title:          req.Title,
			AssigneeUserId: sql.NullString{String: uid, Valid: true},
			Status:         "pending",
			Extra:          "{}",
			CreatedAt:      now,
			UpdatedAt:      now,
			CreatedBy:      nullString(l.currentUserID()),
			UpdatedBy:      nullString(l.currentUserID()),
		}
		if err := l.insertWorkItemWithCreatedWebhookEvent(wi, workItemWebhookContext{
			EventType:     "work_item.created",
			ProjectID:     nullableStringOrEmpty(projectId),
			RequirementID: nullableStringOrEmpty(reqID),
			BugID:         bugID,
		}); err != nil {
			return nil, fmt.Errorf("failed to create work_item: %w", err)
		}
		workItemIds = append(workItemIds, wiID)

		if err := l.svcCtx.BugWorkItemsModel.Link(l.ctx, bugID, wiID); err != nil {
			return nil, fmt.Errorf("failed to link bug to work_item: %w", err)
		}
	}

	if err := publishBugWebhookEvent(l.ctx, l.svcCtx, bug, "bug.created"); err != nil {
		return nil, err
	}

	// 发送 Lark 通知（批量场景跳过：调用方在整批提交后单独发一条汇总通知，见函数注释）
	if !suppressNotification {
		dmTargets := larknotify.ExtractUserLarkOpenIDs(l.ctx,
			l.collectNotifyTargets(bug, workItemIds),
			l.svcCtx.UsersModel)
		if len(dmTargets) > 0 || true {
			assigneeUIDs := l.getAssigneeUserIDsFromWorkItems(workItemIds)
			assigneeNames := l.getUserNames(assigneeUIDs)
			l.sendBugNotificationAfterCommit(larknotify.BugNotificationPush{
				BugID:         bugID,
				BugNo:         bugNo,
				BugTitle:      req.Title,
				CreatorName:   l.getUserName(l.currentUserID()),
				AssigneeNames: strings.Join(assigneeNames, "、"),
				StatusLabel:   "新建",
				SpaceID:       l.notificationSpaceID(bug),
				DMClient:      l.svcCtx.LarkOpenAPIClient,
				DMTargets:     dmTargets,
			})
		}
	}
	if err := enqueueBugCreatedActivityEvent(l.ctx, l.svcCtx, bug); err != nil {
		return nil, err
	}

	return l.fillBugData(bug, workItemIds)
}

// Get 获取 Bug 详情
func (l *BugLogic) Get(id string) (*types.BugData, error) {
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("bug not found")
		}
		return nil, err
	}

	// 优先返回当前登录用户作为经办人的 work_item，避免用户看到/操作他人的任务
	var workItemIds []string
	// if uid := l.currentUserID(); uid != "" {
	workItemIds, _ = l.svcCtx.BugWorkItemsModel.FindWorkItemIDsByAssignee(l.ctx, id, l.currentUserID())
	// }
	return l.fillBugData(bug, workItemIds)
}

// List Bug 列表
func (l *BugLogic) List(req *types.BugsQuery) (*types.BugsPageData, error) {
	page := req.Page
	if page <= 0 {
		page = 1
	}
	pageSize := req.PageSize
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	if strings.TrimSpace(req.SpaceId) != "" && !callerMayReadSpace(l.ctx, req.SpaceId) {
		return nil, ErrPermSpaceRead
	}

	filter := model.BugsFilter{
		ProjectId:         req.ProjectId,
		RequirementId:     req.RequirementId,
		Status:            req.Status,
		NotInStatus:       req.NotInStatus,
		Severity:          req.Severity,
		BugType:           req.BugType,
		ClientType:        req.ClientType,
		DiscoveryMethod:   req.DiscoveryMethod,
		DiscoveryPhase:    req.DiscoveryPhase,
		PrimaryBusinessId: req.PrimaryBusinessId,
		AssigneeId:        req.AssigneeId,
		DiscovererId:      req.DiscovererId,
		CreatedById:       req.CreatedById,
		Keyword:           req.Keyword,
		Note:              req.Note,
		SortBy:            req.SortBy,
		SortOrder:         req.SortOrder,
		UpdatedAtFrom:     req.UpdatedAtFrom,
		UpdatedAtTo:       req.UpdatedAtTo,
		CreatedAtFrom:     req.CreatedAtFrom,
		CreatedAtTo:       req.CreatedAtTo,
	}
	// 统一构建 BusinessIDs：权限范围 + 空间范围取交集
	authScope, hasAuthScope := ctxkey.GetListScope(l.ctx)
	var spaceBusinessIDs []string
	if req.SpaceId != "" {
		ids, err := l.svcCtx.BusinessScopeRepo.GetBusinessIDsBySpaceIDs(l.ctx, []string{req.SpaceId})
		if err == nil {
			spaceBusinessIDs = ids
		}
	}

	// 合并逻辑：
	// 1. 传了 spaceId 且空间有业务线 → SpaceBusinessIDs 作为硬性约束，BusinessIDs 作为用户权限
	// 2. 传了 spaceId 但空间无业务线 → SpaceBusinessIDs 为空范围，返回空结果
	// 3. 没传 spaceId → 只用用户权限 BusinessIDs
	if req.SpaceId != "" {
		if len(spaceBusinessIDs) == 0 {
			filter.SpaceBusinessIDs = []string{} // 空范围
		} else {
			filter.SpaceBusinessIDs = spaceBusinessIDs
		}
		// F9：开关打开时改走 space_id 优先、NULL 回退的语义（见 buildWhere）。
		// 开关关闭时这两个字段不参与任何条件，查询与改造前完全一致。
		filter.SpaceID = req.SpaceId
		filter.SpaceFilterEnabled = l.bugSpaceFilterEnabled()
	}
	if hasAuthScope {
		filter.BusinessIDs = authScope.BusinessIDs
		filter.CurrentUserID = l.currentUserID()
		// 未分配业务线的 Bug 对同空间成员可见——仅当所查空间确实在授权范围内。
		filter.UnassignedSpaceVisible = spaceInAuthorizedScope(authScope, req.SpaceId)
	}

	bugs, total, err := l.svcCtx.BugsModel.FindList(l.ctx, filter, (page-1)*pageSize, pageSize)
	if err != nil {
		return nil, err
	}

	// 批量填充关联数据
	bugIDs := make([]string, len(bugs))
	for i, b := range bugs {
		bugIDs[i] = b.Id
	}
	workItemMap, workItemErr := l.svcCtx.BugWorkItemsModel.BatchFindWorkItemIDs(l.ctx, bugIDs)
	if workItemErr != nil && l.strictRelatedReads && !errors.Is(workItemErr, model.ErrNotFound) {
		return nil, workItemErr
	}
	bizMap, businessErr := l.svcCtx.BugBusinessModel.BatchFindBusinessIDs(l.ctx, bugIDs)
	if businessErr != nil && l.strictRelatedReads && !errors.Is(businessErr, model.ErrNotFound) {
		return nil, businessErr
	}
	related, prefetchErr := l.prefetchBugListRelatedData(bugs, workItemMap, l.strictRelatedReads)
	if prefetchErr != nil {
		return nil, prefetchErr
	}

	list := make([]types.BugListItemData, len(bugs))
	for i, bug := range bugs {
		if l.strictRelatedReads {
			item, itemErr := l.buildBugListItemWithPrefetch(bug, workItemMap[bug.Id], bizMap[bug.Id], related, true)
			if itemErr != nil {
				return nil, itemErr
			}
			list[i] = item
			continue
		}
		item, _ := l.buildBugListItemWithPrefetch(bug, workItemMap[bug.Id], bizMap[bug.Id], related, false)
		list[i] = item
	}

	l.attachListTags(list)

	return &types.BugsPageData{
		List:     list,
		Page:     page,
		PageSize: pageSize,
		Total:    int(total),
		HasMore:  int(total) > page*pageSize,
	}, nil
}

type bugListRelatedData struct {
	workItems     map[string]*model.WorkItems
	requirements  map[string]*model.Requirements
	users         map[string]*model.Users
	projects      map[string]*model.Projects
	businessNames map[string]string
}

func (l *BugLogic) prefetchBugListRelatedData(
	bugs []*model.Bugs,
	workItemMap map[string][]string,
	strict bool,
) (*bugListRelatedData, error) {
	related := &bugListRelatedData{
		workItems:     map[string]*model.WorkItems{},
		requirements:  map[string]*model.Requirements{},
		users:         map[string]*model.Users{},
		projects:      map[string]*model.Projects{},
		businessNames: map[string]string{},
	}
	if len(bugs) == 0 {
		return related, nil
	}

	workItemIDSet := make(map[string]struct{})
	requirementIDSet := make(map[string]struct{})
	projectIDSet := make(map[string]struct{})
	businessIDSet := make(map[string]struct{})
	for _, bug := range bugs {
		if bug == nil {
			continue
		}
		if bug.RequirementId.Valid && strings.TrimSpace(bug.RequirementId.String) != "" {
			requirementIDSet[strings.TrimSpace(bug.RequirementId.String)] = struct{}{}
		}
		if bug.ProjectId.Valid && strings.TrimSpace(bug.ProjectId.String) != "" {
			projectIDSet[strings.TrimSpace(bug.ProjectId.String)] = struct{}{}
		}
		if id := strings.TrimSpace(bug.PrimaryBusinessId); id != "" {
			businessIDSet[id] = struct{}{}
		}
		for _, wiID := range workItemMap[bug.Id] {
			if wiID = strings.TrimSpace(wiID); wiID != "" {
				workItemIDSet[wiID] = struct{}{}
			}
		}
	}

	workItemIDs := setKeys(workItemIDSet)
	if len(workItemIDs) > 0 {
		items, err := l.svcCtx.WorkItemsModel.FindByIDs(l.ctx, workItemIDs)
		if err != nil {
			if strict {
				return nil, err
			}
		} else {
			userIDSet := make(map[string]struct{})
			for _, wi := range items {
				if wi == nil {
					continue
				}
				related.workItems[wi.Id] = wi
				if wi.AssigneeUserId.Valid && strings.TrimSpace(wi.AssigneeUserId.String) != "" {
					userIDSet[strings.TrimSpace(wi.AssigneeUserId.String)] = struct{}{}
				}
			}
			userIDs := setKeys(userIDSet)
			if len(userIDs) > 0 && l.svcCtx.UsersModel != nil {
				users, userErr := l.svcCtx.UsersModel.FindByIDs(l.ctx, userIDs)
				if userErr != nil {
					if strict && !errors.Is(userErr, model.ErrNotFound) {
						return nil, userErr
					}
				} else {
					for _, user := range users {
						if user != nil {
							related.users[user.Id] = user
						}
					}
				}
			}
		}
	}

	requirementIDs := setKeys(requirementIDSet)
	if len(requirementIDs) > 0 {
		rows, err := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, requirementIDs)
		if err != nil {
			if strict {
				return nil, err
			}
		} else {
			for _, row := range rows {
				if row != nil {
					related.requirements[row.Id] = row
				}
			}
		}
	}

	projectIDs := setKeys(projectIDSet)
	if len(projectIDs) > 0 {
		rows, err := l.svcCtx.ProjectsModel.FindByIDs(l.ctx, projectIDs)
		if err != nil {
			if strict {
				return nil, err
			}
		} else {
			for _, row := range rows {
				if row != nil {
					related.projects[row.Id] = row
				}
			}
		}
	}

	if len(businessIDSet) > 0 {
		businessIDs := setKeys(businessIDSet)
		if l.svcCtx.DefaultDB != nil {
			type businessNameRow struct {
				ID   string `gorm:"column:id"`
				Name string `gorm:"column:name"`
			}
			var rows []businessNameRow
			err := l.svcCtx.DefaultDB.Table("business").
				Select("id, name").
				Where("id IN ? AND deleted_at IS NULL", businessIDs).
				Find(&rows).Error
			if err != nil {
				if strict {
					return nil, err
				}
			} else {
				for _, row := range rows {
					if id := strings.TrimSpace(row.ID); id != "" {
						related.businessNames[id] = row.Name
					}
				}
			}
		}
		fallbackIDs := make([]string, 0)
		for _, id := range businessIDs {
			if _, ok := related.businessNames[id]; !ok {
				fallbackIDs = append(fallbackIDs, id)
			}
		}
		if len(fallbackIDs) > 0 {
			rows, err := l.svcCtx.ParentBusinessInfoModel.FindByBusinessIds(l.ctx, fallbackIDs)
			if err != nil {
				if strict && !errors.Is(err, model.ErrNotFound) {
					return nil, err
				}
			} else {
				for _, row := range rows {
					if row == nil {
						continue
					}
					id := strings.TrimSpace(row.BusinessId)
					if id == "" {
						continue
					}
					if _, exists := related.businessNames[id]; !exists {
						related.businessNames[id] = row.BusinessName
					}
				}
			}
		}
	}

	return related, nil
}

func setKeys(set map[string]struct{}) []string {
	if len(set) == 0 {
		return nil
	}
	out := make([]string, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	return out
}

// Summary Bug 统计（返回全局固定四个 tab 的统计，不接收 filter 参数）
func (l *BugLogic) Summary(req *types.BugSummaryReq) (*types.BugSummaryData, error) {
	filter := model.BugsFilter{
		Keyword: req.Keyword,
	}
	// 空间硬约束（如有）AND（权限业务线 OR 我相关），与 List / query/search 默认权限一致。
	if spaceID := strings.TrimSpace(req.SpaceId); spaceID != "" {
		ids, err := l.svcCtx.BusinessScopeRepo.GetBusinessIDsBySpaceIDs(l.ctx, []string{spaceID})
		if err != nil {
			return nil, err
		}
		filter.SpaceBusinessIDs = ids // 无业务线时为空切片 → 空结果
		// F9：与 List 同一套判定，两处必须一致——否则列表和汇总数字对不上。
		filter.SpaceID = spaceID
		filter.SpaceFilterEnabled = l.bugSpaceFilterEnabled()
	}
	if scope, hasScope := ctxkey.GetListScope(l.ctx); hasScope {
		filter.BusinessIDs = scope.BusinessIDs
		filter.CurrentUserID = l.currentUserID()
		// 与 List 同一套判定，两处必须一致——否则列表和汇总数字对不上。
		filter.UnassignedSpaceVisible = spaceInAuthorizedScope(scope, req.SpaceId)
	}

	summary, err := l.svcCtx.BugsModel.Summary(l.ctx, filter, l.currentUserID())
	if err != nil {
		return nil, err
	}

	return &types.BugSummaryData{
		Total:       int(summary.Total),
		Unresolved:  int(summary.Unresolved),
		Critical:    int(summary.Critical),
		Closed:      int(summary.Closed),
		MyCompleted: int(summary.MyCompleted),
	}, nil
}

// Update 更新 Bug
func (l *BugLogic) update(id string, req *types.UpdateBugReq) (*types.BugData, error) {
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("bug not found")
		}
		return nil, err
	}

	before := *bug

	changeDetails := make([]string, 0, 8)
	var assigneeActivityChange *bugAssigneeActivityChange

	if req.Title != "" {
		oldTitle := bug.Title
		bug.Title = req.Title
		changeDetails = append(changeDetails, fmt.Sprintf("标题：%s → %s", oldTitle, req.Title))
	}
	if req.Description != "" {
		bug.Description = req.Description
		changeDetails = append(changeDetails, "描述已更新")
	}
	if req.Severity != "" {
		changeDetails = append(changeDetails, fmt.Sprintf("严重等级：%s → %s", severityLabel(bug.Severity), severityLabel(req.Severity)))
		bug.Severity = req.Severity
	}
	if req.BugType != "" {
		changeDetails = append(changeDetails, fmt.Sprintf("Bug 类型：%s → %s", bug.BugType, req.BugType))
		bug.BugType = req.BugType
	}
	if len(req.ClientType) > 0 {
		newClientType := strings.Join(req.ClientType, ",")
		changeDetails = append(changeDetails, fmt.Sprintf("客户端类型：%s → %s", bug.ClientType, newClientType))
		bug.ClientType = newClientType
	}
	if req.DiscoveryMethod != "" {
		changeDetails = append(changeDetails, fmt.Sprintf("发现方式：%s → %s", bug.DiscoveryMethod, req.DiscoveryMethod))
		bug.DiscoveryMethod = req.DiscoveryMethod
	}
	if req.DiscoveryPhase != "" {
		changeDetails = append(changeDetails, fmt.Sprintf("发现阶段：%s → %s", bug.DiscoveryPhase, req.DiscoveryPhase))
		bug.DiscoveryPhase = req.DiscoveryPhase
	}
	if req.Reproducible != "" {
		changeDetails = append(changeDetails, fmt.Sprintf("是否可复现：%s → %s", bug.Reproducible, req.Reproducible))
		bug.Reproducible = req.Reproducible
	}
	if req.AutoSource != "" {
		changeDetails = append(changeDetails, fmt.Sprintf("自动化来源：%s → %s", bug.AutoSource, req.AutoSource))
		bug.AutoSource = req.AutoSource
	}
	if req.ExpectedResult != "" {
		bug.ExpectedResult = req.ExpectedResult
		changeDetails = append(changeDetails, "期望结果已更新")
	}
	if req.ActualResult != "" {
		bug.ActualResult = req.ActualResult
		changeDetails = append(changeDetails, "实际结果已更新")
	}
	if req.RequirementId != nil {
		if *req.RequirementId != "" {
			bug.RequirementId = sql.NullString{String: *req.RequirementId, Valid: true}
		} else {
			bug.RequirementId = sql.NullString{}
		}
		changeDetails = append(changeDetails, "关联需求已更新")
	}
	if req.IterationId != nil {
		if id := strings.TrimSpace(*req.IterationId); id != "" {
			bug.IterationId = sql.NullString{String: id, Valid: true}
		} else {
			bug.IterationId = sql.NullString{}
		}
		changeDetails = append(changeDetails, "所属迭代已更新")
	}
	if req.Note != nil {
		if note := strings.TrimSpace(*req.Note); note != "" {
			bug.Note = sql.NullString{String: note, Valid: true}
		} else {
			bug.Note = sql.NullString{}
		}
		changeDetails = append(changeDetails, "缺陷根因已更新")
	}
	if req.ResolutionReason != nil {
		// 只改 reason，保留 resolution 里已有的修复人、耗时等其他键；解析失败按空对象处理
		var res types.BugResolution
		if bug.Resolution.Valid {
			_ = json.Unmarshal([]byte(bug.Resolution.String), &res)
		}
		res.Reason = strings.TrimSpace(*req.ResolutionReason)
		resJSON, _ := json.Marshal(res)
		bug.Resolution = sql.NullString{String: string(resJSON), Valid: true}
		changeDetails = append(changeDetails, "解决结果已更新")
	}
	if len(req.Retrospective) > 0 {
		merged, err := mergeBugRetrospective(parseBugRetrospective(bug.Retrospective), req.Retrospective)
		if err != nil {
			return nil, err
		}
		bug.Retrospective = serializeBugRetrospective(merged)
		changeDetails = append(changeDetails, "复盘信息已更新")
	}
	if req.PrimaryBusinessId != "" {
		if bug.PrimaryBusinessId != req.PrimaryBusinessId {
			// 主业务线存在性校验
			if err := l.validateBusinessSelectable(req.PrimaryBusinessId); err != nil {
				return nil, err
			}
		}
		changeDetails = append(changeDetails, fmt.Sprintf("主业务线：%s → %s", l.getBusinessName(bug.PrimaryBusinessId), l.getBusinessName(req.PrimaryBusinessId)))
		bug.PrimaryBusinessId = req.PrimaryBusinessId
	}
	if len(req.AssigneeUserIds) > 0 {
		// 向后兼容：取第一个 assignee 写入单值列
		bug.AssigneeUserId = sql.NullString{String: req.AssigneeUserIds[0], Valid: true}

		// 记录旧经办人名字
		oldAssigneeNames := l.getAssigneeNames(id)

		// 1. 获取当前已有的经办人列表（含已软删的，用于判断恢复还是新建）
		allWI, relatedErr := l.svcCtx.BugWorkItemsModel.FindAllWorkItems(l.ctx, id)
		if relatedErr != nil && l.strictRelatedWrites {
			return nil, relatedErr
		}
		oldAssigneeSet := make(map[string]string) // userID -> workItemID
		activeAssigneeSet := make(map[string]bool)
		oldAssigneeUserIDs := make([]string, 0, len(allWI))
		for _, wiID := range allWI {
			wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
			if err != nil && l.strictRelatedWrites {
				return nil, err
			}
			if err != nil || wi == nil || !wi.AssigneeUserId.Valid {
				continue
			}
			oldAssigneeSet[wi.AssigneeUserId.String] = wiID
			if !wi.DeletedAt.Valid {
				activeAssigneeSet[wi.AssigneeUserId.String] = true
				oldAssigneeUserIDs = append(oldAssigneeUserIDs, wi.AssigneeUserId.String)
			}
		}

		// 2. 计算新增的 assignee（在新列表中但不在活跃列表中）
		newSet := make(map[string]bool)
		for _, uid := range req.AssigneeUserIds {
			uid = strings.TrimSpace(uid)
			if uid == "" {
				continue
			}
			newSet[uid] = true
			if activeAssigneeSet[uid] {
				continue // 已存在且有效，跳过
			}

			// 查是否有该用户已被软删的 work_item → 恢复
			if wiID, had := oldAssigneeSet[uid]; had {
				wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
				if err != nil && l.strictRelatedWrites {
					return nil, err
				}
				if err == nil && wi != nil {
					wi.DeletedAt = sql.NullTime{}
					wi.Status = "pending"
					wi.UpdatedAt = time.Now()
					wi.UpdatedBy = nullString(l.currentUserID())
					if err := l.svcCtx.WorkItemsModel.Update(l.ctx, wi); err != nil {
						return nil, fmt.Errorf("failed to restore deleted work_item: %w", err)
					}
					if err := publishWorkItemWebhookEvent(l.ctx, l.svcCtx, wi, workItemWebhookContext{
						EventType:         "work_item.updated",
						ProjectID:         nullableStringOrEmpty(bug.ProjectId),
						RequirementID:     nullableStringOrEmpty(bug.RequirementId),
						BugID:             id,
						PrimaryBusinessID: bug.PrimaryBusinessId,
					}); err != nil {
						return nil, err
					}
				}
			} else {
				// 完全不存在 → 新建
				wiID := uuid.New().String()
				now := time.Now()
				wi := &model.WorkItems{
					Id:             wiID,
					WorkItemType:   "bug",
					Title:          bug.Title,
					AssigneeUserId: sql.NullString{String: uid, Valid: true},
					Status:         "pending",
					Extra:          "{}",
					CreatedAt:      now,
					UpdatedAt:      now,
					CreatedBy:      nullString(l.currentUserID()),
					UpdatedBy:      nullString(l.currentUserID()),
				}
				if err := l.insertWorkItemWithCreatedWebhookEvent(wi, workItemWebhookContext{
					EventType:     "work_item.created",
					ProjectID:     nullableStringOrEmpty(bug.ProjectId),
					RequirementID: nullableStringOrEmpty(bug.RequirementId),
					BugID:         id,
				}); err != nil {
					return nil, fmt.Errorf("failed to create work_item for assignee: %w", err)
				}
				if err := l.svcCtx.BugWorkItemsModel.Link(l.ctx, id, wiID); err != nil {
					return nil, fmt.Errorf("failed to link bug to work_item: %w", err)
				}
				if err := publishWorkItemWebhookEvent(l.ctx, l.svcCtx, wi, workItemWebhookContext{
					EventType:         "work_item.created",
					ProjectID:         nullableStringOrEmpty(bug.ProjectId),
					RequirementID:     nullableStringOrEmpty(bug.RequirementId),
					BugID:             id,
					PrimaryBusinessID: bug.PrimaryBusinessId,
				}); err != nil {
					return nil, err
				}
			}
		}
		assigneeActivityChange = &bugAssigneeActivityChange{
			OldUserIDs: oldAssigneeUserIDs,
			NewUserIDs: normalizeActivityUserIDList(req.AssigneeUserIds),
		}

		// 3. 软删被移除的 assignee 的 work_item（在旧活跃列表中但不在新列表中）
		for uid, wiID := range oldAssigneeSet {
			if newSet[uid] {
				continue // 仍是指派人，保留
			}
			// 该用户被移除，软删其 work_item
			wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
			if err != nil && l.strictRelatedWrites {
				return nil, err
			}
			if err != nil || wi == nil || wi.DeletedAt.Valid {
				continue // 已软删或不存在
			}
			if err := l.svcCtx.WorkItemsModel.SoftDelete(l.ctx, wiID); err != nil {
				return nil, fmt.Errorf("failed to soft delete work_item for removed assignee: %w", err)
			}
			wi.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
			wi.UpdatedAt = time.Now()
			if err := publishWorkItemWebhookEvent(l.ctx, l.svcCtx, wi, workItemWebhookContext{
				EventType:         "work_item.deleted",
				ProjectID:         nullableStringOrEmpty(bug.ProjectId),
				RequirementID:     nullableStringOrEmpty(bug.RequirementId),
				BugID:             id,
				PrimaryBusinessID: bug.PrimaryBusinessId,
			}); err != nil {
				return nil, err
			}
		}

		// 经办人变更详情
		newNames := l.getUserNames(req.AssigneeUserIds)
		oldStr := "-"
		if len(oldAssigneeNames) > 0 {
			oldStr = strings.Join(oldAssigneeNames, "、")
		}
		changeDetails = append(changeDetails, fmt.Sprintf("经办人：%s → %s", oldStr, strings.Join(newNames, "、")))
	}
	if req.CollaborationBusinessIds != nil {
		if err := l.svcCtx.BugBusinessModel.ReplaceBusinesses(l.ctx, id, *req.CollaborationBusinessIds); err != nil {
			return nil, err
		}
		changeDetails = append(changeDetails, "协作业务线已更新")
	}
	if req.Watchers != nil {
		if b, err := json.Marshal(*req.Watchers); err == nil {
			bug.Watchers = sql.NullString{String: string(b), Valid: true}
			changeDetails = append(changeDetails, "关注者已更新")
		}
	}

	if len(changeDetails) == 0 {
		// 没有可更新的
		return l.fillBugDataFromModel(bug)
	}

	// 落库前：若仍绑定迭代，按最终 PrimaryBusinessId 再校验节奏一致性
	//（覆盖「只改业务线 / 只改迭代 / 两者都改」；清空 iterationId 时跳过）
	if bug.IterationId.Valid {
		if err := validateIterationAgainstBusiness(l.ctx, l.svcCtx, bug.PrimaryBusinessId, bug.IterationId.String); err != nil {
			return nil, err
		}
	}

	bug.UpdatedAt = time.Now()
	bug.UpdatedBy = nullString(l.currentUserID())
	if err := l.svcCtx.BugsModel.Update(l.ctx, bug); err != nil {
		return nil, fmt.Errorf("failed to update bug: %w", err)
	}
	if err := publishBugWebhookEvent(l.ctx, l.svcCtx, bug, "bug.updated"); err != nil {
		return nil, err
	}
	if err := enqueueBugPatchActivityEvents(l.ctx, l.svcCtx, &before, bug, assigneeActivityChange); err != nil {
		return nil, err
	}

	// Lark 通知：Bug 信息更新
	workItemIds, workItemErr := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, id)
	if workItemErr != nil && l.strictRelatedWrites {
		return nil, workItemErr
	}
	dmTargets := larknotify.ExtractUserLarkOpenIDs(l.ctx,
		l.collectNotifyTargets(bug, workItemIds),
		l.svcCtx.UsersModel)
	assigneeUIDs := l.getAssigneeUserIDsFromWorkItems(workItemIds)
	assigneeNames := l.getUserNames(assigneeUIDs)
	if len(dmTargets) > 0 {
		l.sendBugNotificationAfterCommit(larknotify.BugNotificationPush{
			BugID:         id,
			BugNo:         bug.BugNo,
			BugTitle:      bug.Title,
			CreatorName:   l.getUserName(l.currentUserID()),
			AssigneeNames: strings.Join(assigneeNames, "、"),
			StatusLabel:   statusMap[bug.Status],
			ActionLine:    strings.Join(changeDetails, "\n"),
			SpaceID:       l.notificationSpaceID(bug),
			DMClient:      l.svcCtx.LarkOpenAPIClient,
			DMTargets:     dmTargets,
		})
	}

	return l.fillBugData(bug, workItemIds)
}

// UpdateStatus 更新 Bug 状态
func (l *BugLogic) updateStatus(id string, req *types.UpdateBugStatusReq) (*types.BugData, error) {
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("bug not found")
		}
		return nil, err
	}

	// 校验状态流转
	if !types.IsValidBugStatusTransition(bug.Status, req.Status) {
		return nil, fmt.Errorf("invalid status transition from %s to %s", bug.Status, req.Status)
	}

	// F12：业务线为空的 Bug 不能向前推进流程。
	//
	// F11 放开了必填，是为了"只给标题和描述就能先把问题记下来"——建单那一刻缺归属可以接受。
	// 但 Bug 一旦要往前走（进入处理、判定解决），归属就必须明确：
	// 排期、统计、通知、验收都以业务线为口径，挂空的 Bug 在这些环节全部落不了地。
	//
	// 只拦"向前"，不拦"向后或收尾"：挂起和关闭是把问题搁置或终结，
	// 此时强制补业务线只会让人卡在原地——想关掉一条误报还得先给它挑个归属，纯属添堵。
	if err := l.ensureBusinessResolvedBeforeAdvance(bug, req.Status); err != nil {
		return nil, err
	}
	// REQ-4550：生产阶段的 Bug 关闭前必须先完成复盘的两个必填项。
	// if err := l.ensureRetrospectiveBeforeClose(bug, req.Status); err != nil {
	// 	return nil, err
	// }

	oldStatus := bug.Status
	before := *bug
	bug.Status = req.Status
	if req.Resolution != nil {
		resJSON, _ := json.Marshal(req.Resolution)
		bug.Resolution = sql.NullString{String: string(resJSON), Valid: true}
	}
	if req.Note != "" {
		bug.Note = sql.NullString{String: req.Note, Valid: true}
	}
	now := time.Now()
	bug.UpdatedAt = now
	bug.UpdatedBy = nullString(l.currentUserID())
	// 进入 resolved / closed 时记录对应时间戳；其它状态流转不改动这两列
	switch req.Status {
	case types.BugStatusResolved:
		bug.ResolvedAt = sql.NullTime{Time: now, Valid: true}
	case types.BugStatusClosed:
		bug.ClosedAt = sql.NullTime{Time: now, Valid: true}
	}

	if err := l.svcCtx.BugsModel.Update(l.ctx, bug); err != nil {
		return nil, fmt.Errorf("failed to update bug status: %w", err)
	}

	// 同步更新关联 work_item 状态
	workItemIds, workItemErr := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, id)
	if workItemErr != nil && l.strictRelatedWrites {
		return nil, workItemErr
	}
	wiStatus := map[string]string{
		types.BugStatusNew:       "pending",
		types.BugStatusHandling:  "in_progress",
		types.BugStatusResolved:  "completed",
		types.BugStatusClosed:    "completed",
		types.BugStatusReopened:  "pending",
		types.BugStatusSuspended: "pending",
	}
	if newWiStatus, ok := wiStatus[req.Status]; ok {
		for _, wiID := range workItemIds {
			wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
			if err != nil {
				if l.strictRelatedWrites {
					return nil, err
				}
				continue
			}
			if wi != nil {
				wi.Status = newWiStatus
				if newWiStatus == "in_progress" && !wi.StartedAt.Valid {
					wi.StartedAt = sql.NullTime{Time: time.Now(), Valid: true}
				}
				if newWiStatus == "completed" {
					wi.CompletedAt = sql.NullTime{Time: time.Now(), Valid: true}
				}
				wi.UpdatedAt = time.Now()
				wi.UpdatedBy = nullString(l.currentUserID())
				if err := l.svcCtx.WorkItemsModel.Update(l.ctx, wi); err != nil {
					if l.strictRelatedWrites {
						return nil, err
					}
				} else {
					if err := publishWorkItemWebhookEvent(l.ctx, l.svcCtx, wi, workItemWebhookContext{
						EventType:         "work_item.status_changed",
						ProjectID:         nullableStringOrEmpty(bug.ProjectId),
						RequirementID:     nullableStringOrEmpty(bug.RequirementId),
						BugID:             id,
						PrimaryBusinessID: bug.PrimaryBusinessId,
					}); err != nil {
						return nil, err
					}
				}
				continue
			}
		}
	}
	if err := publishBugWebhookEvent(l.ctx, l.svcCtx, bug, "bug.status_changed"); err != nil {
		return nil, err
	}
	if err := enqueueBugStatusActivityEvent(l.ctx, l.svcCtx, &before, bug, strings.TrimSpace(req.Note) != ""); err != nil {
		return nil, err
	}

	// Lark 通知：状态变更
	actionLine := fmt.Sprintf("状态：%s → %s", statusMap[oldStatus], statusMap[req.Status])
	dmTargets := larknotify.ExtractUserLarkOpenIDs(l.ctx,
		l.collectNotifyTargets(bug, workItemIds),
		l.svcCtx.UsersModel)
	assigneeUIDs := l.getAssigneeUserIDsFromWorkItems(workItemIds)
	assigneeNames := l.getUserNames(assigneeUIDs)
	if len(dmTargets) > 0 {
		l.sendBugNotificationAfterCommit(larknotify.BugNotificationPush{
			BugID:         id,
			BugNo:         bug.BugNo,
			BugTitle:      bug.Title,
			CreatorName:   l.getUserName(bug.DiscovererId.String),
			AssigneeNames: strings.Join(assigneeNames, "、"),
			StatusLabel:   statusMap[req.Status],
			ActionLine:    actionLine,
			SpaceID:       l.notificationSpaceID(bug),
			DMClient:      l.svcCtx.LarkOpenAPIClient,
			DMTargets:     dmTargets,
		})
	}

	return l.fillBugData(bug, workItemIds)
}

// Delete 软删除 Bug
func (l *BugLogic) delete(id string) error {
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("bug not found")
		}
		return err
	}

	// 软删除关联 work_item
	workItemIds, relatedErr := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, id)
	if relatedErr != nil && l.strictRelatedWrites {
		return relatedErr
	}
	for _, wiID := range workItemIds {
		wi, readErr := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
		if readErr != nil && l.strictRelatedWrites {
			return readErr
		}
		deleteErr := l.svcCtx.WorkItemsModel.SoftDelete(l.ctx, wiID)
		if deleteErr != nil && l.strictRelatedWrites {
			return deleteErr
		}
		if deleteErr == nil && wi != nil {
			wi.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
			wi.UpdatedAt = time.Now()
			if err := publishWorkItemWebhookEvent(l.ctx, l.svcCtx, wi, workItemWebhookContext{
				EventType:         "work_item.deleted",
				ProjectID:         nullableStringOrEmpty(bug.ProjectId),
				RequirementID:     nullableStringOrEmpty(bug.RequirementId),
				BugID:             id,
				PrimaryBusinessID: bug.PrimaryBusinessId,
			}); err != nil {
				return err
			}
		}
	}

	// 先保存业务线快照，避免删除 bug_business 后 bug.deleted 事件丢失协作业务线。
	collaborationBusinessIDs := []string{}
	if l.svcCtx.BugBusinessModel != nil {
		if ids, err := l.svcCtx.BugBusinessModel.FindBusinessIDs(l.ctx, id); err == nil {
			collaborationBusinessIDs = ids
		}
	}

	// 删除关联表
	if err := l.svcCtx.BugWorkItemsModel.DeleteByBugID(l.ctx, id); err != nil && l.strictRelatedWrites {
		return err
	}
	if err := l.svcCtx.BugBusinessModel.DeleteByBugID(l.ctx, id); err != nil && l.strictRelatedWrites {
		return err
	}

	// 软删除 bug
	if err := l.svcCtx.BugsModel.SoftDelete(l.ctx, id); err != nil {
		return fmt.Errorf("failed to delete bug: %w", err)
	}
	bug.DeletedAt = sql.NullTime{Time: time.Now(), Valid: true}
	bug.UpdatedAt = time.Now()
	if err := publishBugWebhookEventWithBusinessIDs(l.ctx, l.svcCtx, bug, "bug.deleted", collaborationBusinessIDs); err != nil {
		return err
	}
	if err := enqueueBugDeletedActivityEvent(l.ctx, l.svcCtx, bug); err != nil {
		return err
	}

	return nil
}

// ListRequirementBugs 查询需求关联的 Bug
func (l *BugLogic) ListRequirementBugs(requirementID string) (*types.RequirementBugsData, error) {
	bugs, err := l.svcCtx.BugsModel.FindByRequirementID(l.ctx, requirementID)
	if err != nil {
		return nil, err
	}

	bugIDs := make([]string, len(bugs))
	for i, b := range bugs {
		bugIDs[i] = b.Id
	}
	workItemMap, _ := l.svcCtx.BugWorkItemsModel.BatchFindWorkItemIDs(l.ctx, bugIDs)
	bizMap, _ := l.svcCtx.BugBusinessModel.BatchFindBusinessIDs(l.ctx, bugIDs)

	list := make([]types.BugListItemData, len(bugs))
	for i, bug := range bugs {
		list[i] = l.toBugListItem(bug, workItemMap[bug.Id], bizMap[bug.Id])
	}
	l.attachListTags(list)

	return &types.RequirementBugsData{
		List:  list,
		Total: len(list),
	}, nil
}

// RemindBug 叮人/催人
func (l *BugLogic) RemindBug(id string, req *types.RemindBugReq) (*types.RemindBugData, error) {
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("bug not found")
		}
		return nil, err
	}

	// 从 work_items 获取所有经办人
	workItemIds, _ := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, id)
	currentUser := l.currentUserID()
	targetIDs := l.getAssigneeUserIDsFromWorkItems(workItemIds)
	// 排除自己
	filtered := make([]string, 0, len(targetIDs))
	for _, uid := range targetIDs {
		if uid != currentUser {
			filtered = append(filtered, uid)
		}
	}
	if len(filtered) == 0 {
		return nil, fmt.Errorf("当前缺少经办人或者经办人不能只有本人")
	}

	// 发送 Lark 通知（叮人额外加入关注人）
	allTargets := l.collectNotifyTargets(bug, workItemIds)
	dmTargets := larknotify.ExtractUserLarkOpenIDs(l.ctx, allTargets, l.svcCtx.UsersModel)
	assigneeNames := l.getUserNames(filtered)
	noteText := req.Note
	if noteText == "" {
		noteText = "请尽快处理该 Bug"
	}
	l.sendBugNotificationAfterCommit(larknotify.BugNotificationPush{
		BugID:         id,
		BugNo:         bug.BugNo,
		BugTitle:      bug.Title,
		CreatorName:   l.getUserName(currentUser),
		AssigneeNames: strings.Join(assigneeNames, "、"),
		StatusLabel:   statusMap[bug.Status],
		Note:          noteText,
		SpaceID:       l.notificationSpaceID(bug),
		DMClient:      l.svcCtx.LarkOpenAPIClient,
		DMTargets:     dmTargets,
	})

	targetNames := l.getUserNames(targetIDs)
	return &types.RemindBugData{
		Sent:           true,
		TargetUserId:   targetIDs[0],
		TargetUserName: strings.Join(targetNames, ", "),
	}, nil
}

// SyncStatusFromWorkItem work_item 状态变更时同步到 bug（双向同步）
func (l *BugLogic) syncStatusFromWorkItem(bugID string, newWiStatus string) error {
	bug, err := l.svcCtx.BugsModel.FindOne(l.ctx, bugID)
	if err != nil {
		return err
	}

	bugStatus := map[string]string{
		"pending":     types.BugStatusNew,
		"in_progress": types.BugStatusHandling,
		"completed":   types.BugStatusResolved,
	}
	if newBugStatus, ok := bugStatus[newWiStatus]; ok && bug.Status != newBugStatus {
		oldStatus := bug.Status
		bug.Status = newBugStatus
		bug.UpdatedAt = time.Now()
		if err := l.svcCtx.BugsModel.Update(l.ctx, bug); err != nil {
			return err
		}

		// Lark 通知：work_item 同步状态变更
		actionLine := fmt.Sprintf("状态：%s → %s", statusMap[oldStatus], statusMap[newBugStatus])
		assigneeUIDs := l.getAssigneeUserIDs(bugID)
		dmTargets := larknotify.ExtractUserLarkOpenIDs(l.ctx, assigneeUIDs, l.svcCtx.UsersModel)
		l.sendBugNotificationAfterCommit(larknotify.BugNotificationPush{
			BugID:       bugID,
			BugNo:       bug.BugNo,
			BugTitle:    bug.Title,
			StatusLabel: statusMap[newBugStatus],
			ActionLine:  actionLine,
			SpaceID:     l.notificationSpaceID(bug),
			DMClient:    l.svcCtx.LarkOpenAPIClient,
			DMTargets:   dmTargets,
		})
	}
	return nil
}

// ===== 私有方法 =====

func (l *BugLogic) fillBugData(bug *model.Bugs, workItemIds []string) (*types.BugData, error) {
	data := l.toBugData(bug, workItemIds)

	// 填充项目名称
	if bug.ProjectId.Valid {
		project, err := l.svcCtx.ProjectsModel.FindOne(l.ctx, bug.ProjectId.String)
		if err == nil && project != nil {
			data.ProjectName = project.Name
		}
	}

	// 填充需求信息
	if bug.RequirementId.Valid {
		req, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, bug.RequirementId.String)
		if err == nil && req != nil {
			data.RequirementTitle = req.Title
			data.RequirementNo = req.RequirementNo
		}
	}

	// 填充人员名称
	if bug.DiscovererId.Valid {
		if user, err := l.svcCtx.UsersModel.FindOne(l.ctx, bug.DiscovererId.String); err == nil && user != nil {
			data.DiscovererName = user.Username
			if user.AvatarURL.Valid {
				data.DiscovererAvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
		}
	}
	// 从 work_items 填充经办人列表（始终查完整列表，不受外部 workItemIds 过滤影响）
	allWIDs, _ := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, bug.Id)
	if len(allWIDs) > 0 && l.svcCtx.UsersModel != nil {
		assigneeIDSet := make(map[string]bool)
		for _, wiID := range allWIDs {
			wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
			if err != nil || wi == nil || !wi.AssigneeUserId.Valid {
				continue
			}
			uid := wi.AssigneeUserId.String
			if assigneeIDSet[uid] {
				continue
			}
			assigneeIDSet[uid] = true
			data.AssigneeUserIds = append(data.AssigneeUserIds, uid)
			info := types.AssigneeInfo{UserId: uid}
			if user, err := l.svcCtx.UsersModel.FindOne(l.ctx, uid); err == nil && user != nil {
				info.UserName = user.Username
				if user.AvatarURL.Valid {
					info.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
				}
			}
			data.Assignees = append(data.Assignees, info)
		}
	}

	// 填充业务线信息
	if bug.PrimaryBusinessId != "" {
		data.PrimaryBusinessId = bug.PrimaryBusinessId
		data.PrimaryBusinessName = l.getBusinessName(bug.PrimaryBusinessId)
	}
	collabIDs, _ := l.svcCtx.BugBusinessModel.FindBusinessIDs(l.ctx, bug.Id)
	if len(collabIDs) > 0 {
		data.CollaborationBusinessIds = collabIDs
		names := make([]string, len(collabIDs))
		for i, id := range collabIDs {
			names[i] = l.getBusinessName(id)
		}
		data.CollaborationBusinessNames = names
	}

	if l.svcCtx.AttachmentsModel != nil {
		attachments, _, err := l.svcCtx.AttachmentsModel.FindByEntity(l.ctx, "bug", bug.Id, 0, 100)
		if err == nil && len(attachments) > 0 {
			data.Attachments = make([]types.AttachmentData, 0, len(attachments))
			for _, a := range attachments {
				data.Attachments = append(data.Attachments, types.AttachmentData{
					Id:         a.Id,
					EntityType: a.EntityType,
					EntityId:   a.EntityId,
					FileUrl:    a.FileUrl,
					FileName:   a.FileName,
					CreatedAt:  a.CreatedAt.UTC().Format(time.RFC3339),
				})
			}
		}
	}

	data.Tags = l.loadBugTags(bug.Id)
	return data, nil
}

func (l *BugLogic) fillBugDataFromModel(bug *model.Bugs) (*types.BugData, error) {
	workItemIds, _ := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, bug.Id)
	return l.fillBugData(bug, workItemIds)
}

func splitClientType(s string) []string {
	if s == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			result = append(result, p)
		}
	}
	return result
}

func intersectStringSlice(a, b []string) []string {
	set := make(map[string]bool, len(b))
	for _, v := range b {
		set[v] = true
	}
	var out []string
	for _, v := range a {
		if set[v] {
			out = append(out, v)
		}
	}
	return out
}

func (l *BugLogic) toBugData(bug *model.Bugs, workItemIds []string) *types.BugData {
	data := &types.BugData{
		Id:              bug.Id,
		BugNo:           bug.BugNo,
		Title:           bug.Title,
		Description:     bug.Description,
		Severity:        bug.Severity,
		BugType:         bug.BugType,
		ClientType:      splitClientType(bug.ClientType),
		DiscoveryMethod: bug.DiscoveryMethod,
		DiscoveryPhase:  bug.DiscoveryPhase,
		Reproducible:    bug.Reproducible,
		AutoSource:      bug.AutoSource,
		ExpectedResult:  bug.ExpectedResult,
		ActualResult:    bug.ActualResult,
		Status:          bug.Status,
		CreatedAt:       bug.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:       bug.UpdatedAt.UTC().Format(time.RFC3339),
		WorkItemIds:     workItemIds,
		Tags:            []types.Tag{},
	}
	if bug.ResolvedAt.Valid {
		s := bug.ResolvedAt.Time.UTC().Format(time.RFC3339)
		data.ResolvedAt = &s
	}
	if bug.ClosedAt.Valid {
		s := bug.ClosedAt.Time.UTC().Format(time.RFC3339)
		data.ClosedAt = &s
	}
	if bug.Note.Valid {
		data.Note = bug.Note.String
	}
	if retro := parseBugRetrospective(bug.Retrospective); retro != nil {
		data.Retrospective = retro
		for _, uid := range retro.CodeReviewerIds {
			reviewer := types.AssigneeInfo{UserId: uid, UserName: uid}
			if user, err := l.svcCtx.UsersModel.FindOne(l.ctx, uid); err == nil && user != nil {
				reviewer.UserName = user.Username
				if user.AvatarURL.Valid {
					reviewer.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
				}
			}
			data.CodeReviewers = append(data.CodeReviewers, reviewer)
		}
	}

	if bug.Resolution.Valid {
		var res types.BugResolution
		if json.Unmarshal([]byte(bug.Resolution.String), &res) == nil {
			if res.FixerId != "" {
				if user, err := l.svcCtx.UsersModel.FindOne(l.ctx, res.FixerId); err == nil && user != nil {
					res.FixerName = user.Username
					if user.AvatarURL.Valid {
						data.FixerAvatarURL = strings.TrimSpace(user.AvatarURL.String)
					}
				}
				data.FixerId = res.FixerId
				data.FixerName = res.FixerName
			}
			if res.FixDurationHours > 0 {
				data.FixDurationHours = &res.FixDurationHours
			}
			data.Resolution = &res
		}
	}
	if bug.RequirementId.Valid {
		data.RequirementId = bug.RequirementId.String
	}
	data.IterationId = nullableStringOrNil(bug.IterationId)
	if bug.ProjectId.Valid {
		data.ProjectId = bug.ProjectId.String
	}
	if bug.Watchers.Valid {
		var watcherIDs []string
		if json.Unmarshal([]byte(bug.Watchers.String), &watcherIDs) == nil {
			watchers := make([]types.WatcherSummary, 0, len(watcherIDs))
			for _, uid := range watcherIDs {
				w := types.WatcherSummary{Id: uid}
				if user, err := l.svcCtx.UsersModel.FindOne(l.ctx, uid); err == nil && user != nil {
					w.Name = user.Username
					if user.AvatarURL.Valid {
						w.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
					}
				}
				watchers = append(watchers, w)
			}
			data.Watchers = watchers
		}
	}
	if bug.DiscovererId.Valid {
		data.DiscovererId = bug.DiscovererId.String
	}

	return data
}

func (l *BugLogic) toBugListItem(bug *model.Bugs, workItemIds []string, bizIDs []string) types.BugListItemData {
	item, _ := l.buildBugListItem(bug, workItemIds, bizIDs, false)
	return item
}

func (l *BugLogic) toBugListItemStrict(bug *model.Bugs, workItemIds []string, bizIDs []string) (types.BugListItemData, error) {
	return l.buildBugListItem(bug, workItemIds, bizIDs, true)
}

func (l *BugLogic) buildBugListItemWithPrefetch(
	bug *model.Bugs,
	workItemIds []string,
	bizIDs []string,
	related *bugListRelatedData,
	strict bool,
) (types.BugListItemData, error) {
	if related == nil {
		return l.buildBugListItem(bug, workItemIds, bizIDs, strict)
	}
	item := types.BugListItemData{
		Id:         bug.Id,
		BugNo:      bug.BugNo,
		Title:      bug.Title,
		Severity:   bug.Severity,
		BugType:    bug.BugType,
		ClientType: splitClientType(bug.ClientType),
		Status:     bug.Status,
		CreatedAt:  bug.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:  bug.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if bug.ResolvedAt.Valid {
		s := bug.ResolvedAt.Time.UTC().Format(time.RFC3339)
		item.ResolvedAt = &s
	}
	if bug.ClosedAt.Valid {
		s := bug.ClosedAt.Time.UTC().Format(time.RFC3339)
		item.ClosedAt = &s
	}
	if bug.Note.Valid {
		item.Note = bug.Note.String
	}
	currentUser := l.currentUserID()
	if currentUser != "" {
		for _, wiID := range workItemIds {
			wi := related.workItems[wiID]
			if wi != nil && wi.AssigneeUserId.Valid && wi.AssigneeUserId.String == currentUser {
				item.WorkItemId = &wiID
				break
			}
		}
	}
	if bug.RequirementId.Valid {
		item.RequirementId = bug.RequirementId.String
		if req := related.requirements[bug.RequirementId.String]; req != nil {
			item.RequirementNo = req.RequirementNo
		}
	}
	item.IterationId = nullableStringOrNil(bug.IterationId)
	if len(workItemIds) > 0 && l.svcCtx.UsersModel != nil {
		seen := make(map[string]bool)
		for _, wiID := range workItemIds {
			wi := related.workItems[wiID]
			if wi == nil || !wi.AssigneeUserId.Valid {
				continue
			}
			uid := wi.AssigneeUserId.String
			if seen[uid] {
				continue
			}
			seen[uid] = true
			info := types.AssigneeInfo{UserId: uid}
			if user := related.users[uid]; user != nil {
				info.UserName = user.Username
				if user.AvatarURL.Valid {
					info.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
				}
			}
			item.Assignees = append(item.Assignees, info)
		}
	}
	if bug.PrimaryBusinessId != "" {
		item.PrimaryBusinessName = related.businessNames[bug.PrimaryBusinessId]
	}
	if bug.ProjectId.Valid {
		if project := related.projects[bug.ProjectId.String]; project != nil {
			item.ProjectName = project.Name
		}
	}
	_ = bizIDs
	_ = strict
	return item, nil
}

func (l *BugLogic) buildBugListItem(bug *model.Bugs, workItemIds []string, bizIDs []string, strict bool) (types.BugListItemData, error) {
	item := types.BugListItemData{
		Id:         bug.Id,
		BugNo:      bug.BugNo,
		Title:      bug.Title,
		Severity:   bug.Severity,
		BugType:    bug.BugType,
		ClientType: splitClientType(bug.ClientType),
		Status:     bug.Status,
		CreatedAt:  bug.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:  bug.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if bug.ResolvedAt.Valid {
		s := bug.ResolvedAt.Time.UTC().Format(time.RFC3339)
		item.ResolvedAt = &s
	}
	if bug.ClosedAt.Valid {
		s := bug.ClosedAt.Time.UTC().Format(time.RFC3339)
		item.ClosedAt = &s
	}
	if bug.Note.Valid {
		item.Note = bug.Note.String
	}
	// 填充当前登录用户关联的 work_item_id
	currentUser := l.currentUserID()
	if currentUser != "" {
		for _, wiID := range workItemIds {
			wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
			if err != nil && strict && !errors.Is(err, model.ErrNotFound) {
				return item, err
			}
			if err == nil && wi != nil && wi.AssigneeUserId.Valid && wi.AssigneeUserId.String == currentUser {
				item.WorkItemId = &wiID
				break
			}
		}
	}
	if bug.RequirementId.Valid {
		item.RequirementId = bug.RequirementId.String
		req, err := l.svcCtx.RequirementsModel.FindOne(l.ctx, bug.RequirementId.String)
		if err != nil && strict && !errors.Is(err, model.ErrNotFound) {
			return item, err
		}
		if err == nil && req != nil {
			item.RequirementNo = req.RequirementNo
		}
	}
	item.IterationId = nullableStringOrNil(bug.IterationId)
	// 从 work_items 填充经办人列表
	if len(workItemIds) > 0 && l.svcCtx.UsersModel != nil {
		seen := make(map[string]bool)
		for _, wiID := range workItemIds {
			wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
			if err != nil {
				if strict && !errors.Is(err, model.ErrNotFound) {
					return item, err
				}
				continue
			}
			if wi == nil || !wi.AssigneeUserId.Valid {
				continue
			}
			uid := wi.AssigneeUserId.String
			if seen[uid] {
				continue
			}
			seen[uid] = true
			info := types.AssigneeInfo{UserId: uid}
			user, err := l.svcCtx.UsersModel.FindOne(l.ctx, uid)
			if err != nil && strict && !errors.Is(err, model.ErrNotFound) {
				return item, err
			}
			if err == nil && user != nil {
				info.UserName = user.Username
				if user.AvatarURL.Valid {
					info.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
				}
			}
			item.Assignees = append(item.Assignees, info)
		}
	}
	if bug.PrimaryBusinessId != "" {
		businessName, err := l.getBusinessNameWithError(bug.PrimaryBusinessId)
		if err != nil && strict && !errors.Is(err, model.ErrNotFound) {
			return item, err
		}
		item.PrimaryBusinessName = businessName
	}
	if bug.ProjectId.Valid {
		project, err := l.svcCtx.ProjectsModel.FindOne(l.ctx, bug.ProjectId.String)
		if err != nil && strict && !errors.Is(err, model.ErrNotFound) {
			return item, err
		}
		if err == nil && project != nil {
			item.ProjectName = project.Name
		}
	}
	_ = bizIDs
	return item, nil
}

func (l *BugLogic) getBusinessName(id string) string {
	name, _ := l.getBusinessNameWithError(id)
	return name
}

func (l *BugLogic) getBusinessNameWithError(id string) (string, error) {
	if id == "" || l.svcCtx.DefaultDB == nil {
		return "", nil
	}
	var name string
	err := l.svcCtx.DefaultDB.Table("business").
		Select("name").
		Where("id = ? AND deleted_at IS NULL", id).
		Scan(&name).Error
	if err != nil {
		return "", err
	}
	if err == nil && name != "" {
		return name, nil
	}
	// fallback: 查 parent_business_info
	biz, err := l.svcCtx.ParentBusinessInfoModel.FindOneByBusinessId(l.ctx, id)
	if err == nil && biz != nil {
		return biz.BusinessName, nil
	}
	if err != nil && !errors.Is(err, model.ErrNotFound) {
		return "", err
	}
	return "", nil
}

func (l *BugLogic) getUserName(id string) string {
	user, err := l.svcCtx.UsersModel.FindOne(l.ctx, id)
	if err == nil && user != nil {
		return user.Username
	}
	return id
}

func (l *BugLogic) getUserNames(ids []string) []string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, l.getUserName(id))
	}
	return names
}

// getAssigneeUserIDsFromWorkItems 从 work_item ID 列表提取经办人 user ID
func (l *BugLogic) getAssigneeUserIDsFromWorkItems(workItemIds []string) []string {
	if len(workItemIds) == 0 {
		return nil
	}
	seen := make(map[string]bool)
	var uids []string
	for _, wiID := range workItemIds {
		wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, wiID)
		if err != nil || wi == nil || !wi.AssigneeUserId.Valid {
			continue
		}
		uid := wi.AssigneeUserId.String
		if !seen[uid] {
			seen[uid] = true
			uids = append(uids, uid)
		}
	}
	return uids
}

// getAssigneeUserIDs 按 bug ID 获取所有经办人 user ID
func (l *BugLogic) getAssigneeUserIDs(bugID string) []string {
	workItemIds, _ := l.svcCtx.BugWorkItemsModel.FindWorkItemIDs(l.ctx, bugID)
	return l.getAssigneeUserIDsFromWorkItems(workItemIds)
}

// getAssigneeNames 按 bug ID 获取所有经办人用户名
func (l *BugLogic) getAssigneeNames(bugID string) []string {
	userIDs := l.getAssigneeUserIDs(bugID)
	return l.getUserNames(userIDs)
}

// statusMap Bug 状态 -> 中文标签
var statusMap = map[string]string{
	"new": "新建", "handling": "处理中", "resolved": "已解决",
	"closed": "已关闭", "reopened": "重新打开", "suspended": "已挂起",
	"rejected": "已拒绝", "verifying": "验证中",
}

// severityMap Bug 严重等级 -> 中文标签
var severityMap = map[string]string{
	"blocker":  "致命",
	"critical": "严重",
	"major":    "主要",
	"minor":    "次要",
	"trivial":  "轻微",
}

// severityLabel 将严重等级转为中文标签，未知值原样返回。
func severityLabel(s string) string {
	if label, ok := severityMap[s]; ok {
		return label
	}
	return s
}

// collectNotifyTargets 收集 Bug 通知的 DM 目标：经办人 + 创建人 + 关注人
func (l *BugLogic) collectNotifyTargets(bug *model.Bugs, workItemIds []string) []string {
	seen := make(map[string]bool)
	var uids []string

	add := func(uid string) {
		uid = strings.TrimSpace(uid)
		if uid != "" && !seen[uid] {
			seen[uid] = true
			uids = append(uids, uid)
		}
	}

	// 经办人
	for _, uid := range l.getAssigneeUserIDsFromWorkItems(workItemIds) {
		add(uid)
	}

	// 创建人（DiscovererId）
	if bug.DiscovererId.Valid {
		add(bug.DiscovererId.String)
	}

	// 关注人（Watchers JSON 数组）
	if bug.Watchers.Valid {
		var watcherIDs []string
		if json.Unmarshal([]byte(bug.Watchers.String), &watcherIDs) == nil {
			for _, uid := range watcherIDs {
				add(uid)
			}
		}
	}

	return uids
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func marshalBugWatchers(watchers []string) sql.NullString {
	if len(watchers) == 0 {
		return sql.NullString{String: "[]", Valid: true}
	}
	b, err := json.Marshal(watchers)
	if err != nil {
		return sql.NullString{String: "[]", Valid: true}
	}
	return sql.NullString{String: string(b), Valid: true}
}

func noteString(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

// validateBusinessSelectable 校验业务线是否存在
func (l *BugLogic) validateBusinessSelectable(businessID string) error {
	id := strings.TrimSpace(businessID)
	if id == "" {
		return nil
	}
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return nil
	}
	_, err := l.svcCtx.BusinessRepo.Get(l.ctx, id)
	if err != nil {
		if err == model.ErrNotFound {
			return fmt.Errorf("business line not found: %s", id)
		}
		return fmt.Errorf("failed to validate business line: %w", err)
	}
	return nil
}

// validateBusinessAuthorized 校验业务线是否在用户授权范围内
func (l *BugLogic) validateBusinessAuthorized(businessID string) error {
	// 没选业务线时无从谈"有没有这条业务线的权限"，直接放行（F11）。
	// 少了这一句，留空建单会撞上"您没有选择该业务线的权限"——
	// 报错信息把人指向权限问题，而真实原因是根本没选业务线，极难排查。
	if strings.TrimSpace(businessID) == "" {
		return nil
	}
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	if !hasScope {
		return nil
	}
	if len(scope.BusinessIDs) == 0 {
		return nil
	}
	for _, allowedID := range scope.BusinessIDs {
		if allowedID == businessID {
			return nil
		}
	}
	return fmt.Errorf("您没有选择该业务线的权限")
}

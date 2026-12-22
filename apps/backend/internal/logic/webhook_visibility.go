package logic

import (
	"context"
	"strings"
	"sync"

	"gateai_aicp/apps/backend/internal/svc"
)

// 个人 Webhook 的推送口径：**相关人员才推**（REQ-3732 D26）。
//
// 这条 2026-09-15 由"能看见就推"改成"是相关人员才推"，是产品口径的收窄，
// 不是安全口径的放宽——相关人员一定看得见，所以新口径是旧口径的子集。
//
// 改的理由：一个人能看见的需求可能有几百条（空间/业务线范围一放就是一大片），
// 按"能看见"推等于订阅了整个空间，第二天就会被淹没。而"我是这条需求的
// 创建人/PM/参与者/工作项负责人"才是他真正要盯的。
//
// 三条判据全部复用人工路径已有的函数，**一行新的权限规则都不写**：
//   - 需求 → IsRequirementRelatedParty（创建人 / PM / 提出人 / 生命周期成员 /
//     参与者表含关注人 / 任一工作项负责人）
//   - Bug  → IsBugRelatedParty（创建人 / 发现人 / 负责人 / 关注人）
//   - 项目 → IsProjectMember
//   - 工作项 / 节点 / 任务 / 产物 → 落回它归属的需求或 Bug 再判
//
// **系统管理员不例外**（D26 拍板）：管理员想收什么自己去勾，
// 不因为身份就把全平台的事件灌给他。
//
// 与旧实现相比少了一整套东西：旧口径要判"空间/业务线范围"，
// 那需要离线把权限中间件的 ctx 造出来（RoleValidator + BusinessIsolationValidator）；
// 新口径只按对象上的人员字段判，**不需要 ctx**，也就没有那套构造逻辑与它的风险。

// WebhookAudienceResolver 一批扇出内的"谁该收"判定器。
//
// 生命周期 = 一个扇出批次，批结束即丢弃，下一批重新 New。
// 这是"0 延迟"的实现方式（D12）：复用只发生在批内，跨批一律重算，
// 所以人员变动最多滞后一个扇出周期。
type WebhookAudienceResolver struct {
	svcCtx  *svc.ServiceContext
	baseCtx context.Context

	mu sync.Mutex
	// decisions 批内的 (用户, 对象) 判定缓存。
	// 同一批里同一个对象往往对应多条事件（改一次需求会连带节点、工作项事件），
	// 不缓存就要把同一道题算很多遍。
	decisions map[audienceKey]bool
	// owners 批内的"对象 → 归属对象"缓存，省掉重复的 FindOne。
	owners map[string]ownerRef
}

type audienceKey struct {
	userID     string
	objectType string
	objectID   string
}

type ownerRef struct {
	objectType string
	objectID   string
}

// NewWebhookAudienceResolver 造一个只服务于当前这一批的判定器。
func NewWebhookAudienceResolver(ctx context.Context, svcCtx *svc.ServiceContext) *WebhookAudienceResolver {
	return &WebhookAudienceResolver{
		svcCtx:    svcCtx,
		baseCtx:   ctx,
		decisions: map[audienceKey]bool{},
		owners:    map[string]ownerRef{},
	}
}

// UsersToNotify 在候选用户里挑出"是这个对象的相关人员"的那些，保持入参顺序。
//
// 判不出来（对象类型不认识、对象查不到、判定报错）一律**不推**：
// 推送是外发动作，不确定就不发。
func (r *WebhookAudienceResolver) UsersToNotify(objectType, objectID string, userIDs []string) []string {
	objectType = strings.TrimSpace(objectType)
	objectID = strings.TrimSpace(objectID)
	if objectType == "" || objectID == "" {
		return nil
	}
	out := make([]string, 0, len(userIDs))
	for _, userID := range userIDs {
		userID = strings.TrimSpace(userID)
		if userID == "" {
			continue
		}
		if r.isRelated(userID, objectType, objectID) {
			out = append(out, userID)
		}
	}
	return out
}

func (r *WebhookAudienceResolver) isRelated(userID, objectType, objectID string) bool {
	key := audienceKey{userID: userID, objectType: objectType, objectID: objectID}
	r.mu.Lock()
	cached, ok := r.decisions[key]
	r.mu.Unlock()
	if ok {
		return cached
	}
	allowed := r.evaluate(userID, objectType, objectID)
	r.mu.Lock()
	r.decisions[key] = allowed
	r.mu.Unlock()
	return allowed
}

func (r *WebhookAudienceResolver) evaluate(userID, objectType, objectID string) bool {
	ctx := r.baseCtx
	switch objectType {
	case "requirement":
		related, err := IsRequirementRelatedParty(ctx, r.svcCtx, objectID, userID)
		return err == nil && related
	case "bug":
		related, err := IsBugRelatedParty(ctx, r.svcCtx, objectID, userID)
		return err == nil && related
	case "project":
		member, err := IsProjectMember(ctx, r.svcCtx, objectID, userID)
		return err == nil && member
	case "work_item", "task", "node", "artifact":
		// 这几类对象没有自己的人员名单，判据落回它归属的需求或 Bug——
		// 与 codrive.work_item.get、实时流 SSE 用的是同一条归属链。
		owner := r.resolveOwner(ctx, objectType, objectID)
		if owner.objectID == "" {
			return false
		}
		return r.isRelated(userID, owner.objectType, owner.objectID)
	default:
		// 空间、业务线这类对象本期不推给个人，遇到就当不相关，而不是当相关。
		return false
	}
}

// resolveOwner 找出工作项/任务/节点/产物归属的需求或 Bug，批内缓存。
func (r *WebhookAudienceResolver) resolveOwner(ctx context.Context, objectType, objectID string) ownerRef {
	cacheKey := objectType + ":" + objectID
	r.mu.Lock()
	if cached, ok := r.owners[cacheKey]; ok {
		r.mu.Unlock()
		return cached
	}
	r.mu.Unlock()

	owner := r.lookupOwner(ctx, objectType, objectID)
	r.mu.Lock()
	r.owners[cacheKey] = owner
	r.mu.Unlock()
	return owner
}

func (r *WebhookAudienceResolver) lookupOwner(ctx context.Context, objectType, objectID string) ownerRef {
	switch objectType {
	case "work_item":
		if r.svcCtx.WorkItemsModel == nil {
			return ownerRef{}
		}
		row, err := r.svcCtx.WorkItemsModel.FindOne(ctx, objectID)
		if err != nil || row == nil {
			return ownerRef{}
		}
		if requirementID := strings.TrimSpace(row.RequirementId); requirementID != "" {
			return ownerRef{objectType: "requirement", objectID: requirementID}
		}
		if r.svcCtx.DefaultDB == nil {
			return ownerRef{}
		}
		var bugID string
		if err := r.svcCtx.DefaultDB.WithContext(ctx).Table("bug_work_items").
			Select("bug_id").Where("work_item_id = ?", objectID).Limit(1).Scan(&bugID).Error; err != nil {
			return ownerRef{}
		}
		if strings.TrimSpace(bugID) == "" {
			return ownerRef{}
		}
		return ownerRef{objectType: "bug", objectID: strings.TrimSpace(bugID)}
	case "node":
		if r.svcCtx.RequirementNodesModel == nil {
			return ownerRef{}
		}
		node, err := r.svcCtx.RequirementNodesModel.FindOne(ctx, objectID)
		if err != nil || node == nil {
			return ownerRef{}
		}
		return ownerRef{objectType: "requirement", objectID: strings.TrimSpace(node.RequirementId)}
	case "task":
		if r.svcCtx.RequirementTasksModel == nil {
			return ownerRef{}
		}
		task, err := r.svcCtx.RequirementTasksModel.FindOne(ctx, objectID)
		if err != nil || task == nil || !task.RequirementId.Valid {
			return ownerRef{}
		}
		return ownerRef{objectType: "requirement", objectID: strings.TrimSpace(task.RequirementId.String)}
	case "artifact":
		if r.svcCtx.TaskArtifactRepo == nil {
			return ownerRef{}
		}
		record, err := r.svcCtx.TaskArtifactRepo.Find(ctx, objectID)
		if err != nil {
			return ownerRef{}
		}
		if workItemID := strings.TrimSpace(record.WorkItemID); workItemID != "" {
			return r.resolveOwner(ctx, "work_item", workItemID)
		}
		if nodeID := strings.TrimSpace(record.RequirementNodeID); nodeID != "" {
			return r.resolveOwner(ctx, "node", nodeID)
		}
		if taskID := strings.TrimSpace(record.TaskID); taskID != "" {
			return r.resolveOwner(ctx, "task", taskID)
		}
		return ownerRef{}
	default:
		return ownerRef{}
	}
}

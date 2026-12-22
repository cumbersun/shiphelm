package logic

import (
	"context"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/pkg/larknotify"
	"gateai_aicp/apps/backend/internal/types"
)

func requirementCreatedPush(req types.LifecycleRequirement, leadBusiness, iteration string) larknotify.LifecyclePush {
	value := func(s string) string {
		if strings.TrimSpace(s) == "" {
			return "未填写"
		}
		return s
	}
	lines := []string{"创建人：" + value(req.CreatorName), "类型：" + value(req.TemplateName), "优先级：" + value(req.Priority), "主导业务线：" + value(leadBusiness), "所属迭代：" + value(iteration), "所属项目：" + value(req.ProjectName)}
	roleNames := map[string][]string{}
	for _, group := range req.Members {
		role := strings.ToUpper(group.RoleKey)
		if role == "PM" {
			role = "PMO"
		}
		if strings.EqualFold(group.MemberType, "WATCHER") {
			role = "关注人"
		}
		for _, user := range group.Users {
			if user.Username != "" {
				roleNames[role] = append(roleNames[role], user.Username)
			}
		}
	}
	order := []string{"PMO", "PD", "DEV", "QC", "UI"}
	seen := map[string]bool{}
	for _, key := range order {
		seen[key] = true
	}
	for _, group := range req.Members {
		key := strings.ToUpper(group.RoleKey)
		if key == "PM" {
			key = "PMO"
		}
		if !seen[key] && key != "" && !strings.EqualFold(group.MemberType, "WATCHER") {
			order = append(order, key)
			seen[key] = true
		}
	}
	order = append(order, "关注人")
	for _, key := range order {
		if len(roleNames[key]) == 0 {
			continue
		}
		label := key
		if key == "DEV" {
			label = "Dev"
		}
		lines = append(lines, label+"："+strings.Join(roleNames[key], "、"))
	}
	return larknotify.LifecyclePush{TemplateType: "requirement_created", PostTitle: "🆕 需求创建成功", RequirementID: req.ID, RequirementNo: req.RequirementNo, RequirementTitle: req.Title, OperatorUsername: req.CreatorName, ExtraLines: lines}
}

// Snapshot is captured before commit; delivery only runs after a successful commit.
func (l *LifecycleAPILogic) sendRequirementCreatedNotification(req types.LifecycleRequirement) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(l.ctx), 5*time.Second)
	defer cancel()
	lookup := *l
	lookup.ctx = ctx
	leadBusiness, iteration := "", ""
	if req.LeadBusinessID != "" && l.svcCtx.BusinessRepo != nil {
		if business, err := l.svcCtx.BusinessRepo.Get(ctx, req.LeadBusinessID); err == nil {
			leadBusiness = business.Name
		}
	}
	if req.IterationID != nil && *req.IterationID != "" && l.svcCtx.IterationModel != nil {
		if row, err := l.svcCtx.IterationModel.FindByID(ctx, *req.IterationID); err == nil && row != nil {
			iteration = row.Name
		}
	}
	members := make([]types.CreateLifecycleProjectMemberRoleGroup, 0, len(req.Members))
	for _, group := range req.Members {
		entry := types.CreateLifecycleProjectMemberRoleGroup{RoleKey: group.RoleKey, MemberType: group.MemberType}
		for _, user := range group.Users {
			entry.Users = append(entry.Users, user.UserID)
		}
		members = append(members, entry)
	}
	nc := lookup.buildNotifyContext(req.CreatorID, "", members)
	push := requirementCreatedPush(req, leadBusiness, iteration)
	push.OperatorUserID = nc.OperatorUserID
	push.FollowerUserIDs = nc.FollowerUserIDs
	push.DMTargets = nc.DMTargets
	push.DMClient = l.svcCtx.LarkOpenAPIClient
	larknotify.SendLifecyclePushAsync(ctx, l.svcCtx.ConfPtr(), push, l.svcCtx.UsersModel)
}

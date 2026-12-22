package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TaskLogic 通用 task 业务逻辑
type TaskLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewTaskLogic(ctx context.Context, svcCtx *svc.ServiceContext) *TaskLogic {
	return &TaskLogic{
		ctx:    bindActivityOperation(ctx),
		svcCtx: svcCtx,
	}
}

// Create 创建通用 task（不依赖 requirement/card）
func (l *TaskLogic) Create(req *types.CreateTaskReq) (*types.CreateTaskData, error) {
	workItemID := strings.TrimSpace(req.WorkItemId)
	if workItemID == "" {
		return nil, fmt.Errorf("workItemId is required")
	}

	// 校验 work_item 存在
	if l.svcCtx.WorkItemsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	wi, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("work item not found")
		}
		return nil, err
	}

	// 如果是 bug 类型 work_item，加载 bug 详细信息用于丰富 prompt
	var bugInfo *model.Bugs
	if strings.TrimSpace(wi.WorkItemType) == "bug" && l.svcCtx.BugWorkItemsModel != nil && l.svcCtx.BugsModel != nil {
		bugID, err := l.svcCtx.BugWorkItemsModel.FindBugIDByWorkItemID(l.ctx, workItemID)
		if err != nil {
			return nil, err
		}
		if bugID != "" {
			bugInfo, err = l.svcCtx.BugsModel.FindOne(l.ctx, bugID)
			if err != nil && err != model.ErrNotFound {
				return nil, err
			}
		}
	}

	// 处理 skill/agent
	agentIDs := normalizeOrderedAgentIDs(req.AgentIDs)
	skillIDs := append([]string(nil), req.SkillIDs...)

	now := time.Now()
	taskID := uuid.New().String()
	taskNo := fmt.Sprintf("TASK-B-%s-%s", now.Format("20060102"), uuid.New().String()[:6])

	// 构建 input_payload
	inputPayload := map[string]any{
		"skillIds": skillIDs,
		"agentIds": agentIDs,
	}
	// 注入 work_item 上下文（bug 信息）
	if bugInfo != nil {
		inputPayload["workItemContext"] = map[string]any{
			"type":           "bug",
			"bugNo":          bugInfo.BugNo,
			"title":          bugInfo.Title,
			"severity":       bugInfo.Severity,
			"bugType":        bugInfo.BugType,
			"clientType":     bugInfo.ClientType,
			"status":         bugInfo.Status,
			"description":    bugInfo.Description,
			"expectedResult": bugInfo.ExpectedResult,
			"actualResult":   bugInfo.ActualResult,
		}
	}
	inputPayloadText := "{}"
	if b, err := json.Marshal(inputPayload); err == nil {
		inputPayloadText = string(b)
	}

	extraText, err := buildGenericTaskExtra(workItemID, skillIDs, agentIDs, req.LaunchPlatform)
	if err != nil {
		return nil, err
	}

	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		prompt = buildWorkItemPrompt(bugInfo, skillIDs, agentIDs, workItemID)
	}

	triggerSource := strings.TrimSpace(req.TriggerSource)
	if triggerSource == "" {
		triggerSource = "USER"
	}
	currentUserID, _ := l.ctx.Value(ctxkey.UserIDKey).(string)

	task := &model.RequirementTasks{
		Id:                taskID,
		TaskNo:            taskNo,
		RequirementId:     sql.NullString{String: "", Valid: false},
		RequirementNodeId: sql.NullString{String: "", Valid: false},
		TaskType:          "EXECUTE_SKILL",
		Prompt:            prompt,
		InputPayload:      inputPayloadText,
		ResultSummary:     "{}",
		GeneratedMaterial: "[]",
		Status:            "pending",
		TriggerSource:     triggerSource,
		WorkItemId:        sql.NullString{String: workItemID, Valid: true},
		CreatedAt:         now,
		UpdatedAt:         now,
		CreatedBy:         nullableStringFromRaw(currentUserID),
		UpdatedBy:         nullableStringFromRaw(currentUserID),
		Extra:             extraText,
	}

	if wi.AssigneeUserId.Valid {
		task.AssigneeUserId = wi.AssigneeUserId
	}

	if _, err := l.svcCtx.RequirementTasksModel.Insert(l.ctx, task); err != nil {
		return nil, err
	}
	if err := l.recordSkillUsage(skillIDs); err != nil {
		return nil, err
	}
	if err := l.recordAgentUsage(agentIDs); err != nil {
		return nil, err
	}
	if err := enqueueTaskStartedActivityEvent(l.ctx, l.svcCtx, workItemID, wi.Status, "in_progress", wi.StartedAt.Valid); err != nil {
		return nil, err
	}

	return &types.CreateTaskData{
		Id:     taskID,
		TaskNo: taskNo,
		Status: "pending",
	}, nil
}

func (l *TaskLogic) recordSkillUsage(skillIDs []string) error {
	if len(skillIDs) == 0 {
		return nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("database not configured")
	}
	return l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("skills").
		Where("id IN ? AND deleted_at IS NULL", skillIDs).
		UpdateColumn("call_count", gorm.Expr("COALESCE(call_count, 0) + 1")).Error
}

func (l *TaskLogic) recordAgentUsage(agentIDs []string) error {
	if len(agentIDs) == 0 {
		return nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return fmt.Errorf("database not configured")
	}
	return l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("agents").
		Where("id IN ? AND deleted_at IS NULL", agentIDs).
		UpdateColumn("call_count", gorm.Expr("COALESCE(call_count, 0) + 1")).Error
}

// buildWorkItemPrompt 根据 work_item 类型构建 prompt
func buildWorkItemPrompt(bugInfo *model.Bugs, skillIDs []string, agentIDs []string, workItemID string) string {
	if bugInfo != nil {
		parts := []string{
			fmt.Sprintf("你正在处理一个 Bug 修复任务。"),
			fmt.Sprintf("- Bug: %s %s", bugInfo.BugNo, bugInfo.Title),
			fmt.Sprintf("- 严重程度: %s", bugInfo.Severity),
			fmt.Sprintf("- 缺陷类型: %s", bugInfo.BugType),
			fmt.Sprintf("- 缺陷所属端: %s", bugInfo.ClientType),
		}
		if bugInfo.ExpectedResult != "" {
			parts = append(parts, fmt.Sprintf("- 预期结果: %s", bugInfo.ExpectedResult))
		}
		if bugInfo.ActualResult != "" {
			parts = append(parts, fmt.Sprintf("- 实际结果: %s", bugInfo.ActualResult))
		}
		if bugInfo.Description != "" {
			parts = append(parts, fmt.Sprintf("- 缺陷描述: %s", bugInfo.Description))
		}
		parts = append(parts, "执行要求：阅读相关代码，定位缺陷原因，做最小必要修改，完成后运行必要验证并说明修改点和风险。")
		return strings.Join(parts, "\n")
	}
	if len(skillIDs) > 0 {
		return fmt.Sprintf("run skills %s for work item %s", strings.Join(skillIDs, ","), workItemID)
	}
	if len(agentIDs) > 0 {
		return fmt.Sprintf("run agents %s for work item %s", strings.Join(agentIDs, ","), workItemID)
	}
	return fmt.Sprintf("run task for work item %s", workItemID)
}

func buildGenericTaskExtra(workItemID string, skillIDs, agentIDs []string, launchPlatform string) (string, error) {
	body, err := json.Marshal(map[string]any{
		"workItemId":      workItemID,
		lifecycleExtraKey: lifecycleTaskExtra{SkillIDs: skillIDs, AgentIDs: agentIDs, LaunchPlatform: strings.TrimSpace(launchPlatform)},
	})
	return string(body), err
}

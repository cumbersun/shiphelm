package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
)

const (
	agentTaskDefaultPageSize = 20
	agentTaskMaxPageSize     = 100
)

// SearchAgentTasks 查任务执行记录（REQ-3774 G-2）。
//
// 两种用法，返回体刻意不同：
//   - 按工作项列：多行摘要，**不含 error_message**。列表里给报错正文，
//     一屏几十条失败任务就能把上下文吃光，而模型这时候要的只是"哪几条失败了"。
//   - 按单条任务查：一行，**带 error_message**。这时候它才真的需要报错正文。
//
// 三个字段一律不外泄：prompt（任务的内部输入）、input_payload、generated_material
// （产物正文——要读走 artifact.get）。它们是这张表里最大的三个字段，也是最不该
// 直接塞进模型上下文的三个。
func (l *AgentMCPLogic) SearchAgentTasks(request *types.AgentTaskSearchRequest) (*types.AgentTaskSearchResponse, error) {
	if request == nil {
		return nil, ErrAgentValidation
	}
	workItemRef := strings.TrimSpace(request.WorkItem)
	taskRef := strings.TrimSpace(request.Task)
	if workItemRef == "" && taskRef == "" {
		return nil, fmt.Errorf("%w: one of work_item or task is required", ErrAgentValidation)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	page := request.Page
	if page <= 0 {
		page = 1
	}
	pageSize := agentPageSize(request.PageSize, agentTaskDefaultPageSize, agentTaskMaxPageSize)

	// 单条查询：可见性落回它归属的工作项，与 work_item.get 同一口径。
	if taskRef != "" {
		row, err := l.findAgentTaskRow(taskRef)
		if err != nil {
			return nil, err
		}
		if err := l.ensureAgentTaskReadable(row); err != nil {
			return nil, err
		}
		return &types.AgentTaskSearchResponse{
			Items:    []types.AgentTaskSummary{shapeAgentTaskWithNo(row, true, l.agentWorkItemNo(row.WorkItemID))},
			Page:     1,
			PageSize: 1,
			Total:    1,
		}, nil
	}

	workItemID, err := l.resolveAgentWorkItemForTasks(workItemRef)
	if err != nil {
		return nil, err
	}
	rows, total, err := l.findAgentTaskRows(workItemID, strings.TrimSpace(request.Status), page, pageSize)
	if err != nil {
		return nil, err
	}
	response := &types.AgentTaskSearchResponse{
		Items:    make([]types.AgentTaskSummary, 0, len(rows)),
		Page:     page,
		PageSize: pageSize,
		Total:    total,
	}
	// 列表里所有任务都属于同一个工作项，编号只查一次。
	workItemNo := l.agentWorkItemNo(workItemID)
	for _, row := range rows {
		response.Items = append(response.Items, shapeAgentTaskWithNo(row, false, workItemNo))
	}
	return response, nil
}

// agentTaskRow 只 select 需要的列。**不 select** prompt / input_payload /
// generated_material —— 不查出来就不可能漏出去，比查出来再记得删安全。
type agentTaskRow struct {
	ID            string
	TaskNo        string
	WorkItemID    string
	RequirementID string
	TaskType      string
	Status        string
	ResultSummary *string
	ErrorMessage  *string
	StartedAt     *time.Time
	FinishedAt    *time.Time
	CreatedAt     *time.Time
	UpdatedAt     *time.Time
}

const agentTaskColumns = `id, task_no, COALESCE(work_item_id, '') AS work_item_id,
	COALESCE(requirement_id::text, '') AS requirement_id, COALESCE(task_type, '') AS task_type,
	COALESCE(status, '') AS status, result_summary::text AS result_summary, error_message,
	started_at, finished_at, created_at, updated_at`

func (l *AgentMCPLogic) findAgentTaskRow(taskRef string) (*agentTaskRow, error) {
	var row agentTaskRow
	// 稳定 ID 与 task_no 都接受：模型手上拿到的常常是页面上显示的编号。
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(
		`SELECT `+agentTaskColumns+` FROM requirement_tasks
		 WHERE deleted_at IS NULL AND (task_no = ? OR id::text = ?) LIMIT 1`,
		taskRef, taskRef).Scan(&row).Error
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(row.ID) == "" {
		return nil, fmt.Errorf("%w: task %q not found", ErrAgentValidation, taskRef)
	}
	return &row, nil
}

func (l *AgentMCPLogic) findAgentTaskRows(workItemID, status string, page, pageSize int) ([]*agentTaskRow, int64, error) {
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_tasks").
		Where("deleted_at IS NULL AND work_item_id = ?", workItemID)
	if status != "" {
		query = query.Where("status = ?", status)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []*agentTaskRow
	if err := query.Select(agentTaskColumns).
		Order("created_at DESC, id DESC").
		Offset((page - 1) * pageSize).Limit(pageSize).
		Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// resolveAgentWorkItemForTasks 解析工作项引用并做可见性校验。
func (l *AgentMCPLogic) resolveAgentWorkItemForTasks(workItemRef string) (string, error) {
	// REQ-3774 A：双接受 uuid 与 WI-123。
	workItemRef, err := l.resolveAgentWorkItemRef(workItemRef)
	if err != nil {
		return "", err
	}
	row, err := l.svcCtx.WorkItemsModel.FindOne(l.ctx, workItemRef)
	if err != nil || row == nil {
		return "", fmt.Errorf("%w: work item %q not found", ErrAgentValidation, workItemRef)
	}
	if err := l.ensureAgentWorkItemReadable(row); err != nil {
		return "", err
	}
	return strings.TrimSpace(row.Id), nil
}

// ensureAgentTaskReadable 把任务的可见性落回它归属的工作项/需求上，不另写一套。
func (l *AgentMCPLogic) ensureAgentTaskReadable(row *agentTaskRow) error {
	if l.lifecycle == nil || row == nil {
		return nil
	}
	if workItemID := strings.TrimSpace(row.WorkItemID); workItemID != "" {
		if _, err := l.resolveAgentWorkItemForTasks(workItemID); err == nil {
			return nil
		}
	}
	if requirementID := strings.TrimSpace(row.RequirementID); requirementID != "" {
		return l.lifecycle.EnsureRequirementReadable(requirementID)
	}
	return fmt.Errorf("%w: task has no readable owner", ErrAgentValidation)
}

func shapeAgentTaskWithNo(row *agentTaskRow, includeError bool, workItemNo string) types.AgentTaskSummary {
	summary := types.AgentTaskSummary{
		TaskID:      strings.TrimSpace(row.ID),
		TaskNo:      strings.TrimSpace(row.TaskNo),
		TaskType:    strings.TrimSpace(row.TaskType),
		Status:      strings.TrimSpace(row.Status),
		StatusLabel: agentWorkItemStatusLabel(row.Status),
		StartedAt:   agentTaskTime(row.StartedAt),
		FinishedAt:  agentTaskTime(row.FinishedAt),
		CreatedAt:   agentTaskTime(row.CreatedAt),
		UpdatedAt:   agentTaskTime(row.UpdatedAt),
	}
	if workItemID := strings.TrimSpace(row.WorkItemID); workItemID != "" {
		summary.WorkItem = agentTitledRef(workItemID, workItemNo, "")
	}
	if row.ResultSummary != nil {
		summary.ResultSummary = strings.TrimSpace(*row.ResultSummary)
	}
	// error_message 只在单条查询时给：列表里给报错正文，一屏几十条失败任务
	// 就能把上下文吃光，而那时候模型要的只是"哪几条失败了"。
	if includeError && row.ErrorMessage != nil {
		summary.ErrorMessage = strings.TrimSpace(*row.ErrorMessage)
	}
	return summary
}

func agentTaskTime(value *time.Time) string {
	if value == nil || value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

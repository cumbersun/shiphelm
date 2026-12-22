package extractor

import (
	"context"
	"net/http"

	"gateai_aicp/apps/backend/internal/repo"
)

// TaskToSpaceIDExtractor 任务 ID 转空间 ID
// 路径：requirement_tasks → requirements → projects → space_id
type TaskToSpaceIDExtractor struct {
	baseExtractor
	spaceIDQueryRepo repo.SpaceIDQueryRepo
}

// Extract 从任务 ID 提取空间 ID
// 支持的路由模式：/api/tasks/:taskId/status
func (e *TaskToSpaceIDExtractor) Extract(ctx context.Context, r *http.Request) string {
	// 路由中使用的路径参数名为 taskId
	taskID := extractParamFromRequest(r, "taskId", "task_id")
	if taskID != "" {
		spaceID, err := e.spaceIDQueryRepo.GetSpaceIDByTaskID(ctx, taskID)
		if err == nil && spaceID != "" {
			return spaceID
		}
	}
	return e.extractNext(ctx, r)
}

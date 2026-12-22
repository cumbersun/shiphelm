package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
)

// validateRequirementProjectAssignment only guards new ownership. Existing
// associations remain editable even when their project is terminal or deleted.
// Call inside the mutation transaction: FOR SHARE serializes assignment with
// project status changes and soft deletion until the requirement write commits.
func (l *LifecycleAPILogic) validateRequirementProjectAssignment(currentID, targetID string) error {
	targetID = strings.TrimSpace(targetID)
	if targetID != "" && targetID == strings.TrimSpace(currentID) {
		return nil
	}
	if targetID == "" {
		return fmt.Errorf("请选择所属项目")
	}
	var status string
	var deleted bool
	if l.svcCtx.DefaultDB != nil {
		var row struct {
			Status  string
			Deleted bool
		}
		result := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`SELECT status, deleted_at IS NOT NULL AS deleted FROM projects WHERE id = ? FOR SHARE`, targetID).Scan(&row)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return fmt.Errorf("项目不存在或已删除，不能新增关联需求")
		}
		status, deleted = row.Status, row.Deleted
	} else if l.svcCtx.ProjectsModel != nil {
		row, err := l.svcCtx.ProjectsModel.FindOne(l.ctx, targetID)
		if err == model.ErrNotFound {
			return fmt.Errorf("项目不存在或已删除，不能新增关联需求")
		}
		if err != nil {
			return err
		}
		status, deleted = row.Status, row.DeletedAt.Valid
	} else if l.svcCtx.ProjectRepo != nil {
		row, err := l.svcCtx.ProjectRepo.Get(l.ctx, targetID)
		if err != nil {
			return err
		}
		status = row.Status
	}
	if deleted {
		return fmt.Errorf("项目已删除，不能新增关联需求")
	}
	if isProjectStatusCompleted(status) {
		return fmt.Errorf("已结项、已取消或已终止的项目不能新增关联需求，请选择其他项目")
	}
	return nil
}

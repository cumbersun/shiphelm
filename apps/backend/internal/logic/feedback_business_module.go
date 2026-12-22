package logic

import (
	"gateai_aicp/apps/backend/internal/types"
	"github.com/google/uuid"
)

func (l *LifecycleAPILogic) normalizeFeedbackBusinessModule(spaceID, businessID string, attributes *types.FeedbackAttributes) error {
	// Existing free-text records remain readable/editable. New selections use
	// a stable resource-pool ID and their name is always taken from the store.
	if attributes.BusinessModuleID == "" {
		return nil
	}
	if uuid.Validate(attributes.BusinessModuleID) != nil {
		return feedbackFieldError("attributes.businessModuleId", "请选择有效的业务模块")
	}
	var module struct{ Name string }
	result := l.svcCtx.DefaultDB.WithContext(l.ctx).Raw("SELECT name FROM business_modules WHERE id = ? AND space_id = ? AND business_id = ? AND status = 'ACTIVE' AND deleted_at IS NULL", attributes.BusinessModuleID, spaceID, businessID).Scan(&module)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return feedbackFieldError("attributes.businessModuleId", "业务模块已停用或不属于主导业务线，请重新选择")
	}
	attributes.BusinessModule = module.Name
	return nil
}

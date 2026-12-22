package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"gorm.io/gorm"
)

// validateIterationAgainstBusiness 校验「业务线迭代节奏」与「平台迭代类型」是否一致。
// 供需求 / Bug 等单据在绑定 iterationId 时复用，与具体单据类型无关。
//
// 规则：
//  1. iterationID 为空：不校验（表示不绑定或清空迭代）；
//  2. 迭代必须存在且未软删；
//  3. 业务线 iterationMode=none：不允许绑定任何迭代；
//  4. 业务线 iterationMode=week/biweek：必须与迭代的 iteration_type 相同。
//
// businessID 为判定节奏所用的业务线 ID（需求侧传项目 leadBusinessId，Bug 侧传 primaryBusinessId）；
// 缺失时无法判定节奏，直接拒绝绑定。
func validateIterationAgainstBusiness(ctx context.Context, svcCtx *svc.ServiceContext, businessID, iterationID string) error {
	iterationID = strings.TrimSpace(iterationID)
	if iterationID == "" {
		return nil
	}
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return fmt.Errorf("绑定迭代前请先选择业务线")
	}
	if svcCtx == nil || svcCtx.DefaultDB == nil || svcCtx.BusinessRepo == nil {
		return fmt.Errorf("database not configured")
	}

	var iter model.Iteration
	err := svcCtx.DefaultDB.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", iterationID).
		First(&iter).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("迭代不存在或已删除")
	}
	if err != nil {
		return err
	}

	biz, err := svcCtx.BusinessRepo.Get(ctx, businessID)
	if err != nil {
		return mapBusinessRepoLogicError(err)
	}
	mode := strings.ToLower(strings.TrimSpace(biz.IterationMode))
	if mode == "" {
		mode = "none"
	}
	iterType := strings.ToLower(strings.TrimSpace(iter.IterationType))

	// 业务线不走迭代时，不允许挂 iterationId。
	if mode == "none" {
		return fmt.Errorf("当前业务线未启用迭代，不能绑定迭代")
	}
	// week / biweek 必须与平台 Iteration.iteration_type 一致。
	if mode != iterType {
		return fmt.Errorf("业务线迭代模式为 %s，与所选迭代类型 %s 不一致，请重新选择", mode, iterType)
	}
	return nil
}

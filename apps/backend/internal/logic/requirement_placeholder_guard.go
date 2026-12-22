package logic

import (
	"context"
	"fmt"
	"strings"

	"gorm.io/gorm"

	"gateai_aicp/apps/backend/internal/model"
)

// 占位归属的需求**不允许推进流程**（T32 立、T37 改判定方式）。
//
// 理由：一条既没有项目也没有业务线的需求如果能一路走到上线，归属信息就永远补不回来了。
// 所以创建、编辑、补全都放行，只在流转这一步拦住。
//
// T37 起判定不再比对配置里的 ID，改成查需求所属项目的 project_key（唯一约束保证）。
//
// F19（2026-08-30）业务线侧判据整体改写：
//   旧判据 = "业务线等于该空间占位业务线"
//   新判据 = "业务线为空"
// 占位业务线因一期 P0 跨空间可见性泄漏已永久废除，业务线缺省改为留 NULL（F17）。
// 旧判据比对的是一个已经不存在的实体，**恒为 false，守卫等于失效**——
// 业务线为空的需求可以一路推进到上线，归属再也补不回来，正是这条守卫要防的事。

// requirementOwnershipStatus 需求归属的占位命中情况。
type requirementOwnershipStatus struct {
	ProjectIsPlaceholder  bool
	BusinessIsUnresolved bool
}

// missingFields 返回命中占位的归属字段名（中文，用于错误消息）。
func (s requirementOwnershipStatus) missingFields() []string {
	var missing []string
	if s.ProjectIsPlaceholder {
		missing = append(missing, "所属项目")
	}
	if s.BusinessIsUnresolved {
		missing = append(missing, "主导业务线")
	}
	return missing
}

// loadRequirementOwnershipStatus 查这条需求的归属是不是还落在占位实体上。
//
// 两次查询：先取需求所属项目的 project_key 判项目侧，再判业务线侧（业务线那次只在
// 需求确实填了业务线时才发生）。
//
// **查询出错一律向上抛，也就是阻断本次流转**——校验不了就不放行，宁可让用户重试，
// 也不能在数据库抖动的窗口里让占位需求溜过守卫（那种漏过是不可逆的：需求一旦推进，
// 归属信息就永远补不回来了）。
func loadRequirementOwnershipStatus(ctx context.Context, db *gorm.DB, row *model.Requirements) (requirementOwnershipStatus, error) {
	if row == nil || db == nil {
		return requirementOwnershipStatus{}, nil
	}
	projectID := strings.TrimSpace(row.ProjectId.String)
	if projectID == "" {
		return requirementOwnershipStatus{}, nil
	}

	var project struct {
		ProjectKey string `gorm:"column:project_key"`
		SpaceID    string `gorm:"column:space_id"`
	}
	if err := db.WithContext(ctx).Table("projects").
		Select("project_key, COALESCE(space_id::text, '') AS space_id").
		Where("id = ? AND deleted_at IS NULL", projectID).
		Limit(1).Scan(&project).Error; err != nil {
		return requirementOwnershipStatus{}, err
	}

	status := requirementOwnershipStatus{
		ProjectIsPlaceholder: isPlaceholderProjectKey(project.ProjectKey),
	}

	// 项目与业务线现在是**互相独立**的两件事，不能再互相推断。
	//
	// 原代码在这里写着"项目本身就是占位时，业务线必然也是占位的（两者由脚本成对创建并绑定）"
	// 并直接 return。F18 之后占位项目**不再绑定任何业务线**，这个前提已经不成立：
	// 沿用它会把"项目占位但业务线已补全"误报成两个字段都缺，用户补完业务线仍被拦，
	// 而错误提示还在让他补一个已经补过的字段。
	//
	// 判据改为"业务线为空"：主导业务线与 lead 业务线都空才算未归属。
	// 库层本就允许为空（business_id / lead_business_id 均可空），
	// 这条守卫正是为了让"允许为空地建"和"不允许带着空归属推进"两件事并存。
	status.BusinessIsUnresolved = strings.TrimSpace(row.BusinessId.String) == "" &&
		strings.TrimSpace(row.LeadBusinessId.String) == ""
	return status, nil
}

// errRequirementOwnershipUnresolved 组装可行动的拦截错误。
//
// 文案要求：必须说清楚"缺什么、去哪补、补完能干什么"。这条错误会被 Abee 原样转述给用户，
// 含糊的报错会让模型自己编一套猜测的解决办法。
func errRequirementOwnershipUnresolved(missing []string) error {
	fields := strings.Join(missing, "和")
	return fmt.Errorf(
		"%w: 这条需求的%s还是「无」，补全后才能推进流程。请在需求详情页把%s改成真实值，再重试本次操作",
		ErrAgentBusinessRule, fields, fields)
}

// ensureRequirementOwnershipResolved 是流转前的占位守卫，节点完成与 Agent 侧阶段推进共用。
func ensureRequirementOwnershipResolved(ctx context.Context, db *gorm.DB, row *model.Requirements) error {
	status, err := loadRequirementOwnershipStatus(ctx, db, row)
	if err != nil {
		return err
	}
	missing := status.missingFields()
	if len(missing) == 0 {
		return nil
	}
	return errRequirementOwnershipUnresolved(missing)
}

package logic

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
)

type lifecycleRequirementProjectContext struct {
	ProjectID string
	// ProjectKey T37：占位判定的唯一依据（uk_projects_project_key 是本数据模型里唯一有
	// 真实唯一性保证的字段）。带在上下文里，列表渲染判定占位时零额外查询。
	ProjectKey         string
	ProjectName        string
	ProjectDescription string
	SpaceID            string
	SpaceName          string
	BusinessID         string // 发起业务线
	BusinessName       string
	LeadBusinessID     string // 主导业务线（迭代节奏校验以此为准）
}

func (l *LifecycleAPILogic) resolveProjectName(projectID string) (string, error) {
	project, err := l.resolveRequirementProjectContext(projectID)
	if err != nil {
		return "", err
	}
	return project.ProjectName, nil
}

// resolveRequirementBusinessName 只解析需求自身的业务线名称。
// 需求没有业务线时必须返回空，不能把项目业务线名称伪装成需求业务线。
func (l *LifecycleAPILogic) resolveRequirementBusinessName(businessID string, project lifecycleRequirementProjectContext) string {
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return ""
	}
	// T37：占位归属对外显示为空，让界面看起来就是"未填"，而不是多出一个叫"无"的
	// 业务线让人以为真有这么个归属。判定锚在项目上——项目是占位的，业务线必然也是占位的
	// （两者由脚本成对创建、经 project_business 绑定）。
	if isPlaceholderProjectKey(project.ProjectKey) {
		return ""
	}
	if businessID == strings.TrimSpace(project.BusinessID) {
		return strings.TrimSpace(project.BusinessName)
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return ""
	}
	business, err := l.svcCtx.BusinessRepo.Get(l.ctx, businessID)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(business.Name)
}

func (l *LifecycleAPILogic) resolveRequirementProjectContext(projectID string) (lifecycleRequirementProjectContext, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		return lifecycleRequirementProjectContext{}, nil
	}
	if l != nil && l.svcCtx != nil && l.svcCtx.ProjectRepo != nil {
		project, err := l.svcCtx.ProjectRepo.Get(l.ctx, projectID)
		if err == nil {
			return lifecycleRequirementProjectContext{
				ProjectID:  project.ID,
				ProjectKey: project.ProjectKey,
				// T37：占位项目保留 ProjectID（写入/校验仍要用），只把展示名置空。
				ProjectName:        placeholderAwareProjectName(project.ProjectKey, project.Name),
				ProjectDescription: project.Description,
				SpaceID:            project.SpaceID,
				SpaceName:          project.SpaceName,
				BusinessID:         project.BusinessID,
				BusinessName:       project.BusinessName,
				LeadBusinessID:     project.LeadBusinessID,
			}, nil
		}
		if err != repo.ErrProjectNotFound && err != repo.ErrProjectRepositoryNotConfigured {
			return lifecycleRequirementProjectContext{}, err
		}
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.ProjectsModel == nil {
		return lifecycleRequirementProjectContext{}, nil
	}
	project, err := l.svcCtx.ProjectsModel.FindOne(l.ctx, projectID)
	if err != nil {
		if err == model.ErrNotFound {
			return lifecycleRequirementProjectContext{}, nil
		}
		return lifecycleRequirementProjectContext{}, err
	}
	// ProjectsModel 没有 space_id / business_id / lead_business_id 字段，用 GORM 直查 projects 表补全
	spaceID := ""
	businessID := ""
	leadBusinessID := ""
	if l.svcCtx.DefaultDB != nil {
		var row struct {
			SpaceID        string `gorm:"column:space_id"`
			BusinessID     string `gorm:"column:business_id"`
			LeadBusinessID string `gorm:"column:lead_business_id"`
		}
		if l.svcCtx.DefaultDB.WithContext(l.ctx).Table("projects").
			Select("space_id, business_id, lead_business_id").
			Where("id = ? AND deleted_at IS NULL", project.Id).
			Scan(&row).Error == nil {
			spaceID = strings.TrimSpace(row.SpaceID)
			businessID = strings.TrimSpace(row.BusinessID)
			leadBusinessID = strings.TrimSpace(row.LeadBusinessID)
		}
	}
	return lifecycleRequirementProjectContext{
		ProjectID:          project.Id,
		ProjectKey:         project.ProjectKey,
		ProjectName:        placeholderAwareProjectName(project.ProjectKey, project.Name),
		ProjectDescription: nullableStringOrEmpty(project.Description),
		SpaceID:            spaceID,
		BusinessID:         businessID,
		LeadBusinessID:     leadBusinessID,
	}, nil
}

// validateRequirementProjectScope 校验 PATCH 中的 spaceId / businessId 与关联项目一致。
//
// businessId 在「与项目 space 一致」前提下允许：
//   - 与项目 business_id 完全一致
//   - 所选业务线为项目绑定业务线的直接子级（项目挂一级、需求选二级）
//   - 项目与所选均为二级且 parent_id 相同（同级业务线切换）
//   - 所选为项目绑定业务线的祖先（沿 parent_id 向上）
//   - 其余情况：所选业务线与项目同属一个 space_id 则放行（如切换到同空间另一条一级根），
//     一级/子级可选性仍由 ValidateBusinessSelectable 约束
func (l *LifecycleAPILogic) validateRequirementProjectScope(spaceID, businessID string, project lifecycleRequirementProjectContext) error {
	spaceID = strings.TrimSpace(spaceID)
	businessID = strings.TrimSpace(businessID)
	pjSpace := strings.TrimSpace(project.SpaceID)
	pjBusiness := strings.TrimSpace(project.BusinessID)
	if spaceID != "" && pjSpace != "" && pjSpace != spaceID {
		return fmt.Errorf("spaceId does not match project")
	}
	if businessID == "" || pjBusiness == "" {
		return nil
	}
	if pjBusiness == businessID {
		return nil
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return fmt.Errorf("businessId does not match project")
	}
	row, err := l.svcCtx.BusinessRepo.Get(l.ctx, businessID)
	if err != nil {
		return mapBusinessRepoLogicError(err)
	}
	if pjSpace != "" && strings.TrimSpace(row.SpaceID) != "" && row.SpaceID != pjSpace {
		return fmt.Errorf("businessId does not match project")
	}
	reqParent := strings.TrimSpace(row.ParentID)
	if reqParent == pjBusiness {
		return nil
	}
	pjRow, err := l.svcCtx.BusinessRepo.Get(l.ctx, pjBusiness)
	if err != nil {
		return mapBusinessRepoLogicError(err)
	}
	pjParent := strings.TrimSpace(pjRow.ParentID)
	if pjParent != "" && reqParent != "" && pjParent == reqParent {
		return nil
	}
	for walk := pjParent; walk != ""; {
		if walk == businessID {
			return nil
		}
		pRow, err := l.svcCtx.BusinessRepo.Get(l.ctx, walk)
		if err != nil {
			return mapBusinessRepoLogicError(err)
		}
		walk = strings.TrimSpace(pRow.ParentID)
	}
	if pjSpace != "" && strings.TrimSpace(row.SpaceID) == pjSpace {
		return nil
	}
	return fmt.Errorf("businessId does not match project")
}

// placeholderAwareProjectName 占位项目的展示名一律为空（T37）。
func placeholderAwareProjectName(projectKey, name string) string {
	if isPlaceholderProjectKey(projectKey) {
		return ""
	}
	return name
}

// placeholderAwareBusinessName 占位项目下的业务线展示名一律为空（T37）。
// 判定用项目的 key：占位项目与占位业务线由脚本成对创建并绑定，项目是占位的业务线必然也是。
func placeholderAwareBusinessName(projectKey, name string) string {
	if isPlaceholderProjectKey(projectKey) {
		return ""
	}
	return name
}

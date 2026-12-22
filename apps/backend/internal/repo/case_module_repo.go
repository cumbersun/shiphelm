package repo

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

// 用例模块树（技术方案 §4.0-6/§5.1）：按（空间×业务线×目录类型）建树，层级上限 5 级（2026-10-21 决议），
// 邻接表 + 应用层环检测；系统「未分类」模块不可删除（可改名，按 is_system 而非名字识别）。

const CaseModuleMaxDepth = 5

var (
	ErrCaseModuleNotFound      = errors.New("case module not found")
	ErrCaseModuleNameExists    = errors.New("case module name exists under the same parent")
	ErrCaseModuleDepthExceeded = errors.New("case module depth exceeds limit")
	ErrCaseModuleCycle         = errors.New("case module move would create a cycle")
	ErrCaseModuleSystem        = errors.New("system module cannot be deleted")
)

// CaseModuleConflicts 删除前置检查结果（§7 delete-check）。
type CaseModuleConflicts struct {
	ChildrenCount int64 `json:"children_count"`
	CaseSetCount  int64 `json:"case_set_count"`
}

// CaseModuleRepository 模块树仓储。
type CaseModuleRepository interface {
	List(ctx context.Context, spaceID, catalogType string) ([]CaseModuleRow, error)
	Get(ctx context.Context, id string) (*CaseModuleRow, error)
	Create(ctx context.Context, row *CaseModuleRow) error
	Rename(ctx context.Context, id, name, operator string, baseVersion int64) error
	Move(ctx context.Context, id string, newParent *string, operator string, baseVersion int64) error
	SoftDelete(ctx context.Context, id, operator string) error
	DeleteCheck(ctx context.Context, id string) (*CaseModuleConflicts, error)
	// EnsureSystemDefault 返回（空间×业务线×目录类型）的「未分类」系统模块，不存在则创建（§4.0-6）。
	EnsureSystemDefault(ctx context.Context, spaceID, businessID, catalogType, operator string) (*CaseModuleRow, error)
	Depth(ctx context.Context, id string) (int, error)
	// NearestLivingAncestor 从 moduleID（可能已软删）沿 parent_id 上溯，返回首个未删祖先 id；
	// 全链皆删或不存在时返回 ""（TC_M04_005 恢复落最近存活上级）。
	NearestLivingAncestor(ctx context.Context, moduleID string) (string, error)
	// SubtreeIDs 返回以 rootID 为根的整棵子树模块 id（含自身，仅未删），供「点父模块含子集合」聚合（TC_M01_031）。
	SubtreeIDs(ctx context.Context, rootID string) ([]string, error)
}

type caseModuleRepo struct{ db *gorm.DB }

// NewCaseModuleRepository 构造模块树仓储。
func NewCaseModuleRepository(db *gorm.DB) CaseModuleRepository { return &caseModuleRepo{db: db} }

func (r *caseModuleRepo) List(ctx context.Context, spaceID, catalogType string) ([]CaseModuleRow, error) {
	var rows []CaseModuleRow
	q := ScopeAuthorizedBusiness(ctx, r.db.WithContext(ctx)).
		Where("space_id = ? and catalog_type = ? and deleted_at is null", spaceID, catalogType).
		Order("sort_key, created_at")
	if err := q.Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

func (r *caseModuleRepo) Get(ctx context.Context, id string) (*CaseModuleRow, error) {
	var row CaseModuleRow
	err := r.db.WithContext(ctx).Where("id = ? and deleted_at is null", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCaseModuleNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *caseModuleRepo) Create(ctx context.Context, row *CaseModuleRow) error {
	if row.ParentID != nil {
		depth, err := r.Depth(ctx, *row.ParentID)
		if err != nil {
			return err
		}
		if depth+1 > CaseModuleMaxDepth {
			return ErrCaseModuleDepthExceeded
		}
	}
	err := r.db.WithContext(ctx).Create(row).Error
	if isUniqueViolation(err) {
		return ErrCaseModuleNameExists
	}
	return err
}

func (r *caseModuleRepo) Rename(ctx context.Context, id, name, operator string, baseVersion int64) error {
	if _, err := r.Get(ctx, id); err != nil {
		return err
	}
	res := r.db.WithContext(ctx).Model(&CaseModuleRow{}).
		Where("id = ? and version = ? and deleted_at is null", id, baseVersion).
		Updates(map[string]any{"name": name, "updated_by": NilIfEmpty(operator), "updated_at": time.Now(), "version": gorm.Expr("version + 1")})
	if isUniqueViolation(res.Error) {
		return ErrCaseModuleNameExists
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *caseModuleRepo) Move(ctx context.Context, id string, newParent *string, operator string, baseVersion int64) error {
	if newParent != nil {
		// 环检测：沿新父链上溯，不得遇到自身。
		cur := newParent
		for cur != nil {
			if *cur == id {
				return ErrCaseModuleCycle
			}
			p, err := r.Get(ctx, *cur)
			if err != nil {
				return err
			}
			cur = p.ParentID
		}
		depth, err := r.Depth(ctx, *newParent)
		if err != nil {
			return err
		}
		subDepth, err := r.subtreeDepth(ctx, id)
		if err != nil {
			return err
		}
		if depth+subDepth > CaseModuleMaxDepth {
			return ErrCaseModuleDepthExceeded
		}
	}
	res := r.db.WithContext(ctx).Model(&CaseModuleRow{}).
		Where("id = ? and version = ? and deleted_at is null", id, baseVersion).
		Updates(map[string]any{"parent_id": newParent, "updated_by": NilIfEmpty(operator), "updated_at": time.Now(), "version": gorm.Expr("version + 1")})
	if isUniqueViolation(res.Error) {
		return ErrCaseModuleNameExists
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *caseModuleRepo) SoftDelete(ctx context.Context, id, operator string) error {
	row, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	if row.IsSystem {
		return ErrCaseModuleSystem
	}
	now := time.Now()
	return r.db.WithContext(ctx).Model(&CaseModuleRow{}).
		Where("id = ? and deleted_at is null", id).
		Updates(map[string]any{"deleted_at": now, "updated_by": NilIfEmpty(operator), "updated_at": now}).Error
}

func (r *caseModuleRepo) DeleteCheck(ctx context.Context, id string) (*CaseModuleConflicts, error) {
	out := &CaseModuleConflicts{}
	if err := r.db.WithContext(ctx).Model(&CaseModuleRow{}).
		Where("parent_id = ? and deleted_at is null", id).Count(&out.ChildrenCount).Error; err != nil {
		return nil, err
	}
	if err := r.db.WithContext(ctx).Model(&CaseSetRow{}).
		Where("module_id = ? and deleted_at is null", id).Count(&out.CaseSetCount).Error; err != nil {
		return nil, err
	}
	return out, nil
}

const caseModuleSystemName = "未分类"

func (r *caseModuleRepo) EnsureSystemDefault(ctx context.Context, spaceID, businessID, catalogType, operator string) (*CaseModuleRow, error) {
	var row CaseModuleRow
	err := r.db.WithContext(ctx).
		Where("space_id = ? and business_id = ? and catalog_type = ? and is_system = true and deleted_at is null",
			spaceID, businessID, catalogType).
		First(&row).Error
	if err == nil {
		return &row, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	row = CaseModuleRow{
		SpaceID: spaceID, BusinessID: businessID, CatalogType: catalogType,
		Name: caseModuleSystemName, IsSystem: true, Version: 1,
		CreatedBy: NilIfEmpty(operator), UpdatedBy: NilIfEmpty(operator),
	}
	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		if isUniqueViolation(err) { // 并发创建：回读既有行
			if err2 := r.db.WithContext(ctx).
				Where("space_id = ? and business_id = ? and catalog_type = ? and is_system = true and deleted_at is null",
					spaceID, businessID, catalogType).First(&row).Error; err2 == nil {
				return &row, nil
			}
		}
		return nil, err
	}
	return &row, nil
}

func (r *caseModuleRepo) Depth(ctx context.Context, id string) (int, error) {
	depth := 0
	cur := &id
	for cur != nil {
		depth++
		if depth > CaseModuleMaxDepth+1 { // 防御：数据异常成环时不死循环
			return depth, ErrCaseModuleCycle
		}
		row, err := r.Get(ctx, *cur)
		if err != nil {
			return 0, err
		}
		cur = row.ParentID
	}
	return depth, nil
}

// subtreeDepth 返回以 id 为根的子树高度（含自身）。
func (r *caseModuleRepo) subtreeDepth(ctx context.Context, id string) (int, error) {
	var children []CaseModuleRow
	if err := r.db.WithContext(ctx).Where("parent_id = ? and deleted_at is null", id).Find(&children).Error; err != nil {
		return 0, err
	}
	max := 0
	for _, c := range children {
		d, err := r.subtreeDepth(ctx, c.ID)
		if err != nil {
			return 0, err
		}
		if d > max {
			max = d
		}
	}
	return max + 1, nil
}

func (r *caseModuleRepo) NearestLivingAncestor(ctx context.Context, moduleID string) (string, error) {
	cur := moduleID
	for i := 0; cur != "" && i <= CaseModuleMaxDepth+1; i++ {
		var row CaseModuleRow
		// 含软删读取，以便顺着已删模块的 parent 继续上溯。
		if err := r.db.WithContext(ctx).Where("id = ?", cur).First(&row).Error; err != nil {
			return "", nil // 链断（父已物理清理）→ 无存活祖先
		}
		if row.DeletedAt == nil {
			return row.ID, nil
		}
		if row.ParentID == nil {
			return "", nil
		}
		cur = *row.ParentID
	}
	return "", nil
}

func (r *caseModuleRepo) SubtreeIDs(ctx context.Context, rootID string) ([]string, error) {
	out := []string{rootID}
	frontier := []string{rootID}
	for depth := 0; len(frontier) > 0 && depth <= CaseModuleMaxDepth+1; depth++ {
		var children []CaseModuleRow
		if err := r.db.WithContext(ctx).
			Where("parent_id in ? and deleted_at is null", frontier).Find(&children).Error; err != nil {
			return nil, err
		}
		frontier = frontier[:0]
		for _, c := range children {
			out = append(out, c.ID)
			frontier = append(frontier, c.ID)
		}
	}
	return out, nil
}

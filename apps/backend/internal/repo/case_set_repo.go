package repo

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"
)

// 用例集仓储（技术方案 §5.3/§4.1）：
// blocking 互斥用条件更新原子抢占；move 校验目标模块业务线一致；同名 409 由唯一键承载。

var (
	ErrCaseSetNotFound         = errors.New("case set not found")
	ErrCaseSetNameExists       = errors.New("case set name exists in target module")
	ErrCaseSetBlocked          = errors.New("case set is blocked by an exclusive operation")
	ErrCaseSetModuleMismatch   = errors.New("target module belongs to a different business line")
	ErrCaseSetVersionConflict  = errors.New("case set version conflict")
	ErrCaseSetNotDeleted       = errors.New("case set is not in recycle bin")
	ErrCaseSetBlockingConflict = errors.New("another exclusive operation is in progress")
)

// CaseSetFilter 列表过滤。
type CaseSetFilter struct {
	SpaceID       string
	BusinessID    string
	CatalogType   string
	ModuleID      string
	ModuleIDs     []string // 非空时按集合（含子树）过滤，优先于 ModuleID（TC_M01_031）
	RequirementID string
	Keyword       string
	Status        string
	Page          int
	PageSize      int
}

// CaseSetRepository 用例集仓储。
type CaseSetRepository interface {
	List(ctx context.Context, f CaseSetFilter) ([]CaseSetRow, int64, error)
	Get(ctx context.Context, id string) (*CaseSetRow, error)
	GetIncludingDeleted(ctx context.Context, id string) (*CaseSetRow, error)
	Create(ctx context.Context, row *CaseSetRow) error
	UpdateMeta(ctx context.Context, id string, fields map[string]any, baseVersion int64) error
	Move(ctx context.Context, id, targetModuleID, operator string, baseVersion int64) error
	SetStatus(ctx context.Context, id, status, operator string) error
	SoftDelete(ctx context.Context, id, operator string) error
	Restore(ctx context.Context, id, operator string) error
	RestoreToModule(ctx context.Context, id, operator, targetModuleID string) error
	ListRecycle(ctx context.Context, spaceID string, limit int) ([]CaseSetRow, error)
	// AcquireBlocking 原子抢占集合级互斥（§5.3）：blocking_op 为空时置位，否则返回 ErrCaseSetBlockingConflict。
	AcquireBlocking(ctx context.Context, id, op, taskID string) error
	ReleaseBlocking(ctx context.Context, id, taskID string) error
	// ReclaimExpiredBlocking 对账回收超期阻塞（#91），返回回收的集合 id。
	ReclaimExpiredBlocking(ctx context.Context, op string, olderThan time.Duration) ([]string, error)
}

type caseSetRepo struct {
	db      *gorm.DB
	modules CaseModuleRepository
}

// NewCaseSetRepository 构造用例集仓储。
func NewCaseSetRepository(db *gorm.DB) CaseSetRepository {
	return &caseSetRepo{db: db, modules: NewCaseModuleRepository(db)}
}

func (r *caseSetRepo) List(ctx context.Context, f CaseSetFilter) ([]CaseSetRow, int64, error) {
	q := ScopeAuthorizedBusiness(ctx, r.db.WithContext(ctx).Model(&CaseSetRow{})).
		Where("deleted_at is null")
	if f.SpaceID != "" {
		q = q.Where("space_id = ?", f.SpaceID)
	}
	if f.BusinessID != "" {
		q = q.Where("business_id = ?", f.BusinessID)
	}
	if f.CatalogType != "" {
		q = q.Where("catalog_type = ?", f.CatalogType)
	}
	if len(f.ModuleIDs) > 0 {
		q = q.Where("module_id in ?", f.ModuleIDs)
	} else if f.ModuleID != "" {
		q = q.Where("module_id = ?", f.ModuleID)
	}
	if f.RequirementID != "" {
		q = q.Where("requirement_id = ?", f.RequirementID)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Keyword != "" {
		// 转义 LIKE 元字符，否则用户输入的 % / _ 会被当通配符（TC_M01_033）。
		q = q.Where("name ilike ? escape '\\'", "%"+escapeLike(f.Keyword)+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if f.PageSize <= 0 {
		f.PageSize = 20
	}
	if f.Page <= 0 {
		f.Page = 1
	}
	var rows []CaseSetRow
	if err := q.Order("updated_at desc").
		Offset((f.Page - 1) * f.PageSize).Limit(f.PageSize).
		Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (r *caseSetRepo) Get(ctx context.Context, id string) (*CaseSetRow, error) {
	var row CaseSetRow
	err := r.db.WithContext(ctx).Where("id = ? and deleted_at is null", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCaseSetNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *caseSetRepo) GetIncludingDeleted(ctx context.Context, id string) (*CaseSetRow, error) {
	var row CaseSetRow
	err := r.db.WithContext(ctx).Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrCaseSetNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (r *caseSetRepo) Create(ctx context.Context, row *CaseSetRow) error {
	err := r.db.WithContext(ctx).Create(row).Error
	if isUniqueViolation(err) {
		return ErrCaseSetNameExists
	}
	return err
}

func (r *caseSetRepo) UpdateMeta(ctx context.Context, id string, fields map[string]any, baseVersion int64) error {
	fields["updated_at"] = time.Now()
	fields["version"] = gorm.Expr("version + 1")
	res := r.db.WithContext(ctx).Model(&CaseSetRow{}).
		Where("id = ? and version = ? and deleted_at is null", id, baseVersion).
		Updates(fields)
	if isUniqueViolation(res.Error) {
		return ErrCaseSetNameExists
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrCaseSetVersionConflict
	}
	return nil
}

func (r *caseSetRepo) Move(ctx context.Context, id, targetModuleID, operator string, baseVersion int64) error {
	set, err := r.Get(ctx, id)
	if err != nil {
		return err
	}
	mod, err := r.modules.Get(ctx, targetModuleID)
	if err != nil {
		return err
	}
	// /move 校验目标模块业务线 == 集合业务线，不等拒绝并提示走迁移归属（#67）。
	if mod.SpaceID != set.SpaceID || mod.BusinessID != set.BusinessID || mod.CatalogType != set.CatalogType {
		return ErrCaseSetModuleMismatch
	}
	return r.UpdateMeta(ctx, id, map[string]any{"module_id": targetModuleID, "updated_by": operator}, baseVersion)
}

func (r *caseSetRepo) SetStatus(ctx context.Context, id, status, operator string) error {
	return r.db.WithContext(ctx).Model(&CaseSetRow{}).
		Where("id = ? and deleted_at is null", id).
		Updates(map[string]any{"status": status, "updated_by": NilIfEmpty(operator), "updated_at": time.Now()}).Error
}

func (r *caseSetRepo) SoftDelete(ctx context.Context, id, operator string) error {
	now := time.Now()
	return r.db.WithContext(ctx).Model(&CaseSetRow{}).
		Where("id = ? and deleted_at is null", id).
		Updates(map[string]any{"deleted_at": now, "updated_by": NilIfEmpty(operator), "updated_at": now}).Error
}

func (r *caseSetRepo) Restore(ctx context.Context, id, operator string) error {
	return r.RestoreToModule(ctx, id, operator, "")
}

// RestoreToModule 从回收站恢复；targetModuleID 非空时同时重挂到该模块
// （原模块已删时落「未分类」，TC_M04_005）。软删态下 UpdateMeta 的 deleted_at 守卫
// 会拦截改模块，故在同一条恢复语句里完成。
func (r *caseSetRepo) RestoreToModule(ctx context.Context, id, operator, targetModuleID string) error {
	fields := map[string]any{"deleted_at": nil, "updated_by": NilIfEmpty(operator), "updated_at": time.Now()}
	if targetModuleID != "" {
		fields["module_id"] = targetModuleID
	}
	res := r.db.WithContext(ctx).Model(&CaseSetRow{}).
		Where("id = ? and deleted_at is not null", id).
		Updates(fields)
	if isUniqueViolation(res.Error) {
		return ErrCaseSetNameExists
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrCaseSetNotDeleted
	}
	return nil
}

func (r *caseSetRepo) ListRecycle(ctx context.Context, spaceID string, limit int) ([]CaseSetRow, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows []CaseSetRow
	q := ScopeAuthorizedBusiness(ctx, r.db.WithContext(ctx)).
		Where("deleted_at is not null and deleted_at > ?", time.Now().AddDate(0, 0, -90))
	// space_id 可选：空串不加该条件（否则 '' 塞进 uuid 列 500，TC 回收站不带空间）；
	// 可见范围仍由业务线 scope 收敛。
	if spaceID != "" {
		q = q.Where("space_id = ?", spaceID)
	}
	err := q.Order("deleted_at desc").Limit(limit).Find(&rows).Error
	return rows, err
}

func (r *caseSetRepo) AcquireBlocking(ctx context.Context, id, op, taskID string) error {
	res := r.db.WithContext(ctx).Model(&CaseSetRow{}).
		Where("id = ? and blocking_op is null and deleted_at is null", id).
		Updates(map[string]any{"blocking_op": op, "blocking_since": time.Now(), "blocking_task_id": taskID})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		if _, err := r.Get(ctx, id); err != nil {
			return err
		}
		return ErrCaseSetBlockingConflict
	}
	return nil
}

func (r *caseSetRepo) ReleaseBlocking(ctx context.Context, id, taskID string) error {
	return r.db.WithContext(ctx).Model(&CaseSetRow{}).
		Where("id = ? and blocking_task_id = ?", id, taskID).
		Updates(map[string]any{"blocking_op": nil, "blocking_since": nil, "blocking_task_id": nil}).Error
}

func (r *caseSetRepo) ReclaimExpiredBlocking(ctx context.Context, op string, olderThan time.Duration) ([]string, error) {
	var rows []CaseSetRow
	cutoff := time.Now().Add(-olderThan)
	if err := r.db.WithContext(ctx).
		Where("blocking_op = ? and blocking_since < ?", op, cutoff).Find(&rows).Error; err != nil {
		return nil, err
	}
	var ids []string
	for _, row := range rows {
		res := r.db.WithContext(ctx).Model(&CaseSetRow{}).
			Where("id = ? and blocking_op = ? and blocking_since < ?", row.ID, op, cutoff).
			Updates(map[string]any{"blocking_op": nil, "blocking_since": nil, "blocking_task_id": nil})
		if res.Error == nil && res.RowsAffected > 0 {
			ids = append(ids, row.ID)
		}
	}
	return ids, nil
}

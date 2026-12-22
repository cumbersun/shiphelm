package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

var (
	ErrBusinessNotFound                = errors.New("business not found")
	ErrBusinessAlreadyExists           = errors.New("business already exists")
	ErrBusinessRepositoryNotConfigured = errors.New("business repository is not configured")
	ErrParentBusinessNotFound          = errors.New("parent business not found")
	ErrNestedSubBusinessNotAllowed     = errors.New("nested sub-business not allowed")
	ErrBusinessHasActiveChildren       = errors.New("business has active children")
	ErrBusinessHasChildren             = errors.New("business has children")
	ErrBusinessHasModules              = errors.New("business has modules")
	ErrBusinessInUse                   = errors.New("business is in use")
)

type BusinessRepository interface {
	List(ctx context.Context, filter BusinessListFilter) ([]BusinessRecord, int64, error)
	Create(ctx context.Context, input CreateBusinessInput) (BusinessRecord, error)
	Get(ctx context.Context, id string) (BusinessRecord, error)
	Update(ctx context.Context, input UpdateBusinessInput) (BusinessRecord, error)
	Delete(ctx context.Context, id, updatedBy string) error

	// ListChildrenByParentIDs 批量按父级 ID 查询子业务线，
	// 用于列表/详情接口一次性补 children，避免 N+1 查询。
	// status 为空表示不限制，传 "ACTIVE" 仅返回启用的子级。
	ListChildrenByParentIDs(ctx context.Context, parentIDs []string, status string) ([]BusinessRecord, error)

	// CountActiveChildren 统计指定父级下 ACTIVE 状态的子业务线数量，
	// 用于删除一级前的存在性校验和 hasChildren 推导。
	CountActiveChildren(ctx context.Context, parentID string) (int64, error)
}

type BusinessDeleteConflictCounts struct {
	ChildrenCount int64 `json:"childrenCount"`
	ModulesCount  int64 `json:"modulesCount"`
}

type BusinessDeleteConflictChecker interface {
	GetDeleteConflictCounts(ctx context.Context, id string) (BusinessDeleteConflictCounts, error)
}

// BusinessListFilter 业务线列表过滤条件。
//
// ParentID 三态语义：
//   - nil   : 不限制层级（兼容旧调用方，返回一二级混合）
//   - *""   : parent_id IS NULL，只返回一级业务线
//   - *"id" : parent_id = id，返回该父级下的子业务线
type BusinessListFilter struct {
	SpaceID      string
	SpaceIDs     []string
	Status       string
	Keyword      string
	ResolveQuery string
	ParentID     *string
	BusinessIDs  []string
	Offset       int
	Limit        int
}

type CreateBusinessInput struct {
	SpaceID       string
	ParentID      string // 非空表示创建二级业务线
	Name          string
	Description   string
	Status        string
	IterationMode string
	CreatedBy     string
	UpdatedBy     string
}

type UpdateBusinessInput struct {
	ID            string
	SpaceID       string
	Name          string
	Description   string
	Status        string
	IterationMode string
	UpdatedBy     string
}

type BusinessRecord struct {
	ID            string
	SpaceID       string
	SpaceName     string
	ParentID      string
	Name          string
	Description   string
	Status        string
	IterationMode string
	CreatedBy     string
	UpdatedBy     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type sqlBusinessRepository struct {
	db                 *gorm.DB
	businessTable      string
	spaceBusinessTable string
	spacesTable        string
}

func NewBusinessRepository(db *gorm.DB) BusinessRepository {
	if db == nil {
		return nil
	}
	table := resolveBusinessTable(db)
	if table == "" {
		return nil
	}
	return &sqlBusinessRepository{
		db:                 db,
		businessTable:      table,
		spaceBusinessTable: "space_business",
		spacesTable:        "spaces",
	}
}

func resolveBusinessTable(db *gorm.DB) string {
	if db == nil {
		return ""
	}
	return "business"
}

func (r *sqlBusinessRepository) List(ctx context.Context, filter BusinessListFilter) ([]BusinessRecord, int64, error) {
	if r == nil || r.db == nil || strings.TrimSpace(r.businessTable) == "" {
		return nil, 0, ErrBusinessRepositoryNotConfigured
	}
	spaceID := strings.TrimSpace(filter.SpaceID)
	spaceIDs := uniqueTrimmedBusinessIDs(filter.SpaceIDs)
	if spaceID == "" && filter.SpaceIDs == nil {
		return nil, 0, ErrBusinessRepositoryNotConfigured
	}
	if spaceID == "" && len(spaceIDs) == 0 {
		return []BusinessRecord{}, 0, nil
	}

	base := r.baseJoinedQuery(ctx)
	if spaceID != "" {
		base = base.Where("sb.space_id = ?", spaceID)
	} else {
		base = base.Where("sb.space_id IN ?", spaceIDs)
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		base = base.Where("b.status = ?", status)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		base = base.Where("b.name ILIKE ?", "%"+keyword+"%")
	}
	resolveQuery := strings.TrimSpace(filter.ResolveQuery)
	if resolveQuery != "" {
		pattern := "%" + escapeBusinessILIKE(resolveQuery) + "%"
		base = base.Where(`(
			b.id::text ILIKE ? ESCAPE '~'
			OR b.name ILIKE ? ESCAPE '~'
			OR b.status ILIKE ? ESCAPE '~'
		)`, pattern, pattern, pattern)
	}

	// parent_id 过滤：nil=不限制；指针指向空串=只查一级；其他值=查该父级下的子级
	if filter.ParentID != nil {
		if strings.TrimSpace(*filter.ParentID) == "" {
			base = base.Where("b.parent_id IS NULL")
		} else {
			base = base.Where("b.parent_id = ?", strings.TrimSpace(*filter.ParentID))
		}
	}

	// 按业务线 ID 列表过滤（用于权限控制）
	if len(filter.BusinessIDs) > 0 {
		base = base.Where("b.id = ANY(?)", pq.Array(filter.BusinessIDs))
	}

	var total int64
	if err := base.Distinct("b.id").Count(&total).Error; err != nil {
		return nil, 0, err
	}

	rows := make([]businessJoinedRow, 0)
	query := base.Distinct().Select(r.businessSelectFields())
	if resolveQuery != "" {
		query = query.Select(r.businessSelectFields()+`, CASE
				WHEN lower(b.id::text) = lower(?) THEN 3
				WHEN lower(b.name) = lower(?) THEN 2
				ELSE 1
			END AS resolve_rank`, resolveQuery, resolveQuery).
			Order("resolve_rank DESC")
	}
	query = query.Order("b.created_at DESC, b.id DESC")
	if filter.Limit > 0 {
		query = query.Offset(filter.Offset).Limit(filter.Limit)
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, 0, err
	}

	list := make([]BusinessRecord, 0, len(rows))
	for _, row := range rows {
		list = append(list, row.toRecord())
	}
	return list, total, nil
}

func uniqueTrimmedBusinessIDs(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func escapeBusinessILIKE(value string) string {
	value = strings.ReplaceAll(value, "~", "~~")
	value = strings.ReplaceAll(value, "%", "~%")
	return strings.ReplaceAll(value, "_", "~_")
}

func (r *sqlBusinessRepository) Create(ctx context.Context, input CreateBusinessInput) (BusinessRecord, error) {
	if r == nil || r.db == nil || strings.TrimSpace(r.businessTable) == "" {
		return BusinessRecord{}, ErrBusinessRepositoryNotConfigured
	}

	now := time.Now().UTC()
	parentID := strings.TrimSpace(input.ParentID)
	spaceID := strings.TrimSpace(input.SpaceID)

	row := businessRow{
		ID:            uuid.NewString(),
		ParentID:      businessNullString(parentID),
		Name:          strings.TrimSpace(input.Name),
		Description:   strings.TrimSpace(input.Description),
		Status:        strings.TrimSpace(input.Status),
		IterationMode: strings.TrimSpace(input.IterationMode),
		CreatedBy:     businessNullString(strings.TrimSpace(input.CreatedBy)),
		UpdatedBy:     businessNullString(strings.TrimSpace(input.UpdatedBy)),
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 如果是创建二级业务线，先校验父级并继承父级 space_id
		if parentID != "" {
			parent, err := r.getRowInTx(ctx, tx, parentID)
			if err != nil {
				if errors.Is(err, ErrBusinessNotFound) {
					return ErrParentBusinessNotFound
				}
				return err
			}
			// 父级必须是一级业务线（parent_id 必须为 NULL）
			if parent.ParentID.Valid && strings.TrimSpace(parent.ParentID.String) != "" {
				return ErrNestedSubBusinessNotAllowed
			}
			// 继承父级 space_id（通过 space_business 反查）
			parentSpaceID, err := r.findSpaceIDByBusinessID(ctx, tx, parentID)
			if err != nil {
				return err
			}
			if spaceID == "" {
				spaceID = parentSpaceID
			} else if spaceID != parentSpaceID {
				// 显式传入的 spaceId 必须与父级一致
				return errors.New("spaceId must match parent's spaceId")
			}
		}

		if spaceID == "" {
			return ErrBusinessRepositoryNotConfigured
		}
		if _, err := r.findSpace(ctx, tx, spaceID); err != nil {
			return err
		}
		if err := tx.Table(r.businessTable).Create(&row).Error; err != nil {
			return normalizeBusinessRepoError(err)
		}
		// space_business 关系：一二级平等写入，便于复用现有 JOIN 查询和权限链路
		rel := businessSpaceRelationRow{
			ID:           uuid.NewString(),
			SpaceID:      spaceID,
			BusinessID:   row.ID,
			ConfiguredBy: businessNullString(strings.TrimSpace(input.CreatedBy)),
			ConfiguredAt: now,
			CreatedAt:    now,
			UpdatedAt:    now,
			CreatedBy:    businessNullString(strings.TrimSpace(input.CreatedBy)),
			UpdatedBy:    businessNullString(strings.TrimSpace(input.UpdatedBy)),
			Extra:        json.RawMessage(`{}`),
		}
		if err := tx.Table(r.spaceBusinessTable).Create(&rel).Error; err != nil {
			return normalizeBusinessRepoError(err)
		}
		return nil
	})
	if err != nil {
		return BusinessRecord{}, mapBusinessInfraError(err)
	}
	return r.Get(ctx, row.ID)
}

func (r *sqlBusinessRepository) Get(ctx context.Context, id string) (BusinessRecord, error) {
	if r == nil || r.db == nil || strings.TrimSpace(r.businessTable) == "" {
		return BusinessRecord{}, ErrBusinessRepositoryNotConfigured
	}

	var row businessJoinedRow
	err := r.baseJoinedQuery(ctx).
		Select(r.businessSelectFields()).
		Where("b.id = ?", strings.TrimSpace(id)).
		Take(&row).Error
	if err != nil {
		return BusinessRecord{}, normalizeBusinessRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlBusinessRepository) Update(ctx context.Context, input UpdateBusinessInput) (BusinessRecord, error) {
	if r == nil || r.db == nil || strings.TrimSpace(r.businessTable) == "" {
		return BusinessRecord{}, ErrBusinessRepositoryNotConfigured
	}

	now := time.Now().UTC()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if _, err := r.findSpace(ctx, tx, strings.TrimSpace(input.SpaceID)); err != nil {
			return err
		}
		updates := map[string]any{
			"name":           strings.TrimSpace(input.Name),
			"description":    strings.TrimSpace(input.Description),
			"status":         strings.TrimSpace(input.Status),
			"iteration_mode": strings.TrimSpace(input.IterationMode),
			"updated_by":     businessNullString(strings.TrimSpace(input.UpdatedBy)),
			"updated_at":     now,
		}
		result := tx.Table(r.businessTable).Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).Updates(updates)
		if result.Error != nil {
			return normalizeBusinessRepoError(result.Error)
		}
		if result.RowsAffected == 0 {
			return ErrBusinessNotFound
		}

		if err := tx.Table(r.spaceBusinessTable).
			Where("business_id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).
			Updates(map[string]any{
				"deleted_at": now,
				"updated_at": now,
				"updated_by": businessNullString(strings.TrimSpace(input.UpdatedBy)),
			}).Error; err != nil {
			return err
		}

		rel := businessSpaceRelationRow{
			ID:           uuid.NewString(),
			SpaceID:      strings.TrimSpace(input.SpaceID),
			BusinessID:   strings.TrimSpace(input.ID),
			ConfiguredBy: businessNullString(strings.TrimSpace(input.UpdatedBy)),
			ConfiguredAt: now,
			CreatedAt:    now,
			UpdatedAt:    now,
			CreatedBy:    businessNullString(strings.TrimSpace(input.UpdatedBy)),
			UpdatedBy:    businessNullString(strings.TrimSpace(input.UpdatedBy)),
			Extra:        json.RawMessage(`{}`),
		}
		if err := tx.Table(r.spaceBusinessTable).Create(&rel).Error; err != nil {
			return normalizeBusinessRepoError(err)
		}
		return nil
	})
	if err != nil {
		return BusinessRecord{}, mapBusinessInfraError(err)
	}
	return r.Get(ctx, input.ID)
}

func (r *sqlBusinessRepository) Delete(ctx context.Context, id, updatedBy string) error {
	if r == nil || r.db == nil || strings.TrimSpace(r.businessTable) == "" {
		return ErrBusinessRepositoryNotConfigured
	}

	trimmedID := strings.TrimSpace(id)
	now := time.Now().UTC()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 删除前校验：任何未删除的子业务线和模块都阻止删除。
		var children int64
		if err := tx.Table(r.businessTable).
			Where("parent_id = ? AND deleted_at IS NULL", trimmedID).
			Count(&children).Error; err != nil {
			return err
		}
		if children > 0 {
			return ErrBusinessHasChildren
		}
		var modules int64
		if err := tx.Table("business_modules").
			Where("business_id = ? AND deleted_at IS NULL", trimmedID).
			Count(&modules).Error; err != nil {
			return err
		}
		if modules > 0 {
			return ErrBusinessHasModules
		}

		// 仍被项目或需求引用时禁止删除（含一级/二级业务线）
		var projectRefs int64
		if err := tx.Table("projects").
			Where("business_id = ? AND deleted_at IS NULL", trimmedID).
			Count(&projectRefs).Error; err != nil {
			return err
		}
		if projectRefs > 0 {
			return ErrBusinessInUse
		}
		var requirementRefs int64
		if err := tx.Table("requirements").
			Where("business_id = ? AND deleted_at IS NULL", trimmedID).
			Count(&requirementRefs).Error; err != nil {
			return err
		}
		if requirementRefs > 0 {
			return ErrBusinessInUse
		}

		result := tx.Table(r.businessTable).Where("id = ? AND deleted_at IS NULL", trimmedID).Updates(map[string]any{
			"deleted_at": now,
			"updated_at": now,
			"updated_by": businessNullString(strings.TrimSpace(updatedBy)),
		})
		if result.Error != nil {
			return normalizeBusinessRepoError(result.Error)
		}
		if result.RowsAffected == 0 {
			return ErrBusinessNotFound
		}
		if err := tx.Table(r.spaceBusinessTable).
			Where("business_id = ? AND deleted_at IS NULL", trimmedID).
			Updates(map[string]any{
				"deleted_at": now,
				"updated_at": now,
				"updated_by": businessNullString(strings.TrimSpace(updatedBy)),
			}).Error; err != nil {
			return err
		}
		return nil
	})
	return mapBusinessInfraError(err)
}

func (r *sqlBusinessRepository) GetDeleteConflictCounts(ctx context.Context, id string) (BusinessDeleteConflictCounts, error) {
	if r == nil || r.db == nil || strings.TrimSpace(r.businessTable) == "" {
		return BusinessDeleteConflictCounts{}, ErrBusinessRepositoryNotConfigured
	}
	trimmedID := strings.TrimSpace(id)
	var counts BusinessDeleteConflictCounts
	if err := r.db.WithContext(ctx).Table(r.businessTable).
		Where("parent_id = ? AND deleted_at IS NULL", trimmedID).
		Count(&counts.ChildrenCount).Error; err != nil {
		return BusinessDeleteConflictCounts{}, mapBusinessInfraError(err)
	}
	if err := r.db.WithContext(ctx).Table("business_modules").
		Where("business_id = ? AND deleted_at IS NULL", trimmedID).
		Count(&counts.ModulesCount).Error; err != nil {
		return BusinessDeleteConflictCounts{}, mapBusinessInfraError(err)
	}
	return counts, nil
}

type businessRow struct {
	ID            string         `gorm:"column:id"`
	ParentID      sql.NullString `gorm:"column:parent_id"`
	Name          string         `gorm:"column:name"`
	Description   string         `gorm:"column:description"`
	Status        string         `gorm:"column:status"`
	IterationMode string         `gorm:"column:iteration_mode"`
	CreatedBy     sql.NullString `gorm:"column:created_by"`
	UpdatedBy     sql.NullString `gorm:"column:updated_by"`
	CreatedAt     time.Time      `gorm:"column:created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
	DeletedAt     sql.NullTime   `gorm:"column:deleted_at"`
}

func (businessRow) TableName() string {
	return "business"
}

func (r businessRow) toRecord() BusinessRecord {
	return BusinessRecord{
		ID:            strings.TrimSpace(r.ID),
		ParentID:      businessNullableStringValue(r.ParentID),
		Name:          strings.TrimSpace(r.Name),
		Description:   strings.TrimSpace(r.Description),
		Status:        strings.TrimSpace(r.Status),
		IterationMode: normalizeBusinessIterationModeValue(r.IterationMode),
		CreatedBy:     businessNullableStringValue(r.CreatedBy),
		UpdatedBy:     businessNullableStringValue(r.UpdatedBy),
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	}
}

type businessJoinedRow struct {
	ID            string         `gorm:"column:id"`
	SpaceID       string         `gorm:"column:space_id"`
	SpaceName     string         `gorm:"column:space_name"`
	ParentID      sql.NullString `gorm:"column:parent_id"`
	Name          string         `gorm:"column:name"`
	Description   string         `gorm:"column:description"`
	Status        string         `gorm:"column:status"`
	IterationMode string         `gorm:"column:iteration_mode"`
	CreatedBy     sql.NullString `gorm:"column:created_by"`
	UpdatedBy     sql.NullString `gorm:"column:updated_by"`
	CreatedAt     time.Time      `gorm:"column:created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
}

func (r businessJoinedRow) toRecord() BusinessRecord {
	return BusinessRecord{
		ID:            strings.TrimSpace(r.ID),
		SpaceID:       strings.TrimSpace(r.SpaceID),
		SpaceName:     strings.TrimSpace(r.SpaceName),
		ParentID:      businessNullableStringValue(r.ParentID),
		Name:          strings.TrimSpace(r.Name),
		Description:   strings.TrimSpace(r.Description),
		Status:        strings.TrimSpace(r.Status),
		IterationMode: normalizeBusinessIterationModeValue(r.IterationMode),
		CreatedBy:     businessNullableStringValue(r.CreatedBy),
		UpdatedBy:     businessNullableStringValue(r.UpdatedBy),
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	}
}

type businessSpaceRelationRow struct {
	ID           string          `gorm:"column:id"`
	SpaceID      string          `gorm:"column:space_id"`
	BusinessID   string          `gorm:"column:business_id"`
	ConfiguredBy sql.NullString  `gorm:"column:configured_by"`
	ConfiguredAt time.Time       `gorm:"column:configured_at"`
	CreatedAt    time.Time       `gorm:"column:created_at"`
	UpdatedAt    time.Time       `gorm:"column:updated_at"`
	CreatedBy    sql.NullString  `gorm:"column:created_by"`
	UpdatedBy    sql.NullString  `gorm:"column:updated_by"`
	DeletedAt    sql.NullTime    `gorm:"column:deleted_at"`
	Extra        json.RawMessage `gorm:"column:extra"`
}

type spaceLookupRow struct {
	ID   string `gorm:"column:id"`
	Name string `gorm:"column:name"`
}

func (r *sqlBusinessRepository) businessSelectFields() string {
	return "b.id, sb.space_id, s.name AS space_name, b.parent_id, b.name, b.description, b.status, b.iteration_mode, b.created_by, b.updated_by, b.created_at, b.updated_at"
}

func normalizeBusinessIterationModeValue(raw string) string {
	mode := strings.ToLower(strings.TrimSpace(raw))
	switch mode {
	case "week", "biweek", "none":
		return mode
	default:
		return "none"
	}
}

// ListChildrenByParentIDs 批量按父级 ID 查询子业务线（一次性 IN 查询，避免 N+1）。
// status 为空表示不限制；传 "ACTIVE" 仅返回启用的子级。
func (r *sqlBusinessRepository) ListChildrenByParentIDs(ctx context.Context, parentIDs []string, status string) ([]BusinessRecord, error) {
	if r == nil || r.db == nil || strings.TrimSpace(r.businessTable) == "" {
		return nil, ErrBusinessRepositoryNotConfigured
	}
	if len(parentIDs) == 0 {
		return []BusinessRecord{}, nil
	}

	query := r.baseJoinedQuery(ctx).
		Where("b.parent_id = ANY(?)", pq.Array(parentIDs))
	if s := strings.TrimSpace(status); s != "" {
		query = query.Where("b.status = ?", s)
	}

	rows := make([]businessJoinedRow, 0)
	if err := query.Select(r.businessSelectFields()).
		Order("b.created_at DESC, b.id DESC").
		Scan(&rows).Error; err != nil {
		return nil, err
	}

	list := make([]BusinessRecord, 0, len(rows))
	for _, row := range rows {
		list = append(list, row.toRecord())
	}
	return list, nil
}

// CountActiveChildren 统计指定父级下 ACTIVE 状态的子业务线数量。
func (r *sqlBusinessRepository) CountActiveChildren(ctx context.Context, parentID string) (int64, error) {
	if r == nil || r.db == nil || strings.TrimSpace(r.businessTable) == "" {
		return 0, ErrBusinessRepositoryNotConfigured
	}
	parentID = strings.TrimSpace(parentID)
	if parentID == "" {
		return 0, nil
	}

	var count int64
	err := r.db.WithContext(ctx).
		Table(r.businessTable).
		Where("parent_id = ? AND status = 'ACTIVE' AND deleted_at IS NULL", parentID).
		Count(&count).Error
	if err != nil {
		return 0, err
	}
	return count, nil
}

// getRowInTx 在事务中按 ID 取出 business 原始行（含 parent_id），用于 Create 时的父级校验。
func (r *sqlBusinessRepository) getRowInTx(ctx context.Context, tx *gorm.DB, id string) (businessRow, error) {
	var row businessRow
	err := tx.WithContext(ctx).
		Table(r.businessTable).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Take(&row).Error
	if err != nil {
		return businessRow{}, normalizeBusinessRepoError(err)
	}
	return row, nil
}

// findSpaceIDByBusinessID 反查指定业务线在 space_business 中的 space_id。
func (r *sqlBusinessRepository) findSpaceIDByBusinessID(ctx context.Context, tx *gorm.DB, businessID string) (string, error) {
	var spaceID string
	err := tx.WithContext(ctx).
		Table(r.spaceBusinessTable).
		Select("space_id").
		Where("business_id = ? AND deleted_at IS NULL", strings.TrimSpace(businessID)).
		Order("created_at DESC").
		Limit(1).
		Pluck("space_id", &spaceID).Error
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(spaceID), nil
}

func (r *sqlBusinessRepository) baseJoinedQuery(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).
		Table(r.businessTable + " AS b").
		Joins("JOIN " + r.spaceBusinessTable + " AS sb ON sb.business_id = b.id AND sb.deleted_at IS NULL").
		Joins("JOIN " + r.spacesTable + " AS s ON s.id = sb.space_id AND s.deleted_at IS NULL").
		Where("b.deleted_at IS NULL")
}

func (r *sqlBusinessRepository) findSpace(ctx context.Context, tx *gorm.DB, id string) (*spaceLookupRow, error) {
	var row spaceLookupRow
	err := tx.WithContext(ctx).
		Table(r.spacesTable).
		Select("id, name").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrSpaceNotFound
		}
		return nil, err
	}
	return &row, nil
}

func mapBusinessInfraError(err error) error {
	if errors.Is(err, ErrSpaceNotFound) {
		return err
	}
	if errors.Is(err, ErrParentBusinessNotFound) ||
		errors.Is(err, ErrNestedSubBusinessNotAllowed) ||
		errors.Is(err, ErrBusinessHasActiveChildren) ||
		errors.Is(err, ErrBusinessInUse) {
		return err
	}
	return normalizeBusinessRepoError(err)
}

func businessNullString(value string) sql.NullString {
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func businessNullableStringValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func normalizeBusinessRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrBusinessNotFound
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		if pqErr.Code == "23505" {
			return ErrBusinessAlreadyExists
		}
	}
	return err
}

package model

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrMissionNotFound = errors.New("mission not found")

type Mission struct {
	TaskType       string         `gorm:"column:task_type;default:normal"`
	ID             string         `gorm:"column:id;primaryKey"`
	SpaceID        string         `gorm:"column:space_id"`
	MissionNo      string         `gorm:"column:mission_no"`
	Title          string         `gorm:"column:title"`
	Description    string         `gorm:"column:description"`
	Priority       string         `gorm:"column:priority"`
	Status         string         `gorm:"column:status"`
	IterationID    sql.NullString `gorm:"column:iteration_id"`
	EstimateDays   sql.NullString `gorm:"column:estimate_days"`
	PlannedStartAt sql.NullTime   `gorm:"column:planned_start_at"`
	PlannedEndAt   sql.NullTime   `gorm:"column:planned_end_at"`
	StartedAt      sql.NullTime   `gorm:"column:started_at"`
	CompletedAt    sql.NullTime   `gorm:"column:completed_at"`
	Extra          string         `gorm:"column:extra"`
	CreatedBy      sql.NullString `gorm:"column:created_by"`
	UpdatedBy      sql.NullString `gorm:"column:updated_by"`
	CreatedAt      time.Time      `gorm:"column:created_at"`
	UpdatedAt      time.Time      `gorm:"column:updated_at"`
	DeletedAt      sql.NullTime   `gorm:"column:deleted_at"`
}

func (Mission) TableName() string {
	return "missions"
}

type MissionBusiness struct {
	MissionID    string       `gorm:"column:mission_id;primaryKey"`
	BusinessID   string       `gorm:"column:business_id;primaryKey"`
	BusinessType string       `gorm:"column:business_type"`
	CreatedAt    time.Time    `gorm:"column:created_at"`
	UpdatedAt    time.Time    `gorm:"column:updated_at"`
	DeletedAt    sql.NullTime `gorm:"column:deleted_at"`
}

func (MissionBusiness) TableName() string {
	return "mission_business"
}

type MissionMember struct {
	ID         string         `gorm:"column:id;primaryKey"`
	MissionID  string         `gorm:"column:mission_id"`
	UserID     string         `gorm:"column:user_id"`
	MemberType string         `gorm:"column:member_type"`
	JoinedAt   time.Time      `gorm:"column:joined_at"`
	SortOrder  int            `gorm:"column:sort_order"`
	CreatedBy  sql.NullString `gorm:"column:created_by"`
	UpdatedBy  sql.NullString `gorm:"column:updated_by"`
	CreatedAt  time.Time      `gorm:"column:created_at"`
	UpdatedAt  time.Time      `gorm:"column:updated_at"`
	DeletedAt  sql.NullTime   `gorm:"column:deleted_at"`
}

func (MissionMember) TableName() string {
	return "mission_members"
}

type MissionListFilter struct {
	TaskType         string
	AcceptanceResult string
	SpaceID          string
	Keyword          string
	Priority         string
	Status           string
	IterationID      string
	AssigneeUserID   string
	BusinessIDs      []string
	// Visibility fields are injected by the service from trusted authorization,
	// separately from the caller's business/person filters.
	RestrictVisibility   bool
	ScopeBusinessIDs     []string
	AcceptanceReviewerID string
	Page                 int
	PageSize             int
}

type MissionModel struct {
	db *gorm.DB
}

func NewMissionModel(db *gorm.DB) *MissionModel {
	if db == nil {
		return nil
	}
	return &MissionModel{db: db}
}

func (m *MissionModel) Create(ctx context.Context, mission *Mission, businesses []MissionBusiness, members []MissionMember) error {
	if m == nil || m.db == nil {
		return errors.New("missions model not configured")
	}
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if strings.TrimSpace(mission.MissionNo) == "" {
			var seq int64
			if err := tx.Raw("SELECT nextval('public.mission_no_seq')").Scan(&seq).Error; err != nil {
				return err
			}
			mission.MissionNo = strconv.FormatInt(seq, 10)
		}
		if err := tx.Create(mission).Error; err != nil {
			return err
		}
		if len(businesses) > 0 {
			missionID := strings.TrimSpace(mission.ID)
			if missionID == "" {
				return errors.New("mission id is required")
			}
			for i := range businesses {
				businesses[i].MissionID = missionID
			}
			if err := tx.Create(&businesses).Error; err != nil {
				return err
			}
		}
		if len(members) > 0 {
			for i := range members {
				members[i].MissionID = mission.ID
			}
			if err := tx.Create(&members).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (m *MissionModel) FindOne(ctx context.Context, id string) (*Mission, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("missions model not configured")
	}
	var row Mission
	err := m.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrMissionNotFound
	}
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func (m *MissionModel) FindList(ctx context.Context, filter MissionListFilter) ([]*Mission, int64, error) {
	if m == nil || m.db == nil {
		return nil, 0, errors.New("missions model not configured")
	}
	spaceID := strings.TrimSpace(filter.SpaceID)
	if spaceID == "" {
		return nil, 0, errors.New("space_id is required")
	}
	query := m.db.WithContext(ctx).Model(&Mission{}).
		Where("missions.deleted_at IS NULL").
		Where("missions.space_id = ?", spaceID)
	if filter.TaskType != "" {
		query = query.Where("COALESCE(missions.task_type,'normal')=?", filter.TaskType)
	}
	if filter.AcceptanceResult != "" {
		query = query.Where("missions.task_type='acceptance'")
		query = query.Where("COALESCE((SELECT ar.result FROM mission_acceptance_records ar WHERE ar.mission_id=missions.id),'unselected')=?", filter.AcceptanceResult)
	}
	if strings.TrimSpace(filter.Keyword) != "" {
		like := "%" + strings.TrimSpace(filter.Keyword) + "%"
		query = query.Where("(missions.title ILIKE ? OR missions.description ILIKE ? OR missions.mission_no ILIKE ?)", like, like, like)
	}
	if strings.TrimSpace(filter.Priority) != "" {
		query = query.Where("missions.priority = ?", strings.TrimSpace(filter.Priority))
	}
	if strings.TrimSpace(filter.Status) != "" {
		query = query.Where("missions.status = ?", strings.TrimSpace(filter.Status))
	}
	if strings.TrimSpace(filter.IterationID) != "" {
		query = query.Where("missions.iteration_id = ?", strings.TrimSpace(filter.IterationID))
	}
	if strings.TrimSpace(filter.AssigneeUserID) != "" {
		query = query.Where(
			"EXISTS (SELECT 1 FROM mission_members mm WHERE mm.mission_id = missions.id AND mm.deleted_at IS NULL AND mm.member_type = 'OWNER' AND mm.user_id = ?)",
			strings.TrimSpace(filter.AssigneeUserID),
		)
	}
	if len(filter.BusinessIDs) > 0 {
		query = query.Where(
			"EXISTS (SELECT 1 FROM mission_business mb WHERE mb.mission_id = missions.id AND mb.deleted_at IS NULL AND mb.business_id IN ?)",
			filter.BusinessIDs,
		)
	}
	if filter.RestrictVisibility {
		var clauses []string
		var args []any
		if len(filter.ScopeBusinessIDs) > 0 {
			clauses = append(clauses, `EXISTS (SELECT 1 FROM mission_business mb_scope WHERE mb_scope.mission_id=missions.id AND mb_scope.deleted_at IS NULL AND mb_scope.business_id IN ?)`)
			args = append(args, filter.ScopeBusinessIDs)
		}
		if filter.AcceptanceReviewerID != "" {
			clauses = append(clauses, `(missions.task_type='acceptance' AND EXISTS (SELECT 1 FROM mission_acceptance_records ar_scope WHERE ar_scope.mission_id=missions.id AND ar_scope.reviewer_id=?) AND EXISTS (SELECT 1 FROM mission_members mm_scope WHERE mm_scope.mission_id=missions.id AND mm_scope.deleted_at IS NULL AND mm_scope.member_type='OWNER' AND mm_scope.user_id=?))`)
			args = append(args, filter.AcceptanceReviewerID, filter.AcceptanceReviewerID)
		}
		if len(clauses) == 0 {
			query = query.Where("FALSE")
		} else {
			query = query.Where("("+strings.Join(clauses, " OR ")+")", args...)
		}
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []*Mission{}, 0, nil
	}

	page := filter.Page
	if page <= 0 {
		page = 1
	}
	pageSize := filter.PageSize
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}

	items := make([]*Mission, 0, pageSize)
	if err := query.Order("missions.updated_at DESC, missions.id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error; err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (m *MissionModel) Patch(ctx context.Context, id string, updates map[string]any) (*Mission, error) {
	if m == nil || m.db == nil {
		return nil, errors.New("missions model not configured")
	}
	if len(updates) == 0 {
		return m.FindOne(ctx, id)
	}
	result := m.db.WithContext(ctx).
		Model(&Mission{}).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, ErrMissionNotFound
	}
	return m.FindOne(ctx, id)
}

func (m *MissionModel) SoftDelete(ctx context.Context, id, updatedBy string) error {
	if m == nil || m.db == nil {
		return errors.New("missions model not configured")
	}
	updates := map[string]any{
		"deleted_at": time.Now().UTC(),
		"updated_at": time.Now().UTC(),
	}
	if strings.TrimSpace(updatedBy) != "" {
		updates["updated_by"] = strings.TrimSpace(updatedBy)
	}
	result := m.db.WithContext(ctx).
		Model(&Mission{}).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrMissionNotFound
	}
	return nil
}

func (m *MissionModel) ReplaceBusinesses(ctx context.Context, missionID string, businesses []MissionBusiness) error {
	if m == nil || m.db == nil {
		return errors.New("missions model not configured")
	}
	missionID = strings.TrimSpace(missionID)
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := tx.Model(&MissionBusiness{}).
			Where("mission_id = ? AND deleted_at IS NULL", missionID).
			Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		if len(businesses) == 0 {
			return nil
		}
		for i := range businesses {
			businesses[i].MissionID = missionID
			businesses[i].CreatedAt = now
			businesses[i].UpdatedAt = now
			businesses[i].DeletedAt = sql.NullTime{}
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "mission_id"}, {Name: "business_id"}},
			DoUpdates: clause.Assignments(map[string]any{"business_type": gorm.Expr("excluded.business_type"), "updated_at": now, "deleted_at": nil}),
		}).Create(&businesses).Error
	})
}

func (m *MissionModel) FindBusinessesByMissionIDs(ctx context.Context, missionIDs []string) (map[string][]MissionBusiness, error) {
	result := make(map[string][]MissionBusiness)
	if m == nil || m.db == nil || len(missionIDs) == 0 {
		return result, nil
	}
	rows := make([]MissionBusiness, 0, len(missionIDs))
	if err := m.db.WithContext(ctx).
		Where("mission_id IN ? AND deleted_at IS NULL", missionIDs).
		Order("mission_id ASC, business_type ASC, business_id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.MissionID] = append(result[row.MissionID], row)
	}
	return result, nil
}

func (m *MissionModel) ReplaceMembers(ctx context.Context, missionID string, members []MissionMember) error {
	if m == nil || m.db == nil {
		return errors.New("missions model not configured")
	}
	missionID = strings.TrimSpace(missionID)
	return m.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := time.Now().UTC()
		if err := tx.Model(&MissionMember{}).
			Where("mission_id = ? AND deleted_at IS NULL", missionID).
			Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error; err != nil {
			return err
		}
		if len(members) == 0 {
			return nil
		}
		for i := range members {
			members[i].MissionID = missionID
			members[i].CreatedAt = now
			members[i].UpdatedAt = now
			members[i].DeletedAt = sql.NullTime{}
		}
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "mission_id"}, {Name: "user_id"}, {Name: "member_type"}},
			DoUpdates: clause.Assignments(map[string]any{
				"updated_at": now,
				"deleted_at": nil,
			}),
		}).Create(&members).Error
	})
}

func (m *MissionModel) FindMembersByMissionIDs(ctx context.Context, missionIDs []string) (map[string][]MissionMember, error) {
	result := make(map[string][]MissionMember)
	if m == nil || m.db == nil || len(missionIDs) == 0 {
		return result, nil
	}
	rows := make([]MissionMember, 0, len(missionIDs))
	if err := m.db.WithContext(ctx).
		Where("mission_id IN ? AND deleted_at IS NULL", missionIDs).
		Order("mission_id ASC, member_type ASC, joined_at ASC, created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.MissionID] = append(result[row.MissionID], row)
	}
	return result, nil
}

func (m *MissionModel) ExistsInBusinessScope(ctx context.Context, missionID string, businessIDs []string) (bool, error) {
	if m == nil || m.db == nil {
		return false, errors.New("missions model not configured")
	}
	if len(businessIDs) == 0 {
		return false, nil
	}
	var count int64
	err := m.db.WithContext(ctx).
		Table("mission_business mb").
		Joins("JOIN missions m ON m.id = mb.mission_id AND m.deleted_at IS NULL").
		Where("mb.mission_id = ? AND mb.deleted_at IS NULL AND mb.business_id IN ?", strings.TrimSpace(missionID), businessIDs).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

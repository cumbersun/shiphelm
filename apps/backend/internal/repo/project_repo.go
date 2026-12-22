package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrProjectNotFound                = errors.New("project not found")
	ErrProjectAlreadyExists           = errors.New("project already exists")
	ErrProjectRepositoryNotConfigured = errors.New("project repository is not configured")
	ErrProjectMemberNotFound          = errors.New("project member not found")
	ErrProjectMemberAlreadyExists     = errors.New("project member already exists")
)

type ProjectRepository interface {
	List(ctx context.Context, filter ProjectListFilter) ([]ProjectRecord, error)
	Create(ctx context.Context, input CreateProjectInput) (ProjectRecord, error)
	Get(ctx context.Context, id string) (ProjectRecord, error)
	BatchGet(ctx context.Context, ids []string) ([]ProjectRecord, error)
	Update(ctx context.Context, input UpdateProjectInput) (ProjectRecord, error)
	Delete(ctx context.Context, id, updatedBy string) error
	ListMembers(ctx context.Context, projectID string, page, pageSize int, memberType string) ([]ProjectMemberRecord, int64, error)
	ListRoleInstances(ctx context.Context, projectID string) ([]ProjectRoleInstanceRecord, error)
	BatchListMembers(ctx context.Context, projectIDs []string) (map[string][]ProjectMemberRecord, error)
	AddMember(ctx context.Context, input AddProjectMemberInput) (ProjectMemberRecord, error)
	UpdateMember(ctx context.Context, input UpdateProjectMemberInput) (ProjectMemberRecord, error)
	DeleteMember(ctx context.Context, projectID, userID, memberType, roleKey, updatedBy string) error
	AddRoleInstance(ctx context.Context, input AddProjectRoleInstanceInput) error
	DeleteRoleInstance(ctx context.Context, projectID, memberType, roleKey, updatedBy string) error
	UpdateHealthStatus(ctx context.Context, projectID, healthStatus, updatedBy string) error
}

type ProjectListFilter struct {
	Status         string
	HealthStatus   string
	ProjectLevel   string
	ProjectType    string
	SpaceID        string
	BusinessID     string
	BusinessIDs    []string // 优先于单值 BusinessID；非 nil 时与 CurrentUserID 的创建/参与/关注范围取并集
	View           string
	CurrentUserID  string
	Keyword        string
	Limit          int
	Statuses       []string
	Priorities     []string
}

type CreateProjectInput struct {
	ProjectKey             string
	ProjectCode            string
	ProjectSource          string
	FiscalQuarter          string
	Name                   string
	Description            string
	Background             string
	IncludeScope           string
	ExcludeScope           string
	BusinessGoal           string
	Positioning            string
	LeadBusinessID         string
	BenefitAchievement     string
	HealthStatus           string
	ProjectLevel           string
	ProgressDescription    string
	SpaceID                string
	BusinessID             string
	ProjectType            string
	Priority               string
	Status                 string
	OwnerUserID            string
	PlannedDeliveryDate    *time.Time
	PlannedClosedDate      *time.Time
	ApprovalDate           *time.Time
	ClosedDate             *time.Time
	CreatedBy              string
	UpdatedBy              string
	ExtraPayload           map[string]any
	Members                []AddProjectMemberInput
}

type UpdateProjectInput struct {
	ID                    string
	ProjectCode           string
	ProjectSource         string
	FiscalQuarter         string
	Name                  string
	Description           string
	Background            string
	IncludeScope          string
	ExcludeScope          string
	BusinessGoal          string
	Positioning           string
	LeadBusinessID        string
	BenefitAchievement    string
	HealthStatus          *string
	ProjectLevel          *string
	ProgressDescription   *string
	SpaceID               string
	BusinessID            string
	ProjectType           string
	Priority              string
	Status                string
	OwnerUserID           string
	PlannedDeliveryDate   *time.Time
	PlannedClosedDate     *time.Time
	ApprovalDate          *time.Time
	ClosedDate            *time.Time
	UpdatedBy             string
	ExtraPayload          map[string]any
}

type ProjectRecord struct {
	ID                    string
	ProjectKey            string
	ProjectCode           string
	ProjectSource         string
	FiscalQuarter         string
	Name                  string
	Description           string
	Background            string
	IncludeScope          string
	ExcludeScope          string
	BusinessGoal          string
	Positioning           string
	LeadBusinessID        string
	BenefitAchievement    string
	HealthStatus          string
	ProjectLevel          string
	ProgressDescription   string
	ProjectNo             *int64
	SpaceID               string
	SpaceName             string
	BusinessID            string
	BusinessName          string
	ProjectType           string
	Priority              string
	Status                string
	OwnerUserID           string
	PlannedDeliveryDate   string
	PlannedClosedDate     string
	ApprovalDate          string
	ClosedDate            string
	CreatedAt             time.Time
	UpdatedAt             time.Time
	CreatedBy             string
	UpdatedBy             string
	Extra                 json.RawMessage
}

type AddProjectMemberInput struct {
	ProjectID  string
	UserID     string
	RoleKey    string
	MemberType string
	CreatedBy  string
	UpdatedBy  string
}

type UpdateProjectMemberInput struct {
	ProjectID  string
	UserID     string
	RoleID     string
	RoleKey    string
	MemberType string
	IsPrimary  bool
	UpdatedBy  string
}

type ProjectMemberRecord struct {
	ID         string
	ProjectID  string
	UserID     string
	MemberType string
	UserKey    string
	Username   string
	AvatarURL  string
	Department string
	RoleID     string
	RoleKey    string
	RoleName   string
	IsPrimary  bool
	JoinedAt   time.Time
	UpdatedAt  time.Time
}

type ProjectRoleInstanceRecord struct {
	ID         string
	ProjectID  string
	MemberType string
	RoleKey    string
	CreatedBy  string
	CreatedAt  time.Time
}

type AddProjectRoleInstanceInput struct {
	ProjectID  string
	MemberType string
	RoleKey    string
	CreatedBy  string
}

type sqlProjectRepository struct {
	db *gorm.DB
}

func NewProjectRepository(db *gorm.DB) ProjectRepository {
	if db == nil {
		return nil
	}
	return &sqlProjectRepository{db: db}
}

func (r *sqlProjectRepository) List(ctx context.Context, filter ProjectListFilter) ([]ProjectRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRepositoryNotConfigured
	}
	query := r.projectBaseQuery(ctx)
	if status := strings.TrimSpace(filter.Status); status != "" {
		statuses := projectStatusQueryAliases(status)
		if len(statuses) == 1 {
			query = query.Where("p.status = ?", statuses[0])
		} else {
			query = query.Where("p.status IN ?", statuses)
		}
	}
	if len(filter.Statuses) > 0 {
		statuses := make([]string, 0, len(filter.Statuses)*2)
		for _, status := range filter.Statuses {
			statuses = append(statuses, projectStatusQueryAliases(status)...)
		}
		query = query.Where("p.status IN ?", statuses)
	}
	if len(filter.Priorities) > 0 {
		priorities := make([]string, 0, len(filter.Priorities))
		for _, priority := range filter.Priorities {
			if normalized := strings.TrimSpace(priority); normalized != "" {
				priorities = append(priorities, normalized)
			}
		}
		if len(priorities) > 0 {
			query = query.Where("p.priority IN ?", priorities)
		}
	}
	if healthStatus := strings.TrimSpace(filter.HealthStatus); healthStatus != "" {
		query = query.Where("p.health_status = ?", healthStatus)
	}
	if projectLevel := strings.TrimSpace(filter.ProjectLevel); projectLevel != "" {
		query = query.Where("p.project_level = ?", projectLevel)
	}
	if projectType := strings.TrimSpace(filter.ProjectType); projectType != "" {
		query = query.Where("p.project_type = ?", projectType)
	}
	if spaceID := strings.TrimSpace(filter.SpaceID); spaceID != "" {
		query = query.Where("p.space_id = ?", spaceID)
	}
	if keyword := strings.TrimSpace(filter.Keyword); keyword != "" {
		pattern := "%" + keyword + "%"
		query = query.Where(`p.id::text ILIKE ? OR COALESCE(p.project_code, '') ILIKE ? OR COALESCE(p.project_no::text, '') ILIKE ? OR p.name ILIKE ?`, pattern, pattern, pattern, pattern)
		query = query.Order(clause.Expr{
			SQL:  `CASE WHEN lower(trim(p.id::text)) = lower(trim(?)) OR lower(trim(COALESCE(p.project_code, ''))) = lower(trim(?)) OR lower(trim(COALESCE(p.project_no::text, ''))) = lower(trim(?)) THEN 0 ELSE 1 END`,
			Vars: []any{keyword, keyword, keyword},
		})
	}
	view := strings.ToLower(strings.TrimSpace(filter.View))
	currentUserID := strings.TrimSpace(filter.CurrentUserID)
	switch view {
	case "", "all":
	case "created":
		if currentUserID == "" {
			return []ProjectRecord{}, nil
		}
		query = query.Where("p.created_by = ?", currentUserID)
	case "participating":
		if currentUserID == "" {
			return []ProjectRecord{}, nil
		}
		query = query.Joins("JOIN project_members pmv ON pmv.project_id = p.id AND pmv.deleted_at IS NULL").
			Where("pmv.user_id = ? AND pmv.member_type IN ?", currentUserID, []string{"PARTICIPANT", "OWNER"}).
			Distinct()
	case "watching":
		if currentUserID == "" {
			return []ProjectRecord{}, nil
		}
		query = query.Joins("JOIN project_members pmv ON pmv.project_id = p.id AND pmv.deleted_at IS NULL").
			Where("pmv.user_id = ? AND pmv.member_type = ?", currentUserID, "WATCHER").
			Distinct()
	}

	// 权限可见范围：BusinessIDs 非 nil 时启用；与 CurrentUserID「我创建/参与/关注」取并集。
	if businessIDs := filter.BusinessIDs; businessIDs != nil {
		permParts := make([]string, 0, 4)
		args := make([]any, 0, 4)
		if len(businessIDs) == 0 && strings.TrimSpace(filter.CurrentUserID) == "" {
			return []ProjectRecord{}, nil
		}
		if len(businessIDs) > 0 {
			query = query.Joins("LEFT JOIN project_business pb ON p.id = pb.project_id")
			permParts = append(permParts, "p.business_id IN ? OR pb.business_id IN ?")
			args = append(args, businessIDs, businessIDs)
		}
		if uid := strings.TrimSpace(filter.CurrentUserID); uid != "" {
			permParts = append(permParts,
				"p.created_by = ?",
				`EXISTS (
					SELECT 1 FROM project_members pm_auth_part
					WHERE pm_auth_part.project_id = p.id
						AND pm_auth_part.deleted_at IS NULL
						AND pm_auth_part.member_type IN ('PARTICIPANT', 'OWNER')
						AND pm_auth_part.user_id = ?
				)`,
				`EXISTS (
					SELECT 1 FROM project_members pm_auth_watch
					WHERE pm_auth_watch.project_id = p.id
						AND pm_auth_watch.deleted_at IS NULL
						AND pm_auth_watch.member_type = 'WATCHER'
						AND pm_auth_watch.user_id = ?
				)`,
			)
			args = append(args, uid, uid, uid)
		}
		if len(permParts) == 0 {
			return []ProjectRecord{}, nil
		}
		query = query.Where("("+strings.Join(permParts, " OR ")+")", args...).Distinct()
	} else if businessID := strings.TrimSpace(filter.BusinessID); businessID != "" {
		// 降级：用单值（兼容旧逻辑）
		query = query.Where("p.business_id = ?", businessID)
	}

	rows := make([]projectJoinedRow, 0)
	query = query.Select(projectSelectFields()).Order("p.created_at DESC, p.id DESC")
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]ProjectRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, nil
}

func (r *sqlProjectRepository) Create(ctx context.Context, input CreateProjectInput) (ProjectRecord, error) {
	if r == nil || r.db == nil {
		return ProjectRecord{}, ErrProjectRepositoryNotConfigured
	}
	now := time.Now().UTC()
	extraJSON, err := marshalProjectExtra(input.ExtraPayload)
	if err != nil {
		return ProjectRecord{}, err
	}
	row := projectRow{
		ID:                    uuid.NewString(),
		ProjectKey:            strings.TrimSpace(input.ProjectKey),
		ProjectCode:           projectNullString(strings.TrimSpace(input.ProjectCode)),
		ProjectSource:         projectNullString(strings.TrimSpace(input.ProjectSource)),
		FiscalQuarter:         projectNullString(strings.TrimSpace(input.FiscalQuarter)),
		OwnerUserID:           projectNullString(strings.TrimSpace(input.OwnerUserID)),
		Name:                  strings.TrimSpace(input.Name),
		Description:           projectNullString(strings.TrimSpace(input.Description)),
		Background:            projectNullString(strings.TrimSpace(input.Background)),
		IncludeScope:          projectNullString(strings.TrimSpace(input.IncludeScope)),
		ExcludeScope:          projectNullString(strings.TrimSpace(input.ExcludeScope)),
		BusinessGoal:          projectNullString(strings.TrimSpace(input.BusinessGoal)),
		Positioning:           projectNullString(strings.TrimSpace(input.Positioning)),
		LeadBusinessID:        projectNullString(strings.TrimSpace(input.LeadBusinessID)),
		ClosedDate:            projectNullDate(input.ClosedDate),
		BenefitAchievement:    projectNullString(strings.TrimSpace(input.BenefitAchievement)),
		HealthStatus:          projectNullString(strings.TrimSpace(input.HealthStatus)),
		ProjectLevel:          projectNullString(strings.TrimSpace(input.ProjectLevel)),
		ProgressDescription:   projectNullString(strings.TrimSpace(input.ProgressDescription)),
		Priority:              strings.TrimSpace(input.Priority),
		Status:                strings.TrimSpace(input.Status),
		PlannedDeliveryDate:   projectNullDate(input.PlannedDeliveryDate),
		PlannedClosedDate:     projectNullDate(input.PlannedClosedDate),
		ApprovalDate:          projectNullDate(input.ApprovalDate),
		Meta:                  "{}",
		CreatedAt:             now,
		UpdatedAt:             now,
		CreatedBy:             projectNullString(strings.TrimSpace(input.CreatedBy)),
		UpdatedBy:             projectNullString(strings.TrimSpace(input.UpdatedBy)),
		DeletedAt:             sql.NullTime{},
		Extra:                 extraJSON,
		SpaceID:               projectNullString(strings.TrimSpace(input.SpaceID)),
		BusinessID:            projectNullString(strings.TrimSpace(input.BusinessID)),
		ProjectType:           strings.TrimSpace(input.ProjectType),
	}
	if err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("projects").Omit("project_no").Create(&row).Error; err != nil {
			return normalizeProjectRepoError(err)
		}
		for _, member := range input.Members {
			roleID, err := r.resolveRoleKeyToID(ctx, tx, member.RoleKey)
			if err != nil {
				return err
			}
			pm := projectMemberRow{
				ID:         uuid.NewString(),
				ProjectID:  row.ID,
				UserID:     strings.TrimSpace(member.UserID),
				RoleID:     roleID,
				MemberType: normalizeProjectMemberType(member.MemberType),
				IsPrimary:  false,
				JoinedAt:   now,
				CreatedAt:  now,
				UpdatedAt:  now,
				CreatedBy:  projectNullString(strings.TrimSpace(member.CreatedBy)),
				UpdatedBy:  projectNullString(strings.TrimSpace(member.UpdatedBy)),
				Extra:      json.RawMessage(`{}`),
			}
			if err := tx.Table("project_members").Create(&pm).Error; err != nil {
				return normalizeProjectRepoError(err)
			}
			// 同步创建角色实例，区分「角色删除」与「人员清空」
			ri := projectRoleInstanceRow{
				ID:         uuid.NewString(),
				ProjectID:  row.ID,
				MemberType: pm.MemberType,
				RoleKey:    strings.TrimSpace(member.RoleKey),
				CreatedBy:  pm.CreatedBy,
				CreatedAt:  now,
			}
			if err := tx.Table("project_role_instances").Clauses(clause.OnConflict{DoNothing: true}).Create(&ri).Error; err != nil {
				return normalizeProjectRepoError(err)
			}
		}
		return nil
	}); err != nil {
		return ProjectRecord{}, err
	}
	return r.Get(ctx, row.ID)
}

func (r *sqlProjectRepository) Get(ctx context.Context, id string) (ProjectRecord, error) {
	if r == nil || r.db == nil {
		return ProjectRecord{}, ErrProjectRepositoryNotConfigured
	}
	var row projectJoinedRow
	err := r.projectBaseQuery(ctx).Select(projectSelectFields()).Where("p.id = ?", strings.TrimSpace(id)).Take(&row).Error
	if err != nil {
		return ProjectRecord{}, normalizeProjectRepoError(err)
	}
	return row.toRecord(), nil
}

func (r *sqlProjectRepository) BatchGet(ctx context.Context, ids []string) ([]ProjectRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRepositoryNotConfigured
	}
	if len(ids) == 0 {
		return []ProjectRecord{}, nil
	}
	var rows []projectJoinedRow
	err := r.projectBaseQuery(ctx).Select(projectSelectFields()).Where("p.id IN ?", ids).Find(&rows).Error
	if err != nil {
		return nil, normalizeProjectRepoError(err)
	}
	records := make([]ProjectRecord, len(rows))
	for i, row := range rows {
		records[i] = row.toRecord()
	}
	return records, nil
}

func (r *sqlProjectRepository) Update(ctx context.Context, input UpdateProjectInput) (ProjectRecord, error) {
	if r == nil || r.db == nil {
		return ProjectRecord{}, ErrProjectRepositoryNotConfigured
	}
	extraJSON, err := marshalProjectExtra(input.ExtraPayload)
	if err != nil {
		return ProjectRecord{}, err
	}
	updates := map[string]any{
		"name":                    strings.TrimSpace(input.Name),
		"description":             projectNullString(strings.TrimSpace(input.Description)),
		"project_code":            projectNullString(strings.TrimSpace(input.ProjectCode)),
		"project_source":          projectNullString(strings.TrimSpace(input.ProjectSource)),
		"fiscal_quarter":          projectNullString(strings.TrimSpace(input.FiscalQuarter)),
		"background":              projectNullString(strings.TrimSpace(input.Background)),
		"include_scope":           projectNullString(strings.TrimSpace(input.IncludeScope)),
		"exclude_scope":           projectNullString(strings.TrimSpace(input.ExcludeScope)),
		"business_goal":           projectNullString(strings.TrimSpace(input.BusinessGoal)),
		"positioning":             projectNullString(strings.TrimSpace(input.Positioning)),
		"lead_business_id":        projectNullString(strings.TrimSpace(input.LeadBusinessID)),
		"closed_date":             projectNullDate(input.ClosedDate),
		"benefit_achievement":     projectNullString(strings.TrimSpace(input.BenefitAchievement)),
		"health_status":           nullStringPtr(input.HealthStatus),
		"project_level":           nullStringPtr(input.ProjectLevel),
		"progress_description":    nullStringPtr(input.ProgressDescription),
		"priority":                strings.TrimSpace(input.Priority),
		"owner_user_id":           projectNullString(strings.TrimSpace(input.OwnerUserID)),
		"status":                  strings.TrimSpace(input.Status),
		"planned_delivery_date":   projectNullDate(input.PlannedDeliveryDate),
		"planned_closed_date":     projectNullDate(input.PlannedClosedDate),
		"approval_date":           projectNullDate(input.ApprovalDate),
		"updated_by":              projectNullString(strings.TrimSpace(input.UpdatedBy)),
		"updated_at":              time.Now().UTC(),
		"extra":                   extraJSON,
		"space_id":                projectNullString(strings.TrimSpace(input.SpaceID)),
		"business_id":             projectNullString(strings.TrimSpace(input.BusinessID)),
		"project_type":            strings.TrimSpace(input.ProjectType),
	}
	result := r.db.WithContext(ctx).Table("projects").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ID)).Updates(updates)
	if result.Error != nil {
		return ProjectRecord{}, normalizeProjectRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ProjectRecord{}, ErrProjectNotFound
	}
	return r.Get(ctx, input.ID)
}

func (r *sqlProjectRepository) Delete(ctx context.Context, id, updatedBy string) error {
	if r == nil || r.db == nil {
		return ErrProjectRepositoryNotConfigured
	}
	now := time.Now().UTC()
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := tx.Table("projects").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).Updates(map[string]any{
			"deleted_at": now,
			"updated_at": now,
			"updated_by": projectNullString(strings.TrimSpace(updatedBy)),
		})
		if result.Error != nil {
			return normalizeProjectRepoError(result.Error)
		}
		if result.RowsAffected == 0 {
			return ErrProjectNotFound
		}
		if err := tx.Table("project_members").Where("project_id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).Updates(map[string]any{
			"deleted_at": now,
			"updated_at": now,
			"updated_by": projectNullString(strings.TrimSpace(updatedBy)),
		}).Error; err != nil {
			return err
		}
		return tx.Table("project_relations").
			Where("(project_id = ? OR target_id = ?) AND deleted_at IS NULL", strings.TrimSpace(id), strings.TrimSpace(id)).
			Update("deleted_at", now).Error
	})
	return normalizeProjectRepoError(err)
}

func (r *sqlProjectRepository) UpdateHealthStatus(ctx context.Context, projectID, healthStatus, updatedBy string) error {
	if r == nil || r.db == nil {
		return ErrProjectRepositoryNotConfigured
	}
	result := r.db.WithContext(ctx).Table("projects").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(projectID)).Updates(map[string]any{
		"health_status": nullStringPtr(&healthStatus),
		"updated_at":    time.Now().UTC(),
		"updated_by":    projectNullString(strings.TrimSpace(updatedBy)),
	})
	if result.Error != nil {
		return normalizeProjectRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrProjectNotFound
	}
	return nil
}

func (r *sqlProjectRepository) ListMembers(ctx context.Context, projectID string, page, pageSize int, memberType string) ([]ProjectMemberRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrProjectRepositoryNotConfigured
	}
	base := r.memberBaseQuery(ctx).Where("pm.project_id = ?", strings.TrimSpace(projectID))
	if memberType = strings.TrimSpace(memberType); memberType != "" {
		base = base.Where("pm.member_type = ?", strings.ToUpper(memberType))
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]projectMemberJoinedRow, 0)
	if err := base.Select(projectMemberSelectFields()).Order("pm.joined_at ASC, pm.id ASC").Offset((page - 1) * pageSize).Limit(pageSize).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	result := make([]ProjectMemberRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, total, nil
}

func (r *sqlProjectRepository) BatchListMembers(ctx context.Context, projectIDs []string) (map[string][]ProjectMemberRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRepositoryNotConfigured
	}
	if len(projectIDs) == 0 {
		return map[string][]ProjectMemberRecord{}, nil
	}
	var rows []projectMemberJoinedRow
	err := r.memberBaseQuery(ctx).Select(projectMemberSelectFields()).Where("pm.project_id IN ?", projectIDs).Order("pm.project_id ASC, pm.joined_at ASC, pm.id ASC").Find(&rows).Error
	if err != nil {
		return nil, normalizeProjectRepoError(err)
	}
	result := make(map[string][]ProjectMemberRecord, len(projectIDs))
	for _, row := range rows {
		result[row.ProjectID] = append(result[row.ProjectID], row.toRecord())
	}
	return result, nil
}

func (r *sqlProjectRepository) touchProjectUpdatedAt(ctx context.Context, projectID string) error {
	return r.db.WithContext(ctx).Table("projects").
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(projectID)).
		Update("updated_at", time.Now().UTC()).Error
}

func (r *sqlProjectRepository) AddMember(ctx context.Context, input AddProjectMemberInput) (ProjectMemberRecord, error) {
	if r == nil || r.db == nil {
		return ProjectMemberRecord{}, ErrProjectRepositoryNotConfigured
	}
	roleID, err := r.resolveRoleKeyToID(ctx, r.db, input.RoleKey)
	if err != nil {
		return ProjectMemberRecord{}, err
	}
	now := time.Now().UTC()
	row := projectMemberRow{ID: uuid.NewString(), ProjectID: strings.TrimSpace(input.ProjectID), UserID: strings.TrimSpace(input.UserID), RoleID: roleID, MemberType: normalizeProjectMemberType(input.MemberType), IsPrimary: false, JoinedAt: now, CreatedAt: now, UpdatedAt: now, CreatedBy: projectNullString(strings.TrimSpace(input.CreatedBy)), UpdatedBy: projectNullString(strings.TrimSpace(input.UpdatedBy)), Extra: json.RawMessage(`{}`)}
	if err := r.db.WithContext(ctx).Table("project_members").Create(&row).Error; err != nil {
		return ProjectMemberRecord{}, normalizeProjectRepoError(err)
	}
	_ = r.touchProjectUpdatedAt(ctx, input.ProjectID)
	return r.getMember(ctx, input.ProjectID, input.UserID)
}

func (r *sqlProjectRepository) UpdateMember(ctx context.Context, input UpdateProjectMemberInput) (ProjectMemberRecord, error) {
	if r == nil || r.db == nil {
		return ProjectMemberRecord{}, ErrProjectRepositoryNotConfigured
	}
	roleID := strings.TrimSpace(input.RoleID)
	if roleID == "" && strings.TrimSpace(input.RoleKey) != "" {
		resolvedRoleID, err := r.resolveRoleKeyToID(ctx, r.db, input.RoleKey)
		if err != nil {
			return ProjectMemberRecord{}, err
		}
		roleID = resolvedRoleID
	}
	result := r.db.WithContext(ctx).Table("project_members").Where("project_id = ? AND user_id = ? AND deleted_at IS NULL", strings.TrimSpace(input.ProjectID), strings.TrimSpace(input.UserID)).Updates(map[string]any{"role_id": roleID, "member_type": normalizeProjectMemberType(input.MemberType), "is_primary": input.IsPrimary, "updated_by": projectNullString(strings.TrimSpace(input.UpdatedBy)), "updated_at": time.Now().UTC()})
	if result.Error != nil {
		return ProjectMemberRecord{}, normalizeProjectRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ProjectMemberRecord{}, ErrProjectMemberNotFound
	}
	_ = r.touchProjectUpdatedAt(ctx, input.ProjectID)
	return r.getMember(ctx, input.ProjectID, input.UserID)
}

func (r *sqlProjectRepository) DeleteMember(ctx context.Context, projectID, userID, memberType, roleKey, updatedBy string) error {
	if r == nil || r.db == nil {
		return ErrProjectRepositoryNotConfigured
	}
	roleID, err := r.resolveRoleKeyToID(ctx, r.db, roleKey)
	if err != nil {
		return err
	}
	result := r.db.WithContext(ctx).
		Table("project_members").
		Where(
			"project_id = ? AND user_id = ? AND member_type = ? AND role_id = ? AND deleted_at IS NULL",
			strings.TrimSpace(projectID),
			strings.TrimSpace(userID),
			normalizeProjectMemberType(memberType),
			roleID,
		).
		Updates(map[string]any{
			"deleted_at": time.Now().UTC(),
			"updated_at": time.Now().UTC(),
			"updated_by": projectNullString(strings.TrimSpace(updatedBy)),
		})
	if result.Error != nil {
		return normalizeProjectRepoError(result.Error)
	}
	if result.RowsAffected == 0 {
		return ErrProjectMemberNotFound
	}
	return r.touchProjectUpdatedAt(ctx, projectID)
}

func (r *sqlProjectRepository) getMember(ctx context.Context, projectID, userID string) (ProjectMemberRecord, error) {
	var row projectMemberJoinedRow
	err := r.memberBaseQuery(ctx).Select(projectMemberSelectFields()).Where("pm.project_id = ? AND pm.user_id = ?", strings.TrimSpace(projectID), strings.TrimSpace(userID)).Take(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ProjectMemberRecord{}, ErrProjectMemberNotFound
		}
		return ProjectMemberRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlProjectRepository) AddRoleInstance(ctx context.Context, input AddProjectRoleInstanceInput) error {
	if r == nil || r.db == nil {
		return ErrProjectRepositoryNotConfigured
	}
	now := time.Now().UTC()
	row := projectRoleInstanceRow{
		ID:         uuid.NewString(),
		ProjectID:  strings.TrimSpace(input.ProjectID),
		MemberType: normalizeProjectMemberType(input.MemberType),
		RoleKey:    strings.TrimSpace(input.RoleKey),
		CreatedBy:  projectNullString(strings.TrimSpace(input.CreatedBy)),
		CreatedAt:  now,
	}
	result := r.db.WithContext(ctx).Table("project_role_instances").
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&row)
	if result.Error != nil {
		return normalizeProjectRepoError(result.Error)
	}
	return nil
}

func (r *sqlProjectRepository) DeleteRoleInstance(ctx context.Context, projectID, memberType, roleKey, updatedBy string) error {
	if r == nil || r.db == nil {
		return ErrProjectRepositoryNotConfigured
	}
	r.db.WithContext(ctx).Table("project_role_instances").
		Where("project_id = ? AND member_type = ? AND role_key = ? AND deleted_at IS NULL",
			strings.TrimSpace(projectID),
			normalizeProjectMemberType(memberType),
			strings.TrimSpace(roleKey)).
		Delete(nil)
	return nil
}

func (r *sqlProjectRepository) ListRoleInstances(ctx context.Context, projectID string) ([]ProjectRoleInstanceRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrProjectRepositoryNotConfigured
	}
	var rows []projectRoleInstanceRow
	err := r.db.WithContext(ctx).Table("project_role_instances").
		Where("project_id = ? AND deleted_at IS NULL", strings.TrimSpace(projectID)).
		Find(&rows).Error
	if err != nil {
		return nil, normalizeProjectRepoError(err)
	}
	result := make([]ProjectRoleInstanceRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, nil
}

func (r *sqlProjectRepository) resolveRoleKeyToID(ctx context.Context, db *gorm.DB, roleKey string) (string, error) {
	roleKey = strings.TrimSpace(roleKey)
	if roleKey == "" {
		return "", fmt.Errorf("roleKey is required")
	}
	var roleID string
	err := db.WithContext(ctx).Table("roles").Select("id").Where("role_key = ? AND deleted_at IS NULL AND status = ?", roleKey, "ACTIVE").Take(&roleID).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", fmt.Errorf("role not found with roleKey: %s", roleKey)
		}
		return "", err
	}
	return roleID, nil
}

func (r *sqlProjectRepository) projectBaseQuery(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Table("projects AS p").Joins("LEFT JOIN spaces AS s ON s.id = p.space_id AND s.deleted_at IS NULL").Joins("LEFT JOIN business AS b ON b.id = p.business_id AND b.deleted_at IS NULL").Where("p.deleted_at IS NULL")
}

func (r *sqlProjectRepository) memberBaseQuery(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Table("project_members AS pm").Joins("JOIN users AS u ON u.id = pm.user_id AND u.deleted_at IS NULL").Joins("JOIN roles AS r ON r.id = pm.role_id AND r.deleted_at IS NULL").Where("pm.deleted_at IS NULL")
}

func projectSelectFields() string {
	return "p.id, p.project_key, p.project_code, p.project_source, p.fiscal_quarter, p.name, p.description, p.background, p.include_scope, p.exclude_scope, p.business_goal, p.positioning, p.lead_business_id, p.closed_date, p.project_no, p.benefit_achievement, p.health_status, p.project_level, p.progress_description, p.space_id, s.name AS space_name, p.business_id, b.name AS business_name, p.project_type, p.priority, p.owner_user_id, p.status, p.planned_delivery_date, p.planned_closed_date, p.approval_date, p.created_at, p.updated_at, p.created_by, p.updated_by, p.extra"
}

func projectMemberSelectFields() string {
	return "pm.id, pm.project_id, pm.user_id, pm.member_type, u.user_key, u.username, u.avatar_url, u.department, pm.role_id, r.role_key, r.name AS role_name, pm.is_primary, pm.joined_at, pm.updated_at"
}

type projectRow struct {
	ID                    string          `gorm:"column:id"`
	ProjectKey            string          `gorm:"column:project_key"`
	ProjectCode           sql.NullString  `gorm:"column:project_code"`
	ProjectSource         sql.NullString  `gorm:"column:project_source"`
	FiscalQuarter         sql.NullString  `gorm:"column:fiscal_quarter"`
	OwnerUserID           sql.NullString  `gorm:"column:owner_user_id"`
	Name                  string          `gorm:"column:name"`
	Description           sql.NullString  `gorm:"column:description"`
	Background            sql.NullString  `gorm:"column:background"`
	IncludeScope          sql.NullString  `gorm:"column:include_scope"`
	ExcludeScope          sql.NullString  `gorm:"column:exclude_scope"`
	BusinessGoal          sql.NullString  `gorm:"column:business_goal"`
	Positioning           sql.NullString  `gorm:"column:positioning"`
	LeadBusinessID        sql.NullString  `gorm:"column:lead_business_id"`
	ClosedDate            sql.NullTime    `gorm:"column:closed_date"`
	ProjectNo             sql.NullInt64   `gorm:"column:project_no"`
	BenefitAchievement    sql.NullString  `gorm:"column:benefit_achievement"`
	HealthStatus          sql.NullString  `gorm:"column:health_status"`
	ProjectLevel          sql.NullString  `gorm:"column:project_level"`
	ProgressDescription   sql.NullString  `gorm:"column:progress_description"`
	Priority              string          `gorm:"column:priority"`
	Status                string          `gorm:"column:status"`
	PlannedDeliveryDate   sql.NullTime    `gorm:"column:planned_delivery_date"`
	PlannedClosedDate     sql.NullTime    `gorm:"column:planned_closed_date"`
	ApprovalDate          sql.NullTime    `gorm:"column:approval_date"`
	Meta                  string          `gorm:"column:meta"`
	CreatedAt             time.Time       `gorm:"column:created_at"`
	UpdatedAt             time.Time       `gorm:"column:updated_at"`
	CreatedBy             sql.NullString  `gorm:"column:created_by"`
	UpdatedBy             sql.NullString  `gorm:"column:updated_by"`
	DeletedAt             sql.NullTime    `gorm:"column:deleted_at"`
	Extra                 json.RawMessage `gorm:"column:extra"`
	SpaceID               sql.NullString  `gorm:"column:space_id"`
	BusinessID            sql.NullString  `gorm:"column:business_id"`
	ProjectType           string          `gorm:"column:project_type"`
}

type projectJoinedRow struct {
	ID                    string          `gorm:"column:id"`
	ProjectKey            string          `gorm:"column:project_key"`
	ProjectCode           sql.NullString  `gorm:"column:project_code"`
	ProjectSource         sql.NullString  `gorm:"column:project_source"`
	FiscalQuarter         sql.NullString  `gorm:"column:fiscal_quarter"`
	Name                  string          `gorm:"column:name"`
	Description           sql.NullString  `gorm:"column:description"`
	Background            sql.NullString  `gorm:"column:background"`
	IncludeScope          sql.NullString  `gorm:"column:include_scope"`
	ExcludeScope          sql.NullString  `gorm:"column:exclude_scope"`
	BusinessGoal          sql.NullString  `gorm:"column:business_goal"`
	Positioning           sql.NullString  `gorm:"column:positioning"`
	LeadBusinessID        sql.NullString  `gorm:"column:lead_business_id"`
	ClosedDate            sql.NullTime    `gorm:"column:closed_date"`
	ProjectNo             sql.NullInt64   `gorm:"column:project_no"`
	BenefitAchievement    sql.NullString  `gorm:"column:benefit_achievement"`
	HealthStatus          sql.NullString  `gorm:"column:health_status"`
	ProjectLevel          sql.NullString  `gorm:"column:project_level"`
	ProgressDescription   sql.NullString  `gorm:"column:progress_description"`
	SpaceID               sql.NullString  `gorm:"column:space_id"`
	SpaceName             sql.NullString  `gorm:"column:space_name"`
	BusinessID            sql.NullString  `gorm:"column:business_id"`
	BusinessName          sql.NullString  `gorm:"column:business_name"`
	ProjectType           string          `gorm:"column:project_type"`
	Priority              string          `gorm:"column:priority"`
	OwnerUserID           sql.NullString  `gorm:"column:owner_user_id"`
	Status                string          `gorm:"column:status"`
	PlannedDeliveryDate   sql.NullTime    `gorm:"column:planned_delivery_date"`
	PlannedClosedDate     sql.NullTime    `gorm:"column:planned_closed_date"`
	ApprovalDate          sql.NullTime    `gorm:"column:approval_date"`
	CreatedAt             time.Time       `gorm:"column:created_at"`
	UpdatedAt             time.Time       `gorm:"column:updated_at"`
	CreatedBy             sql.NullString  `gorm:"column:created_by"`
	UpdatedBy             sql.NullString  `gorm:"column:updated_by"`
	Extra                 json.RawMessage `gorm:"column:extra"`
}

func (r projectJoinedRow) toRecord() ProjectRecord {
	return ProjectRecord{
		ID:                    strings.TrimSpace(r.ID),
		ProjectKey:            strings.TrimSpace(r.ProjectKey),
		ProjectCode:           projectNullableStringValue(r.ProjectCode),
		ProjectSource:         projectNullableStringValue(r.ProjectSource),
		FiscalQuarter:         projectNullableStringValue(r.FiscalQuarter),
		Name:                  strings.TrimSpace(r.Name),
		Description:           projectNullableStringValue(r.Description),
		Background:            projectNullableStringValue(r.Background),
		IncludeScope:          projectNullableStringValue(r.IncludeScope),
		ExcludeScope:          projectNullableStringValue(r.ExcludeScope),
		BusinessGoal:          projectNullableStringValue(r.BusinessGoal),
		Positioning:           projectNullableStringValue(r.Positioning),
		LeadBusinessID:        projectNullableStringValue(r.LeadBusinessID),
		BenefitAchievement:    projectNullableStringValue(r.BenefitAchievement),
		HealthStatus:          projectNullableStringValue(r.HealthStatus),
		ProjectLevel:          projectNullableStringValue(r.ProjectLevel),
		ProgressDescription:   projectNullableStringValue(r.ProgressDescription),
		ProjectNo:             projectNullableInt64Ptr(r.ProjectNo),
		SpaceID:               projectNullableStringValue(r.SpaceID),
		SpaceName:             projectNullableStringValue(r.SpaceName),
		BusinessID:            projectNullableStringValue(r.BusinessID),
		BusinessName:          projectNullableStringValue(r.BusinessName),
		ProjectType:           strings.TrimSpace(r.ProjectType),
		Priority:              strings.TrimSpace(r.Priority),
		Status:                strings.TrimSpace(r.Status),
		OwnerUserID:           projectNullableStringValue(r.OwnerUserID),
		PlannedDeliveryDate:   projectNullableDateString(r.PlannedDeliveryDate),
		PlannedClosedDate:     projectNullableDateString(r.PlannedClosedDate),
		ApprovalDate:          projectNullableDateString(r.ApprovalDate),
		ClosedDate:            projectNullableDateString(r.ClosedDate),
		CreatedAt:             r.CreatedAt,
		UpdatedAt:             r.UpdatedAt,
		CreatedBy:             projectNullableStringValue(r.CreatedBy),
		UpdatedBy:             projectNullableStringValue(r.UpdatedBy),
		Extra:                 r.Extra,
	}
}

type projectMemberRow struct {
	ID         string          `gorm:"column:id"`
	ProjectID  string          `gorm:"column:project_id"`
	UserID     string          `gorm:"column:user_id"`
	RoleID     string          `gorm:"column:role_id"`
	MemberType string          `gorm:"column:member_type"`
	IsPrimary  bool            `gorm:"column:is_primary"`
	JoinedAt   time.Time       `gorm:"column:joined_at"`
	CreatedAt  time.Time       `gorm:"column:created_at"`
	UpdatedAt  time.Time       `gorm:"column:updated_at"`
	CreatedBy  sql.NullString  `gorm:"column:created_by"`
	UpdatedBy  sql.NullString  `gorm:"column:updated_by"`
	DeletedAt  sql.NullTime    `gorm:"column:deleted_at"`
	Extra      json.RawMessage `gorm:"column:extra"`
}

type projectMemberJoinedRow struct {
	ID         string         `gorm:"column:id"`
	ProjectID  string         `gorm:"column:project_id"`
	UserID     string         `gorm:"column:user_id"`
	MemberType string         `gorm:"column:member_type"`
	UserKey    string         `gorm:"column:user_key"`
	Username   string         `gorm:"column:username"`
	AvatarURL  sql.NullString `gorm:"column:avatar_url"`
	Department sql.NullString `gorm:"column:department"`
	RoleID     string         `gorm:"column:role_id"`
	RoleKey    string         `gorm:"column:role_key"`
	RoleName   string         `gorm:"column:role_name"`
	IsPrimary  bool           `gorm:"column:is_primary"`
	JoinedAt   time.Time      `gorm:"column:joined_at"`
	UpdatedAt  time.Time      `gorm:"column:updated_at"`
}

func (r projectMemberJoinedRow) toRecord() ProjectMemberRecord {
	return ProjectMemberRecord{ID: strings.TrimSpace(r.ID), ProjectID: strings.TrimSpace(r.ProjectID), UserID: strings.TrimSpace(r.UserID), MemberType: normalizeProjectMemberType(r.MemberType), UserKey: strings.TrimSpace(r.UserKey), Username: strings.TrimSpace(r.Username), AvatarURL: strings.TrimSpace(r.AvatarURL.String), Department: projectNullableStringValue(r.Department), RoleID: strings.TrimSpace(r.RoleID), RoleKey: strings.TrimSpace(r.RoleKey), RoleName: strings.TrimSpace(r.RoleName), IsPrimary: r.IsPrimary, JoinedAt: r.JoinedAt, UpdatedAt: r.UpdatedAt}
}

type projectRoleInstanceRow struct {
	ID         string         `gorm:"column:id"`
	ProjectID  string         `gorm:"column:project_id"`
	MemberType string         `gorm:"column:member_type"`
	RoleKey    string         `gorm:"column:role_key"`
	CreatedBy  sql.NullString `gorm:"column:created_by"`
	CreatedAt  time.Time      `gorm:"column:created_at"`
}

func (r projectRoleInstanceRow) toRecord() ProjectRoleInstanceRecord {
	return ProjectRoleInstanceRecord{
		ID:         strings.TrimSpace(r.ID),
		ProjectID:  strings.TrimSpace(r.ProjectID),
		MemberType: normalizeProjectMemberType(r.MemberType),
		RoleKey:    strings.TrimSpace(r.RoleKey),
		CreatedBy:  projectNullableStringValue(r.CreatedBy),
		CreatedAt:  r.CreatedAt,
	}
}

func marshalProjectExtra(payload map[string]any) (json.RawMessage, error) {
	extra := map[string]any{}
	for key, value := range payload {
		extra[key] = value
	}
	if len(extra) == 0 {
		return json.RawMessage(`{}`), nil
	}
	b, err := json.Marshal(extra)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(b), nil
}

func projectNullString(value string) sql.NullString {
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func nullStringPtr(v *string) sql.NullString {
	if v == nil {
		return sql.NullString{}
	}
	if *v == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: *v, Valid: true}
}

func projectNullableStringValue(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func projectNullDate(value *time.Time) sql.NullTime {
	if value == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: value.UTC(), Valid: true}
}

func projectNullableDateString(value sql.NullTime) string {
	if !value.Valid {
		return ""
	}
	return value.Time.UTC().Format("2006-01-02")
}

func projectNullableInt64Ptr(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	v := value.Int64
	return &v
}

func normalizeProjectMemberType(value string) string {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "OWNER":
		return "OWNER"
	case "WATCHER":
		return "WATCHER"
	default:
		return "PARTICIPANT"
	}
}

func projectStatusQueryAliases(value string) []string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "planning", "todo", "design":
		return []string{"planning", "TODO"}
	case "in_progress", "doing":
		return []string{"in_progress", "DOING"}
	case "completed", "done":
		return []string{"completed", "DONE"}
	default:
		v := strings.TrimSpace(value)
		if v == "" {
			return []string{}
		}
		return []string{v}
	}
}

func normalizeProjectRepoError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrProjectNotFound
	}
	var pqErr *pq.Error
	if errors.As(err, &pqErr) {
		if pqErr.Code == "23505" {
			msg := strings.ToLower(strings.TrimSpace(pqErr.Message))
			if strings.Contains(msg, "project_members") {
				return ErrProjectMemberAlreadyExists
			}
			return ErrProjectAlreadyExists
		}
	}
	return err
}

var projectKeyRegexp = regexp.MustCompile(`[^A-Z0-9]+`)

func GenerateProjectKey(name string) string {
	upper := strings.ToUpper(strings.TrimSpace(name))
	upper = projectKeyRegexp.ReplaceAllString(upper, "-")
	upper = strings.Trim(upper, "-")
	if upper == "" {
		upper = "PROJECT"
	}
	if len(upper) > 24 {
		upper = upper[:24]
	}
	return fmt.Sprintf("%s-%s", upper, strings.ToUpper(uuid.NewString()[:6]))
}

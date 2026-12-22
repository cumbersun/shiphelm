package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var (
	ErrKnowledgeBaseNotFound = errors.New("knowledge base not found")
)

type KnowledgeBaseRecord struct {
	ID          string
	SpaceID     string
	BusinessID  string
	Name        string
	Description string
	RepoURL     string
	Branch      string
	Provider    string
	Token       string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

type KnowledgeBaseListFilter struct {
	SpaceID    string
	BusinessID string
	Keyword    string
}

type CreateKnowledgeBaseInput struct {
	SpaceID     string
	BusinessID  string
	Name        string
	Description string
	RepoURL     string
	Branch      string
	Provider    string
	Token       string
}

type UpdateKnowledgeBaseInput struct {
	ID          string
	SpaceID     string
	BusinessID  string
	Name        string
	Description string
	RepoURL     string
	Branch      string
	Provider    string
	Token       string
}

type KnowledgeBaseRepository interface {
	List(ctx context.Context, filter KnowledgeBaseListFilter) ([]KnowledgeBaseRecord, error)
	Get(ctx context.Context, id string) (KnowledgeBaseRecord, error)
	Create(ctx context.Context, input CreateKnowledgeBaseInput) (KnowledgeBaseRecord, error)
	Update(ctx context.Context, input UpdateKnowledgeBaseInput) (KnowledgeBaseRecord, error)
	Delete(ctx context.Context, id string) error
	ListByBusiness(ctx context.Context, businessID string) ([]KnowledgeBaseRecord, error)
	// GetProjectIDByKnowledgeBaseID 通过 projects.extra->>'knowledgeBaseId' 反查
	// 该 KB 所属的项目 id；返回空字符串 + nil 当 KB 未绑定到任何项目。
	// 用于在不暴露 projects 表读写的前提下，让知识库侧的接口能反查到所属项目做权限检查。
	GetProjectIDByKnowledgeBaseID(ctx context.Context, knowledgeBaseID string) (string, error)
}

type knowledgeBaseRow struct {
	ID          string     `gorm:"column:id"`
	SpaceID     string     `gorm:"column:space_id"`
	BusinessID  string     `gorm:"column:business_id"`
	Name        string     `gorm:"column:name"`
	Description string     `gorm:"column:description"`
	RepoURL     string     `gorm:"column:repo_url"`
	Branch      string     `gorm:"column:branch"`
	Provider    string     `gorm:"column:provider"`
	Token       string     `gorm:"column:token"`
	CreatedAt   time.Time  `gorm:"column:created_at"`
	UpdatedAt   time.Time  `gorm:"column:updated_at"`
	DeletedAt   *time.Time `gorm:"column:deleted_at"`
}

func (r knowledgeBaseRow) toRecord() KnowledgeBaseRecord {
	return KnowledgeBaseRecord{ID: r.ID, SpaceID: r.SpaceID, BusinessID: r.BusinessID, Name: r.Name, Description: r.Description, RepoURL: r.RepoURL, Branch: r.Branch, Provider: r.Provider, Token: r.Token, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

type sqlKnowledgeBaseRepository struct{ db *gorm.DB }

func NewKnowledgeBaseRepository(db *gorm.DB) KnowledgeBaseRepository {
	if db == nil {
		return nil
	}
	return &sqlKnowledgeBaseRepository{db: db}
}

func (r *sqlKnowledgeBaseRepository) base(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Table("knowledge_bases").Where("deleted_at IS NULL")
}

func (r *sqlKnowledgeBaseRepository) List(ctx context.Context, filter KnowledgeBaseListFilter) ([]KnowledgeBaseRecord, error) {
	q := r.base(ctx)
	if s := strings.TrimSpace(filter.SpaceID); s != "" {
		q = q.Where("space_id = ?", s)
	}
	if strings.TrimSpace(filter.BusinessID) != "" {
		q = q.Where("business_id = ?", strings.TrimSpace(filter.BusinessID))
	}
	if kw := strings.TrimSpace(filter.Keyword); kw != "" {
		like := "%" + strings.ToLower(kw) + "%"
		q = q.Where("LOWER(name) LIKE ? OR LOWER(description) LIKE ? OR LOWER(repo_url) LIKE ?", like, like, like)
	}
	var rows []knowledgeBaseRow
	if err := q.Order("updated_at DESC").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]KnowledgeBaseRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toRecord())
	}
	return out, nil
}

func (r *sqlKnowledgeBaseRepository) ListByBusiness(ctx context.Context, businessID string) ([]KnowledgeBaseRecord, error) {
	return r.List(ctx, KnowledgeBaseListFilter{BusinessID: businessID})
}

func (r *sqlKnowledgeBaseRepository) Get(ctx context.Context, id string) (KnowledgeBaseRecord, error) {
	var row knowledgeBaseRow
	err := r.base(ctx).Where("id = ?", strings.TrimSpace(id)).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return KnowledgeBaseRecord{}, ErrKnowledgeBaseNotFound
	}
	if err != nil {
		return KnowledgeBaseRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlKnowledgeBaseRepository) Create(ctx context.Context, input CreateKnowledgeBaseInput) (KnowledgeBaseRecord, error) {
	now := time.Now().UTC()
	row := knowledgeBaseRow{ID: uuid.NewString(), SpaceID: strings.TrimSpace(input.SpaceID), BusinessID: strings.TrimSpace(input.BusinessID), Name: strings.TrimSpace(input.Name), Description: strings.TrimSpace(input.Description), RepoURL: strings.TrimSpace(input.RepoURL), Branch: strings.TrimSpace(input.Branch), Provider: strings.TrimSpace(input.Provider), Token: strings.TrimSpace(input.Token), CreatedAt: now, UpdatedAt: now}
	if row.Branch == "" {
		row.Branch = "main"
	}
	if row.Provider == "" {
		row.Provider = "gitlab"
	}
	if err := r.db.WithContext(ctx).Table("knowledge_bases").Create(&row).Error; err != nil {
		return KnowledgeBaseRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlKnowledgeBaseRepository) Update(ctx context.Context, input UpdateKnowledgeBaseInput) (KnowledgeBaseRecord, error) {
	current, err := r.Get(ctx, input.ID)
	if err != nil {
		return KnowledgeBaseRecord{}, err
	}
	updates := map[string]any{"space_id": strings.TrimSpace(input.SpaceID), "business_id": input.BusinessID, "name": strings.TrimSpace(input.Name), "description": strings.TrimSpace(input.Description), "repo_url": strings.TrimSpace(input.RepoURL), "branch": strings.TrimSpace(input.Branch), "provider": strings.TrimSpace(input.Provider), "token": strings.TrimSpace(input.Token), "updated_at": time.Now().UTC()}
	if strings.TrimSpace(input.Branch) == "" {
		updates["branch"] = "main"
	}
	if strings.TrimSpace(input.Provider) == "" {
		updates["provider"] = "gitlab"
	}
	if err := r.db.WithContext(ctx).Table("knowledge_bases").Where("id = ?", current.ID).Updates(updates).Error; err != nil {
		return KnowledgeBaseRecord{}, err
	}
	return r.Get(ctx, current.ID)
}

func (r *sqlKnowledgeBaseRepository) Delete(ctx context.Context, id string) error {
	res := r.db.WithContext(ctx).Table("knowledge_bases").Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).Update("deleted_at", time.Now().UTC())
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrKnowledgeBaseNotFound
	}
	return nil
}

// GetProjectIDByKnowledgeBaseID 反查 KB 所属 project（KB id 存于 projects.extra JSONB）。
// 空 kbID 直接返回空；KB 未绑定到任何 active 项目时返回空字符串 + nil；
// 查询出错返回 error。
func (r *sqlKnowledgeBaseRepository) GetProjectIDByKnowledgeBaseID(ctx context.Context, knowledgeBaseID string) (string, error) {
	if r == nil || r.db == nil {
		return "", nil
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	if kbID == "" {
		return "", nil
	}
	var row struct {
		ID string `gorm:"column:id"`
	}
	err := r.db.WithContext(ctx).
		Table("projects").
		Select("id").
		Where("extra ->> 'knowledgeBaseId' = ? AND deleted_at IS NULL", kbID).
		Limit(1).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(row.ID), nil
}

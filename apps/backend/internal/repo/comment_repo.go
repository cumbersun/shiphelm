package repo

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"
)

var (
	ErrCommentNotFound                = errors.New("comment not found")
	ErrCommentRepositoryNotConfigured = errors.New("comment repository is not configured")
)

// CommentRepository 评论数据访问接口。
type CommentRepository interface {
	List(ctx context.Context, filter CommentListFilter) ([]CommentRecord, int, error)
	Get(ctx context.Context, id string) (CommentRecord, error)
	Create(ctx context.Context, input CreateCommentInput) (CommentRecord, error)
	Update(ctx context.Context, input UpdateCommentInput) (CommentRecord, error)
	SoftDelete(ctx context.Context, id, deletedBy string) error
}

// CommentListFilter 评论列表查询过滤。
type CommentListFilter struct {
	EntityType string // 可选：requirement/card/project/issue
	EntityID   string // 可选：挂载实体 ID
	ParentID   string // 空=顶层评论；传 comment id 查楼中楼
	Offset     int
	Limit      int
}

// CommentRecord 评论记录。
type CommentRecord struct {
	ID               string
	EntityType       string
	EntityID         string
	ParentID         string // 空=顶层
	Content          string
	MentionedUserIDs []string
	CreatedBy        string
	UpdatedBy        string
	CreatedAt        time.Time
	UpdatedAt        time.Time
	ReplyCount       int // 仅顶层评论有效
}

// CreateCommentInput 创建评论参数。
type CreateCommentInput struct {
	EntityType       string
	EntityID         string
	ParentID         string // 空=顶层
	Content          string
	MentionedUserIDs []string
	CreatedBy        string
}

// UpdateCommentInput 编辑评论参数。
type UpdateCommentInput struct {
	ID               string
	Content          string // 空=不更新
	MentionedUserIDs []string
	UpdatedBy        string
}

// ─── GORM 行结构 ─────────────────────────────────────────

type commentRow struct {
	ID               string          `gorm:"column:id" db:"id"`
	EntityType       string          `gorm:"column:entity_type" db:"entity_type"`
	EntityID         string          `gorm:"column:entity_id" db:"entity_id"`
	ParentID         *string         `gorm:"column:parent_id" db:"parent_id"`
	Content          string          `gorm:"column:content" db:"content"`
	MentionedUserIDs pq.StringArray  `gorm:"column:mentioned_user_ids;type:uuid[]" db:"mentioned_user_ids"`
	CreatedBy        string          `gorm:"column:created_by" db:"created_by"`
	UpdatedBy        *string         `gorm:"column:updated_by" db:"updated_by"`
	CreatedAt        time.Time       `gorm:"column:created_at" db:"created_at"`
	UpdatedAt        time.Time       `gorm:"column:updated_at" db:"updated_at"`
}

func (commentRow) TableName() string {
	return "requirement_comments"
}

func (r commentRow) toRecord() CommentRecord {
	rec := CommentRecord{
		ID:               r.ID,
		EntityType:       r.EntityType,
		EntityID:         r.EntityID,
		Content:          r.Content,
		MentionedUserIDs: []string(r.MentionedUserIDs),
		CreatedBy:        r.CreatedBy,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
	if r.ParentID != nil {
		rec.ParentID = *r.ParentID
	}
	if r.UpdatedBy != nil {
		rec.UpdatedBy = *r.UpdatedBy
	}
	if rec.MentionedUserIDs == nil {
		rec.MentionedUserIDs = []string{}
	}
	return rec
}

// ─── 实现 ─────────────────────────────────────────

type sqlCommentRepository struct {
	db *gorm.DB
}

// NewCommentRepository 创建评论 Repository。db 为 nil 时返回 nil。
func NewCommentRepository(db *gorm.DB) CommentRepository {
	if db == nil {
		return nil
	}
	return &sqlCommentRepository{db: db}
}

func (r *sqlCommentRepository) List(ctx context.Context, filter CommentListFilter) ([]CommentRecord, int, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrCommentRepositoryNotConfigured
	}

	base := r.db.WithContext(ctx).Table("requirement_comments").
		Where("deleted_at IS NULL")
	if strings.TrimSpace(filter.EntityType) != "" {
		base = base.Where("entity_type = ?", strings.TrimSpace(filter.EntityType))
	}
	if strings.TrimSpace(filter.EntityID) != "" {
		base = base.Where("entity_id = ?", strings.TrimSpace(filter.EntityID))
	}

	if filter.ParentID != "" {
		base = base.Where("parent_id = ?", filter.ParentID)
	} else {
		base = base.Where("parent_id IS NULL")
	}

	// 总数
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []CommentRecord{}, 0, nil
	}

	// 分页查询
	rows := make([]commentRow, 0)
	query := base.Order("created_at DESC").
		Offset(filter.Offset).Limit(filter.Limit)
	if err := query.Find(&rows).Error; err != nil {
		return nil, 0, err
	}

	records := make([]CommentRecord, 0, len(rows))
	for _, row := range rows {
		records = append(records, row.toRecord())
	}

	// 回复计数（仅顶层评论）
	if filter.ParentID == "" && len(records) > 0 {
		replyCounts, err := r.countReplies(ctx, records)
		if err == nil {
			for i := range records {
				records[i].ReplyCount = replyCounts[records[i].ID]
			}
		}
	}

	return records, int(total), nil
}

func (r *sqlCommentRepository) Get(ctx context.Context, id string) (CommentRecord, error) {
	if r == nil || r.db == nil {
		return CommentRecord{}, ErrCommentRepositoryNotConfigured
	}

	var row commentRow
	err := r.db.WithContext(ctx).
		Where("id = ? AND deleted_at IS NULL", strings.TrimSpace(id)).
		First(&row).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return CommentRecord{}, ErrCommentNotFound
		}
		return CommentRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlCommentRepository) Create(ctx context.Context, input CreateCommentInput) (CommentRecord, error) {
	if r == nil || r.db == nil {
		return CommentRecord{}, ErrCommentRepositoryNotConfigured
	}

	now := time.Now().UTC()
	row := commentRow{
		ID:               uuid.NewString(),
		EntityType:       input.EntityType,
		EntityID:         input.EntityID,
		Content:          input.Content,
		MentionedUserIDs: dedupUserIDs(input.MentionedUserIDs),
		CreatedBy:        input.CreatedBy,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	if input.ParentID != "" {
		pid := input.ParentID
		row.ParentID = &pid
	}

	if err := r.db.WithContext(ctx).Create(&row).Error; err != nil {
		return CommentRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlCommentRepository) Update(ctx context.Context, input UpdateCommentInput) (CommentRecord, error) {
	if r == nil || r.db == nil {
		return CommentRecord{}, ErrCommentRepositoryNotConfigured
	}

	updates := map[string]any{
		"updated_at": time.Now().UTC(),
	}
	if input.Content != "" {
		updates["content"] = input.Content
	}
	if input.MentionedUserIDs != nil {
		updates["mentioned_user_ids"] = dedupUserIDs(input.MentionedUserIDs)
	}
	if input.UpdatedBy != "" {
		updates["updated_by"] = input.UpdatedBy
	}

	if err := r.db.WithContext(ctx).
		Table("requirement_comments").
		Where("id = ? AND deleted_at IS NULL", input.ID).
		Updates(updates).Error; err != nil {
		return CommentRecord{}, err
	}

	return r.Get(ctx, input.ID)
}

func (r *sqlCommentRepository) SoftDelete(ctx context.Context, id, deletedBy string) error {
	if r == nil || r.db == nil {
		return ErrCommentRepositoryNotConfigured
	}

	now := time.Now().UTC()
	result := r.db.WithContext(ctx).
		Table("requirement_comments").
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]any{
			"deleted_at": now,
			"updated_at": now,
			"updated_by": deletedBy,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return ErrCommentNotFound
	}
	return nil
}

// ─── 内部方法 ─────────────────────────────────────────

// countReplies 批量统计顶层评论的直接子评论数。
func (r *sqlCommentRepository) countReplies(ctx context.Context, topComments []CommentRecord) (map[string]int, error) {
	parentIDs := make([]string, 0, len(topComments))
	for _, c := range topComments {
		if c.ParentID == "" {
			parentIDs = append(parentIDs, c.ID)
		}
	}
	if len(parentIDs) == 0 {
		return map[string]int{}, nil
	}

	type replyCountRow struct {
		ParentID string
		Cnt      int
	}
	var counts []replyCountRow
	err := r.db.WithContext(ctx).Table("requirement_comments").
		Select("parent_id, count(*) as cnt").
		Where("parent_id IN ? AND deleted_at IS NULL", parentIDs).
		Group("parent_id").
		Scan(&counts).Error
	if err != nil {
		return nil, err
	}

	m := make(map[string]int, len(counts))
	for _, c := range counts {
		m[c.ParentID] = c.Cnt
	}
	return m, nil
}

// dedupUserIDs 去重 + trim + 过滤空串。
func dedupUserIDs(ids []string) pq.StringArray {
	if len(ids) == 0 {
		return pq.StringArray{}
	}
	seen := make(map[string]struct{}, len(ids))
	result := make(pq.StringArray, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		result = append(result, id)
	}
	return result
}

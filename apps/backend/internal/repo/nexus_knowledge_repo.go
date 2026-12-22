package repo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

var ErrKnowledgeMappingNotFound = errors.New("knowledge mapping not found")

type KnowledgeMappingRecord struct {
	ID              string
	ProjectID       string
	SkillID         string
	WikiID          string
	WikiName        string
	RetrievalPolicy map[string]any
	MaterialPolicy  map[string]any
	Enabled         bool
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type KnowledgeMappingRepository interface {
	GetForTask(ctx context.Context, projectID string, skillIDs []string) (KnowledgeMappingRecord, error)
	GetProjectDefault(ctx context.Context, projectID string) (KnowledgeMappingRecord, error)
	UpsertProjectDefault(ctx context.Context, rec KnowledgeMappingRecord) (KnowledgeMappingRecord, error)
	ListEnabledMappings(ctx context.Context) ([]KnowledgeMappingRecord, error)
	UpsertStandaloneWikiVisibility(ctx context.Context, wikiID string, businessIDs []string) error
	DeleteStandaloneWikiVisibility(ctx context.Context, wikiID string) error
	DeleteWikiMappings(ctx context.Context, wikiID string) error
}

type knowledgeMappingRow struct {
	ID              string         `gorm:"column:id"`
	ProjectID       sql.NullString `gorm:"column:project_id"`
	SkillID         sql.NullString `gorm:"column:skill_id"`
	WikiID          string         `gorm:"column:wiki_id"`
	WikiName        string         `gorm:"column:wiki_name"`
	RetrievalPolicy []byte         `gorm:"column:retrieval_policy"`
	MaterialPolicy  []byte         `gorm:"column:material_policy"`
	Enabled         bool           `gorm:"column:enabled"`
	CreatedAt       time.Time      `gorm:"column:created_at"`
	UpdatedAt       time.Time      `gorm:"column:updated_at"`
}

func (r knowledgeMappingRow) toRecord() KnowledgeMappingRecord {
	return KnowledgeMappingRecord{
		ID:              r.ID,
		ProjectID:       nullableRepoString(r.ProjectID),
		SkillID:         nullableRepoString(r.SkillID),
		WikiID:          r.WikiID,
		WikiName:        r.WikiName,
		RetrievalPolicy: unmarshalJSONMap(r.RetrievalPolicy),
		MaterialPolicy:  unmarshalJSONMap(r.MaterialPolicy),
		Enabled:         r.Enabled,
		CreatedAt:       r.CreatedAt,
		UpdatedAt:       r.UpdatedAt,
	}
}

type sqlKnowledgeMappingRepo struct{ db *gorm.DB }

func NewKnowledgeMappingRepository(db *gorm.DB) KnowledgeMappingRepository {
	if db == nil {
		return nil
	}
	return &sqlKnowledgeMappingRepo{db: db}
}

func (r *sqlKnowledgeMappingRepo) GetForTask(ctx context.Context, projectID string, skillIDs []string) (KnowledgeMappingRecord, error) {
	if r == nil || r.db == nil {
		return KnowledgeMappingRecord{}, ErrKnowledgeRepoNotConfigured
	}
	projectID = strings.TrimSpace(projectID)
	for _, skillID := range cleanStringList(skillIDs) {
		var row knowledgeMappingRow
		err := r.db.WithContext(ctx).Table("knowledge_source_mappings").
			Where("project_id = ? AND skill_id = ? AND enabled = TRUE", projectID, skillID).
			Order("updated_at DESC").
			Take(&row).Error
		if err == nil {
			return row.toRecord(), nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return KnowledgeMappingRecord{}, err
		}
	}

	var row knowledgeMappingRow
	err := r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("project_id = ? AND skill_id IS NULL AND enabled = TRUE", projectID).
		Order("updated_at DESC").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return KnowledgeMappingRecord{}, ErrKnowledgeMappingNotFound
	}
	if err != nil {
		return KnowledgeMappingRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlKnowledgeMappingRepo) GetProjectDefault(ctx context.Context, projectID string) (KnowledgeMappingRecord, error) {
	if r == nil || r.db == nil {
		return KnowledgeMappingRecord{}, ErrKnowledgeRepoNotConfigured
	}
	var row knowledgeMappingRow
	err := r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("project_id = ? AND skill_id IS NULL", strings.TrimSpace(projectID)).
		Order("enabled DESC, updated_at DESC").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return KnowledgeMappingRecord{}, ErrKnowledgeMappingNotFound
	}
	if err != nil {
		return KnowledgeMappingRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlKnowledgeMappingRepo) UpsertProjectDefault(ctx context.Context, rec KnowledgeMappingRecord) (KnowledgeMappingRecord, error) {
	if r == nil || r.db == nil {
		return KnowledgeMappingRecord{}, ErrKnowledgeRepoNotConfigured
	}
	now := time.Now().UTC()
	projectID := strings.TrimSpace(rec.ProjectID)
	wikiID := strings.TrimSpace(rec.WikiID)
	updates := map[string]any{
		"wiki_id":          wikiID,
		"wiki_name":        strings.TrimSpace(rec.WikiName),
		"retrieval_policy": marshalJSONMap(rec.RetrievalPolicy),
		"material_policy":  marshalJSONMap(rec.MaterialPolicy),
		"enabled":          rec.Enabled,
		"updated_at":       now,
	}

	var existing knowledgeMappingRow
	err := r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("project_id = ? AND skill_id IS NULL", projectID).
		Order("enabled DESC, updated_at DESC").
		Take(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if err2 := r.db.WithContext(ctx).Table("knowledge_source_mappings").
			Where("project_id = ? AND skill_id IS NULL AND enabled = TRUE", projectID).
			Updates(map[string]any{"enabled": false, "updated_at": now}).Error; err2 != nil {
			return KnowledgeMappingRecord{}, err2
		}
		row := knowledgeMappingRow{
			ID:              uuid.NewString(),
			ProjectID:       nullRepoString(projectID),
			SkillID:         sql.NullString{},
			WikiID:          wikiID,
			WikiName:        strings.TrimSpace(rec.WikiName),
			RetrievalPolicy: marshalJSONMap(rec.RetrievalPolicy),
			MaterialPolicy:  marshalJSONMap(rec.MaterialPolicy),
			Enabled:         rec.Enabled,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		if err2 := r.db.WithContext(ctx).Table("knowledge_source_mappings").Create(&row).Error; err2 != nil {
			return KnowledgeMappingRecord{}, err2
		}
		return row.toRecord(), nil
	}
	if err != nil {
		return KnowledgeMappingRecord{}, err
	}
	if err2 := r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("project_id = ? AND skill_id IS NULL AND id <> ? AND enabled = TRUE", projectID, existing.ID).
		Updates(map[string]any{"enabled": false, "updated_at": now}).Error; err2 != nil {
		return KnowledgeMappingRecord{}, err2
	}
	if err2 := r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("id = ?", existing.ID).Updates(updates).Error; err2 != nil {
		return KnowledgeMappingRecord{}, err2
	}
	return r.getMappingByID(ctx, existing.ID)
}

func (r *sqlKnowledgeMappingRepo) getMappingByID(ctx context.Context, id string) (KnowledgeMappingRecord, error) {
	var row knowledgeMappingRow
	err := r.db.WithContext(ctx).Table("knowledge_source_mappings").Where("id = ?", strings.TrimSpace(id)).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return KnowledgeMappingRecord{}, ErrKnowledgeMappingNotFound
	}
	if err != nil {
		return KnowledgeMappingRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlKnowledgeMappingRepo) ListEnabledMappings(ctx context.Context) ([]KnowledgeMappingRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrKnowledgeRepoNotConfigured
	}
	var rows []knowledgeMappingRow
	if err := r.db.WithContext(ctx).
		Table("knowledge_source_mappings").
		Where("enabled = TRUE").
		Order("updated_at DESC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]KnowledgeMappingRecord, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toRecord())
	}
	return out, nil
}

// UpsertStandaloneWikiVisibility 把"独立 wiki"(未绑定项目)的业务线 ID 列表持久化到
// knowledge_source_mappings 表中以 project_id IS NULL 表示的"独立可见性"行。
// 该方法使用 retrieval_policy JSONB 中的 "standalone_business_ids" 字段作为侧载存储,
// 不需要新建表(满足 plan 里的"零迁移"约束)。
// 每个 wiki 只允许一个独立可见性行;重复 upsert 会覆盖前一次的 businessIds。
func (r *sqlKnowledgeMappingRepo) UpsertStandaloneWikiVisibility(ctx context.Context, wikiID string, businessIDs []string) error {
	if r == nil || r.db == nil {
		return ErrKnowledgeRepoNotConfigured
	}
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil
	}
	cleaned := cleanStringList(businessIDs)
	now := time.Now().UTC()
	payload, err := json.Marshal(map[string]any{
		"standalone_business_ids": cleaned,
	})
	if err != nil {
		return err
	}
	var existing knowledgeMappingRow
	err = r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("wiki_id = ? AND project_id IS NULL AND skill_id IS NULL", wikiID).
		Order("updated_at DESC").
		Take(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row := knowledgeMappingRow{
			ID:              uuid.NewString(),
			ProjectID:       sql.NullString{},
			SkillID:         sql.NullString{},
			WikiID:          wikiID,
			WikiName:        "",
			RetrievalPolicy: payload,
			MaterialPolicy:  []byte(`{}`),
			Enabled:         true,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		return r.db.WithContext(ctx).Table("knowledge_source_mappings").Create(&row).Error
	}
	if err != nil {
		return err
	}
	updates := map[string]any{
		"retrieval_policy": payload,
		"enabled":          true,
		"updated_at":       now,
	}
	return r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("id = ?", existing.ID).
		Updates(updates).Error
}

// DeleteStandaloneWikiVisibility 移除独立 wiki 的可见性行。
// wiki 不存在或已绑定项目时该方法是 no-op。
func (r *sqlKnowledgeMappingRepo) DeleteStandaloneWikiVisibility(ctx context.Context, wikiID string) error {
	if r == nil || r.db == nil {
		return ErrKnowledgeRepoNotConfigured
	}
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("wiki_id = ? AND project_id IS NULL AND skill_id IS NULL", wikiID).
		Delete(&knowledgeMappingRow{}).Error
}

// DeleteWikiMappings 移除某个 Nexus wiki 的所有本地绑定关系。
// 删除远端 wiki 后必须清理项目默认绑定,否则项目详情仍会展示已删除的 wiki。
func (r *sqlKnowledgeMappingRepo) DeleteWikiMappings(ctx context.Context, wikiID string) error {
	if r == nil || r.db == nil {
		return ErrKnowledgeRepoNotConfigured
	}
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return nil
	}
	return r.db.WithContext(ctx).Table("knowledge_source_mappings").
		Where("wiki_id = ?", wikiID).
		Delete(&knowledgeMappingRow{}).Error
}

func unmarshalJSONMap(raw []byte) map[string]any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out == nil {
		return map[string]any{}
	}
	return out
}

func marshalJSONMap(value map[string]any) []byte {
	if value == nil {
		value = map[string]any{}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return []byte(`{}`)
	}
	return raw
}

func nullableRepoString(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func nullRepoString(value string) sql.NullString {
	value = strings.TrimSpace(value)
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

func cleanStringList(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	return out
}

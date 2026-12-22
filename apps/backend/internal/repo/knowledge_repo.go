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

var (
	ErrKnowledgeSourceNotFound    = errors.New("knowledge source not found")
	ErrKnowledgeDocumentNotFound  = errors.New("knowledge document not found")
	ErrKnowledgeTraceNotFound     = errors.New("knowledge trace not found")
	ErrKnowledgeRepoNotConfigured = errors.New("knowledge repository not configured")
)

// ---- 输入/记录结构体 ----

type UpsertKnowledgeSourceInput struct {
	ProjectID string
	RepoURL   string
	Branch    string
	Provider  string
}

type KnowledgeSourceRecord struct {
	ID           string
	ProjectID    string
	RepoURL      string
	Branch       string
	Provider     string
	SyncStatus   string
	LastSyncedAt *time.Time
	LastCommit   string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type UpsertDocumentInput struct {
	ProjectID       string
	SourceID        string
	DocType         string
	TraceID         string
	Path            string
	Title           string
	Summary         string
	Tags            []string
	ContentRaw      string
	ContentRendered string
	SourceCommit    string
}

type DocRecord struct {
	ID              string
	ProjectID       string
	SourceID        string
	DocType         string
	TraceID         string
	Path            string
	Title           string
	Summary         string
	Tags            []string
	ContentRaw      string
	ContentRendered string
	SourceCommit    string
	UpdatedAt       time.Time
	CreatedAt       time.Time
}

type DocListFilter struct {
	DocType  string
	TraceID  string
	Keyword  string
	Page     int
	PageSize int
}

type UpsertTraceInput struct {
	ProjectID string
	SourceID  string
	TraceID   string
	Title     string
	Status    string
	Roles     []string
	TracePath string
	StateJSON map[string]any
}

type TraceRecord struct {
	ID        string
	ProjectID string
	SourceID  string
	TraceID   string
	Title     string
	Status    string
	Roles     []string
	TracePath string
	StateJSON map[string]any
	UpdatedAt time.Time
	CreatedAt time.Time
}

type TraceListFilter struct {
	Status   string
	Keyword  string
	Page     int
	PageSize int
}

// ---- 接口定义 ----

type KnowledgeSourceRepository interface {
	Upsert(ctx context.Context, input UpsertKnowledgeSourceInput) (KnowledgeSourceRecord, error)
	GetByProjectID(ctx context.Context, projectID string) (KnowledgeSourceRecord, error)
	UpdateSyncStatus(ctx context.Context, id, status, commit string, syncedAt *time.Time) error
}

type KnowledgeDocumentRepository interface {
	UpsertBatch(ctx context.Context, docs []UpsertDocumentInput) error
	ListByProject(ctx context.Context, projectID string, filter DocListFilter) ([]DocRecord, int64, error)
	GetByID(ctx context.Context, id string) (DocRecord, error)
	CountByProject(ctx context.Context, projectID string) (int64, error)
	ListByTrace(ctx context.Context, projectID, traceID string) ([]DocRecord, error)
}

type KnowledgeTraceRepository interface {
	UpsertBatch(ctx context.Context, traces []UpsertTraceInput) error
	ListByProject(ctx context.Context, projectID string, filter TraceListFilter) ([]TraceRecord, int64, error)
	GetByTraceID(ctx context.Context, projectID, traceID string) (TraceRecord, error)
	CountByProject(ctx context.Context, projectID string) (int64, error)
	CountActiveByProject(ctx context.Context, projectID string) (int64, error)
}

// ---- GORM 行结构 ----

type knowledgeSourceRow struct {
	ID           string         `gorm:"column:id"`
	ProjectID    string         `gorm:"column:project_id"`
	RepoURL      string         `gorm:"column:repo_url"`
	Branch       string         `gorm:"column:branch"`
	Provider     string         `gorm:"column:provider"`
	SyncStatus   string         `gorm:"column:sync_status"`
	LastSyncedAt sql.NullTime   `gorm:"column:last_synced_at"`
	LastCommit   sql.NullString `gorm:"column:last_commit"`
	CreatedAt    time.Time      `gorm:"column:created_at"`
	UpdatedAt    time.Time      `gorm:"column:updated_at"`
}

func (r knowledgeSourceRow) toRecord() KnowledgeSourceRecord {
	rec := KnowledgeSourceRecord{
		ID:         r.ID,
		ProjectID:  r.ProjectID,
		RepoURL:    r.RepoURL,
		Branch:     r.Branch,
		Provider:   r.Provider,
		SyncStatus: r.SyncStatus,
		LastCommit: r.LastCommit.String,
		CreatedAt:  r.CreatedAt,
		UpdatedAt:  r.UpdatedAt,
	}
	if r.LastSyncedAt.Valid {
		t := r.LastSyncedAt.Time
		rec.LastSyncedAt = &t
	}
	return rec
}

type knowledgeDocRow struct {
	ID              string    `gorm:"column:id"`
	ProjectID       string    `gorm:"column:project_id"`
	SourceID        string    `gorm:"column:source_id"`
	DocType         string    `gorm:"column:doc_type"`
	TraceID         string    `gorm:"column:trace_id"`
	Path            string    `gorm:"column:path"`
	Title           string    `gorm:"column:title"`
	Summary         string    `gorm:"column:summary"`
	TagsJSON        []byte    `gorm:"column:tags_json"`
	ContentRaw      string    `gorm:"column:content_raw"`
	ContentRendered string    `gorm:"column:content_rendered"`
	SourceCommit    string    `gorm:"column:source_commit"`
	UpdatedAt       time.Time `gorm:"column:updated_at"`
	CreatedAt       time.Time `gorm:"column:created_at"`
}

func (r knowledgeDocRow) toRecord() DocRecord {
	rec := DocRecord{
		ID:              r.ID,
		ProjectID:       r.ProjectID,
		SourceID:        r.SourceID,
		DocType:         r.DocType,
		TraceID:         r.TraceID,
		Path:            r.Path,
		Title:           r.Title,
		Summary:         r.Summary,
		ContentRaw:      r.ContentRaw,
		ContentRendered: r.ContentRendered,
		SourceCommit:    r.SourceCommit,
		UpdatedAt:       r.UpdatedAt,
		CreatedAt:       r.CreatedAt,
	}
	if len(r.TagsJSON) > 0 {
		_ = json.Unmarshal(r.TagsJSON, &rec.Tags)
	}
	if rec.Tags == nil {
		rec.Tags = []string{}
	}
	return rec
}

type knowledgeTraceRow struct {
	ID        string    `gorm:"column:id"`
	ProjectID string    `gorm:"column:project_id"`
	SourceID  string    `gorm:"column:source_id"`
	TraceID   string    `gorm:"column:trace_id"`
	Title     string    `gorm:"column:title"`
	Status    string    `gorm:"column:status"`
	RolesJSON []byte    `gorm:"column:roles_json"`
	TracePath string    `gorm:"column:trace_path"`
	StateJSON []byte    `gorm:"column:state_json"`
	UpdatedAt time.Time `gorm:"column:updated_at"`
	CreatedAt time.Time `gorm:"column:created_at"`
}

func (r knowledgeTraceRow) toRecord() TraceRecord {
	rec := TraceRecord{
		ID:        r.ID,
		ProjectID: r.ProjectID,
		SourceID:  r.SourceID,
		TraceID:   r.TraceID,
		Title:     r.Title,
		Status:    r.Status,
		TracePath: r.TracePath,
		UpdatedAt: r.UpdatedAt,
		CreatedAt: r.CreatedAt,
	}
	if len(r.RolesJSON) > 0 {
		_ = json.Unmarshal(r.RolesJSON, &rec.Roles)
	}
	if rec.Roles == nil {
		rec.Roles = []string{}
	}
	if len(r.StateJSON) > 0 {
		_ = json.Unmarshal(r.StateJSON, &rec.StateJSON)
	}
	if rec.StateJSON == nil {
		rec.StateJSON = map[string]any{}
	}
	return rec
}

// ---- KnowledgeSourceRepository 实现 ----

type sqlKnowledgeSourceRepo struct{ db *gorm.DB }

func NewKnowledgeSourceRepository(db *gorm.DB) KnowledgeSourceRepository {
	if db == nil {
		return nil
	}
	return &sqlKnowledgeSourceRepo{db: db}
}

func (r *sqlKnowledgeSourceRepo) Upsert(ctx context.Context, input UpsertKnowledgeSourceInput) (KnowledgeSourceRecord, error) {
	if r == nil || r.db == nil {
		return KnowledgeSourceRecord{}, ErrKnowledgeRepoNotConfigured
	}
	now := time.Now().UTC()
	branch := strings.TrimSpace(input.Branch)
	if branch == "" {
		branch = "main"
	}
	provider := strings.TrimSpace(input.Provider)
	if provider == "" {
		provider = "gitlab"
	}
	var existing knowledgeSourceRow
	err := r.db.WithContext(ctx).Table("project_knowledge_sources").
		Where("project_id = ?", strings.TrimSpace(input.ProjectID)).
		Take(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row := knowledgeSourceRow{
			ID:         uuid.NewString(),
			ProjectID:  strings.TrimSpace(input.ProjectID),
			RepoURL:    strings.TrimSpace(input.RepoURL),
			Branch:     branch,
			Provider:   provider,
			SyncStatus: "idle",
			CreatedAt:  now,
			UpdatedAt:  now,
		}
		if err2 := r.db.WithContext(ctx).Table("project_knowledge_sources").Create(&row).Error; err2 != nil {
			return KnowledgeSourceRecord{}, err2
		}
		return r.GetByProjectID(ctx, input.ProjectID)
	}
	if err != nil {
		return KnowledgeSourceRecord{}, err
	}
	updates := map[string]any{
		"repo_url":   strings.TrimSpace(input.RepoURL),
		"branch":     branch,
		"provider":   provider,
		"updated_at": now,
	}
	if err2 := r.db.WithContext(ctx).Table("project_knowledge_sources").
		Where("id = ?", existing.ID).Updates(updates).Error; err2 != nil {
		return KnowledgeSourceRecord{}, err2
	}
	return r.GetByProjectID(ctx, input.ProjectID)
}

func (r *sqlKnowledgeSourceRepo) GetByProjectID(ctx context.Context, projectID string) (KnowledgeSourceRecord, error) {
	if r == nil || r.db == nil {
		return KnowledgeSourceRecord{}, ErrKnowledgeRepoNotConfigured
	}
	var row knowledgeSourceRow
	err := r.db.WithContext(ctx).Table("project_knowledge_sources").
		Where("project_id = ?", strings.TrimSpace(projectID)).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return KnowledgeSourceRecord{}, ErrKnowledgeSourceNotFound
	}
	if err != nil {
		return KnowledgeSourceRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlKnowledgeSourceRepo) UpdateSyncStatus(ctx context.Context, id, status, commit string, syncedAt *time.Time) error {
	if r == nil || r.db == nil {
		return ErrKnowledgeRepoNotConfigured
	}
	updates := map[string]any{
		"sync_status": strings.TrimSpace(status),
		"last_commit": sql.NullString{String: strings.TrimSpace(commit), Valid: strings.TrimSpace(commit) != ""},
		"updated_at":  time.Now().UTC(),
	}
	if syncedAt != nil {
		updates["last_synced_at"] = sql.NullTime{Time: syncedAt.UTC(), Valid: true}
	}
	return r.db.WithContext(ctx).Table("project_knowledge_sources").
		Where("id = ?", strings.TrimSpace(id)).Updates(updates).Error
}

// ---- KnowledgeDocumentRepository 实现 ----

type sqlKnowledgeDocRepo struct{ db *gorm.DB }

func NewKnowledgeDocumentRepository(db *gorm.DB) KnowledgeDocumentRepository {
	if db == nil {
		return nil
	}
	return &sqlKnowledgeDocRepo{db: db}
}

func (r *sqlKnowledgeDocRepo) UpsertBatch(ctx context.Context, docs []UpsertDocumentInput) error {
	if r == nil || r.db == nil {
		return ErrKnowledgeRepoNotConfigured
	}
	if len(docs) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, d := range docs {
			tagsJSON, _ := json.Marshal(d.Tags)
			updates := map[string]any{
				"doc_type":         d.DocType,
				"trace_id":         d.TraceID,
				"title":            d.Title,
				"summary":          d.Summary,
				"tags_json":        tagsJSON,
				"content_raw":      d.ContentRaw,
				"content_rendered": d.ContentRendered,
				"source_commit":    d.SourceCommit,
				"updated_at":       now,
			}
			var existing knowledgeDocRow
			err := tx.Table("project_knowledge_documents").
				Where("source_id = ? AND path = ?", d.SourceID, d.Path).
				Take(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				row := knowledgeDocRow{
					ID:              uuid.NewString(),
					ProjectID:       d.ProjectID,
					SourceID:        d.SourceID,
					DocType:         d.DocType,
					TraceID:         d.TraceID,
					Path:            d.Path,
					Title:           d.Title,
					Summary:         d.Summary,
					TagsJSON:        tagsJSON,
					ContentRaw:      d.ContentRaw,
					ContentRendered: d.ContentRendered,
					SourceCommit:    d.SourceCommit,
					UpdatedAt:       now,
					CreatedAt:       now,
				}
				if err2 := tx.Table("project_knowledge_documents").Create(&row).Error; err2 != nil {
					return err2
				}
				continue
			}
			if err != nil {
				return err
			}
			if err2 := tx.Table("project_knowledge_documents").
				Where("id = ?", existing.ID).Updates(updates).Error; err2 != nil {
				return err2
			}
		}
		return nil
	})
}

func (r *sqlKnowledgeDocRepo) ListByProject(ctx context.Context, projectID string, filter DocListFilter) ([]DocRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrKnowledgeRepoNotConfigured
	}
	base := r.db.WithContext(ctx).Table("project_knowledge_documents").
		Where("project_id = ?", strings.TrimSpace(projectID))
	if filter.DocType != "" {
		base = base.Where("doc_type = ?", strings.TrimSpace(filter.DocType))
	}
	if filter.TraceID != "" {
		base = base.Where("trace_id = ?", strings.TrimSpace(filter.TraceID))
	}
	if filter.Keyword != "" {
		kw := "%" + strings.ToLower(strings.TrimSpace(filter.Keyword)) + "%"
		base = base.Where("LOWER(title) LIKE ? OR LOWER(path) LIKE ?", kw, kw)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, pageSize := filter.Page, filter.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	var rows []knowledgeDocRow
	if err := base.Order("updated_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	result := make([]DocRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, total, nil
}

func (r *sqlKnowledgeDocRepo) GetByID(ctx context.Context, id string) (DocRecord, error) {
	if r == nil || r.db == nil {
		return DocRecord{}, ErrKnowledgeRepoNotConfigured
	}
	var row knowledgeDocRow
	err := r.db.WithContext(ctx).Table("project_knowledge_documents").
		Where("id = ?", strings.TrimSpace(id)).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return DocRecord{}, ErrKnowledgeDocumentNotFound
	}
	if err != nil {
		return DocRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlKnowledgeDocRepo) CountByProject(ctx context.Context, projectID string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrKnowledgeRepoNotConfigured
	}
	var count int64
	err := r.db.WithContext(ctx).Table("project_knowledge_documents").
		Where("project_id = ?", strings.TrimSpace(projectID)).Count(&count).Error
	return count, err
}

func (r *sqlKnowledgeDocRepo) ListByTrace(ctx context.Context, projectID, traceID string) ([]DocRecord, error) {
	if r == nil || r.db == nil {
		return nil, ErrKnowledgeRepoNotConfigured
	}
	var rows []knowledgeDocRow
	err := r.db.WithContext(ctx).Table("project_knowledge_documents").
		Where("project_id = ? AND trace_id = ?", strings.TrimSpace(projectID), strings.TrimSpace(traceID)).
		Order("doc_type ASC").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	result := make([]DocRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, nil
}

// ---- KnowledgeTraceRepository 实现 ----

type sqlKnowledgeTraceRepo struct{ db *gorm.DB }

func NewKnowledgeTraceRepository(db *gorm.DB) KnowledgeTraceRepository {
	if db == nil {
		return nil
	}
	return &sqlKnowledgeTraceRepo{db: db}
}

func (r *sqlKnowledgeTraceRepo) UpsertBatch(ctx context.Context, traces []UpsertTraceInput) error {
	if r == nil || r.db == nil {
		return ErrKnowledgeRepoNotConfigured
	}
	if len(traces) == 0 {
		return nil
	}
	now := time.Now().UTC()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, t := range traces {
			rolesJSON, _ := json.Marshal(t.Roles)
			stateJSON, _ := json.Marshal(t.StateJSON)
			updates := map[string]any{
				"title":      t.Title,
				"status":     t.Status,
				"roles_json": rolesJSON,
				"trace_path": t.TracePath,
				"state_json": stateJSON,
				"updated_at": now,
			}
			var existing knowledgeTraceRow
			err := tx.Table("project_knowledge_traces").
				Where("source_id = ? AND trace_id = ?", t.SourceID, t.TraceID).
				Take(&existing).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				row := knowledgeTraceRow{
					ID:        uuid.NewString(),
					ProjectID: t.ProjectID,
					SourceID:  t.SourceID,
					TraceID:   t.TraceID,
					Title:     t.Title,
					Status:    t.Status,
					RolesJSON: rolesJSON,
					TracePath: t.TracePath,
					StateJSON: stateJSON,
					UpdatedAt: now,
					CreatedAt: now,
				}
				if err2 := tx.Table("project_knowledge_traces").Create(&row).Error; err2 != nil {
					return err2
				}
				continue
			}
			if err != nil {
				return err
			}
			if err2 := tx.Table("project_knowledge_traces").
				Where("id = ?", existing.ID).Updates(updates).Error; err2 != nil {
				return err2
			}
		}
		return nil
	})
}

func (r *sqlKnowledgeTraceRepo) ListByProject(ctx context.Context, projectID string, filter TraceListFilter) ([]TraceRecord, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrKnowledgeRepoNotConfigured
	}
	base := r.db.WithContext(ctx).Table("project_knowledge_traces").
		Where("project_id = ?", strings.TrimSpace(projectID))
	if filter.Status != "" {
		base = base.Where("status = ?", strings.TrimSpace(filter.Status))
	}
	if filter.Keyword != "" {
		kw := "%" + strings.ToLower(strings.TrimSpace(filter.Keyword)) + "%"
		base = base.Where("LOWER(title) LIKE ? OR LOWER(trace_id) LIKE ?", kw, kw)
	}
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page, pageSize := filter.Page, filter.PageSize
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	var rows []knowledgeTraceRow
	if err := base.Order("updated_at DESC").Offset((page - 1) * pageSize).Limit(pageSize).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	result := make([]TraceRecord, 0, len(rows))
	for _, row := range rows {
		result = append(result, row.toRecord())
	}
	return result, total, nil
}

func (r *sqlKnowledgeTraceRepo) GetByTraceID(ctx context.Context, projectID, traceID string) (TraceRecord, error) {
	if r == nil || r.db == nil {
		return TraceRecord{}, ErrKnowledgeRepoNotConfigured
	}
	var row knowledgeTraceRow
	err := r.db.WithContext(ctx).Table("project_knowledge_traces").
		Where("project_id = ? AND trace_id = ?", strings.TrimSpace(projectID), strings.TrimSpace(traceID)).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return TraceRecord{}, ErrKnowledgeTraceNotFound
	}
	if err != nil {
		return TraceRecord{}, err
	}
	return row.toRecord(), nil
}

func (r *sqlKnowledgeTraceRepo) CountByProject(ctx context.Context, projectID string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrKnowledgeRepoNotConfigured
	}
	var count int64
	err := r.db.WithContext(ctx).Table("project_knowledge_traces").
		Where("project_id = ?", strings.TrimSpace(projectID)).Count(&count).Error
	return count, err
}

func (r *sqlKnowledgeTraceRepo) CountActiveByProject(ctx context.Context, projectID string) (int64, error) {
	if r == nil || r.db == nil {
		return 0, ErrKnowledgeRepoNotConfigured
	}
	activeStatuses := []string{"proposed", "traced", "coding", "qa"}
	var count int64
	err := r.db.WithContext(ctx).Table("project_knowledge_traces").
		Where("project_id = ? AND status IN ?", strings.TrimSpace(projectID), activeStatuses).
		Count(&count).Error
	return count, err
}

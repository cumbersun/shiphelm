package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// agentProjectKnowledgeMappingRepository keeps project creation and its Nexus
// mapping in the Agent action transaction. Its default-mapping write uses
// explicit JSONB casts because []byte values are encoded as binary parameters
// by the transaction connection and PostgreSQL rejects them with SQLSTATE 22P02.
type agentProjectKnowledgeMappingRepository struct {
	repo.KnowledgeMappingRepository
	db *gorm.DB
}

func newAgentProjectKnowledgeMappingRepository(db *gorm.DB) repo.KnowledgeMappingRepository {
	if db == nil {
		return nil
	}
	return &agentProjectKnowledgeMappingRepository{
		KnowledgeMappingRepository: repo.NewKnowledgeMappingRepository(db),
		db:                         db,
	}
}

func (r *agentProjectKnowledgeMappingRepository) UpsertProjectDefault(ctx context.Context, record repo.KnowledgeMappingRecord) (repo.KnowledgeMappingRecord, error) {
	if r == nil || r.db == nil || r.KnowledgeMappingRepository == nil {
		return repo.KnowledgeMappingRecord{}, repo.ErrKnowledgeRepoNotConfigured
	}
	retrievalPolicy, err := agentProjectMappingJSON(record.RetrievalPolicy)
	if err != nil {
		return repo.KnowledgeMappingRecord{}, err
	}
	materialPolicy, err := agentProjectMappingJSON(record.MaterialPolicy)
	if err != nil {
		return repo.KnowledgeMappingRecord{}, err
	}

	projectID := strings.TrimSpace(record.ProjectID)
	now := time.Now().UTC()
	existing, err := r.KnowledgeMappingRepository.GetProjectDefault(ctx, projectID)
	if err == nil {
		if err := r.db.WithContext(ctx).Exec(`
			UPDATE knowledge_source_mappings
			SET wiki_id = ?, wiki_name = ?, retrieval_policy = CAST(? AS jsonb),
				material_policy = CAST(? AS jsonb), enabled = ?, updated_at = ?
			WHERE id = ?`,
			strings.TrimSpace(record.WikiID), strings.TrimSpace(record.WikiName),
			retrievalPolicy, materialPolicy, record.Enabled, now, existing.ID,
		).Error; err != nil {
			return repo.KnowledgeMappingRecord{}, err
		}
		return r.KnowledgeMappingRepository.GetProjectDefault(ctx, projectID)
	}
	if !errors.Is(err, repo.ErrKnowledgeMappingNotFound) {
		return repo.KnowledgeMappingRecord{}, err
	}

	if err := r.db.WithContext(ctx).Exec(`
		UPDATE knowledge_source_mappings
		SET enabled = FALSE, updated_at = ?
		WHERE project_id = ? AND skill_id IS NULL AND enabled = TRUE`,
		now, projectID,
	).Error; err != nil {
		return repo.KnowledgeMappingRecord{}, err
	}

	created := repo.KnowledgeMappingRecord{
		ID:              uuid.NewString(),
		ProjectID:       projectID,
		WikiID:          strings.TrimSpace(record.WikiID),
		WikiName:        strings.TrimSpace(record.WikiName),
		RetrievalPolicy: record.RetrievalPolicy,
		MaterialPolicy:  record.MaterialPolicy,
		Enabled:         record.Enabled,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := r.db.WithContext(ctx).Exec(`
		INSERT INTO knowledge_source_mappings (
			id, project_id, skill_id, wiki_id, wiki_name,
			retrieval_policy, material_policy, enabled, created_at, updated_at
		) VALUES (?, ?, NULL, ?, ?, CAST(? AS jsonb), CAST(? AS jsonb), ?, ?, ?)`,
		created.ID, created.ProjectID, created.WikiID, created.WikiName,
		retrievalPolicy, materialPolicy, created.Enabled, created.CreatedAt, created.UpdatedAt,
	).Error; err != nil {
		return repo.KnowledgeMappingRecord{}, err
	}
	return created, nil
}

func agentProjectMappingJSON(value map[string]any) (string, error) {
	if value == nil {
		value = map[string]any{}
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

package logic

import (
	"fmt"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func knowledgeBaseToResponse(row repo.KnowledgeBaseRecord) *types.KnowledgeBase {
	return &types.KnowledgeBase{
		ID:          row.ID,
		SpaceID:     row.SpaceID,
		BusinessID:  row.BusinessID,
		Name:        row.Name,
		Description: row.Description,
		RepoURL:     row.RepoURL,
		Branch:      row.Branch,
		Provider:    row.Provider,
		HasToken:    strings.TrimSpace(row.Token) != "",
		CreatedAt:   row.CreatedAt.UTC().Unix(),
		UpdatedAt:   row.UpdatedAt.UTC().Unix(),
	}
}

func (l *LifecycleAPILogic) ListKnowledgeBases(spaceID string, businessID string, keyword string) (*types.KnowledgeBasesResponse, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	rows, err := l.svcCtx.KnowledgeBaseRepo.List(l.ctx, repo.KnowledgeBaseListFilter{SpaceID: strings.TrimSpace(spaceID), BusinessID: strings.TrimSpace(businessID), Keyword: strings.TrimSpace(keyword)})
	if err != nil {
		return nil, err
	}
	out := &types.KnowledgeBasesResponse{List: make([]types.KnowledgeBase, 0, len(rows))}
	for _, row := range rows {
		out.List = append(out.List, *knowledgeBaseToResponse(row))
	}
	return out, nil
}

func (l *LifecycleAPILogic) CreateKnowledgeBase(req *types.CreateKnowledgeBaseRequest) (*types.KnowledgeBase, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	if strings.TrimSpace(req.SpaceID) == "" {
		return nil, fmt.Errorf("spaceId is required")
	}
	if strings.TrimSpace(req.BusinessID) == "" {
		return nil, fmt.Errorf("businessId is required")
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, fmt.Errorf("name is required")
	}
	if strings.TrimSpace(req.RepoURL) == "" {
		return nil, fmt.Errorf("repoUrl is required")
	}
	row, err := l.svcCtx.KnowledgeBaseRepo.Create(l.ctx, repo.CreateKnowledgeBaseInput{SpaceID: req.SpaceID, BusinessID: req.BusinessID, Name: req.Name, Description: req.Description, RepoURL: req.RepoURL, Branch: req.Branch, Provider: req.Provider, Token: req.Token})
	if err != nil {
		return nil, err
	}
	return knowledgeBaseToResponse(row), nil
}

func (l *LifecycleAPILogic) GetKnowledgeBase(id string) (*types.KnowledgeBase, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	row, err := l.svcCtx.KnowledgeBaseRepo.Get(l.ctx, strings.TrimSpace(id))
	if err == repo.ErrKnowledgeBaseNotFound {
		return nil, fmt.Errorf("knowledge base not found")
	}
	if err != nil {
		return nil, err
	}
	return knowledgeBaseToResponse(row), nil
}

func (l *LifecycleAPILogic) PatchKnowledgeBase(id string, req *types.PatchKnowledgeBaseRequest) (*types.KnowledgeBase, error) {
	if l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	current, err := l.svcCtx.KnowledgeBaseRepo.Get(l.ctx, strings.TrimSpace(id))
	if err == repo.ErrKnowledgeBaseNotFound {
		return nil, fmt.Errorf("knowledge base not found")
	}
	if err != nil {
		return nil, err
	}
	input := repo.UpdateKnowledgeBaseInput{ID: current.ID, SpaceID: current.SpaceID, BusinessID: current.BusinessID, Name: current.Name, Description: current.Description, RepoURL: current.RepoURL, Branch: current.Branch, Provider: current.Provider, Token: current.Token}
	if req.SpaceID != nil {
		input.SpaceID = strings.TrimSpace(*req.SpaceID)
	}
	if req.BusinessID != nil {
		input.BusinessID = strings.TrimSpace(*req.BusinessID)
	}
	if req.Name != nil {
		input.Name = strings.TrimSpace(*req.Name)
	}
	if req.Description != nil {
		input.Description = strings.TrimSpace(*req.Description)
	}
	if req.RepoURL != nil {
		input.RepoURL = strings.TrimSpace(*req.RepoURL)
	}
	if req.Branch != nil {
		input.Branch = strings.TrimSpace(*req.Branch)
	}
	if req.Provider != nil {
		input.Provider = strings.TrimSpace(*req.Provider)
	}
	if req.Token != nil {
		input.Token = strings.TrimSpace(*req.Token)
	}
	updated, err := l.svcCtx.KnowledgeBaseRepo.Update(l.ctx, input)
	if err != nil {
		return nil, err
	}
	return knowledgeBaseToResponse(updated), nil
}

func (l *LifecycleAPILogic) DeleteKnowledgeBase(id string) error {
	if l.svcCtx == nil || l.svcCtx.KnowledgeBaseRepo == nil {
		return fmt.Errorf("database not configured")
	}
	err := l.svcCtx.KnowledgeBaseRepo.Delete(l.ctx, strings.TrimSpace(id))
	if err == repo.ErrKnowledgeBaseNotFound {
		return fmt.Errorf("knowledge base not found")
	}
	return err
}

func (l *LifecycleAPILogic) PatchProjectKnowledgeBase(projectID, knowledgeBaseID string) (*types.ProjectKnowledgeBaseResponse, error) {
	if l.svcCtx == nil || l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	current, err := l.svcCtx.ProjectRepo.Get(l.ctx, strings.TrimSpace(projectID))
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	ownerUserIDs := resolveProjectOwnerUserIDsFromRecord(current)
	updated, err := l.svcCtx.ProjectRepo.Update(l.ctx, repo.UpdateProjectInput{ID: current.ID, Name: current.Name, Description: current.Description, SpaceID: current.SpaceID, BusinessID: current.BusinessID, ProjectType: current.ProjectType, Priority: current.Priority, Status: current.Status, OwnerUserID: current.OwnerUserID, PlannedDeliveryDate: parseProjectDateString(current.PlannedDeliveryDate), ApprovalDate: parseProjectDateString(current.ApprovalDate), UpdatedBy: strings.TrimSpace(l.resolveActorUserID("")), ExtraPayload: buildProjectExtraPayloadWithMilestone(ownerUserIDs, knowledgeBaseID, resolveProjectMilestoneFromRecord(current))})
	if err != nil {
		return nil, mapProjectRepoLogicError(err)
	}
	return &types.ProjectKnowledgeBaseResponse{KnowledgeBaseID: resolveProjectKnowledgeBaseIDFromRecord(updated)}, nil
}

func parseProjectDateString(raw string) *time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parsed, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return nil
	}
	return &parsed
}

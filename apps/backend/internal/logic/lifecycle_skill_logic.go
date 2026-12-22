package logic

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/types"
)

func (l *LifecycleAPILogic) ListSkills(status, category, visibility string) (*types.LifecycleSkillLibraryResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	filter := model.SkillsFilter{
		Status:     strings.TrimSpace(status),
		Category:   strings.TrimSpace(category),
		Visibility: strings.TrimSpace(visibility),
	}
	total, err := l.svcCtx.SkillsModel.Count(l.ctx, filter)
	if err != nil {
		return nil, err
	}

	resp := &types.LifecycleSkillLibraryResponse{
		Total: total,
		List:  []types.LifecycleSkillLibraryItem{},
	}
	if total == 0 {
		return resp, nil
	}

	rows, err := l.svcCtx.SkillsModel.FindList(l.ctx, filter, 0, int(total))
	if err != nil {
		return nil, err
	}

	resp.Total = 0
	resp.List = make([]types.LifecycleSkillLibraryItem, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(row.Visibility.String), "PRIVATE") {
			continue
		}
		displayName := strings.TrimSpace(row.DisplayName.String)
		if displayName == "" {
			displayName = row.Name
		}
		resp.List = append(resp.List, types.LifecycleSkillLibraryItem{
			ID:                          row.Id,
			SkillKey:                    row.SkillKey,
			Name:                        row.Name,
			DisplayName:                 displayName,
			Category:                    strings.TrimSpace(row.Category.String),
			Description:                 strings.TrimSpace(row.Description.String),
			Version:                     row.Version,
			Status:                      row.Status,
			Visibility:                  strings.TrimSpace(row.Visibility.String),
			TimeoutSeconds:              row.TimeoutSeconds,
			ApplicableAudienceScenarios: strings.TrimSpace(row.ApplicableAudienceScenarios.String),
			UsageFlow:                   strings.TrimSpace(row.UsageFlow.String),
		})
	}
	resp.Total = int64(len(resp.List))

	return resp, nil
}

func (l *LifecycleAPILogic) ListAccessibleSkills() (*types.LifecycleSkillLibraryResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()

	authorizedIDs, err := l.authorizedSkillIDs("", userID, isAdmin, true)
	if err != nil {
		return nil, err
	}

	if authorizedIDs != nil && len(authorizedIDs) == 0 {
		return &types.LifecycleSkillLibraryResponse{Total: 0, List: []types.LifecycleSkillLibraryItem{}}, nil
	}

	type skillRow struct {
		ID                          string         `gorm:"column:id"`
		SkillKey                    string         `gorm:"column:skill_key"`
		Name                        string         `gorm:"column:name"`
		DisplayName                 sql.NullString `gorm:"column:display_name"`
		Category                    sql.NullString `gorm:"column:category"`
		Description                 sql.NullString `gorm:"column:description"`
		Version                     string         `gorm:"column:version"`
		Status                      string         `gorm:"column:status"`
		Visibility                  sql.NullString `gorm:"column:visibility"`
		TimeoutSeconds              int64          `gorm:"column:timeout_seconds"`
		ApplicableAudienceScenarios sql.NullString `gorm:"column:applicable_audience_scenarios"`
		UsageFlow                   sql.NullString `gorm:"column:usage_flow"`
	}

	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("skills").
		Select("id, skill_key, name, display_name, category, description, version, status, visibility, timeout_seconds, applicable_audience_scenarios, usage_flow").
		Where("deleted_at IS NULL AND status = 'ACTIVE'")

	if authorizedIDs != nil {
		ids := make([]string, 0, len(authorizedIDs))
		for id := range authorizedIDs {
			ids = append(ids, id)
		}
		query = query.Where("id IN ?", ids)
	}

	var rows []skillRow
	if err := query.Order("created_at DESC").Scan(&rows).Error; err != nil {
		return nil, err
	}

	resp := &types.LifecycleSkillLibraryResponse{
		List: make([]types.LifecycleSkillLibraryItem, 0, len(rows)),
	}
	for _, row := range rows {
		displayName := strings.TrimSpace(row.DisplayName.String)
		if displayName == "" {
			displayName = row.Name
		}
		resp.List = append(resp.List, types.LifecycleSkillLibraryItem{
			ID:                          row.ID,
			SkillKey:                    row.SkillKey,
			Name:                        row.Name,
			DisplayName:                 displayName,
			Category:                    strings.TrimSpace(row.Category.String),
			Description:                 strings.TrimSpace(row.Description.String),
			Version:                     row.Version,
			Status:                      row.Status,
			Visibility:                  strings.TrimSpace(row.Visibility.String),
			TimeoutSeconds:              row.TimeoutSeconds,
			ApplicableAudienceScenarios: strings.TrimSpace(row.ApplicableAudienceScenarios.String),
			UsageFlow:                   strings.TrimSpace(row.UsageFlow.String),
		})
	}
	resp.Total = int64(len(resp.List))
	return resp, nil
}

func (l *LifecycleAPILogic) GetSkillContent(skillID string) (*types.SkillContentResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	skillID = strings.TrimSpace(skillID)
	if skillID == "" {
		return nil, fmt.Errorf("skillId is required")
	}
	row, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
	if err == model.ErrNotFound {
		row, err = l.svcCtx.SkillsModel.FindOneBySkillKey(l.ctx, skillID)
	}
	if err == model.ErrNotFound {
		return nil, fmt.Errorf("skill not found")
	}
	if err != nil {
		return nil, err
	}
	if content, source, err := l.readSkillContentFromStorage(row); err != nil {
		return nil, err
	} else if content != "" {
		return &types.SkillContentResponse{
			SkillID:  row.Id,
			SkillKey: row.SkillKey,
			Content:  content,
			Source:   source,
		}, nil
	}
	source := skillSourcePathFromExtra(row.Extra)
	content, err := readSkillContentFromSource(".", source)
	if err != nil {
		return nil, err
	}
	return &types.SkillContentResponse{
		SkillID:  row.Id,
		SkillKey: row.SkillKey,
		Content:  content,
		Source:   source,
	}, nil
}

func (l *LifecycleAPILogic) readSkillContentFromStorage(row *model.Skills) (string, string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageClient == nil || l.svcCtx.StorageObjectsModel == nil || row == nil {
		return "", "", nil
	}
	if !l.svcCtx.Conf().StorageMigration.SkillReadObjectEnabled {
		return "", "", nil
	}
	objectID := storageObjectIDFromResourceURL(skillResourceURLFromRow(row))
	if objectID == "" {
		return "", "", nil
	}
	objectRow, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, objectID)
	if err != nil {
		return "", "", err
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, objectRow.ObjectKey)
	if err != nil {
		return "", "", err
	}
	return string(body), "storage://" + objectID, nil
}

func skillSourcePathFromExtra(raw string) string {
	var payload struct {
		Source string `json:"source"`
	}
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	_ = json.Unmarshal([]byte(raw), &payload)
	return strings.TrimSpace(payload.Source)
}

func storageObjectIDFromResourceURL(value string) string {
	value = strings.TrimSpace(value)
	const prefix = "storage://"
	if !strings.HasPrefix(value, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(value, prefix))
}

func readSkillContentFromSource(root, source string) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", fmt.Errorf("skill source is empty")
	}
	source = strings.ReplaceAll(source, "\\", "/")
	clean := filepath.Clean(source)
	if filepath.IsAbs(clean) || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || clean == ".." {
		return "", fmt.Errorf("invalid skill source")
	}
	body, err := os.ReadFile(filepath.Join(root, clean))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

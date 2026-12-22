package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/httpx"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/gorm"
)

type agentRow struct {
	ID            string         `gorm:"column:id;primaryKey"`
	Name          string         `gorm:"column:name"`
	Description   string         `gorm:"column:description"`
	Instruction   string         `gorm:"column:instruction"`
	ScopeType     string         `gorm:"column:scope_type"`
	Scene         string         `gorm:"column:scene"`
	Version       string         `gorm:"column:version"`
	CallCount     int64          `gorm:"column:call_count"`
	FavoriteCount int64          `gorm:"column:favorite_count"`
	OwnerUserID   sql.NullString `gorm:"column:owner_user_id"`
	Extra         string         `gorm:"column:extra"`
	CreatedAt     time.Time      `gorm:"column:created_at"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
	DeletedAt     gorm.DeletedAt `gorm:"column:deleted_at"`
}

func (agentRow) TableName() string { return "agents" }

type agentDTO struct {
	IsOwned        *bool                 `json:"isOwned,omitempty"`
	CanDelete      bool                  `json:"canDelete"`
	ChangeLogs     []agentChangeLogDTO   `json:"changeLogs"`
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	Description    string                `json:"description"`
	Instruction    string                `json:"instruction"`
	Owner          string                `json:"owner"`
	OwnerAvatarURL string                `json:"ownerAvatarUrl,omitempty"`
	ReadOnly       bool                  `json:"readOnly,omitempty"`
	ScopeType      string                `json:"scopeType"`
	Scene          string                `json:"scene"`
	Version        string                `json:"version"`
	CallCount      int64                 `json:"callCount"`
	FavoriteCount  int64                 `json:"favoriteCount"`
	IsFavorited    bool                  `json:"isFavorited"`
	CreatedAt      string                `json:"createdAt"`
	UpdatedAt      string                `json:"updatedAt"`
	Skills         []string              `json:"skills,omitempty"`
	UsageRecords   []agentUsageRecordDTO `json:"usageRecords,omitempty"`
	Overview       *types.SkillOverview  `json:"overview,omitempty"`
}

type agentUsageRecordDTO struct {
	TaskID        string `json:"taskId"`
	WorkItemID    string `json:"workItemId,omitempty"`
	TaskTitle     string `json:"taskTitle,omitempty"`
	UserID        string `json:"userId"`
	UserName      string `json:"userName,omitempty"`
	UserAvatarURL string `json:"userAvatarUrl,omitempty"`
	CreatedAt     int64  `json:"createdAt"`
}

type platformAgentDTO struct {
	CanDelete      bool                 `json:"canDelete"`
	ChangeLogs     []agentChangeLogDTO  `json:"changeLogs"`
	ID             string               `json:"id"`
	Name           string               `json:"name"`
	Description    string               `json:"description"`
	Instruction    string               `json:"instruction"`
	Owner          string               `json:"owner"`
	OwnerAvatarURL string               `json:"ownerAvatarUrl,omitempty"`
	ScopeType      string               `json:"scopeType"`
	Scene          string               `json:"scene"`
	Version        string               `json:"version"`
	CallCount      int64                `json:"callCount"`
	FavoriteCount  int64                `json:"favoriteCount"`
	IsFavorited    bool                 `json:"isFavorited"`
	CreatedAt      string               `json:"createdAt"`
	UpdatedAt      string               `json:"updatedAt"`
	Skills         []string             `json:"skills,omitempty"`
	Overview       *types.SkillOverview `json:"overview,omitempty"`
}

type agentOwner struct {
	Name      string
	AvatarURL string
}

type listAgentsResp struct {
	List []agentDTO `json:"list"`
}

type listPlatformAgentsResp struct {
	List []platformAgentDTO `json:"list"`
}

type listPlatformAddedResp struct {
	IDs []string `json:"ids"`
}

type agentFavoriteRow struct {
	AgentID string `gorm:"column:agent_id"`
	UserID  string `gorm:"column:user_id"`
}

type agentFavoriteStats struct {
	Count       int64
	IsFavorited bool
}

type agentFavoriteResponse struct {
	AgentID       string `json:"agentId"`
	IsFavorited   bool   `json:"isFavorited"`
	FavoriteCount int64  `json:"favoriteCount"`
}

func loadAgentFavoriteStats(ctx context.Context, svcCtx *svc.ServiceContext, userID string, agentIDs []string) (map[string]agentFavoriteStats, error) {
	stats := make(map[string]agentFavoriteStats, len(agentIDs))
	if len(agentIDs) == 0 {
		return stats, nil
	}
	var rows []agentFavoriteRow
	if err := svcCtx.DefaultDB.WithContext(ctx).Table("agent_favorites").
		Select("agent_id, user_id").Where("agent_id in ?", agentIDs).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		item := stats[row.AgentID]
		item.Count++
		item.IsFavorited = item.IsFavorited || row.UserID == userID
		stats[row.AgentID] = item
	}
	return stats, nil
}

func setAgentFavoriteRow(db *gorm.DB, userID, agentID string, favorite bool) (int64, error) {
	var count int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var result *gorm.DB
		if favorite {
			result = tx.Exec("INSERT INTO public.agent_favorites (agent_id, user_id) VALUES (?, ?) ON CONFLICT (user_id, agent_id) DO NOTHING", agentID, userID)
		} else {
			result = tx.Exec("DELETE FROM public.agent_favorites WHERE user_id = ? AND agent_id = ?", userID, agentID)
		}
		if result.Error != nil {
			return result.Error
		}
		if err := tx.Table("agent_favorites").Where("agent_id = ?", agentID).Count(&count).Error; err != nil {
			return err
		}
		return tx.Table("agents").Where("id = ?", agentID).Update("favorite_count", count).Error
	})
	return count, err
}

func SetAgentFavoriteHandler(svcCtx *svc.ServiceContext, favorite bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		agentID := strings.TrimSpace(pathvar.Vars(r)["agentId"])
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if agentID == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "agentId is required")
			return
		}
		if _, err := uuid.Parse(agentID); err != nil {
			writeLifecycleError(r, w, http.StatusNotFound, "agent not found")
			return
		}
		if _, err := findAccessibleAgent(r, svcCtx, agentID, userID); err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, gorm.ErrRecordNotFound) {
				status = http.StatusNotFound
			}
			writeLifecycleCause(r, w, status, err)
			return
		}
		count, err := setAgentFavoriteRow(svcCtx.DefaultDB.WithContext(r.Context()), userID, agentID, favorite)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, agentFavoriteResponse{AgentID: agentID, IsFavorited: favorite, FavoriteCount: count})
	}
}

type agentSkillBindingRow struct {
	Disabled  bool           `gorm:"column:disabled"`
	ID        string         `gorm:"column:id;primaryKey"`
	AgentID   string         `gorm:"column:agent_id"`
	SkillID   string         `gorm:"column:skill_id"`
	SkillKey  string         `gorm:"column:skill_key"`
	SortOrder int            `gorm:"column:sort_order"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at"`
}

func (agentSkillBindingRow) TableName() string { return "agent_skill_bindings" }

type skillRow struct {
	ID          string `gorm:"column:id;primaryKey"`
	SkillKey    string `gorm:"column:skill_key"`
	Name        string `gorm:"column:name"`
	DisplayName string `gorm:"column:display_name"`
}

func (skillRow) TableName() string { return "skills" }

type agentSkillItem struct {
	Enabled   bool   `json:"enabled"`
	AgentID   string `json:"agentId"`
	SkillID   string `json:"skillId"`
	SkillKey  string `json:"skillKey"`
	SkillName string `json:"skillName"`
	SortOrder int    `json:"sortOrder"`
}

type listAgentSkillsResp struct {
	List []agentSkillItem `json:"list"`
}

type listAgentSkillOptionsResp struct {
	List []agentSkillOptionItem `json:"list"`
}

type agentSkillOptionItem struct {
	ID          string `json:"id"`
	SkillKey    string `json:"skillKey"`
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
}

type putAgentSkillsReq struct {
	DisabledSkillIDs *[]string `json:"disabledSkillIds,optional"`
	SkillIDs         []string  `json:"skillIds"`
}

type createAgentReq struct {
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Instruction string               `json:"instruction"`
	ScopeType   string               `json:"scopeType,optional"`
	Scene       string               `json:"scene,optional"`
	Version     string               `json:"version,optional"`
	SkillIDs    []string             `json:"skillIds,optional"`
	Overview    *types.SkillOverview `json:"overview,optional"`
}

type patchAgentReq struct {
	ScopeType   *string              `json:"scopeType,optional"`
	Version     *string              `json:"version,optional"`
	Name        *string              `json:"name,optional"`
	Description *string              `json:"description,optional"`
	Instruction *string              `json:"instruction,optional"`
	Scene       *string              `json:"scene,optional"`
	SkillIDs    *[]string            `json:"skillIds,optional"`
	Overview    *types.SkillOverview `json:"overview,optional"`
}

type addPlatformAgentReq struct {
	Name string `json:"name"`
}

func linkedPlatformAgentID(extraText string) string {
	extraText = strings.TrimSpace(extraText)
	if extraText == "" {
		return ""
	}
	var extra map[string]any
	if err := json.Unmarshal([]byte(extraText), &extra); err != nil {
		return ""
	}
	platformID, _ := extra["platformAgentId"].(string)
	return strings.TrimSpace(platformID)
}

func agentOverviewFromExtra(extraText string) *types.SkillOverview {
	var extra struct {
		Overview *types.SkillOverview `json:"overview"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(extraText)), &extra); err != nil {
		return nil
	}
	return extra.Overview
}

func encodeAgentExtra(existing string, overview *types.SkillOverview) (string, error) {
	extra := map[string]json.RawMessage{}
	if text := strings.TrimSpace(existing); text != "" {
		if err := json.Unmarshal([]byte(text), &extra); err != nil {
			return "", err
		}
	}
	if overview != nil {
		value, err := json.Marshal(overview)
		if err != nil {
			return "", err
		}
		extra["overview"] = value
	}
	encoded, err := json.Marshal(extra)
	return string(encoded), err
}

func canManagePublicAgent(r *http.Request, svcCtx *svc.ServiceContext, row *agentRow, userID string) bool {
	if row == nil {
		return false
	}

	// 管理员（系统管理员或空间管理员）可以管理任意 Agent
	permissionData, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if len(permissionData) > 0 {
		isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
		isSpaceAdmin, _ := permissionData["is_space_admin"].(bool)
		if isSystemAdmin || isSpaceAdmin {
			return true
		}
	}

	// PUBLIC Agent：所有可见用户均可访问
	if row.ScopeType == "PUBLIC" {
		return true
	}

	// 非管理员：仅允许创建人管理自己的 PRIVATE Agent
	return row.OwnerUserID.Valid && row.OwnerUserID.String == userID
}
func loadAgentSkillLabels(ctx context.Context, svcCtx *svc.ServiceContext, agentIDs []string) map[string][]string {
	labelsByAgentID := make(map[string][]string, len(agentIDs))
	if svcCtx == nil || svcCtx.DefaultDB == nil || len(agentIDs) == 0 {
		return labelsByAgentID
	}

	uniqueAgentIDs := make([]string, 0, len(agentIDs))
	seenAgentID := make(map[string]struct{}, len(agentIDs))
	for _, id := range agentIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seenAgentID[id]; ok {
			continue
		}
		seenAgentID[id] = struct{}{}
		uniqueAgentIDs = append(uniqueAgentIDs, id)
	}
	if len(uniqueAgentIDs) == 0 {
		return labelsByAgentID
	}

	var bindings []agentSkillBindingRow
	if err := svcCtx.DefaultDB.WithContext(ctx).
		Where("deleted_at is null and agent_id in ?", uniqueAgentIDs).
		Order("agent_id asc, sort_order asc").
		Find(&bindings).Error; err != nil {
		return labelsByAgentID
	}

	skillIDs := make([]string, 0, len(bindings))
	seenSkillID := make(map[string]struct{}, len(bindings))
	for _, binding := range bindings {
		if strings.TrimSpace(binding.SkillID) == "" {
			continue
		}
		if _, ok := seenSkillID[binding.SkillID]; ok {
			continue
		}
		seenSkillID[binding.SkillID] = struct{}{}
		skillIDs = append(skillIDs, binding.SkillID)
	}

	skillsByID := make(map[string]skillRow, len(skillIDs))
	if len(skillIDs) > 0 {
		var rows []skillRow
		if err := svcCtx.DefaultDB.WithContext(ctx).Where("id in ?", skillIDs).Find(&rows).Error; err == nil {
			for _, row := range rows {
				skillsByID[row.ID] = row
			}
		}
	}

	for _, binding := range bindings {
		label := strings.TrimSpace(binding.SkillKey)
		if skill, ok := skillsByID[binding.SkillID]; ok {
			if name := strings.TrimSpace(skill.Name); name != "" {
				label = name
			} else if key := strings.TrimSpace(skill.SkillKey); key != "" {
				label = key
			}
		}
		if label == "" {
			continue
		}
		labelsByAgentID[binding.AgentID] = append(labelsByAgentID[binding.AgentID], label)
	}

	return labelsByAgentID
}

func ListAgentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		var rows []agentRow
		query := svcCtx.DefaultDB.WithContext(r.Context()).
			Where("deleted_at is null").Where("scope_type = ?", "PRIVATE")
		permissionData, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
		isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
		isSuperAdmin, _ := permissionData["is_super_admin"].(bool)
		if !isSystemAdmin && !isSuperAdmin {
			query = query.Where("owner_user_id = ?", userID)
		}
		if err := query.Order("updated_at desc").Find(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		// 引用是用户自己的使用记录；管理员只需要看到他人的原创 Agent。
		visibleRows := rows[:0]
		for _, row := range rows {
			isOwned := row.OwnerUserID.Valid && strings.TrimSpace(row.OwnerUserID.String) == userID
			if !isOwned && linkedPlatformAgentID(row.Extra) != "" {
				continue
			}
			visibleRows = append(visibleRows, row)
		}
		rows = visibleRows
		favoriteAgentIDs := make([]string, 0, len(rows))
		for _, row := range rows {
			favoriteAgentIDs = append(favoriteAgentIDs, row.ID)
		}
		favoriteStats, err := loadAgentFavoriteStats(r.Context(), svcCtx, userID, favoriteAgentIDs)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		linkedPlatformIDs := make([]string, 0)
		linkedByPrivateID := make(map[string]string)
		for _, row := range rows {
			if pid := linkedPlatformAgentID(row.Extra); pid != "" {
				linkedByPrivateID[row.ID] = pid
				linkedPlatformIDs = append(linkedPlatformIDs, pid)
			}
		}
		platformByID := make(map[string]agentRow)
		if len(linkedPlatformIDs) > 0 {
			var platformRows []agentRow
			_ = svcCtx.DefaultDB.WithContext(r.Context()).
				Where("deleted_at is null and id in ?", linkedPlatformIDs).
				Find(&platformRows).Error
			for _, row := range platformRows {
				platformByID[row.ID] = row
			}
		}
		skillLabelsByAgentID := loadAgentSkillLabels(r.Context(), svcCtx, append(linkedPlatformIDs, func() []string {
			ids := make([]string, 0, len(rows))
			for _, row := range rows {
				if _, linked := linkedByPrivateID[row.ID]; !linked {
					ids = append(ids, row.ID)
				}
			}
			return ids
		}()...))
		list := make([]agentDTO, 0, len(rows))
		for _, row := range rows {
			if pid := linkedByPrivateID[row.ID]; pid != "" {
				if src, ok := platformByID[pid]; ok {
					row.Name = src.Name
					row.Description = src.Description
					row.Instruction = src.Instruction
					row.Scene = src.Scene
					row.Version = src.Version
					row.UpdatedAt = src.UpdatedAt
					row.Extra = linkedAgentDisplayExtra(row.Extra, src.Extra)
				}
			}
			dto := toAgentDTO(row, resolveAgentOwner(r.Context(), svcCtx, row))
			isOwned := row.OwnerUserID.Valid && row.OwnerUserID.String == userID
			dto.IsOwned = &isOwned
			dto.CanDelete = canDeleteAgent(r, &row, userID)
			dto.FavoriteCount = favoriteStats[row.ID].Count
			dto.IsFavorited = favoriteStats[row.ID].IsFavorited
			if pid := linkedByPrivateID[row.ID]; pid != "" {
				dto.Skills = skillLabelsByAgentID[pid]
			} else {
				dto.Skills = skillLabelsByAgentID[row.ID]
			}
			list = append(list, dto)
		}
		writeLifecycleSuccess(r, w, http.StatusOK, listAgentsResp{List: list})
	}
}

func ListPlatformAgentsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		var rows []agentRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).
			Where("deleted_at is null").
			Where("scope_type = ?", "PUBLIC").
			Order("updated_at desc").
			Find(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		favoriteAgentIDs := make([]string, 0, len(rows))
		for _, row := range rows {
			favoriteAgentIDs = append(favoriteAgentIDs, row.ID)
		}
		favoriteStats, err := loadAgentFavoriteStats(r.Context(), svcCtx, userID, favoriteAgentIDs)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		skillLabelsByAgentID := loadAgentSkillLabels(r.Context(), svcCtx, func() []string {
			ids := make([]string, 0, len(rows))
			for _, row := range rows {
				ids = append(ids, row.ID)
			}
			return ids
		}())
		list := make([]platformAgentDTO, 0, len(rows))
		for _, row := range rows {
			owner := resolveAgentOwner(r.Context(), svcCtx, row)
			favorite := favoriteStats[row.ID]
			list = append(list, platformAgentDTO{
				CanDelete:      canDeleteAgent(r, &row, userID),
				ChangeLogs:     agentChangeLogsFromExtra(row.Extra),
				ID:             row.ID,
				Name:           row.Name,
				Description:    row.Description,
				Instruction:    row.Instruction,
				Owner:          owner.Name,
				OwnerAvatarURL: owner.AvatarURL,
				ScopeType:      "PUBLIC",
				Scene:          normalizedAgentScene(row.Scene),
				Version:        normalizedAgentVersion(row.Version),
				CallCount:      row.CallCount,
				FavoriteCount:  favorite.Count,
				IsFavorited:    favorite.IsFavorited,
				CreatedAt:      row.CreatedAt.Local().Format("2006-01-02 15:04:05"),
				UpdatedAt:      row.UpdatedAt.Local().Format("2006-01-02 15:04:05"),
				Skills:         skillLabelsByAgentID[row.ID],
				Overview:       agentOverviewFromExtra(row.Extra),
			})
		}
		writeLifecycleSuccess(r, w, http.StatusOK, listPlatformAgentsResp{List: list})
	}
}

func ListPlatformAddedHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		var rows []agentRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).
			Where("deleted_at is null and scope_type = ? and owner_user_id = ?", "PRIVATE", userID).
			Find(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		ids := make([]string, 0)
		seen := make(map[string]struct{})
		for _, row := range rows {
			if strings.TrimSpace(row.Extra) == "" {
				continue
			}
			var extra map[string]any
			if err := json.Unmarshal([]byte(row.Extra), &extra); err != nil {
				continue
			}
			platformID, _ := extra["platformAgentId"].(string)
			platformID = strings.TrimSpace(platformID)
			if platformID == "" {
				continue
			}
			if _, ok := seen[platformID]; ok {
				continue
			}
			seen[platformID] = struct{}{}
			ids = append(ids, platformID)
		}
		writeLifecycleSuccess(r, w, http.StatusOK, listPlatformAddedResp{IDs: ids})
	}
}

func CreateAgentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		var req createAgentReq
		if err := httpx.Parse(r, &req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		name := strings.TrimSpace(req.Name)
		if name == "" {
			writeLifecycleError(r, w, http.StatusBadRequest, "name is required")
			return
		}
		scopeType := strings.ToUpper(strings.TrimSpace(req.ScopeType))
		if scopeType == "" {
			scopeType = "PRIVATE"
		}
		if scopeType != "PRIVATE" && scopeType != "PUBLIC" {
			writeLifecycleError(r, w, http.StatusBadRequest, "scopeType must be PRIVATE or PUBLIC")
			return
		}
		if scopeType == "PUBLIC" {
			permissionData, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
			// Permission middleware may be disabled in local/dev; in that case permissionData is empty.
			if len(permissionData) > 0 {
				isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
				isSpaceAdmin, _ := permissionData["is_space_admin"].(bool)
				if !isSystemAdmin && !isSpaceAdmin {
					writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermAgentCreatePublic.Error())
					return
				}
			} else if !svcCtx.Conf().Auth.DisableMiddleware {
				writeLifecycleError(r, w, http.StatusForbidden, logic.ErrPermAgentCreatePublic.Error())
				return
			}
		}
		extra, err := encodeAgentExtra("", req.Overview)
		if err != nil {
			writeLifecycleError(r, w, http.StatusBadRequest, "invalid overview")
			return
		}
		extra, err = appendAgentChangeLog(extra, req.Version, "创建 Agent", time.Now())
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		row := agentRow{
			ID:          uuid.NewString(),
			Name:        name,
			Description: strings.TrimSpace(req.Description),
			Instruction: req.Instruction,
			ScopeType:   scopeType,
			Scene:       normalizedAgentScene(req.Scene),
			Version:     normalizedAgentVersion(req.Version),
			Extra:       extra,
		}
		row.OwnerUserID = sql.NullString{String: userID, Valid: true}
		cleanIDs := make([]string, 0, len(req.SkillIDs))
		seen := map[string]struct{}{}
		for _, raw := range req.SkillIDs {
			v := strings.TrimSpace(raw)
			if v == "" {
				continue
			}
			if _, ok := seen[v]; ok {
				continue
			}
			seen[v] = struct{}{}
			cleanIDs = append(cleanIDs, v)
		}
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			if len(cleanIDs) == 0 {
				return nil
			}
			var skillRows []skillRow
			if err := tx.Where("id in ?", cleanIDs).Find(&skillRows).Error; err != nil {
				return err
			}
			keyByID := map[string]string{}
			for _, s := range skillRows {
				keyByID[s.ID] = s.SkillKey
			}
			for idx, skillID := range cleanIDs {
				binding := agentSkillBindingRow{
					ID:        uuid.NewString(),
					AgentID:   row.ID,
					SkillID:   skillID,
					SkillKey:  keyByID[skillID],
					SortOrder: idx + 1,
				}
				if err := tx.Create(&binding).Error; err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		dto := toAgentDTO(row, resolveAgentOwner(r.Context(), svcCtx, row))
		dto.CanDelete = canDeleteAgent(r, &row, userID)
		writeLifecycleSuccess(r, w, http.StatusCreated, dto)
	}
}

func GetAgentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		id := strings.TrimSpace(pathvar.Vars(r)["id"])
		row, err := findAccessibleAgent(r, svcCtx, id, userID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeLifecycleError(r, w, http.StatusNotFound, "agent not found")
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		if row.ScopeType == "PRIVATE" {
			if pid := linkedPlatformAgentID(row.Extra); pid != "" {
				var src agentRow
				if err := svcCtx.DefaultDB.WithContext(r.Context()).
					Where("deleted_at is null and id = ?", pid).
					First(&src).Error; err == nil {
					row.Name = src.Name
					row.Description = src.Description
					row.Instruction = src.Instruction
					row.Scene = src.Scene
					row.Version = src.Version
					row.UpdatedAt = src.UpdatedAt
					row.Extra = linkedAgentDisplayExtra(row.Extra, src.Extra)
				}
			}
		}
		dto := toAgentDTO(*row, resolveAgentOwner(r.Context(), svcCtx, *row))
		dto.CanDelete = canDeleteAgent(r, row, userID)
		favoriteStats, err := loadAgentFavoriteStats(r.Context(), svcCtx, userID, []string{row.ID})
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		dto.FavoriteCount = favoriteStats[row.ID].Count
		dto.IsFavorited = favoriteStats[row.ID].IsFavorited
		dto.UsageRecords = loadAgentUsageRecords(r.Context(), svcCtx, row.ID, userID)
		writeLifecycleSuccess(r, w, http.StatusOK, dto)
	}
}

func loadAgentUsageRecords(ctx context.Context, svcCtx *svc.ServiceContext, agentID, userID string) []agentUsageRecordDTO {
	if svcCtx == nil || svcCtx.DefaultDB == nil || strings.TrimSpace(agentID) == "" || strings.TrimSpace(userID) == "" {
		return []agentUsageRecordDTO{}
	}
	type usageRow struct {
		TaskID        string    `gorm:"column:task_id"`
		WorkItemID    string    `gorm:"column:work_item_id"`
		TaskTitle     string    `gorm:"column:task_title"`
		UserID        string    `gorm:"column:user_id"`
		UserName      string    `gorm:"column:user_name"`
		UserAvatarURL string    `gorm:"column:user_avatar_url"`
		CreatedAt     time.Time `gorm:"column:created_at"`
	}
	var rows []usageRow
	err := svcCtx.DefaultDB.WithContext(ctx).
		Table("public.requirement_tasks rt").
		Select(`rt.id AS task_id, COALESCE(rt.work_item_id::text, '') AS work_item_id,
		        COALESCE(wi.title, rt.task_no, '') AS task_title,
		        COALESCE(rt.triggered_by_user_id::text, rt.assignee_user_id::text, rt.created_by::text, '') AS user_id,
		        COALESCE(u.username, '') AS user_name, COALESCE(u.avatar_url, '') AS user_avatar_url,
		        rt.created_at`).
		Joins("LEFT JOIN public.work_items wi ON wi.id::text = rt.work_item_id::text AND wi.deleted_at IS NULL").
		Joins("LEFT JOIN public.users u ON u.id::text = COALESCE(rt.triggered_by_user_id::text, rt.assignee_user_id::text, rt.created_by::text) AND u.deleted_at IS NULL").
		Where("rt.deleted_at IS NULL").
		Where("jsonb_exists(COALESCE(rt.input_payload::jsonb, '{}'::jsonb) -> 'agentIds', ?)", agentID).
		Where("COALESCE(rt.triggered_by_user_id::text, rt.assignee_user_id::text, rt.created_by::text, '') = ?", userID).
		Order("rt.created_at DESC").Limit(20).Scan(&rows).Error
	if err != nil {
		return []agentUsageRecordDTO{}
	}
	records := make([]agentUsageRecordDTO, 0, len(rows))
	for _, row := range rows {
		records = append(records, agentUsageRecordDTO{
			TaskID: row.TaskID, WorkItemID: row.WorkItemID, TaskTitle: row.TaskTitle,
			UserID: row.UserID, UserName: row.UserName, UserAvatarURL: strings.TrimSpace(row.UserAvatarURL), CreatedAt: row.CreatedAt.Unix(),
		})
	}
	return records
}

func PatchAgentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		id := strings.TrimSpace(pathvar.Vars(r)["id"])
		row, err := findAccessibleAgent(r, svcCtx, id, userID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeLifecycleError(r, w, http.StatusNotFound, "agent not found")
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		if !canManagePublicAgent(r, svcCtx, row, userID) {
			writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
			return
		}
		if row.ScopeType == "PRIVATE" && linkedPlatformAgentID(row.Extra) != "" {
			writeLifecycleError(r, w, http.StatusForbidden, "linked_agent_read_only")
			return
		}
		var req patchAgentReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		updates := map[string]any{}
		if req.ScopeType != nil {
			if strings.ToUpper(strings.TrimSpace(*req.ScopeType)) != "PUBLIC" {
				writeLifecycleError(r, w, http.StatusBadRequest, "scopeType only supports upgrading to PUBLIC")
				return
			}
			permissionData, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
			isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
			isSuperAdmin, _ := permissionData["is_super_admin"].(bool)
			if !isSystemAdmin && !isSuperAdmin {
				writeLifecycleError(r, w, http.StatusForbidden, "only system admins can upgrade agents")
				return
			}
			if row.ScopeType != "PUBLIC" {
				updates["scope_type"] = "PUBLIC"
			}
		}
		if req.Name != nil {
			next := strings.TrimSpace(*req.Name)
			if next == "" {
				writeLifecycleError(r, w, http.StatusBadRequest, "name cannot be empty")
				return
			}
			updates["name"] = next
		}
		if req.Description != nil {
			updates["description"] = strings.TrimSpace(*req.Description)
		}
		if req.Instruction != nil {
			updates["instruction"] = *req.Instruction
		}
		if req.Scene != nil {
			updates["scene"] = normalizedAgentScene(*req.Scene)
		}
		if req.Version != nil {
			version := strings.TrimSpace(*req.Version)
			if version == "" {
				writeLifecycleError(r, w, http.StatusBadRequest, "version cannot be empty")
				return
			}
			updates["version"] = version
		}
		if req.Overview != nil {
			extra, encodeErr := encodeAgentExtra(row.Extra, req.Overview)
			if encodeErr != nil {
				writeLifecycleError(r, w, http.StatusBadRequest, "invalid overview")
				return
			}
			updates["extra"] = extra
		}
		if len(updates) > 0 || req.SkillIDs != nil {
			err := svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
				cleanIDs := []string{}
				disabledByID := map[string]bool{}
				skillChanged := false
				if req.SkillIDs != nil {
					seen := map[string]struct{}{}
					for _, raw := range *req.SkillIDs {
						v := strings.TrimSpace(raw)
						if v == "" {
							continue
						}
						if _, ok := seen[v]; ok {
							continue
						}
						seen[v] = struct{}{}
						cleanIDs = append(cleanIDs, v)
					}
					var err error
					disabledByID, err = loadDisabledAgentSkills(tx, id)
					if err != nil {
						return err
					}
					skillChanged = len(cleanIDs) != len(disabledByID)
					for _, skillID := range cleanIDs {
						if _, exists := disabledByID[skillID]; !exists {
							skillChanged = true
						}
					}
				}
				note := "更新 Agent 配置"
				if req.SkillIDs != nil {
					note = "更新 Agent 配置及关联 Skills"
				}
				if _, upgrading := updates["scope_type"]; upgrading {
					note = "升级 Agent 为组织级"
				}
				if err := saveAgentChange(tx, id, updates, note, skillChanged); err != nil {
					return err
				}
				if req.SkillIDs == nil {
					return nil
				}
				if err := tx.Where("agent_id = ?", id).Delete(&agentSkillBindingRow{}).Error; err != nil {
					return err
				}
				if len(cleanIDs) == 0 {
					return nil
				}
				var skillRows []skillRow
				if err := tx.Where("id in ?", cleanIDs).Find(&skillRows).Error; err != nil {
					return err
				}
				keyByID := map[string]string{}
				for _, s := range skillRows {
					keyByID[s.ID] = s.SkillKey
				}
				for idx, skillID := range cleanIDs {
					row := agentSkillBindingRow{
						Disabled:  disabledByID[skillID],
						ID:        uuid.NewString(),
						AgentID:   id,
						SkillID:   skillID,
						SkillKey:  keyByID[skillID],
						SortOrder: idx + 1,
					}
					if err := tx.Create(&row).Error; err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
		}
		updated, err := findAccessibleAgent(r, svcCtx, id, userID)
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		dto := toAgentDTO(*updated, resolveAgentOwner(r.Context(), svcCtx, *updated))
		dto.CanDelete = canDeleteAgent(r, updated, userID)
		writeLifecycleSuccess(r, w, http.StatusOK, dto)
	}
}

func DeleteAgentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		id := strings.TrimSpace(pathvar.Vars(r)["id"])
		row, err := findAccessibleAgent(r, svcCtx, id, userID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeLifecycleError(r, w, http.StatusNotFound, "agent not found")
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		if !canDeleteAgent(r, row, userID) {
			writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
			return
		}
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Where("id = ?", id).Delete(&agentRow{}).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]string{"id": id})
	}
}

func AddPlatformAgentHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		if userID == "" {
			writeLifecycleError(r, w, http.StatusUnauthorized, "x-user-id is required")
			return
		}
		sourceID := strings.TrimSpace(pathvar.Vars(r)["id"])
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		var source agentRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Where("id = ? and deleted_at is null and scope_type = ?", sourceID, "PUBLIC").First(&source).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeLifecycleError(r, w, http.StatusNotFound, "platform agent not found")
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		var req addPlatformAgentReq
		_ = httpx.Parse(r, &req)
		name := strings.TrimSpace(req.Name)
		if name == "" {
			name = source.Name
		}
		extra, err := encodeAgentExtra(`{"platformAgentId":"`+sourceID+`"}`, agentOverviewFromExtra(source.Extra))
		if err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		extra = linkedAgentDisplayExtra(extra, source.Extra)
		clone := agentRow{
			ID:          uuid.NewString(),
			Name:        name,
			Description: source.Description,
			Instruction: source.Instruction,
			ScopeType:   "PRIVATE",
			Scene:       normalizedAgentScene(source.Scene),
			Version:     normalizedAgentVersion(source.Version),
			OwnerUserID: sql.NullString{String: userID, Valid: true},
			Extra:       extra,
		}
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Create(&clone).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		dto := toAgentDTO(clone, resolveAgentOwner(r.Context(), svcCtx, clone))
		dto.CanDelete = canDeleteAgent(r, &clone, userID)
		writeLifecycleSuccess(r, w, http.StatusCreated, dto)
	}
}

func ListAgentSkillsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		id := strings.TrimSpace(pathvar.Vars(r)["id"])
		agent, err := findAccessibleAgent(r, svcCtx, id, userID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeLifecycleError(r, w, http.StatusNotFound, "agent not found")
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}

		// 权限校验：只有管理员或 Agent 创建人可以查看 skills
		if !canManagePublicAgent(r, svcCtx, agent, userID) {
			writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
			return
		}

		sourceAgentID := id
		if pid := linkedPlatformAgentID(agent.Extra); pid != "" {
			sourceAgentID = pid
		}
		var bindings []agentSkillBindingRow
		if err := svcCtx.DefaultDB.WithContext(r.Context()).
			Where("deleted_at is null and agent_id = ?", sourceAgentID).
			Order("sort_order asc").
			Find(&bindings).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		skillIDs := make([]string, 0, len(bindings))
		for _, b := range bindings {
			skillIDs = append(skillIDs, b.SkillID)
		}
		nameByID := map[string]skillRow{}
		if len(skillIDs) > 0 {
			var rows []skillRow
			if err := svcCtx.DefaultDB.WithContext(r.Context()).Where("id in ?", skillIDs).Find(&rows).Error; err != nil {
				writeLifecycleCause(r, w, http.StatusInternalServerError, err)
				return
			}
			for _, s := range rows {
				nameByID[s.ID] = s
			}
		}
		items := make([]agentSkillItem, 0, len(bindings))
		for _, b := range bindings {
			s := nameByID[b.SkillID]
			skillKey := strings.TrimSpace(b.SkillKey)
			if skillKey == "" {
				skillKey = s.SkillKey
			}
			items = append(items, agentSkillItem{
				Enabled:   !b.Disabled,
				AgentID:   b.AgentID,
				SkillID:   b.SkillID,
				SkillKey:  skillKey,
				SkillName: skillDisplayName(s),
				SortOrder: b.SortOrder,
			})
		}
		writeLifecycleSuccess(r, w, http.StatusOK, listAgentSkillsResp{List: items})
	}
}

func PutAgentSkillsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		id := strings.TrimSpace(pathvar.Vars(r)["id"])
		agent, err := findAccessibleAgent(r, svcCtx, id, userID)
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeLifecycleError(r, w, http.StatusNotFound, "agent not found")
				return
			}
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		if !canManagePublicAgent(r, svcCtx, agent, userID) {
			writeLifecycleError(r, w, http.StatusForbidden, "forbidden")
			return
		}
		if agent.ScopeType == "PRIVATE" && linkedPlatformAgentID(agent.Extra) != "" {
			writeLifecycleError(r, w, http.StatusForbidden, "linked_agent_read_only")
			return
		}
		var req putAgentSkillsReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeLifecycleCause(r, w, http.StatusBadRequest, err)
			return
		}
		cleanIDs := make([]string, 0, len(req.SkillIDs))
		seen := map[string]struct{}{}
		for _, raw := range req.SkillIDs {
			v := strings.TrimSpace(raw)
			if v == "" {
				continue
			}
			if _, ok := seen[v]; ok {
				continue
			}
			seen[v] = struct{}{}
			cleanIDs = append(cleanIDs, v)
		}
		if req.DisabledSkillIDs != nil {
			for _, skillID := range *req.DisabledSkillIDs {
				if _, ok := seen[skillID]; !ok {
					writeLifecycleError(r, w, http.StatusBadRequest, "disabledSkillIds must be included in skillIds")
					return
				}
			}
		}
		if err := svcCtx.DefaultDB.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			disabledByID, err := loadDisabledAgentSkills(tx, id)
			if err != nil {
				return err
			}
			skillChanged := len(cleanIDs) != len(disabledByID)
			for _, skillID := range cleanIDs {
				if _, exists := disabledByID[skillID]; !exists {
					skillChanged = true
				}
			}
			if req.DisabledSkillIDs != nil {
				selectedDisabled := map[string]bool{}
				for _, skillID := range *req.DisabledSkillIDs {
					selectedDisabled[skillID] = true
				}
				for _, skillID := range cleanIDs {
					if disabledByID[skillID] != selectedDisabled[skillID] {
						skillChanged = true
					}
				}
			}
			if err := saveAgentChange(tx, id, map[string]any{}, "更新关联 Skills", skillChanged); err != nil {
				return err
			}
			if req.DisabledSkillIDs != nil {
				disabledByID = map[string]bool{}
				for _, skillID := range *req.DisabledSkillIDs {
					disabledByID[skillID] = true
				}
			}
			if err := tx.Where("agent_id = ?", id).Delete(&agentSkillBindingRow{}).Error; err != nil {
				return err
			}
			if len(cleanIDs) == 0 {
				return nil
			}
			var skillRows []skillRow
			if err := tx.Where("id in ?", cleanIDs).Find(&skillRows).Error; err != nil {
				return err
			}
			keyByID := map[string]string{}
			for _, s := range skillRows {
				keyByID[s.ID] = s.SkillKey
			}
			for idx, skillID := range cleanIDs {
				row := agentSkillBindingRow{
					Disabled:  disabledByID[skillID],
					ID:        uuid.NewString(),
					AgentID:   id,
					SkillID:   skillID,
					SkillKey:  keyByID[skillID],
					SortOrder: idx + 1,
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		writeLifecycleSuccess(r, w, http.StatusOK, map[string]bool{"updated": true})
	}
}

func ListAgentSkillOptionsHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if svcCtx.DefaultDB == nil {
			writeLifecycleError(r, w, http.StatusInternalServerError, "database not configured")
			return
		}
		userID := strings.TrimSpace(r.Context().Value(ctxkey.UserIDKey).(string))
		var rows []skillRow
		query := svcCtx.DefaultDB.WithContext(r.Context()).
			Where("deleted_at is null").
			Where("lower(status) in ?", []string{"active", "enabled"}).
			Order("updated_at desc")
		if userID == "" {
			query = query.Where("upper(coalesce(visibility, 'PUBLIC')) = 'PUBLIC'")
		} else {
			query = query.Where("(upper(coalesce(visibility, 'PUBLIC')) = 'PUBLIC' OR created_by = ?)", userID)
		}
		if err := query.Find(&rows).Error; err != nil {
			writeLifecycleCause(r, w, http.StatusInternalServerError, err)
			return
		}
		items := make([]agentSkillOptionItem, 0, len(rows))
		for _, row := range rows {
			items = append(items, agentSkillOptionItem{
				ID:          row.ID,
				SkillKey:    row.SkillKey,
				Name:        row.Name,
				DisplayName: skillDisplayName(row),
			})
		}
		writeLifecycleSuccess(r, w, http.StatusOK, listAgentSkillOptionsResp{List: items})
	}
}

func skillDisplayName(skill skillRow) string {
	if name := strings.TrimSpace(skill.DisplayName); name != "" {
		return name
	}
	return strings.TrimSpace(skill.Name)
}

func findAccessibleAgent(r *http.Request, svcCtx *svc.ServiceContext, id, userID string) (*agentRow, error) {
	if svcCtx.DefaultDB == nil {
		return nil, errors.New("database not configured")
	}
	q := svcCtx.DefaultDB.WithContext(r.Context()).Where("id = ? and deleted_at is null", id)

	// 管理员（系统管理员或空间管理员）可以查看所有 Agent（包括他人的 PRIVATE Agent）
	isAdmin := false
	if permissionData, ok := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{}); ok && len(permissionData) > 0 {
		isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
		isSpaceAdmin, _ := permissionData["is_space_admin"].(bool)
		isAdmin = isSystemAdmin || isSpaceAdmin
	}

	if !isAdmin {
		if strings.TrimSpace(userID) != "" {
			q = q.Where("scope_type = ? or (scope_type = ? and owner_user_id = ?)", "PUBLIC", "PRIVATE", userID)
		} else {
			q = q.Where("scope_type = ?", "PUBLIC")
		}
	}
	// 管理员不加 scope 过滤，可以查到任意 Agent

	var row agentRow
	if err := q.First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

func resolveAgentOwner(ctx context.Context, svcCtx *svc.ServiceContext, row agentRow) agentOwner {
	if !row.OwnerUserID.Valid || strings.TrimSpace(row.OwnerUserID.String) == "" {
		if row.ScopeType == "PUBLIC" {
			return agentOwner{Name: "Gate Codrive"}
		}
		return agentOwner{}
	}
	ownerUserID := strings.TrimSpace(row.OwnerUserID.String)
	if svcCtx == nil || svcCtx.UsersModel == nil {
		return agentOwner{Name: ownerUserID}
	}
	users, err := svcCtx.UsersModel.FindByIDs(ctx, []string{ownerUserID})
	if err != nil || len(users) == 0 {
		return agentOwner{Name: ownerUserID}
	}
	owner := agentOwner{Name: strings.TrimSpace(users[0].Username)}
	if owner.Name == "" {
		owner.Name = ownerUserID
	}
	if users[0].AvatarURL.Valid {
		owner.AvatarURL = strings.TrimSpace(users[0].AvatarURL.String)
	}
	return owner
}

func toAgentDTO(row agentRow, owner agentOwner) agentDTO {
	readOnly := row.ScopeType == "PRIVATE" && linkedPlatformAgentID(row.Extra) != ""
	return agentDTO{
		ChangeLogs:     agentChangeLogsFromExtra(row.Extra),
		ID:             row.ID,
		Name:           row.Name,
		Description:    row.Description,
		Instruction:    row.Instruction,
		Owner:          owner.Name,
		OwnerAvatarURL: owner.AvatarURL,
		ReadOnly:       readOnly,
		ScopeType:      row.ScopeType,
		Scene:          normalizedAgentScene(row.Scene),
		Version:        normalizedAgentVersion(row.Version),
		CallCount:      row.CallCount,
		FavoriteCount:  row.FavoriteCount,
		Overview:       agentOverviewFromExtra(row.Extra),
		CreatedAt:      row.CreatedAt.Local().Format("2006-01-02 15:04:05"),
		UpdatedAt:      row.UpdatedAt.Local().Format("2006-01-02 15:04:05"),
	}
}

func normalizedAgentScene(value string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return "其他"
}

func normalizedAgentVersion(value string) string {
	if value = strings.TrimSpace(value); value != "" {
		return value
	}
	return "0.0.1"
}

func loadDisabledAgentSkills(tx *gorm.DB, agentID string) (map[string]bool, error) {
	var bindings []agentSkillBindingRow
	if err := tx.Where("agent_id = ?", agentID).Find(&bindings).Error; err != nil {
		return nil, err
	}
	disabled := make(map[string]bool, len(bindings))
	for _, binding := range bindings {
		disabled[binding.SkillID] = binding.Disabled
	}
	return disabled, nil
}

func canDeleteAgent(r *http.Request, row *agentRow, userID string) bool {
	if row == nil || strings.TrimSpace(userID) == "" {
		return false
	}
	permissionData, _ := r.Context().Value(ctxkey.PermissionDataKey).(map[string]interface{})
	isSystemAdmin, _ := permissionData["is_system_admin"].(bool)
	return isSystemAdmin || (!strings.EqualFold(strings.TrimSpace(row.ScopeType), "PUBLIC") && row.OwnerUserID.Valid && strings.TrimSpace(row.OwnerUserID.String) == userID)
}

package logic

import (
	"archive/zip"
	"bytes"
	"crypto/md5"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gopkg.in/yaml.v3"
	"gorm.io/gorm"
)

type SkillUploadFileInput struct {
	FileName    string
	ContentType string
	Body        []byte
}

// === cardNodeInfo 内部结构 ===

type cardNodeInfo struct {
	TemplateID   string
	TemplateName string
	NodeID       string
	NodeCode     string
	Title        string
	RoleID       string
	RoleName     string
	Series       string
}

type skillCreatorInfo struct {
	Name      string
	AvatarURL string
}

// === 1. GET /cards — 合并接口 ===

func (l *LifecycleAPILogic) ListSpaceSkillCards(spaceID string, withSkills bool, templateNodeID, nodeCode string, page, pageSize int) (any, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()
	categoryRoleIDs := l.currentUserCategoryRoleIDs()

	// 查询模板节点
	nodes, err := l.loadTemplateNodesForSkillManagement(templateNodeID, nodeCode, categoryRoleIDs, isAdmin)
	if err != nil {
		return nil, err
	}

	if !withSkills {
		list := make([]types.CardListItem, 0, len(nodes))
		for _, n := range nodes {
			list = append(list, types.CardListItem{
				TemplateID:     n.TemplateID,
				TemplateName:   n.TemplateName,
				TemplateNodeID: n.NodeID,
				NodeCode:       n.NodeCode,
				CardTitle:      n.Title,
				RoleID:         n.RoleID,
				RoleName:       n.RoleName,
				Series:         n.Series,
			})
		}
		return types.CardListResponse{List: list}, nil
	}

	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}

	total := len(nodes)
	start := (page - 1) * pageSize
	end := start + pageSize
	if start >= total {
		return types.CardWithSkillsResponse{Total: total, Page: page, PageSize: pageSize, List: []types.CardWithSkills{}}, nil
	}
	if end > total {
		end = total
	}

	pageNodes := nodes[start:end]
	list := make([]types.CardWithSkills, 0, len(pageNodes))
	for _, n := range pageNodes {
		skills, err := l.loadSkillsForNode(spaceID, n.NodeID, userID, isAdmin)
		if err != nil {
			return nil, err
		}
		list = append(list, types.CardWithSkills{
			TemplateID:     n.TemplateID,
			TemplateName:   n.TemplateName,
			TemplateNodeID: n.NodeID,
			NodeCode:       n.NodeCode,
			CardTitle:      n.Title,
			RoleID:         n.RoleID,
			RoleName:       n.RoleName,
			Skills:         skills,
		})
	}

	return types.CardWithSkillsResponse{Total: total, Page: page, PageSize: pageSize, List: list}, nil
}

func (l *LifecycleAPILogic) loadTemplateNodesForSkillManagement(templateNodeID, nodeCode string, categoryRoleIDs []string, isAdmin bool) ([]cardNodeInfo, error) {
	type row struct {
		TemplateID   string `gorm:"column:template_id"`
		TemplateName string `gorm:"column:template_name"`
		NodeID       string `gorm:"column:node_id"`
		NodeCode     string `gorm:"column:node_code"`
		Title        string `gorm:"column:title"`
		RoleID       string `gorm:"column:role_id"`
		RoleName     string `gorm:"column:role_name"`
		Series       string `gorm:"column:series"`
	}

	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_template_nodes rtn").
		Select(`rt.id AS template_id, rt.name AS template_name,
		        rtn.id AS node_id, rtn.node_code, rtn.title,
		        rtn.role_id, r.name AS role_name, rtn.series`).
		Joins("JOIN requirement_template_phases rtp ON rtp.id = rtn.template_phase_id AND rtp.deleted_at IS NULL").
		Joins("JOIN requirement_templates rt ON rt.id = rtp.template_id AND rt.deleted_at IS NULL").
		Joins("LEFT JOIN roles r ON r.id = rtn.role_id").
		Where("rtn.deleted_at IS NULL AND rt.status = 'PUBLISHED'")

	if templateNodeID = strings.TrimSpace(templateNodeID); templateNodeID != "" {
		query = query.Where("rtn.id = ?", templateNodeID)
	} else if nodeCode = strings.TrimSpace(nodeCode); nodeCode != "" {
		query = query.Where("rtn.node_code = ?", nodeCode)
	}

	if !isAdmin && len(categoryRoleIDs) > 0 {
		query = query.Where("(rtn.role_id IN ? OR rtn.role_id IS NULL)", categoryRoleIDs)
	}

	query = query.Order("rtp.phase_order ASC, rtn.sort_order ASC")

	var rows []row
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}

	result := make([]cardNodeInfo, 0, len(rows))
	for _, r := range rows {
		result = append(result, cardNodeInfo{
			TemplateID:   r.TemplateID,
			TemplateName: r.TemplateName,
			NodeID:       r.NodeID,
			NodeCode:     r.NodeCode,
			Title:        r.Title,
			RoleID:       r.RoleID,
			RoleName:     r.RoleName,
			Series:       r.Series,
		})
	}
	return result, nil
}

func (l *LifecycleAPILogic) loadSkillsForNode(spaceID, nodeID, userID string, isAdmin bool) ([]types.SkillListItem, error) {
	type row struct {
		SkillID                     string         `gorm:"column:skill_id"`
		SkillKey                    string         `gorm:"column:skill_key"`
		Name                        string         `gorm:"column:name"`
		DisplayName                 sql.NullString `gorm:"column:display_name"`
		Description                 sql.NullString `gorm:"column:description"`
		ApplicableAudienceScenarios sql.NullString `gorm:"column:applicable_audience_scenarios"`
		Visibility                  sql.NullString `gorm:"column:visibility"`
		CreatedBy                   sql.NullString `gorm:"column:created_by"`
		UsageFlow                   sql.NullString `gorm:"column:usage_flow"`
		Extra                       string         `gorm:"column:extra"`
	}

	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_template_node_skills rtns").
		Select(`s.id AS skill_id, s.skill_key, s.name, s.display_name, s.description,
		        s.applicable_audience_scenarios, s.visibility, s.created_by,
		        s.usage_flow, s.extra`).
		Joins("JOIN skills s ON s.id = rtns.skill_id").
		Where("rtns.template_node_id = ? AND rtns.deleted_at IS NULL AND s.deleted_at IS NULL AND s.status = 'ACTIVE'", nodeID).
		Order("rtns.sort_order ASC")

	authorizedIDs, err := l.authorizedSkillIDs(spaceID, userID, isAdmin, false)
	if err != nil {
		return nil, err
	}
	if len(authorizedIDs) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(authorizedIDs))
	for id := range authorizedIDs {
		ids = append(ids, id)
	}
	query = query.Where("s.id IN ?", ids)

	var rows []row
	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}

	result := make([]types.SkillListItem, 0, len(rows))
	for _, r := range rows {
		result = append(result, types.SkillListItem{
			SkillID:                     r.SkillID,
			SkillKey:                    r.SkillKey,
			Name:                        r.Name,
			DisplayName:                 nullStringValOrDefault(r.DisplayName, r.Name),
			Description:                 r.Description.String,
			ApplicableAudienceScenarios: r.ApplicableAudienceScenarios.String,
			UsageFlows:                  parseSkillUsageFlows(r.UsageFlow.String, r.Extra),
			Visibility:                  normalizeVisibility(r.Visibility.String),
			CanEdit:                     canEditSkill(isAdmin, r.CreatedBy.String, userID),
		})
	}
	return result, nil
}

// === 1b. GET /skills — 以 skill 为主体，附带关联卡片 ===

// ListSpaceSkills 列出指定空间维度的 skill（按空间授权）。
func (l *LifecycleAPILogic) ListSpaceSkills(spaceID string) (*types.SkillWithCardsResponse, error) {
	return l.listSkillsImpl(spaceID, false)
}

// ListGlobalSkills 全局 skill 目录：组织级全员可见；个人级创建者及系统管理员可见。
func (l *LifecycleAPILogic) ListGlobalSkills() (*types.SkillWithCardsResponse, error) {
	return l.listSkillsImpl("", true)
}

func (l *LifecycleAPILogic) listSkillsImpl(spaceID string, global bool) (*types.SkillWithCardsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()

	type skillRow struct {
		SkillID                     string         `gorm:"column:skill_id"`
		SkillKey                    string         `gorm:"column:skill_key"`
		Name                        string         `gorm:"column:name"`
		CallCount                   int64          `gorm:"column:call_count"`
		FavoriteCount               int64          `gorm:"column:favorite_count"`
		IsFavorited                 bool           `gorm:"column:is_favorited"`
		DisplayName                 sql.NullString `gorm:"column:display_name"`
		Description                 sql.NullString `gorm:"column:description"`
		Category                    sql.NullString `gorm:"column:category"`
		Version                     string         `gorm:"column:version"`
		ApplicableAudienceScenarios sql.NullString `gorm:"column:applicable_audience_scenarios"`
		Visibility                  sql.NullString `gorm:"column:visibility"`
		CreatedBy                   sql.NullString `gorm:"column:created_by"`
		CreatedAt                   time.Time      `gorm:"column:created_at"`
		UpdatedAt                   time.Time      `gorm:"column:updated_at"`
		UsageFlow                   sql.NullString `gorm:"column:usage_flow"`
		Extra                       string         `gorm:"column:extra"`
		SpaceID                     sql.NullString `gorm:"column:space_id"`
	}

	var rows []skillRow
	selectSQL := `s.id AS skill_id, s.skill_key, s.name, s.display_name, s.description,
		        s.category, s.version, s.applicable_audience_scenarios, s.visibility, s.created_by, s.created_at, s.updated_at,
		        s.usage_flow, s.extra, s.space_id, COALESCE(s.call_count, 0) AS call_count,
		        COALESCE(fc.favorite_count, 0) AS favorite_count, false AS is_favorited`
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("skills s").
		Select(selectSQL).
		Joins(`LEFT JOIN (
			SELECT skill_id, COUNT(*) AS favorite_count
			FROM public.skill_favorites
			GROUP BY skill_id
		) fc ON fc.skill_id = s.id`).
		Where("s.deleted_at IS NULL AND s.status = 'ACTIVE'").
		Order("COALESCE(s.call_count, 0) DESC, s.created_at DESC")
	if userID != "" {
		selectSQL = strings.Replace(selectSQL, "false AS is_favorited", "(my_fav.user_id IS NOT NULL) AS is_favorited", 1)
		query = query.Select(selectSQL).
			Joins("LEFT JOIN public.skill_favorites my_fav ON my_fav.skill_id = s.id AND my_fav.user_id = ?", userID)
	}

	var authorizedIDs map[string]bool
	var err error
	if global {
		authorizedIDs, err = l.authorizedSkillIDsGlobal(userID)
	} else {
		authorizedIDs, err = l.authorizedSkillIDs(spaceID, userID, isAdmin, false)
	}
	if err != nil {
		return nil, err
	}
	if len(authorizedIDs) == 0 {
		return &types.SkillWithCardsResponse{Total: 0, Page: 1, PageSize: 0, List: []types.SkillWithCardsItem{}}, nil
	}
	ids := make([]string, 0, len(authorizedIDs))
	for id := range authorizedIDs {
		ids = append(ids, id)
	}
	query = query.Where("s.id IN ?", ids)

	if err := query.Scan(&rows).Error; err != nil {
		return nil, err
	}

	total := len(rows)

	skillIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		skillIDs = append(skillIDs, r.SkillID)
	}

	type nodeLinkRow struct {
		SkillID string `gorm:"column:skill_id"`
		NodeID  string `gorm:"column:node_id"`
	}
	var nodeLinks []nodeLinkRow
	if len(skillIDs) > 0 {
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("requirement_template_node_skills rtns").
			Select(`rtns.skill_id, rtns.template_node_id AS node_id`).
			Where("rtns.skill_id IN ? AND rtns.deleted_at IS NULL", skillIDs).
			Scan(&nodeLinks).Error; err != nil {
			return nil, err
		}
	}

	nodeIDSet := make(map[string]bool)
	skillNodes := make(map[string][]string)
	for _, nl := range nodeLinks {
		if !nodeIDSet[nl.NodeID] {
			nodeIDSet[nl.NodeID] = true
		}
		skillNodes[nl.SkillID] = append(skillNodes[nl.SkillID], nl.NodeID)
	}

	linkedNodeIDs := make([]string, 0, len(nodeIDSet))
	for nid := range nodeIDSet {
		linkedNodeIDs = append(linkedNodeIDs, nid)
	}

	type linkedNodeRow struct {
		NodeID       string `gorm:"column:node_id"`
		Title        string `gorm:"column:title"`
		RoleName     string `gorm:"column:role_name"`
		Series       string `gorm:"column:series"`
		TemplateName string `gorm:"column:template_name"`
	}
	cardRefByNodeID := make(map[string]types.SkillCardRef, len(linkedNodeIDs))
	if len(linkedNodeIDs) > 0 {
		var nodeRows []linkedNodeRow
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
			Table("requirement_template_nodes rtn").
			Select(`rtn.id AS node_id, rtn.title, rtn.series,
			        COALESCE(r.name, '') AS role_name, rt.name AS template_name`).
			Joins("JOIN requirement_template_phases rtp ON rtp.id = rtn.template_phase_id AND rtp.deleted_at IS NULL").
			Joins("JOIN requirement_templates rt ON rt.id = rtp.template_id AND rt.deleted_at IS NULL").
			Joins("LEFT JOIN roles r ON r.id = rtn.role_id").
			Where("rtn.id IN ? AND rtn.deleted_at IS NULL", linkedNodeIDs).
			Scan(&nodeRows).Error; err != nil {
			return nil, err
		}
		for _, n := range nodeRows {
			cardRefByNodeID[n.NodeID] = types.SkillCardRef{
				TemplateNodeID: n.NodeID,
				TemplateName:   n.TemplateName,
				CardTitle:      n.Title,
				RoleName:       n.RoleName,
				Series:         n.Series,
			}
		}
	}

	// 批量查询 USERS_GRANTS skill 的授权用户（含用户名和部门）
	type grantedUserRow struct {
		SkillID    string `gorm:"column:skill_id"`
		UserID     string `gorm:"column:user_id"`
		Username   string `gorm:"column:username"`
		Department string `gorm:"column:department"`
		AvatarURL  string `gorm:"column:avatar_url"`
	}
	grantedUsersMap := make(map[string][]types.SkillGrantedUser)
	{
		usersGrantsSkillIDs := make([]string, 0)
		for _, r := range rows {
			if normalizeVisibility(r.Visibility.String) == types.SkillVisibilityUsersGrants {
				usersGrantsSkillIDs = append(usersGrantsSkillIDs, r.SkillID)
			}
		}
		if len(usersGrantsSkillIDs) > 0 {
			var grantRows []grantedUserRow
			if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
				Table(`"public"."skill_grants" sg`).
				Select(`sg.skill_id, u.id AS user_id, u.username, COALESCE(u.department, '') AS department, COALESCE(u.avatar_url, '') AS avatar_url`).
				Joins(`JOIN "public"."users" u ON u.id = sg.user_id AND u.deleted_at IS NULL`).
				Where("sg.skill_id IN ? AND sg.user_id IS NOT NULL", usersGrantsSkillIDs).
				Scan(&grantRows).Error; err == nil {
				for _, gr := range grantRows {
					grantedUsersMap[gr.SkillID] = append(grantedUsersMap[gr.SkillID], types.SkillGrantedUser{
						ID:         gr.UserID,
						Username:   gr.Username,
						Department: gr.Department,
						AvatarURL:  strings.TrimSpace(gr.AvatarURL),
					})
				}
			}
		}
	}

	// 批量查询 Skill 上传人与版本更新人的用户名和头像，避免前端再请求全量 users 接口。
	creatorInfoMap := make(map[string]skillCreatorInfo)
	{
		creatorIDSet := make(map[string]struct{})
		for _, r := range rows {
			if id := strings.TrimSpace(r.CreatedBy.String); id != "" {
				creatorIDSet[id] = struct{}{}
			}
			for _, log := range skillChangeLogsFromExtra(r.Extra, nil) {
				if id := strings.TrimSpace(log.CreatedBy); id != "" {
					creatorIDSet[id] = struct{}{}
				}
			}
		}
		if len(creatorIDSet) > 0 {
			creatorIDs := make([]string, 0, len(creatorIDSet))
			for id := range creatorIDSet {
				creatorIDs = append(creatorIDs, id)
			}
			type creatorRow struct {
				ID        string `gorm:"column:id"`
				Username  string `gorm:"column:username"`
				AvatarURL string `gorm:"column:avatar_url"`
			}
			var creatorRows []creatorRow
			if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
				Table(`"public"."users"`).
				Select(`id, username, COALESCE(avatar_url, '') AS avatar_url`).
				Where("id IN ? AND deleted_at IS NULL", creatorIDs).
				Scan(&creatorRows).Error; err == nil {
				for _, cr := range creatorRows {
					creatorInfoMap[cr.ID] = skillCreatorInfo{Name: cr.Username, AvatarURL: strings.TrimSpace(cr.AvatarURL)}
				}
			}
		}
	}

	list := make([]types.SkillWithCardsItem, 0, len(rows))
	for _, r := range rows {
		linkedCards := make([]types.SkillCardRef, 0)
		for _, nid := range skillNodes[r.SkillID] {
			if ref, ok := cardRefByNodeID[nid]; ok {
				linkedCards = append(linkedCards, ref)
			}
		}

		grantedUsers := grantedUsersMap[r.SkillID]
		if grantedUsers == nil {
			grantedUsers = []types.SkillGrantedUser{}
		}
		grantedUserIDs := make([]string, 0, len(grantedUsers))
		for _, u := range grantedUsers {
			grantedUserIDs = append(grantedUserIDs, u.ID)
		}

		list = append(list, types.SkillWithCardsItem{
			SkillID:                     r.SkillID,
			SkillKey:                    r.SkillKey,
			Name:                        r.Name,
			CallCount:                   r.CallCount,
			FavoriteCount:               r.FavoriteCount,
			IsFavorited:                 r.IsFavorited,
			DisplayName:                 nullStringValOrDefault(r.DisplayName, r.Name),
			Description:                 r.Description.String,
			Category:                    r.Category.String,
			Version:                     normalizeSkillVersionLabel(firstNonEmpty(r.Version, "v1.0")),
			ChangeLogs:                  skillChangeLogsFromExtra(r.Extra, creatorInfoMap),
			ApplicableAudienceScenarios: r.ApplicableAudienceScenarios.String,
			UsageFlows:                  parseSkillUsageFlows(r.UsageFlow.String, r.Extra),
			Visibility:                  normalizeVisibility(r.Visibility.String),
			CanEdit:                     canEditSkill(isAdmin, r.CreatedBy.String, userID),
			LinkedCards:                 linkedCards,
			SpaceID:                     r.SpaceID.String,
			CreatedBy:                   r.CreatedBy.String,
			CreatedByName:               creatorInfoMap[r.CreatedBy.String].Name,
			CreatedByAvatarURL:          creatorInfoMap[r.CreatedBy.String].AvatarURL,
			CreatedAt:                   r.CreatedAt.Unix(),
			UpdatedAt:                   r.UpdatedAt.Unix(),
			GrantedUserIDs:              grantedUserIDs,
			GrantedUsers:                grantedUsers,
			Overview:                    skillOverviewFromExtra(r.Extra),
		})
	}

	return &types.SkillWithCardsResponse{Total: total, Page: 1, PageSize: total, List: list}, nil
}

// === 2. PATCH /skills — 批量编辑基础信息 ===

func (l *LifecycleAPILogic) PatchSpaceSkills(spaceID string, req *types.BatchPatchSkillsRequest) (*types.BatchPatchSkillsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database not configured")
	}

	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()

	resp := &types.BatchPatchSkillsResponse{
		Updated: []types.UpdatedSkillInfo{},
		Failed:  []types.FailedSkillInfo{},
	}

	for _, item := range req.Skills {
		skillID := strings.TrimSpace(item.SkillID)
		if skillID == "" {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: item.SkillID, Reason: "skillId is required"})
			continue
		}

		skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
		if err != nil {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: "skill not found"})
			continue
		}

		// 权限校验：非管理员只能编辑自己创建的
		if !canEditSkill(isAdmin, skill.CreatedBy.String, userID) {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: ErrPermSkillModify.Error()})
			continue
		}

		fields := make(map[string]any)
		if item.Name != "" {
			fields["name"] = strings.TrimSpace(item.Name)
		}
		if item.DisplayName != "" {
			fields["display_name"] = strings.TrimSpace(item.DisplayName)
		}
		if item.Description != "" {
			fields["description"] = strings.TrimSpace(item.Description)
		}
		version := normalizeSkillVersionLabel(item.Version)
		changeLog := strings.TrimSpace(item.ChangeLog)
		extraPayload := skillExtraPayloadFromRaw(skill.Extra)
		if version != "" {
			if skillVersionExists(extraPayload, version) {
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: fmt.Sprintf("version %s already exists", version)})
				continue
			}
			fields["version"] = version
		}
		if changeLog != "" {
			if version == "" {
				version = normalizeSkillVersionLabel(firstNonEmpty(skill.Version, "v1.0"))
			}
			extraPayload = appendSkillChangeLog(extraPayload, version, changeLog, userID)
			fields["extra"] = skillExtraPayloadJSON(extraPayload)
		}
		if item.Overview != nil {
			appendSkillOverview(extraPayload, item.Overview)
			fields["extra"] = skillExtraPayloadJSON(extraPayload)
		}
		if item.Category != "" {
			fields["category"] = strings.TrimSpace(item.Category)
		}
		if item.ApplicableAudienceScenarios != "" {
			fields["applicable_audience_scenarios"] = strings.TrimSpace(item.ApplicableAudienceScenarios)
		}
		if item.SkillResourceURL != "" {
			fields["skill_resource_url"] = strings.TrimSpace(item.SkillResourceURL)
		}

		hasUsageFlows := len(item.UsageFlows) > 0
		hasTemplateNodeIDs := len(item.TemplateNodeIDs) > 0
		if len(fields) == 0 && !hasUsageFlows && !hasTemplateNodeIDs {
			name := skill.Name
			resp.Updated = append(resp.Updated, types.UpdatedSkillInfo{SkillID: skillID, Name: name, UpdatedAt: skill.UpdatedAt.Unix()})
			continue
		}

		if len(fields) > 0 {
			if hasUsageFlows {
				fields["usage_flow"] = strings.TrimSpace(strings.Join(item.UsageFlows, "\n"))
			}
			if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, fields); err != nil {
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: friendlySkillWriteError(err)})
				continue
			}
		} else if hasUsageFlows {
			if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, map[string]any{
				"usage_flow": strings.TrimSpace(strings.Join(item.UsageFlows, "\n")),
			}); err != nil {
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: friendlySkillWriteError(err)})
				continue
			}
		}

		if hasTemplateNodeIDs {
			if err := l.replaceNodeSkillRelations(skillID, item.TemplateNodeIDs, userID); err != nil {
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: friendlySkillWriteError(err)})
				continue
			}
		}

		name := skill.Name
		if item.Name != "" {
			name = strings.TrimSpace(item.Name)
		}
		resp.Updated = append(resp.Updated, types.UpdatedSkillInfo{SkillID: skillID, Name: name, UpdatedAt: time.Now().Unix()})
	}

	return resp, nil
}

func (l *LifecycleAPILogic) ReplaceSpaceSkillFile(spaceID string, req *types.BatchPatchSkillsRequest, file SkillUploadFileInput) (*types.BatchPatchSkillsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("object storage not configured")
	}
	if req == nil || len(req.Skills) != 1 {
		return nil, fmt.Errorf("one skill is required")
	}
	item := req.Skills[0]
	skillID := strings.TrimSpace(item.SkillID)
	if skillID == "" {
		return nil, fmt.Errorf("skillId is required")
	}
	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
	if err != nil {
		return nil, fmt.Errorf("skill not found")
	}
	userID := l.currentUserID()
	if !canEditSkill(l.isSpaceOrSystemAdmin(), skill.CreatedBy.String, userID) {
		return nil, ErrPermSkillModify
	}
	if err := validateSkillUploadFile(file, ""); err != nil {
		return nil, err
	}
	objectID := storageObjectIDFromResourceURL(skillResourceURLFromRow(skill))
	filename := "SKILL.md"
	isZip := strings.EqualFold(filepath.Ext(file.FileName), ".zip")
	originalBody := file.Body // preserve for checksum calculation
	if isZip {
		extracted, err := singleSkillMarkdownFromZip(file)
		if err != nil {
			return nil, err
		}
		file = extracted
	} else {
		filename = cleanFilenameForZip(file.FileName)
	}
	if !strings.EqualFold(filename, "SKILL.md") {
		filename = "SKILL.md"
	}
	file.FileName = filename

	// Calculate and store content checksum
	checksum := calculateSkillChecksum(originalBody)

	// 兼容历史 skill：可能没有 storage:// 资源记录，直接走上传并回填资源字段。
	if objectID == "" {
		uploadResp, err := l.UploadSpaceSkillFiles(spaceID, []SkillUploadFileInput{file}, skillID)
		if err != nil {
			return nil, err
		}
		if len(uploadResp) == 0 || strings.TrimSpace(uploadResp[0].StorageObjectID) == "" {
			return nil, fmt.Errorf("skill resource not found")
		}
		objectID = strings.TrimSpace(uploadResp[0].StorageObjectID)
		item.SkillResourceURL = "storage://" + objectID
		resp, err := l.PatchSpaceSkills(spaceID, &types.BatchPatchSkillsRequest{SpaceID: req.SpaceID, Skills: []types.PatchSkillItem{item}})
		if err != nil {
			return nil, err
		}
		packageObjectID := ""
		if isZip {
			packageObjectID, err = l.replaceSkillPackageObjectFromArchive(spaceID, skillID, skill.SkillKey, originalBody)
		} else {
			packageObjectID, err = l.replaceSkillPackageObject(spaceID, skillID, skill.SkillKey, objectID, filename, file.Body)
		}
		if err != nil {
			return nil, err
		}
		updates := map[string]any{
			"skill_resource_url":        "storage://" + objectID,
			"current_storage_object_id": objectID,
			"content_checksum":          checksum,
		}
		if packageObjectID != "" {
			updates["package_storage_object_id"] = packageObjectID
		}
		if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, updates); err != nil {
			return nil, err
		}
		if packageObjectID != "" {
			if err := l.attachSkillVersionPackageObject(skillID, 1, packageObjectID); err != nil {
				return nil, err
			}
		}
		return resp, nil
	}
	objectRow, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, objectID)
	if err != nil {
		return nil, fmt.Errorf("skill resource not found")
	}

	contentType := firstNonEmpty(strings.TrimSpace(file.ContentType), objectRow.ContentType.String, "text/markdown")
	_, err = l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
		Key:         objectRow.ObjectKey,
		ContentType: contentType,
		Body:        file.Body,
	})
	if err != nil {
		return nil, err
	}
	packageObjectID := ""
	if isZip {
		packageObjectID, err = l.replaceSkillPackageObjectFromArchive(spaceID, skillID, skill.SkillKey, originalBody)
	} else {
		packageObjectID, err = l.replaceSkillPackageObject(spaceID, skillID, skill.SkillKey, objectRow.Id, filename, file.Body)
	}
	if err != nil {
		return nil, err
	}

	item.SkillResourceURL = "storage://" + objectRow.Id
	resp, err := l.PatchSpaceSkills(spaceID, &types.BatchPatchSkillsRequest{SpaceID: req.SpaceID, Skills: []types.PatchSkillItem{item}})
	if err != nil {
		return nil, err
	}
	updates := map[string]any{
		"skill_resource_url":        "storage://" + objectRow.Id,
		"current_storage_object_id": objectRow.Id,
		"content_checksum":          checksum,
	}
	if packageObjectID != "" {
		updates["package_storage_object_id"] = packageObjectID
	}
	if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, updates); err != nil {
		return nil, err
	}
	if packageObjectID != "" {
		if err := l.attachSkillVersionPackageObject(skillID, 1, packageObjectID); err != nil {
			return nil, err
		}
	}
	return resp, nil
}

func (l *LifecycleAPILogic) replaceNodeSkillRelations(skillID string, templateNodeIDs []string, userID string) error {
	nodeIDs := normalizeIDList(templateNodeIDs)
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			UPDATE public.requirement_template_node_skills
			SET deleted_at = NOW(), updated_at = NOW(), updated_by = NULLIF(?, '')::uuid
			WHERE skill_id = ? AND deleted_at IS NULL
		`, userID, skillID).Error; err != nil {
			return err
		}
		for _, nodeID := range nodeIDs {
			if err := tx.Exec(`
				INSERT INTO public.requirement_template_node_skills (
					id, template_node_id, skill_id, sort_order, is_default,
					created_at, updated_at, created_by, updated_by, extra
				) VALUES (?, ?, ?, 0, false, NOW(), NOW(), NULLIF(?, '')::uuid, NULLIF(?, '')::uuid, '{}'::jsonb)
				ON CONFLICT (template_node_id, skill_id) DO UPDATE SET
					deleted_at = NULL,
					updated_at = NOW(),
					updated_by = EXCLUDED.updated_by
			`, uuid.New().String(), nodeID, skillID, userID, userID).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func normalizeIDList(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	result := make([]string, 0, len(ids))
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

// === 3. PATCH /skills/:skillId/visibility — 编辑可见范围 ===

func (l *LifecycleAPILogic) PatchSpaceSkillVisibility(spaceID, skillID string, req *types.PatchSkillVisibilityRequest) (*types.PatchVisibilityResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil || l.svcCtx.SkillGrantsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	// 个人级升级为组织级属于组织权限变更，只允许系统管理员执行。
	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
	if err != nil {
		return nil, fmt.Errorf("skill not found")
	}
	currentUserID := l.currentUserID()
	if !l.isSystemAdmin() {
		return nil, ErrPermSkillVisibility
	}

	visibility := strings.TrimSpace(req.Visibility)
	if !isSupportedSkillVisibility(visibility) {
		return nil, fmt.Errorf("invalid visibility: %s", visibility)
	}

	previousVisibility := normalizeVisibility(skill.Visibility.String)
	extraPayload := appendSkillVisibilityChangeLog(skillExtraPayloadFromRaw(skill.Extra), previousVisibility, visibility, currentUserID)
	if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, map[string]any{
		"visibility": visibility,
		"extra":      skillExtraPayloadJSON(extraPayload),
		"updated_by": currentUserID,
	}); err != nil {
		return nil, err
	}

	if err := l.svcCtx.SkillGrantsModel.DeleteBySkillID(l.ctx, skillID); err != nil {
		return nil, err
	}

	return &types.PatchVisibilityResponse{SkillID: skillID, Visibility: visibility, UpdatedAt: time.Now().Unix()}, nil
}

// === 4. POST /skills — 批量新增 ===

func (l *LifecycleAPILogic) CreateSpaceSkills(spaceID string, req *types.BatchCreateSkillsRequest) (*types.BatchCreateSkillsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	userID := l.currentUserID()

	resp := &types.BatchCreateSkillsResponse{
		Created: []types.CreatedSkillInfo{},
		Failed:  []types.FailedSkillInfo{},
	}

	for _, item := range req.Skills {
		skillKey := strings.TrimSpace(item.SkillKey)
		if skillKey == "" {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: "", Reason: "skillKey is required"})
			continue
		}

		name := strings.TrimSpace(item.Name)
		if name == "" {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: "", Reason: "name is required"})
			continue
		}

		// 检查 skillKey 是否已被占用
		existing, _ := l.svcCtx.SkillsModel.FindOneBySkillKey(l.ctx, skillKey)
		if existing != nil {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: "", Reason: "skill_key已被占用，请使用其他skill_key"})
			continue
		}

		skillID := uuid.New().String()
		visibility := requestedCreateSkillVisibility(item.Visibility)

		version := normalizeSkillVersionLabel(firstNonEmpty(item.Version, "v1.0"))
		extra := map[string]any{}
		appendSkillOverview(extra, item.Overview)
		if len(item.UsageFlows) > 0 {
			b, _ := json.Marshal(item.UsageFlows)
			extra["usage_flows"] = json.RawMessage(b)
		}
		if folder := strings.TrimSpace(item.ExtraFolder); folder != "" {
			extra["folder"] = folder
		}
		if source := strings.TrimSpace(item.ExtraSource); source != "" {
			extra["source"] = source
		}
		if frontName := strings.TrimSpace(item.ExtraFrontmatterName); frontName != "" {
			extra["frontmatter_name"] = frontName
		}
		extra = appendSkillChangeLog(extra, version, firstNonEmpty(strings.TrimSpace(item.ChangeLog), "创建 Skill "+version), userID)
		extraJSON, _ := json.Marshal(extra)

		skillResourceURL := strings.TrimSpace(item.SkillResourceURL)
		skill := &model.Skills{
			Id:                          skillID,
			SpaceId:                     nullStringVal(spaceID),
			SkillKey:                    skillKey,
			Name:                        name,
			DisplayName:                 nullStringVal(item.DisplayName),
			Description:                 nullStringVal(item.Description),
			Category:                    nullStringVal(item.Category),
			Version:                     version,
			InputSchema:                 "{}",
			OutputSchema:                "{}",
			TimeoutSeconds:              300,
			ApplicableAudienceScenarios: nullStringVal(item.ApplicableAudienceScenarios),
			UsageFlow:                   nullStringVal(strings.TrimSpace(strings.Join(item.UsageFlows, "\n"))),
			Visibility:                  nullStringVal(visibility),
			SkillResourceUrl:            nullStringVal(skillResourceURL),
			Status:                      "ACTIVE",
			CreatedBy:                   nullStringVal(userID),
			UpdatedBy:                   nullStringVal(userID),
			Extra:                       string(extraJSON),
		}

		if _, err := l.svcCtx.SkillsModel.Insert(l.ctx, skill); err != nil {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: friendlySkillWriteError(err)})
			continue
		}

		if storageObjectID := storageObjectIDFromResourceURL(skillResourceURL); storageObjectID != "" {
			archivedURL, err := l.attachUploadedSkillObject(spaceID, skillID, skillKey, storageObjectID, 1)
			if err != nil {
				_ = l.svcCtx.SkillsModel.Delete(l.ctx, skillID)
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: fmt.Sprintf("attach skill resource failed: %v", err)})
				continue
			}
			skillResourceURL = archivedURL
		}

		// 关联模板节点
		linkFailed := false
		for _, tnID := range item.TemplateNodeIDs {
			if tnID = strings.TrimSpace(tnID); tnID == "" {
				continue
			}
			if err := l.insertNodeSkillRelation(tnID, skillID, userID); err != nil {
				_ = l.svcCtx.SkillsModel.Delete(l.ctx, skillID)
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: fmt.Sprintf("link template node %s failed: %v", tnID, err)})
				linkFailed = true
				break
			}
		}
		if linkFailed {
			continue
		}

		resp.Created = append(resp.Created, types.CreatedSkillInfo{SkillID: skillID, Name: name, Visibility: visibility, CreatedAt: time.Now().Unix()})
	}

	return resp, nil
}

func (l *LifecycleAPILogic) UploadSpaceSkillFiles(spaceID string, files []SkillUploadFileInput, skillID string) ([]types.UploadFileResponse, error) {
	if l.svcCtx == nil || l.svcCtx.StorageClient == nil || l.svcCtx.StorageObjectsModel == nil {
		return nil, fmt.Errorf("object storage not configured")
	}
	if !l.svcCtx.Conf().StorageMigration.SkillUploadObjectEnabled {
		return nil, fmt.Errorf("skill upload object storage is disabled")
	}
	spaceID = strings.TrimSpace(spaceID)
	if len(files) == 0 {
		return nil, fmt.Errorf("files is required")
	}

	skillID = strings.TrimSpace(skillID)
	if skillID != "" && len(files) != 1 {
		return nil, fmt.Errorf("skillId upload only supports one file")
	}
	if skillID != "" && filepath.Ext(files[0].FileName) != ".md" {
		return nil, fmt.Errorf("skillId upload only supports md file")
	}

	responses := make([]types.UploadFileResponse, 0, len(files))
	for _, file := range files {
		if len(file.Body) == 0 {
			return nil, fmt.Errorf("empty file: %s", strings.TrimSpace(file.FileName))
		}
		if skillID == "" && strings.EqualFold(filepath.Ext(file.FileName), ".zip") {
			zipResponses, err := l.uploadSkillZipSources(spaceID, file)
			if err != nil {
				return nil, err
			}
			responses = append(responses, zipResponses...)
			continue
		}
		if err := validateSkillUploadFile(file, skillID); err != nil {
			return nil, err
		}
		objectID := uuid.New().String()
		versionNo := int64(0)
		key := ""
		if skillID == "" {
			key = storage.SkillUploadRawObjectKey(spaceID, objectID, file.FileName)
		} else {
			var err error
			versionNo, err = l.nextSkillVersionNo(skillID)
			if err != nil {
				return nil, err
			}
			skillKey, err := l.skillKeyForID(skillID)
			if err != nil {
				return nil, err
			}
			key = storage.SkillUploadDirectoryObjectKey(spaceID, skillKey, file.FileName)
		}

		contentType := firstNonEmpty(strings.TrimSpace(file.ContentType), "application/octet-stream")
		putInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
			Key:         key,
			ContentType: contentType,
			Body:        file.Body,
		})
		if err != nil {
			return nil, err
		}

		now := time.Now()
		storageRow := &model.StorageObject{
			Id:          objectID,
			Provider:    putInfo.Provider,
			Bucket:      firstNonEmpty(putInfo.Bucket, l.svcCtx.Conf().ObjectStorage.Bucket),
			ObjectKey:   putInfo.Key,
			ContentType: nullStringVal(firstNonEmpty(putInfo.ContentType, contentType)),
			SizeBytes:   sql.NullInt64{Int64: putInfo.SizeBytes, Valid: putInfo.SizeBytes >= 0},
			Checksum:    nullStringVal(putInfo.Checksum),
			Status:      "ACTIVE",
			CreatedAt:   now,
			UpdatedAt:   now,
			CreatedBy:   nullStringVal(l.currentUserID()),
			UpdatedBy:   nullStringVal(l.currentUserID()),
			Extra:       skillUploadObjectExtra(spaceID, skillID, file.FileName, versionNo),
		}
		if err := l.insertOrReuseStorageObject(storageRow); err != nil {
			return nil, err
		}
		objectID = storageRow.Id

		if skillID != "" {
			if err := l.attachSkillVersionObject(skillID, versionNo, objectID, file.FileName); err != nil {
				return nil, err
			}
		}

		resourceURL, err := l.svcCtx.StorageClient.SignURL(l.ctx, putInfo.Key, l.skillUploadSignURLTTL())
		if err != nil {
			return nil, err
		}
		responses = append(responses, types.UploadFileResponse{
			ResourceURL:        resourceURL,
			StorageObjectID:    objectID,
			StorageResourceURL: "storage://" + objectID,
			FileName:           file.FileName,
			FileSize:           int64(len(file.Body)),
			MimeType:           firstNonEmpty(putInfo.ContentType, contentType),
		})
	}
	return responses, nil
}

func (l *LifecycleAPILogic) ImportSpaceSkillZip(spaceID string, file SkillUploadFileInput, manifest *types.ImportSkillsManifest) (*types.BatchCreateSkillsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.StorageClient == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("object storage not configured")
	}
	if !l.svcCtx.Conf().StorageMigration.SkillUploadObjectEnabled {
		return nil, fmt.Errorf("skill upload object storage is disabled")
	}
	spaceID = strings.TrimSpace(spaceID)
	if manifest == nil || len(manifest.Skills) == 0 {
		return nil, fmt.Errorf("manifest.skills is required")
	}
	if bodySpaceID := strings.TrimSpace(manifest.SpaceID); bodySpaceID != "" && bodySpaceID != spaceID {
		return nil, fmt.Errorf("spaceId mismatch")
	}
	if len(file.Body) == 0 || !strings.EqualFold(filepath.Ext(file.FileName), ".zip") {
		return nil, fmt.Errorf("one zip file is required")
	}

	entries, _, sources, err := parseSkillZipSources(file.Body)
	if err != nil {
		return nil, err
	}
	sourceByPath := make(map[string]skillZipSource, len(sources))
	for _, source := range sources {
		sourceByPath[source.SkillPath] = source
	}
	for _, item := range manifest.Skills {
		skillKey := strings.TrimSpace(item.SkillKey)
		if skillKey == "" {
			return nil, fmt.Errorf("skillKey is required")
		}
		if _, err := l.svcCtx.SkillsModel.FindOneBySkillKey(l.ctx, skillKey); err == nil {
			return &types.BatchCreateSkillsResponse{Created: []types.CreatedSkillInfo{}, Failed: []types.FailedSkillInfo{{SkillID: "", Reason: "skill_key已被占用，请使用其他skill_key"}}}, nil
		} else if err != model.ErrNotFound {
			return nil, err
		}
		if _, ok := sourceByPath[strings.TrimSpace(item.SkillPath)]; !ok {
			return nil, fmt.Errorf("skillPath not found in zip: %s", strings.TrimSpace(item.SkillPath))
		}
	}

	skillMDObjectIDBySkillKey := make(map[string]string, len(manifest.Skills))
	packageObjectIDBySkillKey := make(map[string]string, len(manifest.Skills))
	for _, item := range manifest.Skills {
		skillKey := strings.TrimSpace(item.SkillKey)
		skillPath := strings.TrimSpace(item.SkillPath)
		skillBody, err := findSkillZipEntryBody(entries, skillPath)
		if err != nil {
			return nil, err
		}
		skillMDObjectID, err := l.putSkillImportObject(
			spaceID,
			storage.SkillUploadDirectoryObjectKey(spaceID, skillKey, "SKILL.md"),
			"text/markdown; charset=utf-8",
			skillBody,
			skillUploadObjectExtra(spaceID, "", "SKILL.md", 1),
		)
		if err != nil {
			return nil, err
		}
		skillMDObjectIDBySkillKey[skillKey] = skillMDObjectID

		packageBody, err := zipSkillDirectory(entries, item.SkillDir)
		if err != nil {
			return nil, err
		}
		packageName := cleanDownloadFilename(firstNonEmpty(path.Base(firstNonEmpty(strings.Trim(item.SkillDir, "/"), item.SkillKey)), item.SkillKey)) + ".zip"
		packageObjectID, err := l.putSkillImportObject(
			spaceID,
			storage.SkillPackageObjectKey(spaceID, skillKey),
			"application/zip",
			packageBody,
			mustMarshalLogicJSON(map[string]any{"spaceId": spaceID, "filename": packageName, "source": "skill-package"}, "{}"),
		)
		if err != nil {
			return nil, err
		}
		packageObjectIDBySkillKey[skillKey] = packageObjectID
	}

	createReq := &types.BatchCreateSkillsRequest{SpaceID: spaceID, Skills: make([]types.CreateSkillItem, 0, len(manifest.Skills))}
	for _, item := range manifest.Skills {
		item.SkillPath = strings.TrimSpace(item.SkillPath)
		item.SkillResourceURL = "storage://" + skillMDObjectIDBySkillKey[strings.TrimSpace(item.SkillKey)]
		if item.ExtraSource == "" {
			item.ExtraSource = item.SkillPath
		}
		if item.ExtraFolder == "" {
			item.ExtraFolder = strings.Trim(strings.TrimSpace(item.SkillDir), "/")
		}
		if item.ExtraFrontmatterName == "" {
			item.ExtraFrontmatterName = sourceByPath[item.SkillPath].SkillName
		}
		createReq.Skills = append(createReq.Skills, item)
	}
	resp, err := l.createImportedSpaceSkills(spaceID, createReq, packageObjectIDBySkillKey)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

func findSkillZipEntryBody(entries []skillZipEntry, skillPath string) ([]byte, error) {
	skillPath = strings.Trim(strings.ReplaceAll(strings.TrimSpace(skillPath), "\\", "/"), "/")
	for _, entry := range entries {
		if strings.Trim(entry.Path, "/") == skillPath {
			return entry.Body, nil
		}
	}
	return nil, fmt.Errorf("skillPath not found in zip: %s", skillPath)
}

func (l *LifecycleAPILogic) putSkillImportObject(spaceID, objectKey, contentType string, body []byte, extra string) (string, error) {
	objectID := uuid.New().String()
	putInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
		Key:         objectKey,
		ContentType: contentType,
		Body:        body,
	})
	if err != nil {
		return "", err
	}
	now := time.Now()
	storageRow := &model.StorageObject{
		Id:          objectID,
		Provider:    putInfo.Provider,
		Bucket:      firstNonEmpty(putInfo.Bucket, l.svcCtx.Conf().ObjectStorage.Bucket),
		ObjectKey:   putInfo.Key,
		ContentType: nullStringVal(firstNonEmpty(putInfo.ContentType, contentType)),
		SizeBytes:   sql.NullInt64{Int64: putInfo.SizeBytes, Valid: putInfo.SizeBytes >= 0},
		Checksum:    nullStringVal(putInfo.Checksum),
		Status:      "ACTIVE",
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   nullStringVal(l.currentUserID()),
		UpdatedBy:   nullStringVal(l.currentUserID()),
		Extra:       firstNonEmpty(extra, "{}"),
	}
	if err := l.insertOrReuseStorageObject(storageRow); err != nil {
		return "", err
	}
	return storageRow.Id, nil
}

func (l *LifecycleAPILogic) createImportedSpaceSkills(spaceID string, req *types.BatchCreateSkillsRequest, packageObjectIDBySkillKey map[string]string) (*types.BatchCreateSkillsResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	userID := l.currentUserID()
	resp := &types.BatchCreateSkillsResponse{
		Created: []types.CreatedSkillInfo{},
		Failed:  []types.FailedSkillInfo{},
	}

	for _, item := range req.Skills {
		skillKey := strings.TrimSpace(item.SkillKey)
		if skillKey == "" {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: "", Reason: "skillKey is required"})
			continue
		}

		name := strings.TrimSpace(item.Name)
		if name == "" {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: "", Reason: "name is required"})
			continue
		}

		existing, _ := l.svcCtx.SkillsModel.FindOneBySkillKey(l.ctx, skillKey)
		if existing != nil {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: "", Reason: "skill_key已被占用，请使用其他skill_key"})
			continue
		}

		skillObjectID := storageObjectIDFromResourceURL(item.SkillResourceURL)
		if skillObjectID == "" {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: "", Reason: "skill resource object is required"})
			continue
		}

		visibility := requestedCreateSkillVisibility(item.Visibility)

		version := normalizeSkillVersionLabel(firstNonEmpty(item.Version, "v1.0"))
		extra := map[string]any{}
		appendSkillOverview(extra, item.Overview)
		if len(item.UsageFlows) > 0 {
			b, _ := json.Marshal(item.UsageFlows)
			extra["usage_flows"] = json.RawMessage(b)
		}
		if folder := strings.TrimSpace(item.ExtraFolder); folder != "" {
			extra["folder"] = folder
		}
		if source := strings.TrimSpace(item.ExtraSource); source != "" {
			extra["source"] = source
		}
		if frontName := strings.TrimSpace(item.ExtraFrontmatterName); frontName != "" {
			extra["frontmatter_name"] = frontName
		}
		extra = appendSkillChangeLog(extra, version, firstNonEmpty(strings.TrimSpace(item.ChangeLog), "创建 Skill "+version), userID)
		extraJSON, _ := json.Marshal(extra)

		skillID := uuid.New().String()
		packageObjectID := strings.TrimSpace(packageObjectIDBySkillKey[skillKey])
		skill := &model.Skills{
			Id:                          skillID,
			SpaceId:                     nullStringVal(spaceID),
			SkillKey:                    skillKey,
			Name:                        name,
			DisplayName:                 nullStringVal(item.DisplayName),
			Description:                 nullStringVal(item.Description),
			Category:                    nullStringVal(item.Category),
			Version:                     version,
			InputSchema:                 "{}",
			OutputSchema:                "{}",
			TimeoutSeconds:              300,
			ApplicableAudienceScenarios: nullStringVal(item.ApplicableAudienceScenarios),
			UsageFlow:                   nullStringVal(strings.TrimSpace(strings.Join(item.UsageFlows, "\n"))),
			Visibility:                  nullStringVal(visibility),
			SkillResourceUrl:            nullStringVal("storage://" + skillObjectID),
			CurrentStorageObjectId:      nullStringVal(skillObjectID),
			PackageStorageObjectId:      nullStringVal(packageObjectID),
			Status:                      "ACTIVE",
			CreatedBy:                   nullStringVal(userID),
			UpdatedBy:                   nullStringVal(userID),
			Extra:                       string(extraJSON),
		}

		if _, err := l.svcCtx.SkillsModel.Insert(l.ctx, skill); err != nil {
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: friendlySkillWriteError(err)})
			continue
		}

		if err := l.attachSkillVersionObject(skillID, 1, skillObjectID, "SKILL.md"); err != nil {
			_ = l.svcCtx.SkillsModel.Delete(l.ctx, skillID)
			resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: fmt.Sprintf("attach skill resource failed: %v", err)})
			continue
		}
		if packageObjectID != "" {
			if err := l.attachSkillVersionPackageObject(skillID, 1, packageObjectID); err != nil {
				_ = l.svcCtx.SkillsModel.Delete(l.ctx, skillID)
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: fmt.Sprintf("attach skill package failed: %v", err)})
				continue
			}
		}

		linkFailed := false
		for _, tnID := range item.TemplateNodeIDs {
			if tnID = strings.TrimSpace(tnID); tnID == "" {
				continue
			}
			if l.svcCtx.DefaultDB == nil {
				_ = l.svcCtx.SkillsModel.Delete(l.ctx, skillID)
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: "template node database not configured"})
				linkFailed = true
				break
			}
			if err := l.insertNodeSkillRelation(tnID, skillID, userID); err != nil {
				_ = l.svcCtx.SkillsModel.Delete(l.ctx, skillID)
				resp.Failed = append(resp.Failed, types.FailedSkillInfo{SkillID: skillID, Reason: fmt.Sprintf("link template node %s failed: %v", tnID, err)})
				linkFailed = true
				break
			}
		}
		if linkFailed {
			continue
		}

		resp.Created = append(resp.Created, types.CreatedSkillInfo{SkillID: skillID, Name: name, Visibility: visibility, CreatedAt: time.Now().Unix()})
	}

	return resp, nil
}

func (l *LifecycleAPILogic) insertOrReuseStorageObject(storageRow *model.StorageObject) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil || storageRow == nil {
		return fmt.Errorf("object storage not configured")
	}
	if err := l.svcCtx.StorageObjectsModel.Insert(l.ctx, storageRow); err != nil {
		bucket := strings.TrimSpace(storageRow.Bucket)
		objectKey := strings.TrimSpace(storageRow.ObjectKey)
		if bucket == "" || objectKey == "" {
			return err
		}
		existing, findErr := l.svcCtx.StorageObjectsModel.FindOneByBucketKey(l.ctx, bucket, objectKey)
		if findErr != nil {
			return err
		}
		storageRow.Id = existing.Id
	}
	return nil
}

type skillZipSource struct {
	RootDir           string
	SkillDir          string
	SkillPath         string
	SkillName         string
	SkillDescription  string
	StorageObjectID   string
	StorageObjectKey  string
	StorageResource   string
	SignedResourceURL string
	FileSize          int64
	MimeType          string
}

func (l *LifecycleAPILogic) uploadSkillZipSources(spaceID string, file SkillUploadFileInput) ([]types.UploadFileResponse, error) {
	entries, rootDir, sources, err := parseSkillZipSources(file.Body)
	if err != nil {
		return nil, err
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("skill zip must contain SKILL.md")
	}
	if rootDir == "" {
		rootDir = filenameWithoutExt(file.FileName)
	}
	for i := range sources {
		sources[i].RootDir = rootDir
	}
	archiveObjectID := uuid.New().String()
	archiveKey := storage.SkillUploadRawObjectKey(spaceID, archiveObjectID, file.FileName)
	archiveContentType := firstNonEmpty(strings.TrimSpace(file.ContentType), "application/zip")
	archivePutInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
		Key:         archiveKey,
		ContentType: archiveContentType,
		Body:        file.Body,
	})
	if err != nil {
		return nil, err
	}
	now := time.Now()
	archiveRow := &model.StorageObject{
		Id:          archiveObjectID,
		Provider:    archivePutInfo.Provider,
		Bucket:      firstNonEmpty(archivePutInfo.Bucket, l.svcCtx.Conf().ObjectStorage.Bucket),
		ObjectKey:   archivePutInfo.Key,
		ContentType: nullStringVal(firstNonEmpty(archivePutInfo.ContentType, archiveContentType)),
		SizeBytes:   sql.NullInt64{Int64: archivePutInfo.SizeBytes, Valid: archivePutInfo.SizeBytes >= 0},
		Checksum:    nullStringVal(archivePutInfo.Checksum),
		Status:      "ACTIVE",
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   nullStringVal(l.currentUserID()),
		UpdatedBy:   nullStringVal(l.currentUserID()),
		Extra:       mustMarshalLogicJSON(map[string]any{"spaceId": spaceID, "filename": strings.TrimSpace(file.FileName), "source": "skill-upload-zip-raw"}, "{}"),
	}
	if err := l.insertOrReuseStorageObject(archiveRow); err != nil {
		return nil, err
	}
	archiveObjectID = archiveRow.Id

	storedSources := make([]skillZipSource, 0, len(sources))
	for _, source := range sources {
		storedSources = append(storedSources, source)
	}

	for _, entry := range entries {
		objectID := uuid.New().String()
		key := storage.SkillUploadDirectoryObjectKey(spaceID, rootDir, entry.Path)
		contentType := contentTypeForZipEntry(entry.Path)
		putInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
			Key:         key,
			ContentType: contentType,
			Body:        entry.Body,
		})
		if err != nil {
			return nil, err
		}
		now := time.Now()
		storageRow := &model.StorageObject{
			Id:          objectID,
			Provider:    putInfo.Provider,
			Bucket:      firstNonEmpty(putInfo.Bucket, l.svcCtx.Conf().ObjectStorage.Bucket),
			ObjectKey:   putInfo.Key,
			ContentType: nullStringVal(firstNonEmpty(putInfo.ContentType, contentType)),
			SizeBytes:   sql.NullInt64{Int64: putInfo.SizeBytes, Valid: putInfo.SizeBytes >= 0},
			Checksum:    nullStringVal(putInfo.Checksum),
			Status:      "ACTIVE",
			CreatedAt:   now,
			UpdatedAt:   now,
			CreatedBy:   nullStringVal(l.currentUserID()),
			UpdatedBy:   nullStringVal(l.currentUserID()),
			Extra:       skillUploadObjectExtraWithArchive(spaceID, "", entry.Path, 0, archiveObjectID),
		}
		if err := l.insertOrReuseStorageObject(storageRow); err != nil {
			return nil, err
		}
		objectID = storageRow.Id
		for i := range storedSources {
			if storedSources[i].SkillPath == entry.Path {
				signedURL, err := l.svcCtx.StorageClient.SignURL(l.ctx, putInfo.Key, l.skillUploadSignURLTTL())
				if err != nil {
					return nil, err
				}
				storedSources[i].StorageObjectID = objectID
				storedSources[i].StorageObjectKey = putInfo.Key
				storedSources[i].StorageResource = "storage://" + objectID
				storedSources[i].SignedResourceURL = signedURL
				storedSources[i].FileSize = int64(len(entry.Body))
				storedSources[i].MimeType = firstNonEmpty(putInfo.ContentType, contentType)
			}
		}
	}

	responses := make([]types.UploadFileResponse, 0, len(storedSources))
	for _, source := range storedSources {
		if source.StorageObjectID == "" {
			return nil, fmt.Errorf("failed to store skill source: %s", source.SkillPath)
		}
		responses = append(responses, types.UploadFileResponse{
			ResourceURL:        source.SignedResourceURL,
			StorageObjectID:    source.StorageObjectID,
			StorageResourceURL: source.StorageResource,
			FileName:           source.SkillPath,
			FileSize:           source.FileSize,
			MimeType:           source.MimeType,
			RootDir:            source.RootDir,
			SkillDir:           source.SkillDir,
			SkillPath:          source.SkillPath,
			ParsedName:         source.SkillName,
			ParsedDescription:  source.SkillDescription,
		})
	}
	return responses, nil
}

func validateSkillUploadFile(file SkillUploadFileInput, skillID string) error {
	filename := strings.TrimSpace(file.FileName)
	if filename == "" {
		return fmt.Errorf("fileName is required")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if strings.TrimSpace(skillID) != "" && ext != ".md" {
		return fmt.Errorf("skillId upload only supports md file")
	}
	switch ext {
	case ".md":
		return validateSkillMarkdown(filename, file.Body)
	case ".zip":
		if strings.TrimSpace(skillID) != "" {
			return fmt.Errorf("skillId upload only supports md file")
		}
		return validateSkillZip(file.Body)
	default:
		return fmt.Errorf("unsupported skill file type: %s", filename)
	}
}

func validateSkillMarkdown(filename string, body []byte) error {
	_, _, err := parseSkillMarkdownMeta(filename, body)
	return err
}

func parseSkillMarkdownMeta(filename string, body []byte) (string, string, error) {
	if !strings.EqualFold(path.Base(strings.ReplaceAll(filename, "\\", "/")), "SKILL.md") {
		return "", "", fmt.Errorf("skill markdown file must be SKILL.md")
	}
	content := strings.TrimPrefix(string(body), "\ufeff")
	if !strings.HasPrefix(content, "---\n") && !strings.HasPrefix(content, "---\r\n") {
		return "", "", fmt.Errorf("SKILL.md frontmatter is required")
	}
	rest := content[3:]
	separator := "\n---"
	idx := strings.Index(rest, separator)
	if idx < 0 {
		return "", "", fmt.Errorf("SKILL.md frontmatter closing marker is required")
	}
	frontmatter := strings.TrimSpace(rest[:idx])
	bodyStart := strings.TrimSpace(rest[idx+len(separator):])
	bodyStart = strings.TrimPrefix(bodyStart, "\r")
	bodyStart = strings.TrimPrefix(bodyStart, "\n")
	if bodyStart == "" {
		return "", "", fmt.Errorf("SKILL.md body is required")
	}
	var meta struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
	}
	if err := yaml.Unmarshal([]byte(frontmatter), &meta); err != nil {
		return "", "", fmt.Errorf("invalid SKILL.md frontmatter: %w", err)
	}
	if strings.TrimSpace(meta.Name) == "" {
		return "", "", fmt.Errorf("SKILL.md frontmatter name is required")
	}
	if strings.TrimSpace(meta.Description) == "" {
		return "", "", fmt.Errorf("SKILL.md frontmatter description is required")
	}
	return strings.TrimSpace(meta.Name), strings.TrimSpace(meta.Description), nil
}

type skillZipEntry struct {
	Path string
	Body []byte
}

func validateSkillZip(body []byte) error {
	_, _, sources, err := parseSkillZipSources(body)
	if err != nil {
		return err
	}
	if len(sources) == 0 {
		return fmt.Errorf("skill zip must contain SKILL.md")
	}
	return nil

}

func parseSkillZipSources(body []byte) ([]skillZipEntry, string, []skillZipSource, error) {
	reader, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return nil, "", nil, fmt.Errorf("invalid skill zip: %w", err)
	}
	if len(reader.File) == 0 {
		return nil, "", nil, fmt.Errorf("skill zip is empty")
	}

	entries := make([]skillZipEntry, 0, len(reader.File))
	sources := make([]skillZipSource, 0)
	rootDir := ""
	rootCandidates := map[string]struct{}{}
	for _, file := range reader.File {
		cleanName, err := cleanSkillZipEntryPath(file.Name)
		if err != nil {
			return nil, "", nil, err
		}
		if cleanName == "" || isIgnoredSkillZipEntry(cleanName) || file.FileInfo().IsDir() {
			continue
		}
		data, err := readZipFile(file)
		if err != nil {
			return nil, "", nil, err
		}
		entries = append(entries, skillZipEntry{Path: cleanName, Body: data})
		parts := strings.Split(cleanName, "/")
		if len(parts) > 1 {
			rootCandidates[parts[0]] = struct{}{}
		}
		if strings.EqualFold(path.Base(cleanName), "SKILL.md") {
			skillName, skillDescription, err := parseSkillMarkdownMeta(cleanName, data)
			if err != nil {
				return nil, "", nil, err
			}
			skillDir := skillDirFromSkillPath(cleanName)
			sources = append(sources, skillZipSource{
				SkillDir:         skillDir,
				SkillPath:        cleanName,
				SkillName:        firstNonEmpty(skillName, path.Base(skillDir)),
				SkillDescription: skillDescription,
			})
		}
	}
	if len(entries) == 0 {
		return nil, "", nil, fmt.Errorf("skill zip is empty")
	}
	if len(rootCandidates) == 1 {
		for root := range rootCandidates {
			rootDir = root
		}
	}
	for i := range sources {
		sources[i].RootDir = rootDir
	}
	return entries, rootDir, sources, nil
}

func cleanSkillZipEntryPath(value string) (string, error) {
	name := strings.TrimSpace(strings.ReplaceAll(value, "\\", "/"))
	if name == "" {
		return "", nil
	}
	if strings.HasPrefix(name, "/") || strings.Contains(name, "../") || path.Clean("/"+name) != "/"+strings.Trim(name, "/") {
		return "", fmt.Errorf("skill zip contains unsafe path: %s", value)
	}
	cleanName := strings.Trim(path.Clean(name), "/")
	if cleanName == "." {
		return "", nil
	}
	return cleanName, nil
}

func skillDirFromSkillPath(skillPath string) string {
	dir := path.Dir(strings.Trim(skillPath, "/"))
	if dir == "." || dir == "" {
		return ""
	}
	return dir
}

func zipSkillDirectory(entries []skillZipEntry, skillDir string) ([]byte, error) {
	skillDir = strings.Trim(strings.TrimSpace(skillDir), "/")
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	matched := false
	for _, entry := range entries {
		entryPath := strings.Trim(entry.Path, "/")
		if skillDir != "" && entryPath != skillDir && !strings.HasPrefix(entryPath, skillDir+"/") {
			continue
		}
		name := strings.TrimPrefix(entryPath, skillDir+"/")
		if name == "" || strings.HasPrefix(name, "../") {
			name = path.Base(entryPath)
		}
		writer, err := zw.Create(name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := writer.Write(entry.Body); err != nil {
			_ = zw.Close()
			return nil, err
		}
		matched = true
	}
	if !matched {
		_ = zw.Close()
		return nil, fmt.Errorf("skillDir not found in zip: %s", skillDir)
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func filenameWithoutExt(filename string) string {
	base := strings.TrimSpace(path.Base(strings.ReplaceAll(filename, "\\", "/")))
	if base == "." || base == "/" || base == "" {
		return "skill"
	}
	name := strings.TrimSuffix(base, path.Ext(base))
	if strings.TrimSpace(name) == "" {
		return "skill"
	}
	return strings.TrimSpace(name)
}

func contentTypeForZipEntry(filename string) string {
	switch strings.ToLower(path.Ext(filename)) {
	case ".md":
		return "text/markdown"
	case ".json":
		return "application/json"
	case ".txt", ".csv", ".log":
		return "text/plain"
	case ".yaml", ".yml":
		return "application/yaml"
	default:
		return "application/octet-stream"
	}
}

func isIgnoredSkillZipEntry(name string) bool {
	parts := strings.Split(strings.Trim(name, "/"), "/")
	for _, part := range parts {
		normalized := strings.ToLower(strings.TrimSpace(part))
		switch normalized {
		case "", "__macosx", ".ds_store":
			return true
		}
		if strings.HasPrefix(normalized, "._") {
			return true
		}
	}
	return false
}

func readZipFile(file *zip.File) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("read skill zip file failed: %w", err)
	}
	defer rc.Close()
	body, err := io.ReadAll(rc)
	if err != nil {
		return nil, fmt.Errorf("read skill zip file failed: %w", err)
	}
	return body, nil
}

func (l *LifecycleAPILogic) insertNodeSkillRelation(nodeID, skillID, userID string) error {
	query := `
			INSERT INTO public.requirement_template_node_skills (
				id, template_node_id, skill_id, sort_order, is_default,
				created_at, updated_at, created_by, updated_by, extra
			) VALUES ($1, $2, $3, 0, false, NOW(), NOW(), NULLIF($4, '')::uuid, NULLIF($4, '')::uuid, '{}'::jsonb)
		ON CONFLICT (template_node_id, skill_id) DO UPDATE SET
			deleted_at = NULL,
			updated_at = NOW(),
			updated_by = EXCLUDED.updated_by
	`
	result := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(query, uuid.New().String(), nodeID, skillID, userID)
	return result.Error
}

func (l *LifecycleAPILogic) nextSkillVersionNo(skillID string) (int64, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return 1, nil
	}
	var maxVersion sql.NullInt64
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw("select max(version_no) from public.skill_versions where skill_id = ?", strings.TrimSpace(skillID)).
		Scan(&maxVersion).Error
	if err != nil {
		return 0, err
	}
	if !maxVersion.Valid || maxVersion.Int64 < 1 {
		return 1, nil
	}
	return maxVersion.Int64 + 1, nil
}

func (l *LifecycleAPILogic) skillKeyForID(skillID string) (string, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return "", fmt.Errorf("database not configured")
	}
	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, strings.TrimSpace(skillID))
	if err != nil {
		return "", fmt.Errorf("skill not found")
	}
	skillKey := strings.TrimSpace(skill.SkillKey)
	if skillKey == "" {
		return "", fmt.Errorf("skillKey is required")
	}
	return skillKey, nil
}

func (l *LifecycleAPILogic) attachUploadedSkillObject(spaceID, skillID, skillKey, uploadObjectID string, versionNo int64) (string, error) {
	if l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return "", fmt.Errorf("object storage not configured")
	}
	uploadObject, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, strings.TrimSpace(uploadObjectID))
	if err != nil {
		return "", err
	}
	filename := skillUploadFilenameFromExtra(uploadObject.Extra)
	if filename == "" {
		filename = path.Base(uploadObject.ObjectKey)
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, uploadObject.ObjectKey)
	if err != nil {
		return "", err
	}
	archiveObjectID := uuid.New().String()
	archiveKey := storage.SkillUploadDirectoryObjectKey(spaceID, skillKey, filename)
	contentType := firstNonEmpty(uploadObject.ContentType.String, "application/octet-stream")
	putInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
		Key:         archiveKey,
		ContentType: contentType,
		Body:        body,
	})
	if err != nil {
		return "", err
	}
	now := time.Now()
	archiveObject := &model.StorageObject{
		Id:          archiveObjectID,
		Provider:    putInfo.Provider,
		Bucket:      firstNonEmpty(putInfo.Bucket, uploadObject.Bucket, l.svcCtx.Conf().ObjectStorage.Bucket),
		ObjectKey:   putInfo.Key,
		Region:      uploadObject.Region,
		ContentType: nullStringVal(firstNonEmpty(putInfo.ContentType, contentType)),
		SizeBytes:   sql.NullInt64{Int64: putInfo.SizeBytes, Valid: putInfo.SizeBytes >= 0},
		Checksum:    nullStringVal(putInfo.Checksum),
		Status:      "ACTIVE",
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   nullStringVal(l.currentUserID()),
		UpdatedBy:   nullStringVal(l.currentUserID()),
		Extra:       skillUploadObjectExtra(spaceID, skillID, filename, versionNo),
	}
	if err := l.insertOrReuseStorageObject(archiveObject); err != nil {
		return "", err
	}
	archiveObjectID = archiveObject.Id
	if err := l.attachSkillVersionObject(skillID, versionNo, archiveObjectID, filename); err != nil {
		return "", err
	}
	if strings.EqualFold(filepath.Ext(filename), ".md") {
		if err := l.archiveUploadedSkillPackage(spaceID, skillID, skillKey, archiveObjectID, filename, body, versionNo, uploadObject); err != nil {
			return "", err
		}
	}
	return "storage://" + archiveObjectID, nil
}

func (l *LifecycleAPILogic) archiveUploadedSkillPackage(spaceID, skillID, skillKey, sourceObjectID, filename string, body []byte, versionNo int64, uploadObject *model.StorageObject) error {
	if l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return fmt.Errorf("object storage not configured")
	}
	packageBody, sourceForExtra, err := l.buildUploadedSkillPackageBody(skillKey, sourceObjectID, filename, body, uploadObject)
	if err != nil {
		return err
	}

	packageObjectID := uuid.New().String()
	packageFilename := cleanDownloadFilename(skillKey) + ".zip"
	packageKey := storage.SkillPackageObjectKey(spaceID, skillKey)
	putInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
		Key:         packageKey,
		ContentType: "application/zip",
		Body:        packageBody,
	})
	if err != nil {
		return err
	}
	now := time.Now()
	packageObject := &model.StorageObject{
		Id:          packageObjectID,
		Provider:    putInfo.Provider,
		Bucket:      firstNonEmpty(putInfo.Bucket, l.svcCtx.Conf().ObjectStorage.Bucket),
		ObjectKey:   putInfo.Key,
		ContentType: nullStringVal(firstNonEmpty(putInfo.ContentType, "application/zip")),
		SizeBytes:   sql.NullInt64{Int64: putInfo.SizeBytes, Valid: putInfo.SizeBytes >= 0},
		Checksum:    nullStringVal(putInfo.Checksum),
		Status:      "ACTIVE",
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   nullStringVal(l.currentUserID()),
		UpdatedBy:   nullStringVal(l.currentUserID()),
		Extra:       skillArchiveObjectExtra(spaceID, skillID, skillKey, sourceForExtra, packageFilename, versionNo),
	}
	if err := l.insertOrReuseStorageObject(packageObject); err != nil {
		return err
	}
	if err := l.syncSkillDirectoryFromPackage(spaceID, skillID, skillKey, packageBody, versionNo); err != nil {
		return err
	}
	if l.svcCtx.SkillsModel != nil {
		if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, map[string]any{"package_storage_object_id": packageObject.Id}); err != nil {
			return err
		}
	}
	return l.attachSkillVersionPackageObject(skillID, versionNo, packageObject.Id)
}

func (l *LifecycleAPILogic) syncSkillDirectoryFromPackage(spaceID, skillID, skillKey string, packageBody []byte, versionNo int64) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageClient == nil || l.svcCtx.StorageObjectsModel == nil {
		return fmt.Errorf("object storage not configured")
	}
	reader, err := zip.NewReader(bytes.NewReader(packageBody), int64(len(packageBody)))
	if err != nil {
		return err
	}
	root := cleanDownloadFilename(skillKey)
	for _, file := range reader.File {
		if file == nil || file.FileInfo().IsDir() {
			continue
		}
		entryName := strings.Trim(strings.ReplaceAll(file.Name, "\\", "/"), "/")
		if entryName == "" || isIgnoredSkillZipEntry(entryName) {
			continue
		}
		relative := entryName
		if strings.HasPrefix(relative, root+"/") {
			relative = strings.TrimPrefix(relative, root+"/")
		}
		relative = strings.Trim(relative, "/")
		if relative == "" {
			continue
		}
		if strings.EqualFold(path.Ext(relative), ".zip") {
			continue
		}
		body, err := readZipFile(file)
		if err != nil {
			return err
		}
		contentType := contentTypeForZipEntry(relative)
		key := storage.SkillUploadDirectoryObjectKey(spaceID, skillKey, relative)
		putInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
			Key:         key,
			ContentType: contentType,
			Body:        body,
		})
		if err != nil {
			return err
		}
		now := time.Now()
		storageRow := &model.StorageObject{
			Id:          uuid.New().String(),
			Provider:    putInfo.Provider,
			Bucket:      firstNonEmpty(putInfo.Bucket, l.svcCtx.Conf().ObjectStorage.Bucket),
			ObjectKey:   putInfo.Key,
			ContentType: nullStringVal(firstNonEmpty(putInfo.ContentType, contentType)),
			SizeBytes:   sql.NullInt64{Int64: putInfo.SizeBytes, Valid: putInfo.SizeBytes >= 0},
			Checksum:    nullStringVal(putInfo.Checksum),
			Status:      "ACTIVE",
			CreatedAt:   now,
			UpdatedAt:   now,
			CreatedBy:   nullStringVal(l.currentUserID()),
			UpdatedBy:   nullStringVal(l.currentUserID()),
			Extra:       skillUploadObjectExtra(spaceID, skillID, relative, versionNo),
		}
		if err := l.insertOrReuseStorageObject(storageRow); err != nil {
			return err
		}
	}
	return nil
}

func (l *LifecycleAPILogic) buildUploadedSkillPackageBody(skillKey, sourceObjectID, filename string, body []byte, uploadObject *model.StorageObject) ([]byte, string, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.StorageClient == nil || uploadObject == nil {
		pkg, err := buildSingleSkillPackageBody(skillKey, filename, body)
		return pkg, strings.TrimSpace(sourceObjectID), err
	}
	sourceArchiveObjectID := skillUploadSourceArchiveObjectIDFromExtra(uploadObject.Extra)
	if sourceArchiveObjectID != "" && l.svcCtx.StorageObjectsModel != nil {
		archiveObject, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, sourceArchiveObjectID)
		if err == nil && strings.TrimSpace(archiveObject.ObjectKey) != "" {
			archiveBody, getErr := l.svcCtx.StorageClient.Get(l.ctx, archiveObject.ObjectKey)
			if getErr == nil && len(archiveBody) > 0 {
				normalizedBody, normalizeErr := normalizeSkillPackageRoot(archiveBody, skillKey)
				if normalizeErr == nil {
					return normalizedBody, sourceArchiveObjectID, nil
				}
				return archiveBody, sourceArchiveObjectID, nil
			}
		}
	}
	baseKey, relativeFile := skillUploadSourcePrefix(uploadObject.ObjectKey, filename)
	if baseKey == "" {
		pkg, err := buildSingleSkillPackageBody(skillKey, filename, body)
		return pkg, strings.TrimSpace(sourceObjectID), err
	}
	listed, err := l.svcCtx.StorageClient.List(l.ctx, baseKey)
	if err != nil || len(listed) == 0 {
		pkg, buildErr := buildSingleSkillPackageBody(skillKey, filename, body)
		return pkg, strings.TrimSpace(sourceObjectID), buildErr
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	added := 0
	for _, object := range listed {
		objectKey := strings.TrimSpace(object.Key)
		if objectKey == "" {
			continue
		}
		relativeName := strings.TrimPrefix(strings.Trim(objectKey, "/"), strings.Trim(baseKey, "/")+"/")
		relativeName = strings.Trim(relativeName, "/")
		if relativeName == "" || strings.HasPrefix(relativeName, "../") {
			continue
		}
		if strings.EqualFold(path.Ext(relativeName), ".zip") {
			continue
		}
		entryName := path.Join(cleanDownloadFilename(skillKey), relativeName)
		writer, err := zw.Create(entryName)
		if err != nil {
			_ = zw.Close()
			return nil, "", err
		}
		if strings.EqualFold(strings.Trim(relativeName, "/"), relativeFile) {
			if _, err := writer.Write(body); err != nil {
				_ = zw.Close()
				return nil, "", err
			}
			added++
			continue
		}
		fileBody, err := l.svcCtx.StorageClient.Get(l.ctx, objectKey)
		if err != nil {
			_ = zw.Close()
			return nil, "", err
		}
		if _, err := writer.Write(fileBody); err != nil {
			_ = zw.Close()
			return nil, "", err
		}
		added++
	}
	if added == 0 {
		_ = zw.Close()
		pkg, buildErr := buildSingleSkillPackageBody(skillKey, filename, body)
		return pkg, strings.TrimSpace(sourceObjectID), buildErr
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), strings.TrimSpace(sourceObjectID), nil
}

func skillUploadSourcePrefix(objectKey, filename string) (string, string) {
	cleanKey := strings.Trim(strings.ReplaceAll(strings.TrimSpace(objectKey), "\\", "/"), "/")
	cleanName := strings.Trim(strings.ReplaceAll(strings.TrimSpace(filename), "\\", "/"), "/")
	if cleanKey == "" || cleanName == "" {
		return "", ""
	}
	if !strings.HasSuffix(cleanKey, cleanName) {
		return path.Dir(cleanKey), path.Base(cleanName)
	}
	prefix := strings.Trim(strings.TrimSuffix(cleanKey, cleanName), "/")
	if prefix == "" {
		return "", ""
	}
	return prefix, cleanName
}

func normalizeSkillPackageRoot(zipBody []byte, skillKey string) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(zipBody), int64(len(zipBody)))
	if err != nil {
		return nil, err
	}
	skillPath := ""
	for _, file := range reader.File {
		if file == nil || file.FileInfo().IsDir() {
			continue
		}
		name, err := cleanSkillZipEntryPath(file.Name)
		if err != nil {
			return nil, err
		}
		if name == "" || isIgnoredSkillZipEntry(name) || !strings.EqualFold(path.Base(name), "SKILL.md") {
			continue
		}
		if skillPath != "" {
			return nil, fmt.Errorf("skill zip must contain exactly one SKILL.md")
		}
		skillPath = name
	}
	if skillPath == "" {
		return nil, fmt.Errorf("skill zip must contain SKILL.md")
	}

	skillDir := path.Dir(skillPath)
	if skillDir == "." {
		skillDir = ""
	}
	root := cleanDownloadFilename(skillKey)
	if root == "" {
		root = "skill"
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, file := range reader.File {
		if file == nil || file.FileInfo().IsDir() {
			continue
		}
		name, err := cleanSkillZipEntryPath(file.Name)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if name == "" || isIgnoredSkillZipEntry(name) {
			continue
		}
		relative := name
		if skillDir != "" {
			prefix := skillDir + "/"
			if !strings.HasPrefix(relative, prefix) {
				continue
			}
			relative = strings.TrimPrefix(relative, prefix)
		}
		if relative == "" {
			continue
		}
		if name == skillPath {
			relative = "SKILL.md"
		}
		targetName := path.Join(root, relative)
		header := file.FileHeader
		header.Name = targetName
		writer, err := zw.CreateHeader(&header)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		rc, err := file.Open()
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		_, copyErr := io.Copy(writer, rc)
		closeErr := rc.Close()
		if copyErr != nil {
			_ = zw.Close()
			return nil, copyErr
		}
		if closeErr != nil {
			_ = zw.Close()
			return nil, closeErr
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (l *LifecycleAPILogic) replaceSkillPackageObject(spaceID, skillID, skillKey, sourceObjectID, filename string, body []byte) (string, error) {
	if l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return "", fmt.Errorf("object storage not configured")
	}
	packageBody, err := buildSingleSkillPackageBody(skillKey, filename, body)
	if err != nil {
		return "", err
	}
	return l.persistSkillPackageObject(spaceID, skillID, skillKey, packageBody)
}

// replaceSkillPackageObjectFromArchive keeps the unique Skill directory and normalizes its package root.
func (l *LifecycleAPILogic) replaceSkillPackageObjectFromArchive(spaceID, skillID, skillKey string, archiveBody []byte) (string, error) {
	if l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return "", fmt.Errorf("object storage not configured")
	}
	normalizedBody, err := normalizeSkillPackageRoot(archiveBody, skillKey)
	if err != nil {
		return "", err
	}
	return l.persistSkillPackageObject(spaceID, skillID, skillKey, normalizedBody)
}

func (l *LifecycleAPILogic) persistSkillPackageObject(spaceID, skillID, skillKey string, packageBody []byte) (string, error) {
	packageObjectID := ""
	sourceObjectID := ""
	if skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, strings.TrimSpace(skillID)); err == nil {
		packageObjectID = strings.TrimSpace(skill.PackageStorageObjectId.String)
		sourceObjectID = storageObjectIDFromResourceURL(skillResourceURLFromRow(skill))
	}
	if packageObjectID == "" {
		var err error
		packageObjectID, err = l.latestSkillPackageObjectID(skillID)
		if err != nil {
			return "", err
		}
	}
	packageKey := storage.SkillPackageObjectKey(spaceID, skillKey)
	if packageObjectID != "" {
		objectRow, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, packageObjectID)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(objectRow.ObjectKey) == packageKey {
			packageKey = objectRow.ObjectKey
		} else {
			packageObjectID = uuid.New().String()
		}
	} else {
		packageObjectID = uuid.New().String()
	}
	putInfo, err := l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
		Key:         packageKey,
		ContentType: "application/zip",
		Body:        packageBody,
	})
	if err != nil {
		return "", err
	}
	if packageObjectID != "" {
		if _, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, packageObjectID); err == nil {
			if l.svcCtx.SkillsModel != nil {
				if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, map[string]any{"package_storage_object_id": packageObjectID}); err != nil {
					return "", err
				}
			}
			return packageObjectID, nil
		}
	}
	now := time.Now()
	packageObject := &model.StorageObject{
		Id:          packageObjectID,
		Provider:    putInfo.Provider,
		Bucket:      firstNonEmpty(putInfo.Bucket, l.svcCtx.Conf().ObjectStorage.Bucket),
		ObjectKey:   putInfo.Key,
		ContentType: nullStringVal(firstNonEmpty(putInfo.ContentType, "application/zip")),
		SizeBytes:   sql.NullInt64{Int64: putInfo.SizeBytes, Valid: putInfo.SizeBytes >= 0},
		Checksum:    nullStringVal(putInfo.Checksum),
		Status:      "ACTIVE",
		CreatedAt:   now,
		UpdatedAt:   now,
		CreatedBy:   nullStringVal(l.currentUserID()),
		UpdatedBy:   nullStringVal(l.currentUserID()),
		Extra:       skillArchiveObjectExtra(spaceID, skillID, skillKey, sourceObjectID, cleanDownloadFilename(skillKey)+".zip", 1),
	}
	if err := l.insertOrReuseStorageObject(packageObject); err != nil {
		return "", err
	}
	if l.svcCtx.SkillsModel != nil {
		if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, map[string]any{"package_storage_object_id": packageObject.Id}); err != nil {
			return "", err
		}
	}
	return packageObject.Id, nil
}

func (l *LifecycleAPILogic) attachSkillVersionObject(skillID string, versionNo int64, objectID, filename string) error {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil
	}
	fileColumn := "package_object_id"
	if strings.EqualFold(filepath.Ext(filename), ".md") {
		fileColumn = "skill_md_object_id"
	}
	userID := nullStringVal(l.currentUserID())
	extra := mustMarshalLogicJSON(map[string]any{"filename": strings.TrimSpace(filename)}, "{}")
	query := fmt.Sprintf(`
		insert into public.skill_versions (
			id, skill_id, version_no, %s, created_by, extra
		) values (?, ?, ?, ?, ?, ?::jsonb)
		on conflict (skill_id, version_no) do update set
			%s = excluded.%s,
			extra = excluded.extra
	`, fileColumn, fileColumn, fileColumn)
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(query, uuid.New().String(), skillID, versionNo, objectID, userID, extra).Error; err != nil {
		return err
	}
	if l.svcCtx.SkillsModel != nil {
		return l.svcCtx.SkillsModel.UpdateFields(l.ctx, skillID, map[string]any{
			"skill_resource_url":        "storage://" + objectID,
			"current_storage_object_id": objectID,
		})
	}
	return nil
}

func (l *LifecycleAPILogic) attachSkillVersionPackageObject(skillID string, versionNo int64, objectID string) error {
	if l.svcCtx != nil && l.svcCtx.SkillsModel != nil && strings.TrimSpace(objectID) != "" {
		if err := l.svcCtx.SkillsModel.UpdateFields(l.ctx, strings.TrimSpace(skillID), map[string]any{"package_storage_object_id": strings.TrimSpace(objectID)}); err != nil {
			return err
		}
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil
	}
	query := `
		insert into public.skill_versions (
			id, skill_id, version_no, package_object_id, created_by, extra
		) values (?, ?, ?, ?, ?, '{}'::jsonb)
		on conflict (skill_id, version_no) do update set
			package_object_id = excluded.package_object_id
	`
	return l.svcCtx.DefaultDB.WithContext(l.ctx).Exec(query, uuid.New().String(), skillID, versionNo, objectID, nullStringVal(l.currentUserID())).Error
}

func (l *LifecycleAPILogic) skillPackageSignedURL(skillID string) string {
	if l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return ""
	}
	packageObjectID, err := l.skillPackageObjectID(skillID)
	if err != nil || strings.TrimSpace(packageObjectID) == "" {
		return ""
	}
	objectRow, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, packageObjectID)
	if err != nil {
		return ""
	}
	signedURL, err := l.svcCtx.StorageClient.SignURL(l.ctx, objectRow.ObjectKey, l.skillUploadSignURLTTL())
	if err != nil {
		return ""
	}
	return signedURL
}

func (l *LifecycleAPILogic) skillUploadSignURLTTL() int {
	if l == nil || l.svcCtx == nil || l.svcCtx.Conf().ObjectStorage.SignURLTTLSeconds <= 0 {
		return 300
	}
	return l.svcCtx.Conf().ObjectStorage.SignURLTTLSeconds
}

func skillUploadObjectExtra(spaceID, skillID, filename string, versionNo int64) string {
	return skillUploadObjectExtraWithArchive(spaceID, skillID, filename, versionNo, "")
}

func skillUploadObjectExtraWithArchive(spaceID, skillID, filename string, versionNo int64, sourceArchiveObjectID string) string {
	payload := map[string]any{
		"spaceId":  strings.TrimSpace(spaceID),
		"filename": strings.TrimSpace(filename),
	}
	if strings.TrimSpace(skillID) != "" {
		payload["skillId"] = strings.TrimSpace(skillID)
		payload["versionNo"] = versionNo
	}
	if strings.TrimSpace(sourceArchiveObjectID) != "" {
		payload["sourceArchiveObjectId"] = strings.TrimSpace(sourceArchiveObjectID)
	}
	return mustMarshalLogicJSON(payload, "{}")
}

func skillArchiveObjectExtra(spaceID, skillID, skillKey, sourceObjectID, filename string, versionNo int64) string {
	return mustMarshalLogicJSON(map[string]any{
		"spaceId":        strings.TrimSpace(spaceID),
		"skillId":        strings.TrimSpace(skillID),
		"skillKey":       strings.TrimSpace(skillKey),
		"versionNo":      versionNo,
		"filename":       strings.TrimSpace(filename),
		"sourceObjectId": strings.TrimSpace(sourceObjectID),
		"source":         "skill-upload-archive",
	}, "{}")
}

func skillUploadFilenameFromExtra(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var payload struct {
		Filename string `json:"filename"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return ""
	}
	return strings.TrimSpace(payload.Filename)
}

func skillUploadSourceArchiveObjectIDFromExtra(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var payload struct {
		SourceArchiveObjectID string `json:"sourceArchiveObjectId"`
	}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return ""
	}
	return strings.TrimSpace(payload.SourceArchiveObjectID)
}

func mustMarshalLogicJSON(value any, fallback string) string {
	data, err := json.Marshal(value)
	if err != nil {
		return fallback
	}
	return string(data)
}

// === 5. GET /skills/:skillId — 获取明细 ===

func (l *LifecycleAPILogic) GetSpaceSkillDetail(spaceID, skillID string) (*types.SkillDetailResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	isAdmin := l.isSpaceOrSystemAdmin()

	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
	if err != nil {
		return nil, fmt.Errorf("skill not found")
	}
	userID := l.currentUserID()

	authorizedIDs, err := l.authorizedSkillIDs(spaceID, userID, isAdmin, false, skillID)
	if err != nil {
		return nil, err
	}
	if authorizedIDs != nil && !authorizedIDs[skillID] {
		return nil, fmt.Errorf("skill not found")
	}

	return l.skillDetailResponse(skill)
}

func (l *LifecycleAPILogic) GetGlobalSkillDetail(skillID string) (*types.SkillDetailResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
	if err != nil {
		return nil, fmt.Errorf("skill not found")
	}

	isAdmin := l.isSpaceOrSystemAdmin()
	authorizedIDs, err := l.authorizedSkillIDsGlobal(l.currentUserID())
	if err != nil {
		return nil, err
	}
	if !canReadGlobalSkillDetail(skill, isAdmin, authorizedIDs) {
		return nil, fmt.Errorf("skill not found")
	}

	return l.skillDetailResponse(skill)
}

func canReadGlobalSkillDetail(skill *model.Skills, isAdmin bool, authorizedIDs map[string]bool) bool {
	if skill == nil {
		return false
	}
	return authorizedIDs != nil && authorizedIDs[skill.Id]
}

func (l *LifecycleAPILogic) skillDetailResponse(skill *model.Skills) (*types.SkillDetailResponse, error) {
	vis := normalizeVisibility(skill.Visibility.String)
	engagement := l.loadSkillEngagementStats(skill.Id, l.currentUserID())
	creator := l.loadSkillCreatorInfo(skill.CreatedBy.String)

	// 获取授权规则
	grants, _ := l.svcCtx.SkillGrantsModel.FindBySkillID(l.ctx, skill.Id)
	grantRules := make([]types.GrantRule, 0, len(grants))
	for _, g := range grants {
		grantRules = append(grantRules, types.GrantRule{
			SpaceID:    g.SpaceID.String,
			BusinessID: g.BusinessID.String,
			UserID:     g.UserID.String,
		})
	}

	// 获取关联模板节点
	linkedNodes := l.loadLinkedTemplateNodes(skill.Id)

	usageFlows := parseSkillUsageFlows(skill.UsageFlow.String, skill.Extra)
	return &types.SkillDetailResponse{
		SkillID:                     skill.Id,
		SkillKey:                    skill.SkillKey,
		Name:                        skill.Name,
		CallCount:                   engagement.CallCount,
		FavoriteCount:               engagement.FavoriteCount,
		IsFavorited:                 engagement.IsFavorited,
		DisplayName:                 nullStringValOrDefault(skill.DisplayName, skill.Name),
		Description:                 skill.Description.String,
		Category:                    skill.Category.String,
		Version:                     skill.Version,
		Status:                      skill.Status,
		Visibility:                  vis,
		ApplicableAudienceScenarios: skill.ApplicableAudienceScenarios.String,
		UsageFlows:                  usageFlows,
		CreatedBy:                   skill.CreatedBy.String,
		CreatedByName:               creator.Name,
		CreatedByAvatarURL:          creator.AvatarURL,
		CreatedAt:                   skill.CreatedAt.Unix(),
		UpdatedAt:                   skill.UpdatedAt.Unix(),
		SpaceID:                     skill.SpaceId.String,
		Grants:                      grantRules,
		LinkedTemplateNodes:         linkedNodes,
		Overview:                    skillOverviewFromExtra(skill.Extra),
		VisibilityChangeLogs:        l.loadSkillVisibilityChangeLogs(skill.Extra),
		UsageRecords:                l.loadSkillUsageRecords(skill.Id, l.currentUserID()),
	}, nil
}

func (l *LifecycleAPILogic) loadSkillUsageRecords(skillID, userID string) []types.SkillUsageRecordItem {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || strings.TrimSpace(skillID) == "" || strings.TrimSpace(userID) == "" {
		return []types.SkillUsageRecordItem{}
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
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("public.skill_usage_events sue").
		Select(`sue.task_id, COALESCE(sue.work_item_id::text, '') AS work_item_id,
		        COALESCE(wi.title, rt.task_no, '') AS task_title, sue.user_id,
		        COALESCE(u.username, '') AS user_name, COALESCE(u.avatar_url, '') AS user_avatar_url,
		        sue.created_at`).
		Joins("LEFT JOIN public.work_items wi ON wi.id = sue.work_item_id AND wi.deleted_at IS NULL").
		Joins("LEFT JOIN public.requirement_tasks rt ON rt.id = sue.task_id AND rt.deleted_at IS NULL").
		Joins("LEFT JOIN public.users u ON u.id = sue.user_id AND u.deleted_at IS NULL").
		Where("sue.skill_id = ? AND sue.user_id = ?", skillID, userID).
		Order("sue.created_at DESC").Limit(20).Scan(&rows).Error
	if err != nil {
		// Task-backed records remain available independently of the event table.
		rows = nil
	}
	// 本地工具面板创建的通用任务没有 requirement_node_id，不能写入
	// skill_usage_events；从任务 input_payload 中补读这类使用记录。
	var genericRows []usageRow
	if genericErr := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("public.requirement_tasks rt").
		Select(`rt.id AS task_id, COALESCE(rt.work_item_id::text, '') AS work_item_id,
		        COALESCE(wi.title, rt.task_no, '') AS task_title,
		        COALESCE(rt.triggered_by_user_id::text, rt.assignee_user_id::text, rt.created_by::text, '') AS user_id,
		        COALESCE(u.username, '') AS user_name, COALESCE(u.avatar_url, '') AS user_avatar_url,
		        rt.created_at`).
		Joins("LEFT JOIN public.work_items wi ON wi.id::text = rt.work_item_id::text AND wi.deleted_at IS NULL").
		Joins("LEFT JOIN public.users u ON u.id::text = COALESCE(rt.triggered_by_user_id::text, rt.assignee_user_id::text, rt.created_by::text) AND u.deleted_at IS NULL").
		Where("rt.deleted_at IS NULL").
		Where("jsonb_exists(COALESCE(rt.input_payload::jsonb, '{}'::jsonb) -> 'skillIds', ?)", skillID).
		Where("COALESCE(rt.triggered_by_user_id::text, rt.assignee_user_id::text, rt.created_by::text, '') = ?", userID).
		Order("rt.created_at DESC").Limit(20).Scan(&genericRows).Error; genericErr == nil {
		seen := make(map[string]struct{}, len(rows))
		for _, row := range rows {
			seen[row.TaskID] = struct{}{}
		}
		for _, row := range genericRows {
			if _, exists := seen[row.TaskID]; !exists {
				rows = append(rows, row)
				seen[row.TaskID] = struct{}{}
			}
		}
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].CreatedAt.After(rows[j].CreatedAt) })
		if len(rows) > 20 {
			rows = rows[:20]
		}
	}
	result := make([]types.SkillUsageRecordItem, 0, len(rows))
	for _, row := range rows {
		result = append(result, types.SkillUsageRecordItem{
			TaskID: row.TaskID, WorkItemID: row.WorkItemID, TaskTitle: row.TaskTitle,
			UserID: row.UserID, UserName: row.UserName, UserAvatarURL: strings.TrimSpace(row.UserAvatarURL), CreatedAt: row.CreatedAt.Unix(),
		})
	}
	return result
}

func (l *LifecycleAPILogic) loadSkillCreatorInfo(userID string) skillCreatorInfo {
	userID = strings.TrimSpace(userID)
	if userID == "" || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return skillCreatorInfo{}
	}

	type creatorRow struct {
		Username  string `gorm:"column:username"`
		AvatarURL string `gorm:"column:avatar_url"`
	}
	var creator creatorRow
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table(`"public"."users"`).
		Select(`username, COALESCE(avatar_url, '') AS avatar_url`).
		Where("id = ? AND deleted_at IS NULL", userID).
		Take(&creator).Error; err != nil {
		return skillCreatorInfo{}
	}

	return skillCreatorInfo{Name: creator.Username, AvatarURL: strings.TrimSpace(creator.AvatarURL)}
}

func (l *LifecycleAPILogic) DownloadSpaceSkillZip(spaceID, skillID string) (string, []byte, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return "", nil, fmt.Errorf("object storage not configured")
	}
	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, strings.TrimSpace(skillID))
	if err != nil {
		return "", nil, fmt.Errorf("skill not found")
	}
	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()
	authorizedIDs, err := l.authorizedSkillIDs(spaceID, userID, isAdmin, false, skillID)
	if err != nil {
		return "", nil, err
	}
	if authorizedIDs != nil && !authorizedIDs[skillID] {
		return "", nil, ErrPermSkillAccess
	}

	objectID := storageObjectIDFromResourceURL(skillResourceURLFromRow(skill))
	if objectID == "" {
		return "", nil, fmt.Errorf("skill resource not found")
	}
	currentObject, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, objectID)
	if err != nil {
		return "", nil, fmt.Errorf("skill resource not found")
	}
	prefixes := skillDownloadPrefixCandidates(currentObject.ObjectKey, skill.Extra)
	listedByKey := make(map[string]string)
	for _, prefix := range prefixes {
		listedObjects, err := l.svcCtx.StorageClient.List(l.ctx, prefix)
		if err != nil {
			return "", nil, err
		}
		for _, object := range listedObjects {
			name := strings.TrimPrefix(strings.Trim(object.Key, "/"), strings.Trim(prefix, "/")+"/")
			if name == "" || strings.HasPrefix(name, "../") {
				name = path.Base(object.Key)
			}
			if _, exists := listedByKey[object.Key]; !exists {
				listedByKey[object.Key] = name
			}
		}
	}
	if len(listedByKey) == 0 {
		listedByKey[currentObject.ObjectKey] = path.Base(currentObject.ObjectKey)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	usedNames := make(map[string]struct{})
	objectKeys := make([]string, 0, len(listedByKey))
	for objectKey := range listedByKey {
		objectKeys = append(objectKeys, objectKey)
	}
	sort.Strings(objectKeys)
	for _, objectKey := range objectKeys {
		name := listedByKey[objectKey]
		if _, exists := usedNames[name]; exists {
			continue
		}
		usedNames[name] = struct{}{}
		body, err := l.svcCtx.StorageClient.Get(l.ctx, objectKey)
		if err != nil {
			_ = zw.Close()
			return "", nil, err
		}
		writer, err := zw.Create(name)
		if err != nil {
			_ = zw.Close()
			return "", nil, err
		}
		if _, err := writer.Write(body); err != nil {
			_ = zw.Close()
			return "", nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return "", nil, err
	}
	return cleanDownloadFilename(skill.SkillKey) + ".zip", buf.Bytes(), nil
}

func skillDownloadPrefixCandidates(objectKey, extra string) []string {
	currentPrefix := path.Dir(strings.Trim(objectKey, "/"))
	if currentPrefix == "." || currentPrefix == "" {
		currentPrefix = strings.Trim(objectKey, "/")
	}
	candidates := []string{currentPrefix}
	source := strings.Trim(skillSourcePathFromExtra(extra), "/")
	if source != "" {
		marker := "/skills/"
		idx := strings.Index(objectKey, marker)
		if idx >= 0 {
			base := strings.TrimRight(objectKey[:idx+len(marker)], "/")
			sourceDir := path.Dir(source)
			if sourceDir != "." && sourceDir != "" {
				candidates = append(candidates, base+"/"+sourceDir)
			}
		}
	}
	seen := map[string]struct{}{}
	result := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		candidate = strings.Trim(candidate, "/")
		if candidate == "" {
			continue
		}
		if _, ok := seen[candidate]; ok {
			continue
		}
		seen[candidate] = struct{}{}
		result = append(result, candidate)
	}
	return result
}

func (l *LifecycleAPILogic) DownloadSpaceSkillZipByKey(spaceID, skillKey string) (string, []byte, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return "", nil, fmt.Errorf("database not configured")
	}
	skill, err := l.svcCtx.SkillsModel.FindOneBySkillKey(l.ctx, strings.TrimSpace(skillKey))
	if err != nil {
		return "", nil, fmt.Errorf("skill not found")
	}
	if skill.SpaceId.String != "" && skill.SpaceId.String != spaceID {
		return "", nil, fmt.Errorf("skill not found")
	}
	return l.DownloadSpaceSkillZip(spaceID, skill.Id)
}

func (l *LifecycleAPILogic) GetSpaceSkillDownloadByKey(spaceID, skillKey string) (*types.SkillDownloadResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return nil, fmt.Errorf("object storage not configured")
	}
	skill, err := l.svcCtx.SkillsModel.FindOneBySkillKey(l.ctx, strings.TrimSpace(skillKey))
	if err != nil {
		return nil, fmt.Errorf("skill not found")
	}
	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()
	authorizedIDs, err := l.authorizedSkillIDs(spaceID, userID, isAdmin, false, skill.Id)
	if err != nil {
		return nil, err
	}
	if authorizedIDs != nil && !authorizedIDs[skill.Id] {
		return nil, ErrPermSkillAccess
	}

	packageObjectID, err := l.skillPackageObjectID(skill.Id)
	if err != nil || strings.TrimSpace(packageObjectID) == "" {
		return nil, fmt.Errorf("skill package not found")
	}
	objectRow, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, packageObjectID)
	if err != nil {
		return nil, fmt.Errorf("skill package not found")
	}
	canonicalPackageKey := storage.SkillPackageObjectKey(spaceID, skill.SkillKey)
	if strings.TrimSpace(objectRow.ObjectKey) != canonicalPackageKey {
		skillBody, err := l.skillObjectBody(skill)
		if err != nil {
			return nil, err
		}
		if _, err := l.replaceSkillPackageObject(spaceID, skill.Id, skill.SkillKey, storageObjectIDFromResourceURL(skillResourceURLFromRow(skill)), "SKILL.md", skillBody); err != nil {
			return nil, err
		}
		packageObjectID, err = l.skillPackageObjectID(skill.Id)
		if err != nil || strings.TrimSpace(packageObjectID) == "" {
			return nil, fmt.Errorf("skill package not found")
		}
		objectRow, err = l.svcCtx.StorageObjectsModel.FindOne(l.ctx, packageObjectID)
		if err != nil {
			return nil, fmt.Errorf("skill package not found")
		}
	}
	if err := l.refreshSkillPackageObject(skill, objectRow.ObjectKey); err != nil {
		return nil, err
	}
	downloadURL, err := l.svcCtx.StorageClient.SignURL(l.ctx, objectRow.ObjectKey, l.skillUploadSignURLTTL())
	if err != nil {
		return nil, err
	}
	return &types.SkillDownloadResponse{
		FileName:    cleanDownloadFilename(skill.SkillKey) + ".zip",
		DownloadURL: downloadURL,
	}, nil
}

func (l *LifecycleAPILogic) refreshSkillPackageObject(skill *model.Skills, packageObjectKey string) error {
	if skill == nil || l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return fmt.Errorf("object storage not configured")
	}
	objectID := storageObjectIDFromResourceURL(skillResourceURLFromRow(skill))
	if objectID == "" {
		return fmt.Errorf("skill resource not found")
	}
	skillObject, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, objectID)
	if err != nil {
		return fmt.Errorf("skill resource not found")
	}
	body, err := l.svcCtx.StorageClient.Get(l.ctx, skillObject.ObjectKey)
	if err != nil {
		return err
	}
	existingPackageBody, err := l.svcCtx.StorageClient.Get(l.ctx, strings.TrimSpace(packageObjectKey))
	if err != nil {
		return err
	}
	packageBody, err := rebuildSkillPackageBody(existingPackageBody, skill.SkillKey, body)
	if err != nil {
		return err
	}
	_, err = l.svcCtx.StorageClient.Put(l.ctx, storage.PutObjectInput{
		Key:         strings.TrimSpace(packageObjectKey),
		ContentType: "application/zip",
		Body:        packageBody,
	})
	return err
}

func (l *LifecycleAPILogic) skillObjectBody(skill *model.Skills) ([]byte, error) {
	if skill == nil || l.svcCtx == nil || l.svcCtx.StorageObjectsModel == nil || l.svcCtx.StorageClient == nil {
		return nil, fmt.Errorf("object storage not configured")
	}
	objectID := storageObjectIDFromResourceURL(skillResourceURLFromRow(skill))
	if objectID == "" {
		objectID = strings.TrimSpace(skill.CurrentStorageObjectId.String)
	}
	if objectID == "" {
		return nil, fmt.Errorf("skill resource not found")
	}
	skillObject, err := l.svcCtx.StorageObjectsModel.FindOne(l.ctx, objectID)
	if err != nil {
		return nil, fmt.Errorf("skill resource not found")
	}
	return l.svcCtx.StorageClient.Get(l.ctx, skillObject.ObjectKey)
}

func (l *LifecycleAPILogic) skillPackageObjectID(skillID string) (string, error) {
	if l.svcCtx == nil {
		return "", fmt.Errorf("object storage not configured")
	}
	if l.svcCtx.SkillsModel != nil {
		skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, strings.TrimSpace(skillID))
		if err == nil && strings.TrimSpace(skill.PackageStorageObjectId.String) != "" {
			return strings.TrimSpace(skill.PackageStorageObjectId.String), nil
		}
		if err != nil && err != model.ErrNotFound {
			return "", err
		}
	}
	return l.latestSkillPackageObjectID(skillID)
}

func (l *LifecycleAPILogic) latestSkillPackageObjectID(skillID string) (string, error) {
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return "", nil
	}
	var packageObjectID sql.NullString
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Raw(`select package_object_id::text from public.skill_versions where skill_id = ? and package_object_id is not null order by version_no desc, created_at desc limit 1`, strings.TrimSpace(skillID)).
		Scan(&packageObjectID).Error
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(packageObjectID.String), nil
}

func cleanDownloadFilename(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "skill"
	}
	value = strings.ReplaceAll(value, "\\", "-")
	value = strings.ReplaceAll(value, "/", "-")
	return value
}

func cleanFilenameForZip(value string) string {
	name := path.Base(strings.ReplaceAll(strings.TrimSpace(value), "\\", "/"))
	if name == "." || name == "/" || name == "" {
		return "SKILL.md"
	}
	return name
}

func buildSingleSkillPackageBody(skillKey, filename string, body []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	writer, err := zw.Create(path.Join(cleanDownloadFilename(skillKey), cleanFilenameForZip(filename)))
	if err != nil {
		_ = zw.Close()
		return nil, err
	}
	if _, err := writer.Write(body); err != nil {
		_ = zw.Close()
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// rebuildSkillPackageBody keeps existing package entries and only replaces SKILL.md content.
func rebuildSkillPackageBody(existingPackageBody []byte, skillKey string, skillBody []byte) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(existingPackageBody), int64(len(existingPackageBody)))
	if err != nil {
		return buildSingleSkillPackageBody(skillKey, "SKILL.md", skillBody)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	replaced := false
	for _, file := range reader.File {
		if file == nil {
			continue
		}
		header := file.FileHeader
		writer, err := zw.CreateHeader(&header)
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if strings.EqualFold(path.Base(strings.TrimSpace(file.Name)), "SKILL.md") {
			if _, err := writer.Write(skillBody); err != nil {
				_ = zw.Close()
				return nil, err
			}
			replaced = true
			continue
		}
		rc, err := file.Open()
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		_, copyErr := io.Copy(writer, rc)
		closeErr := rc.Close()
		if copyErr != nil {
			_ = zw.Close()
			return nil, copyErr
		}
		if closeErr != nil {
			_ = zw.Close()
			return nil, closeErr
		}
	}
	if !replaced {
		writer, err := zw.Create(path.Join(cleanDownloadFilename(skillKey), "SKILL.md"))
		if err != nil {
			_ = zw.Close()
			return nil, err
		}
		if _, err := writer.Write(skillBody); err != nil {
			_ = zw.Close()
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func singleSkillMarkdownFromZip(file SkillUploadFileInput) (SkillUploadFileInput, error) {
	entries, _, sources, err := parseSkillZipSources(file.Body)
	if err != nil {
		return SkillUploadFileInput{}, err
	}
	if len(sources) != 1 {
		return SkillUploadFileInput{}, fmt.Errorf("zip must contain exactly one SKILL.md")
	}
	for _, entry := range entries {
		if entry.Path == sources[0].SkillPath {
			return SkillUploadFileInput{
				FileName:    "SKILL.md",
				ContentType: "text/markdown",
				Body:        entry.Body,
			}, nil
		}
	}
	return SkillUploadFileInput{}, fmt.Errorf("SKILL.md not found")
}

func (l *LifecycleAPILogic) loadLinkedTemplateNodes(skillID string) []types.TemplateNodeRef {
	type row struct {
		TemplateNodeID string `gorm:"column:template_node_id"`
		NodeCode       string `gorm:"column:node_code"`
		Title          string `gorm:"column:title"`
	}

	var rows []row
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_template_node_skills rtns").
		Select("rtn.id AS template_node_id, rtn.node_code, rtn.title").
		Joins("JOIN requirement_template_nodes rtn ON rtn.id = rtns.template_node_id AND rtn.deleted_at IS NULL").
		Where("rtns.skill_id = ? AND rtns.deleted_at IS NULL", skillID).
		Order("rtns.sort_order ASC").
		Scan(&rows).Error

	if err != nil {
		return []types.TemplateNodeRef{}
	}

	result := make([]types.TemplateNodeRef, 0, len(rows))
	for _, r := range rows {
		result = append(result, types.TemplateNodeRef{
			TemplateNodeID: r.TemplateNodeID,
			NodeCode:       r.NodeCode,
			CardTitle:      r.Title,
		})
	}
	return result
}

// === 6. PATCH /skills/:skillId/disable — 停用 ===

func (l *LifecycleAPILogic) DisableSpaceSkill(spaceID, skillID string) (*types.DisableSkillResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()

	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
	if err != nil {
		return nil, fmt.Errorf("skill not found")
	}
	if skill.SpaceId.String != "" && skill.SpaceId.String != spaceID {
		return nil, fmt.Errorf("skill not found")
	}

	if !canEditSkill(isAdmin, skill.CreatedBy.String, userID) {
		l.Errorf("[skill-delete] permission denied user=%q isAdmin=%v createdBy=%q skillId=%q", userID, isAdmin, strings.TrimSpace(skill.CreatedBy.String), skillID)
		return nil, ErrPermSkillModify
	}

	// 非管理员检查是否被引用
	if !isAdmin {
		hasRef, err := l.checkSkillReferenced(skillID)
		if err != nil {
			return nil, err
		}
		if hasRef {
			return nil, fmt.Errorf("skill is referenced by active requirements")
		}
	}

	if err := l.svcCtx.SkillsModel.UpdateStatus(l.ctx, skillID, "INACTIVE"); err != nil {
		return nil, err
	}

	return &types.DisableSkillResponse{SkillID: skillID, Status: "INACTIVE", DisabledAt: time.Now().Unix()}, nil
}

func (l *LifecycleAPILogic) DeleteSpaceSkill(spaceID, skillID string) (*types.DeleteResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SkillsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	userID := l.currentUserID()
	isAdmin := l.isSpaceOrSystemAdmin()

	skill, err := l.svcCtx.SkillsModel.FindOne(l.ctx, skillID)
	if err != nil {
		return nil, fmt.Errorf("skill not found")
	}
	if strings.EqualFold(strings.TrimSpace(skill.Visibility.String), "PUBLIC") && !l.isSystemAdmin() {
		return nil, ErrPermSkillModify
	}
	if !l.canOperateSkill(isAdmin, skill.CreatedBy.String, userID) {
		return nil, ErrPermSkillModify
	}

	// Soft delete grants and skill-node relations first, then soft delete skill.
	now := time.Now()
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_template_node_skills").
		Where("skill_id = ? AND deleted_at IS NULL", skillID).
		Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error; err != nil {
		return nil, err
	}
	if err := l.svcCtx.SkillGrantsModel.DeleteBySkillID(l.ctx, skillID); err != nil {
		return nil, err
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("skills").
		Where("id = ? AND deleted_at IS NULL", skillID).
		Updates(map[string]any{"deleted_at": now, "updated_at": now}).Error; err != nil {
		return nil, err
	}
	return &types.DeleteResponse{ID: skillID, Message: "deleted successfully"}, nil
}

func (l *LifecycleAPILogic) canOperateSkill(isAdmin bool, createdBy, userID string) bool {
	if canEditSkill(isAdmin, createdBy, userID) {
		return true
	}
	if l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return false
	}
	createdBy = strings.TrimSpace(createdBy)
	userID = strings.TrimSpace(userID)
	if createdBy == "" || userID == "" {
		return false
	}
	creator, err := l.svcCtx.UsersModel.FindOne(l.ctx, createdBy)
	if err != nil {
		return false
	}
	return strings.TrimSpace(creator.UserKey) != "" && strings.EqualFold(strings.TrimSpace(creator.UserKey), userID)
}

func (l *LifecycleAPILogic) checkSkillReferenced(skillID string) (bool, error) {
	var count int64
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirement_template_node_skills rtns").
		Joins("JOIN requirement_template_nodes rtn ON rtn.id = rtns.template_node_id AND rtn.deleted_at IS NULL").
		Where("rtns.skill_id = ? AND rtns.deleted_at IS NULL", skillID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

// === 辅助方法 ===

func normalizeVisibility(v string) string {
	v = strings.TrimSpace(strings.ToUpper(v))
	switch v {
	case types.SkillVisibilityPrivate, types.SkillVisibilityPublic:
		return v
	default:
		return types.SkillVisibilityPrivate
	}
}

func isSupportedSkillVisibility(v string) bool {
	v = strings.TrimSpace(strings.ToUpper(v))
	return v == types.SkillVisibilityPrivate || v == types.SkillVisibilityPublic
}

func normalizeSkillVersionLabel(value string) string {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return ""
	}
	raw = strings.TrimPrefix(strings.TrimPrefix(raw, "v"), "V")
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, ".")
	major := normalizeSkillVersionPart(parts, 0, 1)
	minor := normalizeSkillVersionPart(parts, 1, 0)
	// 兼容历史三段版本数据：旧版本如 v1.0.5 在接口返回、写入和版本历史中映射为 v1.5。
	// 后续历史数据清理完成后，可以删除这段三段版本兼容逻辑。
	patch := normalizeSkillVersionPart(parts, 2, 0)
	if minor == 0 && patch > 0 {
		minor = patch
	}
	return fmt.Sprintf("v%d.%d", major, minor)
}

func normalizeSkillVersionPart(parts []string, index int, fallback int) int {
	if index >= len(parts) {
		return fallback
	}
	part := strings.TrimSpace(parts[index])
	if len(part) == 0 || len(part) > 2 {
		return fallback
	}
	for _, ch := range part {
		if ch < '0' || ch > '9' {
			return fallback
		}
	}
	parsed, err := strconv.Atoi(part)
	if err != nil || parsed < 0 {
		return fallback
	}
	return parsed
}

func normalizeSkillVersionKey(value string) string {
	return strings.ToLower(normalizeSkillVersionLabel(value))
}

func skillExtraPayloadFromRaw(raw string) map[string]any {
	payload := map[string]any{}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return payload
	}
	_ = json.Unmarshal([]byte(raw), &payload)
	return payload
}

func skillExtraPayloadJSON(payload map[string]any) string {
	if payload == nil {
		return "{}"
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func appendSkillOverview(payload map[string]any, overview *types.SkillOverview) {
	if payload == nil || overview == nil {
		return
	}
	payload["overview"] = overview
}

func requestedCreateSkillVisibility(_ string) string {
	return types.SkillVisibilityPrivate
}

func appendSkillVisibilityChangeLog(payload map[string]any, fromVisibility, toVisibility, userID string) map[string]any {
	if payload == nil {
		payload = map[string]any{}
	}
	if normalizeVisibility(fromVisibility) == normalizeVisibility(toVisibility) {
		return payload
	}
	entry := map[string]any{
		"fromVisibility": normalizeVisibility(fromVisibility),
		"toVisibility":   normalizeVisibility(toVisibility),
		"changedAt":      time.Now().Unix(),
		"changedBy":      strings.TrimSpace(userID),
	}
	var logs []any
	if raw, ok := payload["visibility_change_logs"].([]any); ok {
		logs = append(logs, raw...)
	}
	payload["visibility_change_logs"] = append([]any{entry}, logs...)
	return payload
}

func skillVisibilityChangeLogsFromExtra(raw string) []types.SkillVisibilityChangeLogItem {
	payload := skillExtraPayloadFromRaw(raw)
	rawLogs, ok := payload["visibility_change_logs"].([]any)
	if !ok {
		return []types.SkillVisibilityChangeLogItem{}
	}
	result := make([]types.SkillVisibilityChangeLogItem, 0, len(rawLogs))
	for _, rawLog := range rawLogs {
		row, ok := rawLog.(map[string]any)
		if !ok {
			continue
		}
		item := types.SkillVisibilityChangeLogItem{
			FromVisibility: normalizeVisibility(fmt.Sprint(row["fromVisibility"])),
			ToVisibility:   normalizeVisibility(fmt.Sprint(row["toVisibility"])),
			ChangedBy:      strings.TrimSpace(fmt.Sprint(row["changedBy"])),
		}
		switch value := row["changedAt"].(type) {
		case float64:
			item.ChangedAt = int64(value)
		case int64:
			item.ChangedAt = value
		case json.Number:
			item.ChangedAt, _ = value.Int64()
		}
		result = append(result, item)
	}
	return result
}

func (l *LifecycleAPILogic) loadSkillVisibilityChangeLogs(raw string) []types.SkillVisibilityChangeLogItem {
	logs := skillVisibilityChangeLogsFromExtra(raw)
	for index := range logs {
		logs[index].ChangedByName = l.loadSkillCreatorInfo(logs[index].ChangedBy).Name
	}
	return logs
}

func skillOverviewFromExtra(raw string) *types.SkillOverview {
	var payload struct {
		Overview *types.SkillOverview `json:"overview"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &payload); err != nil {
		return nil
	}
	return payload.Overview
}

func appendSkillChangeLog(payload map[string]any, version, note, userID string) map[string]any {
	if payload == nil {
		payload = map[string]any{}
	}
	entry := map[string]any{
		"version":   normalizeSkillVersionLabel(version),
		"note":      strings.TrimSpace(note),
		"createdAt": time.Now().Unix(),
		"createdBy": strings.TrimSpace(userID),
	}
	var logs []any
	if raw, ok := payload["change_logs"].([]any); ok {
		logs = append(logs, raw...)
	}
	payload["change_logs"] = append([]any{entry}, logs...)
	return payload
}

func skillVersionExists(payload map[string]any, version string) bool {
	key := normalizeSkillVersionKey(version)
	if key == "" {
		return false
	}
	for _, log := range skillChangeLogsFromPayload(payload, nil) {
		if normalizeSkillVersionKey(log.Version) == key {
			return true
		}
	}
	return false
}

func skillChangeLogsFromExtra(raw string, creatorInfoMap map[string]skillCreatorInfo) []types.SkillChangeLogItem {
	return skillChangeLogsFromPayload(skillExtraPayloadFromRaw(raw), creatorInfoMap)
}

func skillChangeLogsFromPayload(payload map[string]any, creatorInfoMap map[string]skillCreatorInfo) []types.SkillChangeLogItem {
	if payload == nil {
		return []types.SkillChangeLogItem{}
	}
	raw, ok := payload["change_logs"].([]any)
	if !ok {
		return []types.SkillChangeLogItem{}
	}
	logs := make([]types.SkillChangeLogItem, 0, len(raw))
	for _, item := range raw {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		createdBy := strings.TrimSpace(fmt.Sprint(row["createdBy"]))
		log := types.SkillChangeLogItem{
			Version:   normalizeSkillVersionLabel(fmt.Sprint(row["version"])),
			Note:      strings.TrimSpace(fmt.Sprint(row["note"])),
			CreatedBy: createdBy,
		}
		if creatorInfoMap != nil {
			creator := creatorInfoMap[createdBy]
			log.CreatedByName = creator.Name
			log.CreatedByAvatarURL = creator.AvatarURL
		}
		switch v := row["createdAt"].(type) {
		case float64:
			log.CreatedAt = int64(v)
		case int64:
			log.CreatedAt = v
		case json.Number:
			n, _ := v.Int64()
			log.CreatedAt = n
		}
		if log.Version != "" || log.Note != "" {
			logs = append(logs, log)
		}
	}
	return logs
}

func nullStringValOrDefault(ns sql.NullString, fallback string) string {
	if ns.Valid {
		return strings.TrimSpace(ns.String)
	}
	return strings.TrimSpace(fallback)
}

func nullStringVal(s string) sql.NullString {
	if s = strings.TrimSpace(s); s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func parseUsageFlowsFromText(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return []string{}
	}
	lines := strings.Split(text, "\n")
	result := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line != "" {
			result = append(result, line)
		}
	}
	return result
}

func parseUsageFlowsFromExtra(extra string) []string {
	if extra == "" {
		return []string{}
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(extra), &m); err != nil {
		return []string{}
	}
	if flows, ok := m["usage_flows"].([]any); ok {
		result := make([]string, 0, len(flows))
		for _, f := range flows {
			if s, ok := f.(string); ok && strings.TrimSpace(s) != "" {
				result = append(result, strings.TrimSpace(s))
			}
		}
		return result
	}
	return []string{}
}

// skillResourceURLFromRow 优先读独立列 skill_resource_url，兼容历史写入 extra 的数据。
func skillResourceURLFromRow(skill *model.Skills) string {
	if skill == nil {
		return ""
	}
	if s := strings.TrimSpace(skill.SkillResourceUrl.String); s != "" {
		return s
	}
	if extra := strings.TrimSpace(skill.Extra); extra == "" {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(skill.Extra), &m); err != nil {
		return ""
	}
	if v, ok := m["skill_resource_url"].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func (l *LifecycleAPILogic) currentUserID() string {
	if l.ctx == nil {
		return ""
	}
	if v, ok := l.ctx.Value(ctxkey.UserIDKey).(string); ok {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	// Skill 管理与生命周期其它能力保持一致：支持 x-user-id 的上下文兜底。
	return strings.TrimSpace(l.resolveActorUserID(""))
}

// currentUserCategoryRoleIDs 从权限中间件注入的 context 中读取用户角色 category 对应的 role_id 列表。
func (l *LifecycleAPILogic) currentUserCategoryRoleIDs() []string {
	if l.ctx == nil {
		return nil
	}
	data, ok := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return nil
	}
	if v, ok := data["category_role_ids"].([]string); ok {
		return v
	}
	return nil
}

func (l *LifecycleAPILogic) isSpaceOrSystemAdmin() bool {
	if l.ctx == nil {
		return false
	}
	data, ok := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	if truthyPermissionFlag(data["is_super_admin"]) {
		return true
	}
	if truthyPermissionFlag(data["is_system_admin"]) {
		return true
	}
	if truthyPermissionFlag(data["is_space_admin"]) {
		return true
	}
	return false
}

// isSystemAdmin 仅系统/超级管理员（不含空间管理员）。全局 skill 的可见性/授权管理用此判定。
func (l *LifecycleAPILogic) isSystemAdmin() bool {
	if l.ctx == nil {
		return false
	}
	data, ok := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return false
	}
	return truthyPermissionFlag(data["is_super_admin"]) || truthyPermissionFlag(data["is_system_admin"])
}

func truthyPermissionFlag(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case string:
		raw := strings.TrimSpace(strings.ToLower(v))
		return raw == "true" || raw == "1" || raw == "yes"
	case float64:
		return v == 1
	case int:
		return v == 1
	case int64:
		return v == 1
	default:
		return false
	}
}

func (l *LifecycleAPILogic) authorizedSpaceIDs() []string {
	if l.ctx == nil {
		return nil
	}
	scope, _ := ctxkey.GetListScope(l.ctx)
	return scope.SpaceIDs
}

func (l *LifecycleAPILogic) authorizedBusinessIDs() []string {
	if l.ctx == nil {
		return nil
	}
	scope, _ := ctxkey.GetListScope(l.ctx)
	return scope.BusinessIDs
}

// grantedSkillIDsForSpace 查出当前用户在当前空间范围内有 USERS_GRANTS 权限的 skill_id 列表
// 如果 skill_grants 表中对某 skill 无任何授权记录，该 skill 不会出现在结果中
func (l *LifecycleAPILogic) grantedSkillIDsForSpace(spaceID string) ([]string, error) {
	if l.svcCtx == nil || l.svcCtx.SkillGrantsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}

	spaceIDs := sanitizeUUIDQueryList(l.authorizedSpaceIDs())
	businessIDs := sanitizeUUIDQueryList(l.authorizedBusinessIDs())
	userID := l.currentUserID()

	// spaceIDs 里加入当前查询的空间，确保能匹配到 skill_grants 中明确指定该空间的 grant
	spaceID = strings.TrimSpace(spaceID)
	if spaceID != "" {
		found := false
		for _, sid := range spaceIDs {
			if sid == spaceID {
				found = true
				break
			}
		}
		if !found {
			spaceIDs = append(spaceIDs, spaceID)
		}
	}

	if len(spaceIDs) == 0 && len(businessIDs) == 0 && userID == "" {
		return nil, nil
	}

	return l.svcCtx.SkillGrantsModel.FindGrantedSkillIDs(l.ctx, spaceIDs, businessIDs, userID)
}

// spaceWhere 兼容 space_id 为空串：空串时用 `s.space_id IS NULL` 替代 `s.space_id = ?`，
// 避免 PostgreSQL 将空字符串 cast 为 uuid 触发 22P02。
func spaceWhere(baseCondition string, spaceID string) (string, []interface{}) {
	if strings.TrimSpace(spaceID) == "" {
		// 空字符串：去掉 `OR s.space_id = ?`，只保留 `s.space_id IS NULL`
		return strings.Replace(baseCondition, "OR s.space_id = ?", "", 1), nil
	}
	return baseCondition, []interface{}{spaceID}
}
func sanitizeUUIDQueryList(ids []string) []string {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		s := strings.TrimSpace(id)
		if s == "" {
			continue
		}
		if _, err := uuid.Parse(s); err != nil {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// authorizedSkillIDs 返回当前用户可见的 skill_id 集合，是 skill 可见性校验的唯一真源。
// 覆盖两类型 visibility：
//   - PUBLIC：全员可见
//   - PRIVATE：仅创建者可见
//
// 传了 targetSkillIDs 则只检查这些 skill 是否有权限；不传则返回全部可见 skill_id。
// isAdmin=true 时返回 nil 表示不限制（调用方应跳过 IN 过滤）。
// skipRoleFilter=true 时跳过角色 category 过滤。
// authorizedSkillIDsGlobal 全局 skill 可见集合（不关联空间）：
// 1) PUBLIC 组织全员、所有空间可见；2) PRIVATE 创建者及系统管理员可见。
func (l *LifecycleAPILogic) authorizedSkillIDsGlobal(userID string) (map[string]bool, error) {
	result := make(map[string]bool)

	publicIDs, err := l.authorizedSkillsByVisibility(nil, userID, true, "s.visibility = 'PUBLIC'")
	if err != nil {
		return nil, err
	}
	for id := range publicIDs {
		result[id] = true
	}

	privateCondition := "s.visibility = 'PRIVATE' AND s.created_by = ?"
	if l.isSystemAdmin() {
		privateCondition = "s.visibility = 'PRIVATE'"
	}
	privateCreatorIDs, err := l.authorizedSkillsByVisibility(nil, userID, true, privateCondition)
	if err != nil {
		return nil, err
	}
	for id := range privateCreatorIDs {
		result[id] = true
	}

	return result, nil
}

// grantedSkillIDsForUser 保留给旧授权数据清理期间的兼容查询；新权限模型不再调用。
func (l *LifecycleAPILogic) grantedSkillIDsForUser(userID string) ([]string, error) {
	if l.svcCtx == nil || l.svcCtx.SkillGrantsModel == nil {
		return nil, fmt.Errorf("database not configured")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	return l.svcCtx.SkillGrantsModel.FindGrantedSkillIDs(l.ctx, nil, nil, userID)
}

func (l *LifecycleAPILogic) authorizedSkillIDs(spaceID, userID string, isAdmin, skipRoleFilter bool, targetSkillIDs ...string) (map[string]bool, error) {
	_ = spaceID
	_ = isAdmin
	_ = skipRoleFilter

	requestedSkillCount := len(targetSkillIDs)
	targetSkillIDs = sanitizeUUIDQueryList(targetSkillIDs)
	if requestedSkillCount > 0 && len(targetSkillIDs) == 0 {
		return map[string]bool{}, nil
	}

	result := make(map[string]bool)

	// 1. PUBLIC：组织全员、所有空间可见，不做角色范围过滤。
	publicIDs, err := l.authorizedSkillsByVisibility(targetSkillIDs, userID, true,
		"s.visibility = 'PUBLIC'")
	if err != nil {
		return nil, err
	}
	for id := range publicIDs {
		result[id] = true
	}

	// 2. PRIVATE（创建者）：不做角色范围过滤，保证创建者能看到自己上传的 skill。
	privateCreatorIDs, err := l.authorizedSkillsByVisibility(targetSkillIDs, userID, true,
		"s.visibility = 'PRIVATE' AND s.created_by = ?")
	if err != nil {
		return nil, err
	}
	for id := range privateCreatorIDs {
		result[id] = true
	}

	return result, nil
}

// authorizedSkillsByVisibility 按 visibility 条件查询创建者可见的 skillIDs。
func (l *LifecycleAPILogic) authorizedSkillsByVisibility(targetSkillIDs []string, userID string, skipRoleFilter bool, visibilityCondition string) (map[string]bool, error) {
	var ids []string
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("skills s").
		Select("s.id")
	baseWhere := "s.deleted_at IS NULL AND s.status = 'ACTIVE' AND " + visibilityCondition
	if strings.Contains(visibilityCondition, "?") {
		query = query.Where(baseWhere, userID)
	} else {
		query = query.Where(baseWhere)
	}

	if len(targetSkillIDs) > 0 {
		query = query.Where("s.id IN ?", targetSkillIDs)
	}

	categoryRoleIDs := sanitizeUUIDQueryList(l.currentUserCategoryRoleIDs())
	if !skipRoleFilter && len(categoryRoleIDs) > 0 {
		query = query.Where(`EXISTS (
			SELECT 1 FROM requirement_template_node_skills rtns
			JOIN requirement_template_nodes rtn ON rtn.id = rtns.template_node_id AND rtn.deleted_at IS NULL
			WHERE rtns.skill_id = s.id AND rtns.deleted_at IS NULL
			AND (rtn.role_id IN ? OR rtn.role_id IS NULL)
		)`, categoryRoleIDs)
	}

	if err := query.Pluck("s.id", &ids).Error; err != nil {
		return nil, err
	}
	result := make(map[string]bool, len(ids))
	for _, id := range ids {
		result[id] = true
	}
	return result, nil
}

// containsInTargetList 检查 id 是否在 targetSkillIDs 中。
func containsInTargetList(id string, targetSkillIDs []string) bool {
	for _, tid := range targetSkillIDs {
		if tid == id {
			return true
		}
	}
	return false
}

// parseSkillUsageFlows 统一解析 usageFlows（先 usage_flow 文本，再 extra JSON）。
func parseSkillUsageFlows(usageFlow, extra string) []string {
	flows := parseUsageFlowsFromText(usageFlow)
	if len(flows) == 0 {
		flows = parseUsageFlowsFromExtra(extra)
	}
	return flows
}

// canEditSkill 判断当前用户是否可以编辑该 skill。
func canEditSkill(isAdmin bool, createdBy, userID string) bool {
	return isAdmin || strings.TrimSpace(createdBy) == strings.TrimSpace(userID)
}

func friendlySkillWriteError(err error) string {
	if err == nil {
		return ""
	}

	message := err.Error()
	lowerMessage := strings.ToLower(message)
	if strings.Contains(message, "SQLSTATE 22001") || strings.Contains(lowerMessage, "value too long for type character varying") {
		return "内容长度超过限制，请缩短后重试"
	}
	return message
}

// calculateSkillChecksum computes MD5 of skill file content for installation verification.
func calculateSkillChecksum(body []byte) string {
	h := md5.New()
	h.Write(body)
	return fmt.Sprintf("%x", h.Sum(nil))
}

package logic

import (
	"database/sql"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
)

func (l *AgentMCPLogic) resolveAgentSpaces(normalizedQuery string, req *types.AgentEntityResolveRequest) ([]agentResolutionCandidate, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return nil, fmt.Errorf("space repository is not configured")
	}
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	spaceIDs := []string(nil)
	if hasScope {
		spaceIDs = scope.SpaceIDs
	}
	if requestedID := strings.TrimSpace(req.SpaceID); requestedID != "" {
		if hasScope && !containsAgentID(scope.SpaceIDs, requestedID) {
			return []agentResolutionCandidate{}, nil
		}
		spaceIDs = []string{requestedID}
	}
	rows, _, err := l.svcCtx.SpaceRepo.List(l.ctx, repo.SpaceListFilter{SpaceIDs: spaceIDs})
	if err != nil {
		return nil, err
	}
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		tier := agentEntityMatchTier(normalizedQuery, row.ID, []string{row.Name}, []string{row.Status})
		if tier == agentMatchNone {
			continue
		}
		candidates = append(candidates, agentResolutionCandidate{value: types.AgentEntityCandidate{
			EntityType: "space", ID: row.ID, DisplayName: row.Name, SecondaryText: row.Status,
		}, tier: tier})
	}
	return candidates, nil
}

func (l *AgentMCPLogic) resolveAgentProjects(normalizedQuery string, req *types.AgentEntityResolveRequest) ([]agentResolutionCandidate, error) {
	if l == nil || l.svcCtx == nil {
		return nil, fmt.Errorf("project repository is not configured")
	}
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	actorID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	if candidates, used, err := l.directResolveAgentProjects(normalizedQuery, req, actorID, scope.BusinessIDs, hasScope); err != nil {
		return nil, err
	} else if used {
		return candidates, nil
	}
	if l.svcCtx.ProjectRepo == nil {
		return nil, fmt.Errorf("project repository is not configured")
	}
	filter := repo.ProjectListFilter{
		SpaceID:       strings.TrimSpace(req.SpaceID),
		CurrentUserID: actorID,
	}
	if hasScope {
		filter.BusinessIDs = scope.BusinessIDs
	}
	rows, err := l.svcCtx.ProjectRepo.List(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	requestedID := strings.TrimSpace(req.ProjectID)
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		if requestedID != "" && row.ID != requestedID {
			continue
		}
		projectNo := formatProjectNo(row.ProjectNo)
		tier := agentEntityMatchTier(normalizedQuery, row.ID, []string{row.ProjectKey, row.ProjectCode, row.Name}, []string{row.Status})
		normalizedProjectNo := strings.ToLower(strings.TrimSpace(projectNo))
		if normalizedProjectNo == normalizedQuery && tier < agentMatchExactNumber {
			tier = agentMatchExactNumber
		} else if strings.Contains(normalizedProjectNo, normalizedQuery) && tier < agentMatchSubstring {
			tier = agentMatchSubstring
		}
		if tier == agentMatchNone {
			continue
		}
		candidate := types.AgentEntityCandidate{
			EntityType: "project", ID: row.ID, DisplayName: row.Name,
			SecondaryText: firstNonEmpty(projectNo, strings.TrimSpace(row.ProjectCode), strings.TrimSpace(row.ProjectKey), strings.TrimSpace(row.Status)),
		}
		if strings.TrimSpace(row.SpaceID) != "" {
			candidate.Parent = &types.AgentObjectRef{ID: row.SpaceID, Name: row.SpaceName}
		}
		candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
	}
	return candidates, nil
}

func (l *AgentMCPLogic) directResolveAgentProjects(normalizedQuery string, req *types.AgentEntityResolveRequest, actorID string, businessScope []string, hasScope bool) ([]agentResolutionCandidate, bool, error) {
	if req == nil || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	resolveQuery := strings.TrimSpace(req.Query)
	if resolveQuery == "" {
		return []agentResolutionCandidate{}, true, nil
	}
	pattern := "%" + modelEscapeILIKE(resolveQuery) + "%"
	buildQuery := func(db *gorm.DB) (*gorm.DB, error) {
		query := db.WithContext(l.ctx).
			Table("projects AS p").
			Select(`p.id, p.project_key, p.project_code, p.name, p.status, p.space_id, s.name AS space_name, p.project_no,
				case when lower(trim(p.id::text)) = lower(trim(?)) then 4
					when lower(trim(coalesce('PRJ-' || lpad(p.project_no::text, 4, '0'), ''))) = lower(trim(?)) then 3
					when lower(trim(p.project_key)) = lower(trim(?)) then 2
					when lower(trim(coalesce(p.project_code, ''))) = lower(trim(?)) then 2
					when lower(trim(p.name)) = lower(trim(?)) then 2
					else 1
				end AS match_rank`, resolveQuery, resolveQuery, resolveQuery, resolveQuery, resolveQuery).
			Joins("LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL").
			Where("p.deleted_at IS NULL")

		if requestedID := strings.TrimSpace(req.ProjectID); requestedID != "" {
			query = query.Where("p.id = ?", requestedID)
		}
		if spaceID := strings.TrimSpace(req.SpaceID); spaceID != "" {
			query = query.Where("p.space_id = ?", spaceID)
		}
		query = query.Where(`(
			p.id::text ILIKE ? ESCAPE '~'
			OR p.project_key ILIKE ? ESCAPE '~'
			OR coalesce(p.project_code, '') ILIKE ? ESCAPE '~'
			OR p.name ILIKE ? ESCAPE '~'
			OR coalesce(p.status, '') ILIKE ? ESCAPE '~'
			OR coalesce('PRJ-' || lpad(p.project_no::text, 4, '0'), '') ILIKE ? ESCAPE '~'
		)`, pattern, pattern, pattern, pattern, pattern, pattern)

		if hasScope {
			permParts := make([]string, 0, 4)
			args := make([]any, 0, 5)
			if len(businessScope) > 0 {
				permParts = append(permParts, `(p.business_id IN ? OR EXISTS (
					SELECT 1 FROM project_business pb_auth
					WHERE pb_auth.project_id = p.id AND pb_auth.business_id IN ?
				))`)
				args = append(args, businessScope, businessScope)
			}
			if strings.TrimSpace(actorID) != "" {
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
				args = append(args, actorID, actorID, actorID)
			}
			if len(permParts) == 0 {
				query = query.Where("1 = 0")
			} else {
				query = query.Where("("+strings.Join(permParts, " OR ")+")", args...)
			}
		}
		return query, nil
	}

	type directProjectRow struct {
		ID          string         `gorm:"column:id"`
		ProjectKey  string         `gorm:"column:project_key"`
		ProjectCode sql.NullString `gorm:"column:project_code"`
		Name        string         `gorm:"column:name"`
		Status      string         `gorm:"column:status"`
		SpaceID     sql.NullString `gorm:"column:space_id"`
		SpaceName   sql.NullString `gorm:"column:space_name"`
		ProjectNo   sql.NullInt64  `gorm:"column:project_no"`
	}
	query, err := buildQuery(l.svcCtx.DefaultDB)
	if err != nil {
		return nil, false, err
	}
	var rows []directProjectRow
	if err := query.Order("match_rank desc").Order("lower(p.name) asc").Order("p.id asc").Limit(agentEntityResolveMaxLimit).Find(&rows).Error; err != nil {
		return nil, false, err
	}
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		projectNo := ""
		if row.ProjectNo.Valid {
			projectNo = fmt.Sprintf("PRJ-%04d", row.ProjectNo.Int64)
		}
		tier := agentEntityMatchTier(normalizedQuery, row.ID, []string{row.ProjectKey, strings.TrimSpace(row.ProjectCode.String), row.Name}, []string{row.Status})
		normalizedProjectNo := strings.ToLower(strings.TrimSpace(projectNo))
		if normalizedProjectNo == normalizedQuery && tier < agentMatchExactNumber {
			tier = agentMatchExactNumber
		} else if strings.Contains(normalizedProjectNo, normalizedQuery) && tier < agentMatchSubstring {
			tier = agentMatchSubstring
		}
		if tier == agentMatchNone {
			continue
		}
		candidate := types.AgentEntityCandidate{
			EntityType: "project", ID: row.ID, DisplayName: row.Name,
			SecondaryText: firstNonEmpty(projectNo, strings.TrimSpace(row.ProjectCode.String), strings.TrimSpace(row.ProjectKey), strings.TrimSpace(row.Status)),
		}
		if strings.TrimSpace(row.SpaceID.String) != "" {
			candidate.Parent = &types.AgentObjectRef{ID: strings.TrimSpace(row.SpaceID.String), Name: strings.TrimSpace(row.SpaceName.String)}
		}
		candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
	}
	return candidates, true, nil
}

func (l *AgentMCPLogic) resolveAgentBusinesses(normalizedQuery string, req *types.AgentEntityResolveRequest) ([]agentResolutionCandidate, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.SpaceRepo == nil || l.svcCtx.BusinessRepo == nil {
		return nil, fmt.Errorf("space or business repository is not configured")
	}
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	if hasScope && len(scope.SpaceIDs) == 0 {
		return []agentResolutionCandidate{}, nil
	}
	spaceFilter := repo.SpaceListFilter{}
	if hasScope && len(scope.SpaceIDs) > 0 {
		spaceFilter.SpaceIDs = scope.SpaceIDs
	}
	if spaceID := strings.TrimSpace(req.SpaceID); spaceID != "" {
		if hasScope && len(scope.SpaceIDs) > 0 && !containsAgentID(scope.SpaceIDs, spaceID) {
			return []agentResolutionCandidate{}, nil
		}
		spaceFilter.SpaceIDs = []string{spaceID}
	}
	spaces, _, err := l.svcCtx.SpaceRepo.List(l.ctx, spaceFilter)
	if err != nil {
		return nil, err
	}
	spaceIDs := make([]string, 0, len(spaces))
	for _, space := range spaces {
		spaceIDs = append(spaceIDs, space.ID)
	}
	filter := repo.BusinessListFilter{SpaceIDs: spaceIDs, ResolveQuery: normalizedQuery, Limit: agentEntityResolveMaxLimit}
	// 确认卡会用 business.list 返回的 ID 查名称，范围须与建单目录一致。
	// 个人单据读取的业务线集合不应再次过滤这些引用。
	rows, _, err := l.svcCtx.BusinessRepo.List(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(rows))
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		if _, exists := seen[row.ID]; exists {
			continue
		}
		seen[row.ID] = struct{}{}
		tier := agentEntityMatchTier(normalizedQuery, row.ID, []string{row.Name}, []string{row.Status})
		if tier == agentMatchNone {
			continue
		}
		candidates = append(candidates, agentResolutionCandidate{value: types.AgentEntityCandidate{
			EntityType: "business", ID: row.ID, DisplayName: row.Name, SecondaryText: row.Status,
			Parent: &types.AgentObjectRef{ID: row.SpaceID, Name: row.SpaceName},
		}, tier: tier})
	}
	return candidates, nil
}

// resolveAgentTemplates only exposes published templates because those are the
// templates that can be passed to requirement.create. Requirement templates are
// shared globally and therefore have no space or project scope.
func (l *AgentMCPLogic) resolveAgentTemplates(normalizedQuery string) ([]agentResolutionCandidate, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("requirement template repository is not configured")
	}
	selectable := true
	rows, err := l.svcCtx.RequirementTemplateRepo.List(l.ctx, "PUBLISHED", &selectable)
	if err != nil {
		return nil, err
	}
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		tier := agentEntityMatchTier(normalizedQuery, row.ID, []string{row.TemplateKey, row.Name}, nil)
		if tier == agentMatchNone {
			continue
		}
		secondaryText := strings.TrimSpace(row.TemplateKey)
		if secondaryText != "" {
			secondaryText = fmt.Sprintf("%s · v%d", secondaryText, row.Version)
		} else {
			secondaryText = fmt.Sprintf("v%d", row.Version)
		}
		candidates = append(candidates, agentResolutionCandidate{value: types.AgentEntityCandidate{
			EntityType: "template", ID: row.ID, DisplayName: row.Name, SecondaryText: secondaryText,
		}, tier: tier})
	}
	return candidates, nil
}

func (l *AgentMCPLogic) resolveAgentBugs(normalizedQuery string, req *types.AgentEntityResolveRequest, limit int) ([]agentResolutionCandidate, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.BugsModel == nil {
		return nil, fmt.Errorf("bugs model is not configured")
	}
	filter := model.BugsFilter{
		ProjectId: strings.TrimSpace(req.ProjectID), RequirementId: strings.TrimSpace(req.RequirementID),
		ResolveQuery: strings.TrimSpace(req.Query),
	}
	if scope, hasScope := ctxkey.GetListScope(l.ctx); hasScope {
		filter.BusinessIDs = scope.BusinessIDs
		filter.CurrentUserID, _ = l.ctx.Value(ctxkey.UserIDKey).(string)
	}
	rows, _, err := l.svcCtx.BugsModel.FindList(l.ctx, filter, 0, limit)
	if err != nil {
		return nil, err
	}
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		if row == nil {
			continue
		}
		tier := agentEntityMatchTier(normalizedQuery, row.Id, []string{row.BugNo, row.Title}, nil)
		// 用户只报数字时（"那 2256 呢"）按 Bug 编号精确命中。放在这里而不是塞进
		// agentEntityMatchTier：那个通用函数的 exactNames 混着编号和标题，分不出哪个是编号，
		// 加规则会连标题一起套上编号语义。
		if tier == agentMatchNone && agentBareNumberMatchesEntityNo(normalizedQuery, row.BugNo) {
			tier = agentMatchExactNumber
		}
		if tier == agentMatchNone {
			continue
		}
		candidate := types.AgentEntityCandidate{
			EntityType: "bug", ID: row.Id, DisplayName: row.Title,
			SecondaryText:       firstNonEmpty(strings.TrimSpace(row.BugNo), strings.TrimSpace(row.Status)),
			CurrentStatus:       strings.TrimSpace(row.Status),
			AllowedNextStatuses: types.AllowedBugStatusTransitions(strings.TrimSpace(row.Status)),
		}
		if row.RequirementId.Valid && strings.TrimSpace(row.RequirementId.String) != "" {
			candidate.Parent = &types.AgentObjectRef{ID: strings.TrimSpace(row.RequirementId.String)}
		} else if row.ProjectId.Valid && strings.TrimSpace(row.ProjectId.String) != "" {
			candidate.Parent = &types.AgentObjectRef{ID: strings.TrimSpace(row.ProjectId.String)}
		}
		candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
	}
	return candidates, nil
}

func (l *AgentMCPLogic) directResolveAgentUsers(normalizedQuery string, req *types.AgentEntityResolveRequest, scopedRequirement *model.Requirements) ([]agentResolutionCandidate, bool, error) {
	if req == nil || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, false, nil
	}
	if allowed, err := l.agentUserScopeAllowed(strings.TrimSpace(req.ProjectID), strings.TrimSpace(req.SpaceID)); err != nil {
		return nil, true, err
	} else if !allowed {
		return []agentResolutionCandidate{}, true, nil
	}
	resolveQuery := strings.TrimSpace(req.Query)
	if resolveQuery == "" {
		return []agentResolutionCandidate{}, true, nil
	}
	pattern := "%" + modelEscapeILIKE(resolveQuery) + "%"
	type directUserRow struct {
		ID         string         `gorm:"column:id"`
		UserKey    string         `gorm:"column:user_key"`
		Username   string         `gorm:"column:username"`
		Department sql.NullString `gorm:"column:department"`
	}
	rows := make([]directUserRow, 0, agentEntityResolveMaxLimit)
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("users AS u").
		Select(`u.id, u.user_key, u.username, u.department,
			case when lower(trim(u.id::text)) = lower(trim(?)) then 4
				when lower(trim(u.user_key)) = lower(trim(?)) then 2
				when lower(trim(u.username)) = lower(trim(?)) then 2
				else 1
			end AS match_rank`, resolveQuery, resolveQuery, resolveQuery).
		Where("u.deleted_at IS NULL").
		Where("u.status = ?", "ACTIVE").
		Where(`(
			u.id::text ILIKE ? ESCAPE '~'
			OR u.user_key ILIKE ? ESCAPE '~'
			OR u.username ILIKE ? ESCAPE '~'
			OR coalesce(u.department, '') ILIKE ? ESCAPE '~'
		)`, pattern, pattern, pattern, pattern).
		Order("match_rank desc").
		Order("lower(u.username) asc").
		Order("u.id asc").
		Limit(agentEntityResolveMaxLimit)
	if err := query.Find(&rows).Error; err != nil {
		return nil, true, err
	}
	candidates := make([]agentResolutionCandidate, 0, len(rows))
	for _, row := range rows {
		tier := agentEntityMatchTier(normalizedQuery, row.ID, []string{row.UserKey, row.Username}, []string{strings.TrimSpace(row.Department.String)})
		if tier == agentMatchNone {
			continue
		}
		candidate := types.AgentEntityCandidate{
			EntityType: "user", ID: row.ID, DisplayName: row.Username, SecondaryText: strings.TrimSpace(row.Department.String),
		}
		if scopedRequirement != nil {
			candidate.Parent = &types.AgentObjectRef{ID: scopedRequirement.Id, Name: scopedRequirement.Title}
		} else if projectID := strings.TrimSpace(req.ProjectID); projectID != "" {
			candidate.Parent = &types.AgentObjectRef{ID: projectID}
		} else if spaceID := strings.TrimSpace(req.SpaceID); spaceID != "" {
			candidate.Parent = &types.AgentObjectRef{ID: spaceID}
		}
		candidates = append(candidates, agentResolutionCandidate{value: candidate, tier: tier})
	}
	return candidates, true, nil
}

func containsAgentID(values []string, target string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == target {
			return true
		}
	}
	return false
}

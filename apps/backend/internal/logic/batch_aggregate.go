package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/queryengine"
	queryrequirement "gateai_aicp/apps/backend/internal/queryengine/sources/requirement"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/requirementstatus"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/zeromicro/go-zero/core/logx"
)

// BatchAPILogic provides batch aggregation methods for list/search responses.
// Unlike the single-row Get methods, these collect all IDs upfront,
// do concurrent batch queries, and assemble in memory.
type BatchAPILogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

func NewBatchAPILogic(ctx context.Context, svcCtx *svc.ServiceContext) *BatchAPILogic {
	return &BatchAPILogic{ctx: ctx, svcCtx: svcCtx}
}

// ===================================================================
// Requirement
// ===================================================================

func (l *BatchAPILogic) BatchGetRequirementItems(ids []string) (map[string]any, error) {
	if len(ids) == 0 {
		return map[string]any{}, nil
	}

	rows, err := l.svcCtx.RequirementsModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return map[string]any{}, nil
	}

	// Collect related IDs
	var projectIDs []string
	var userIDs []string
	var roleIDs []string
	var currentVisibleNodeIDs []string
	reqIDs := make([]string, 0, len(rows))
	for _, r := range rows {
		reqIDs = append(reqIDs, r.Id)
		if r.ProjectId.Valid {
			projectIDs = append(projectIDs, r.ProjectId.String)
		}
		if r.PmUserId.Valid {
			userIDs = append(userIDs, r.PmUserId.String)
		}
		if r.ProposerUserId.Valid {
			userIDs = append(userIDs, r.ProposerUserId.String)
		}
		if r.CurrentVisibleNodeId.Valid {
			currentVisibleNodeIDs = append(currentVisibleNodeIDs, r.CurrentVisibleNodeId.String)
		}
	}
	// Deduplicate
	projectIDs = dedupStrings(projectIDs)
	userIDs = dedupStrings(userIDs)
	currentVisibleNodeIDs = dedupStrings(currentVisibleNodeIDs)

	// Batch fetch participants (needed before collecting role/user IDs)
	participantsByReq, _ := l.svcCtx.RequirementParticipantsModel.FindByRequirements(l.ctx, reqIDs)

	// Collect role + user IDs from participants
	for _, p := range participantsByReq {
		if p != nil {
			roleIDs = append(roleIDs, p.RoleId)
			userIDs = append(userIDs, p.UserId)
		}
	}
	roleIDs = dedupStrings(roleIDs)
	userIDs = dedupStrings(userIDs)

	// Concurrent batch queries
	var (
		users                []*model.Users
		roles                []*model.Roles
		projects             []repo.ProjectRecord
		bizMap               map[string][]string
		bizErr               error
		parentBizs           []*model.ParentBusinessInfo
		schedulesByReq       map[string][]types.LifecycleRequirementNodeSchedule
		statusTextByTemplate map[string]map[string]string
		effectiveStatuses    map[string]string
		visibleNodes         []*model.RequirementNodes
		tagsByReq            map[string][]repo.TagRecord
		reviewResults        map[string]string
	)
	g, gCtx := errgroup.WithContext(l.ctx)
	g.Go(func() error {
		var err error
		reviewResults, err = l.loadRequirementReviewResults(gCtx, reqIDs)
		return err
	})

	g.Go(func() error {
		var err error
		users, err = l.svcCtx.UsersModel.FindByIDs(gCtx, userIDs)
		return err
	})
	g.Go(func() error {
		var err error
		roles, err = l.svcCtx.RolesModel.FindByIDs(gCtx, roleIDs)
		return err
	})
	g.Go(func() error {
		var err error
		effectiveStatuses, err = loadEffectiveRequirementStatuses(gCtx, l.svcCtx, reqIDs)
		return err
	})
	g.Go(func() error {
		var err error
		projects, err = l.svcCtx.ProjectRepo.BatchGet(gCtx, projectIDs)
		return err
	})
	if l.svcCtx.BusinessLinkRepo != nil {
		g.Go(func() error {
			bizMap, bizErr = l.svcCtx.BusinessLinkRepo.BatchGetRequirementBusinessIDs(gCtx, reqIDs)
			return bizErr
		})
	}
	if l.svcCtx.RequirementTagRepo != nil {
		g.Go(func() error {
			var err error
			tagsByReq, err = l.svcCtx.RequirementTagRepo.ListByRequirementIDs(gCtx, reqIDs)
			return err
		})
	}

	// Fetch parent business info for primary business IDs
	var primaryBusinessIDs []string
	for _, r := range rows {
		if r.BusinessId.Valid {
			primaryBusinessIDs = append(primaryBusinessIDs, r.BusinessId.String)
		}
	}
	primaryBusinessIDs = dedupStrings(primaryBusinessIDs)
	g.Go(func() error {
		var err error
		parentBizs, err = l.svcCtx.ParentBusinessInfoModel.FindByBusinessIds(gCtx, primaryBusinessIDs)
		return err
	})
	g.Go(func() error {
		var err error
		schedulesByReq, err = NewLifecycleAPILogic(gCtx, l.svcCtx).ListRequirementsNodeSchedules(reqIDs)
		return err
	})
	if len(currentVisibleNodeIDs) > 0 {
		g.Go(func() error {
			var err error
			visibleNodes, err = l.svcCtx.RequirementNodesModel.FindByIDs(gCtx, currentVisibleNodeIDs)
			if err != nil {
				return err
			}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	// Build lookup maps
	userMap := make(map[string]*model.Users, len(users))
	for _, u := range users {
		userMap[u.Id] = u
	}
	roleMap := make(map[string]*model.Roles, len(roles))
	for _, r := range roles {
		roleMap[r.Id] = r
	}
	projectMap := make(map[string]repo.ProjectRecord, len(projects))
	for _, p := range projects {
		projectMap[p.ID] = p
	}
	parentBizMap := make(map[string]*model.ParentBusinessInfo, len(parentBizs))
	for _, b := range parentBizs {
		parentBizMap[b.BusinessId] = b
	}
	// Build visible node map (nodeID -> node)
	nodeMap := make(map[string]*model.RequirementNodes, len(visibleNodes))
	for _, n := range visibleNodes {
		nodeMap[n.Id] = n
	}

	// Assemble results
	result := make(map[string]any, len(rows))
	for _, r := range rows {
		item := l.assembleRequirementList(r, userMap, roleMap, projectMap, participantsByReq, bizMap, parentBizMap, schedulesByReq, statusTextByTemplate, nodeMap)
		if status, ok := effectiveStatuses[r.Id]; ok {
			item.StatusText = status
			item.CurrentVisibleNodeStatusText = status
		}
		item.Tags = tagsOrEmpty(tagsByReq[r.Id])
		item.ReviewResult = reviewResults[r.Id]
		result[r.Id] = item
	}

	return result, nil
}

// loadRequirementReviewResults shares the query field projection so filtering,
// grouping and displayed values cannot use different aggregation rules.
func (l *BatchAPILogic) loadRequirementReviewResults(ctx context.Context, ids []string) (map[string]string, error) {
	results := make(map[string]string, len(ids))
	if len(ids) == 0 {
		return results, nil
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, fmt.Errorf("database unavailable")
	}
	resolved, err := (queryrequirement.ReviewResultResolver{}).Resolve(queryengine.ResolveContext{ResourceAlias: "r"})
	if err != nil {
		return nil, err
	}
	db := l.svcCtx.DefaultDB.WithContext(ctx).Table("requirements AS r").
		Select("r.id, "+resolved.Expression+" AS review_result").Where("r.id IN ? AND r.deleted_at IS NULL", ids)
	for _, join := range resolved.Joins {
		db = db.Joins(join.Type + " JOIN " + join.Table + " " + join.Alias + " ON " + join.On)
	}
	var rows []struct {
		ID           string
		ReviewResult string
	}
	if err := db.Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		results[row.ID] = row.ReviewResult
	}
	return results, nil
}

type requirementListItem struct {
	types.LifecycleRequirement
	Watchers []types.LifecycleProjectOwner `json:"watchers"`
}

func (l *BatchAPILogic) assembleRequirementList(
	row *model.Requirements,
	userMap map[string]*model.Users,
	roleMap map[string]*model.Roles,
	projectMap map[string]repo.ProjectRecord,
	participantsByReq []*model.RequirementParticipants,
	bizMap map[string][]string,
	parentBizMap map[string]*model.ParentBusinessInfo,
	schedulesByReq map[string][]types.LifecycleRequirementNodeSchedule,
	statusTextByTemplate map[string]map[string]string,
	nodeMap map[string]*model.RequirementNodes,
) *requirementListItem {
	projectID := ""
	if row.ProjectId.Valid {
		projectID = row.ProjectId.String
	}
	project, hasProject := projectMap[projectID]

	// Build members from participants
	members, watchers := l.buildMembersFromParticipants(row.Id, participantsByReq, userMap, roleMap)

	// Business lines
	businessID := nullableStringOrEmpty(row.BusinessId)
	// 需求主导业务线
	leadBusinessID := nullableStringOrEmpty(row.LeadBusinessId)
	// 发起方可显式参与协作；与详情一致，仅排除主导方。
	businessIDs := normalizeRequirementCollaborationBusinessIDs(bizMap[row.Id], leadBusinessID)

	// Parent business info
	var parentBusinessID *int64
	var parentBusinessName string
	if pb, ok := parentBizMap[businessID]; ok {
		parentBusinessID = &pb.Id
		parentBusinessName = pb.BusinessName
	}

	// Creator info
	creatorID := ""
	creatorName := ""
	creatorAvatarURL := ""
	if row.CreatedBy.Valid {
		if u, ok := userMap[row.CreatedBy.String]; ok {
			creatorID = u.Id
			creatorName = u.Username
			creatorAvatarURL = nullableStringOrEmpty(u.AvatarURL)
		}
	}

	// PM user
	ownerUserID := nullableStringOrEmpty(row.PmUserId)

	// ProposedAt
	var extra lifecycleRequirementExtra
	if _, err := parseExtraBucket(row.Extra, &extra); err != nil {
		extra = lifecycleRequirementExtra{}
	}
	actualProposer := l.resolveProposerFromRow(row, userMap, extra.ActualProposer)

	// Enabled role keys from extra
	enabledRoleKeys := l.loadEnabledRoleKeysFromExtraRow(row)

	projectName := ""
	spaceID := ""
	spaceName := ""
	businessName := ""
	if hasProject {
		projectName = project.Name
		spaceID = project.SpaceID
		spaceName = project.SpaceName
		if businessID != "" && businessID == strings.TrimSpace(project.BusinessID) {
			businessName = project.BusinessName
		}
	}
	if businessID != "" && businessName == "" && l.svcCtx != nil && l.svcCtx.BusinessRepo != nil {
		if business, err := l.svcCtx.BusinessRepo.Get(l.ctx, businessID); err == nil {
			businessName = strings.TrimSpace(business.Name)
		}
	}

	nodeSchedules := schedulesByReq[row.Id]
	if nodeSchedules == nil {
		nodeSchedules = []types.LifecycleRequirementNodeSchedule{}
	}

	// Directly resolve statusText from current_visible_node_id → node → template status_text.
	var currentVisibleNodeStatusText, currentNodeTitle string
	if row.CurrentVisibleNodeId.Valid {
		if node, ok := nodeMap[row.CurrentVisibleNodeId.String]; ok {
			currentNodeTitle = node.Title
			templateID := ""
			if row.TemplateId.Valid {
				templateID = row.TemplateId.String
			}
			if statusTextMap, ok := statusTextByTemplate[templateID]; ok {
				currentVisibleNodeStatusText = requirementstatus.Normalize(statusTextMap[node.NodeCode])
			}
			if currentVisibleNodeStatusText == "" && node.Title != "" {
				currentVisibleNodeStatusText = requirementstatus.DisplayNodeTitle(node.Title)
			}
			if currentVisibleNodeStatusText == "" {
				currentVisibleNodeStatusText = node.NodeCode
			}
		}
	}
	// statusText is the same as currentVisibleNodeStatusText for list display
	if row.Status == "DONE" {
		currentVisibleNodeStatusText = "已完成"
	} else if row.Status == "TERMINATED" {
		currentVisibleNodeStatusText = "已终止"
	}
	statusText := currentVisibleNodeStatusText
	if row.Status == "DONE" {
		currentNodeTitle = ""
	}
	item := types.LifecycleRequirement{
		ID:             row.Id,
		Title:          row.Title,
		Description:    row.Description,
		ProjectID:      projectID,
		SpaceID:        spaceID,
		SpaceName:      spaceName,
		BusinessID:     businessID,
		LeadBusinessID: leadBusinessID,
		BusinessIDs:    businessIDs,
		// T37：占位归属在界面上显示为空（ID 照常返回，补全归属时前端要用）。
		BusinessName:                 placeholderAwareBusinessName(project.ProjectKey, businessName),
		ParentBusinessID:             parentBusinessID,
		ParentBusinessName:           parentBusinessName,
		ProjectName:                  placeholderAwareProjectName(project.ProjectKey, projectName),
		Priority:                     row.Priority,
		OwnerUserID:                  ownerUserID,
		CreatorID:                    creatorID,
		CreatorName:                  creatorName,
		CreatorAvatarURL:             creatorAvatarURL,
		ActualProposer:               actualProposer,
		Members:                      members,
		EnabledRoleKeys:              enabledRoleKeys,
		Status:                       requirementStatusToLifecycle(row.Status),
		StatusText:                   statusText,
		CurrentVisibleNodeStatusText: currentVisibleNodeStatusText,
		Summary:                      row.Summary.String,
		ReleasedDate:                 nullableTimeToDateString(row.ReleasedDate.Time, row.ReleasedDate.Valid),
		ReleasedAt:                   nullableTimeToUnixTimestamp(row.ReleasedAt.Time, row.ReleasedAt.Valid),
		FeExpectedReleaseDate:        nullableTimeToDateString(row.FeExpectedReleaseDate.Time, row.FeExpectedReleaseDate.Valid),
		AppExpectedReleaseDate:       nullableTimeToDateString(row.AppExpectedReleaseDate.Time, row.AppExpectedReleaseDate.Valid),
		ServerExpectedReleaseDate:    nullableTimeToDateString(row.ServerExpectedReleaseDate.Time, row.ServerExpectedReleaseDate.Valid),
		ExpectedGoLive:               nullableTimeToDateString(row.ExpectedReleaseAt.Time, row.ExpectedReleaseAt.Valid),
		CompletedAt:                  nullableTimeToUnixTimestamp(row.CompletedAt.Time, row.CompletedAt.Valid),
		UpdatedAt:                    toUnixTimestamp(row.UpdatedAt),
		CreatedAt:                    toUnixTimestamp(row.CreatedAt),
		RequirementNo:                row.RequirementNo,
		IterationID:                  nullableStringOrNil(row.IterationId),
		RequiresTranslation:          row.RequiresTranslation,
		InfoReviewSites:              append([]string{}, row.InfoReviewSites...),
		TemplateName:                 nullableStringOrEmpty(row.TemplateNameSnapshot),
		CurrentNodeTitle:             currentNodeTitle,
		RegionalInfo:                 extra.RegionalInfo,
		InfoReviewRequirementType:    nullableStringOrNil(row.InfoReviewRequirementType),
		InfoReviewComplexity:         nullableStringOrNil(row.InfoReviewComplexity),
		InfoReviewClientTypes:        append([]string{}, row.InfoReviewClientTypes...),
		NodeSchedules:                nodeSchedules,
	}
	return &requirementListItem{LifecycleRequirement: item, Watchers: watchers}
}

func (l *BatchAPILogic) buildMembersFromParticipants(
	requirementID string,
	participantsByReq []*model.RequirementParticipants,
	userMap map[string]*model.Users,
	roleMap map[string]*model.Roles,
) ([]types.LifecycleProjectRoleGroup, []types.LifecycleProjectOwner) {
	type roleGroupData struct {
		role  *model.Roles
		users []struct {
			participant *model.RequirementParticipants
			user        *model.Users
		}
	}
	roleGroups := make(map[string]*roleGroupData)
	watchers := make([]types.LifecycleProjectOwner, 0)
	seenWatchers := make(map[string]bool)

	for _, p := range participantsByReq {
		if p == nil || p.RequirementId != requirementID {
			continue
		}
		user := userMap[p.UserId]
		if user == nil {
			continue
		}
		// 列表角色列与详情参与人、筛选口径一致：关注人不进入 PMO/PD 等角色组。
		if normalizeRequirementMemberType(p.MemberType) == "WATCHER" {
			if !seenWatchers[user.Id] {
				watchers = append(watchers, types.LifecycleProjectOwner{
					ID:        user.Id,
					Username:  user.Username,
					AvatarURL: nullableStringOrEmpty(user.AvatarURL),
				})
				seenWatchers[user.Id] = true
			}
			continue
		}
		role := roleMap[p.RoleId]
		if role == nil {
			continue
		}
		roleKey := role.RoleKey
		if _, exists := roleGroups[roleKey]; !exists {
			roleGroups[roleKey] = &roleGroupData{role: role, users: []struct {
				participant *model.RequirementParticipants
				user        *model.Users
			}{}}
		}
		roleGroups[roleKey].users = append(roleGroups[roleKey].users, struct {
			participant *model.RequirementParticipants
			user        *model.Users
		}{
			participant: p,
			user:        user,
		})
	}

	result := make([]types.LifecycleProjectRoleGroup, 0, len(roleGroups))
	roleSortOrders := make(map[string]int64, len(roleGroups))
	for roleKey, group := range roleGroups {
		userList := make([]types.LifecycleProjectRoleUser, 0, len(group.users))
		for _, ud := range group.users {
			dept := ""
			if ud.user.Department.Valid {
				dept = ud.user.Department.String
			}
			userList = append(userList, types.LifecycleProjectRoleUser{
				ID:         ud.participant.Id,
				UserID:     ud.user.Id,
				UserKey:    ud.user.UserKey,
				Username:   ud.user.Username,
				AvatarURL:  nullableStringOrEmpty(ud.user.AvatarURL),
				Department: dept,
				IsPrimary:  ud.participant.IsPrimary,
				JoinedAt:   toUnixTimestamp(ud.participant.CreatedAt),
			})
		}
		roleSortOrders[roleKey] = group.role.SortOrder
		result = append(result, types.LifecycleProjectRoleGroup{
			RoleID:   group.role.Id,
			RoleKey:  roleKey,
			RoleName: group.role.Name,
			Users:    userList,
		})
	}
	sortLifecycleProjectRoleGroups(result, roleSortOrders)
	return result, watchers
}

func (l *BatchAPILogic) resolveProposerFromRow(row *model.Requirements, userMap map[string]*model.Users, actualProposer *string) *string {
	if row.ProposerUserId.Valid {
		if u, ok := userMap[row.ProposerUserId.String]; ok {
			name := u.Username
			return &name
		}
	}
	return actualProposer
}

func (l *BatchAPILogic) loadEnabledRoleKeysFromExtraRow(row *model.Requirements) []string {
	extraStr := ""
	if row.Extra != "" {
		extraStr = row.Extra
	}
	if extraStr == "" {
		return nil
	}
	var extra lifecycleRequirementExtra
	if err := json.Unmarshal([]byte(extraStr), &extra); err != nil {
		return nil
	}
	return extra.EnabledRoleKeys
}

// loadRequirementTemplateStatusTextMap 批量加载需求关联模板的 templateID -> nodeCode -> statusText 映射。
func (l *BatchAPILogic) loadRequirementTemplateStatusTextMap(ctx context.Context, rows []*model.Requirements) (map[string]map[string]string, error) {
	if l.svcCtx.DefaultDB == nil {
		return map[string]map[string]string{}, nil
	}
	templateIDs := make([]string, 0)
	templateIDSet := make(map[string]struct{})
	for _, row := range rows {
		if row == nil || !row.TemplateId.Valid {
			continue
		}
		tid := row.TemplateId.String
		if _, ok := templateIDSet[tid]; !ok {
			templateIDSet[tid] = struct{}{}
			templateIDs = append(templateIDs, tid)
		}
	}
	if len(templateIDs) == 0 {
		return map[string]map[string]string{}, nil
	}

	type statusTextRow struct {
		NodeCode   string         `db:"node_code"`
		StatusText sql.NullString `db:"status_text"`
		TemplateID string         `db:"template_id"`
	}
	var resultRows []statusTextRow
	err := l.svcCtx.DefaultDB.WithContext(ctx).Raw(`
		SELECT rtn.node_code, rtn.status_text, rtp.template_id
		FROM requirement_template_nodes rtn
		JOIN requirement_template_phases rtp ON rtp.id = rtn.template_phase_id AND rtp.deleted_at IS NULL
		WHERE rtp.template_id IN ? AND rtn.deleted_at IS NULL
	`, templateIDs).Scan(&resultRows).Error
	if err != nil {
		return map[string]map[string]string{}, err
	}

	result := make(map[string]map[string]string)
	for _, r := range resultRows {
		if _, ok := result[r.TemplateID]; !ok {
			result[r.TemplateID] = make(map[string]string)
		}
		if r.StatusText.Valid {
			result[r.TemplateID][r.NodeCode] = r.StatusText.String
		}
	}
	return result, nil
}

// ===================================================================
// Bug
// ===================================================================

func (l *BatchAPILogic) BatchGetBugs(ids []string) (map[string]any, error) {
	if len(ids) == 0 {
		return map[string]any{}, nil
	}

	bugs, err := l.svcCtx.BugsModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(bugs) == 0 {
		return map[string]any{}, nil
	}

	bugIDs := make([]string, len(bugs))
	var projectIDs []string
	var reqIDs []string
	var userIDs []string
	for i, b := range bugs {
		bugIDs[i] = b.Id
		if b.ProjectId.Valid {
			projectIDs = append(projectIDs, b.ProjectId.String)
		}
		if b.RequirementId.Valid {
			reqIDs = append(reqIDs, b.RequirementId.String)
		}
		if b.DiscovererId.Valid {
			userIDs = append(userIDs, b.DiscovererId.String)
		}
		if b.CreatedBy.Valid {
			userIDs = append(userIDs, b.CreatedBy.String)
		}
	}
	projectIDs = dedupStrings(projectIDs)
	reqIDs = dedupStrings(reqIDs)
	userIDs = dedupStrings(userIDs)

	// Batch fetch related data
	var (
		workItemMap  map[string][]string
		bizMap       map[string][]string
		users        []*model.Users
		projects     []*model.Projects
		requirements []*model.Requirements
		parentBizs   []*model.ParentBusinessInfo
		tagsByBug    map[string][]repo.TagRecord
	)
	g, gCtx := errgroup.WithContext(l.ctx)

	g.Go(func() error {
		var err error
		workItemMap, err = l.svcCtx.BugWorkItemsModel.BatchFindWorkItemIDs(gCtx, bugIDs)
		return err
	})
	g.Go(func() error {
		var err error
		bizMap, err = l.svcCtx.BugBusinessModel.BatchFindBusinessIDs(gCtx, bugIDs)
		return err
	})
	g.Go(func() error {
		var err error
		users, err = l.svcCtx.UsersModel.FindByIDs(gCtx, userIDs)
		return err
	})
	g.Go(func() error {
		var err error
		projects, err = l.svcCtx.ProjectsModel.FindByIDs(gCtx, projectIDs)
		return err
	})
	g.Go(func() error {
		var err error
		requirements, err = l.svcCtx.RequirementsModel.FindByIDs(gCtx, reqIDs)
		return err
	})
	if l.svcCtx.BugTagRepo != nil {
		g.Go(func() error {
			var err error
			tagsByBug, err = l.svcCtx.BugTagRepo.ListByBugIDs(gCtx, bugIDs)
			return err
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	logx.Infof("BatchGetBugs: bugIDs=%v, workItemMap=%v, bizMap=%v", bugIDs, workItemMap, bizMap)

	// Collect work_item IDs for assignee lookup (after g.Wait to avoid data race)
	var allWorkItemIDs []string
	for _, wIDs := range workItemMap {
		allWorkItemIDs = append(allWorkItemIDs, wIDs...)
	}
	allWorkItemIDs = dedupStrings(allWorkItemIDs)

	logx.Infof("BatchGetBugs: allWorkItemIDs=%v", allWorkItemIDs)

	// Collect business IDs for parent lookup (after g.Wait since bizMap is needed)
	var businessIDs []string
	for _, b := range bugs {
		if b.PrimaryBusinessId != "" {
			businessIDs = append(businessIDs, b.PrimaryBusinessId)
		}
		if bm, ok := bizMap[b.Id]; ok {
			businessIDs = append(businessIDs, bm...)
		}
	}
	businessIDs = dedupStrings(businessIDs)
	if len(businessIDs) > 0 {
		parentBizs, _ = l.svcCtx.ParentBusinessInfoModel.FindByBusinessIds(l.ctx, businessIDs)
	}

	// Build lookup maps
	userMap := make(map[string]*model.Users, len(users))
	for _, u := range users {
		userMap[u.Id] = u
	}
	projectMap := make(map[string]*model.Projects, len(projects))
	for _, p := range projects {
		projectMap[p.Id] = p
	}
	reqMap := make(map[string]*model.Requirements, len(requirements))
	for _, r := range requirements {
		reqMap[r.Id] = r
	}
	parentBizMap := make(map[string]*model.ParentBusinessInfo, len(parentBizs))
	for _, b := range parentBizs {
		parentBizMap[b.BusinessId] = b
	}

	// Fetch work items and collect assignee user IDs (after g.Wait to avoid data race on workItemMap)
	var assigneeUsers []*model.Users
	var workItems []*model.WorkItems
	if len(allWorkItemIDs) > 0 && l.svcCtx.WorkItemsModel != nil {
		workItems, _ = l.svcCtx.WorkItemsModel.FindByIDs(l.ctx, allWorkItemIDs)
		logx.Infof("BatchGetBugs: fetched %d workItems for allWorkItemIDs=%v", len(workItems), allWorkItemIDs)
		assigneeIDSet := make(map[string]struct{})
		for _, wi := range workItems {
			if wi.AssigneeUserId.Valid {
				assigneeIDSet[wi.AssigneeUserId.String] = struct{}{}
			}
		}
		if len(assigneeIDSet) > 0 {
			assigneeUserIDs := make([]string, 0, len(assigneeIDSet))
			for uid := range assigneeIDSet {
				assigneeUserIDs = append(assigneeUserIDs, uid)
			}
			assigneeUsers, _ = l.svcCtx.UsersModel.FindByIDs(l.ctx, assigneeUserIDs)
			logx.Infof("BatchGetBugs: assigneeIDSet=%v, assigneeUsers=%d", assigneeIDSet, len(assigneeUsers))
		}
	} else {
		logx.Infof("BatchGetBugs: skipped work items fetch (allWorkItemIDs=%d, WorkItemsModel=%v)", len(allWorkItemIDs), l.svcCtx.WorkItemsModel != nil)
	}
	assigneeUserMap := make(map[string]*model.Users, len(assigneeUsers))
	for _, u := range assigneeUsers {
		assigneeUserMap[u.Id] = u
	}

	wiMap := make(map[string]*model.WorkItems, len(workItems))
	for _, wi := range workItems {
		wiMap[wi.Id] = wi
	}

	// Assemble
	result := make(map[string]any, len(bugs))
	for _, b := range bugs {
		item := l.assembleBugList(b, workItemMap[b.Id], bizMap[b.Id],
			userMap, assigneeUserMap, projectMap, reqMap, parentBizMap, wiMap)
		item.Tags = tagsOrEmpty(tagsByBug[b.Id])
		result[b.Id] = item
	}
	return result, nil
}

func (l *BatchAPILogic) assembleBugList(
	bug *model.Bugs,
	workItemIDs []string,
	businessIDs []string,
	userMap map[string]*model.Users,
	assigneeUserMap map[string]*model.Users,
	projectMap map[string]*model.Projects,
	reqMap map[string]*model.Requirements,
	parentBizMap map[string]*model.ParentBusinessInfo,
	wiMap map[string]*model.WorkItems,
) *types.BugData {
	data := l.toBugDataBasic(bug, workItemIDs)

	// Project name
	if bug.ProjectId.Valid {
		if p, ok := projectMap[bug.ProjectId.String]; ok {
			data.ProjectName = p.Name
			data.ProjectId = p.Id
		}
	}

	// Requirement info
	if bug.RequirementId.Valid {
		if r, ok := reqMap[bug.RequirementId.String]; ok {
			data.RequirementTitle = r.Title
			data.RequirementNo = r.RequirementNo
			data.RequirementId = r.Id
		}
	}

	// Discoverer
	if bug.DiscovererId.Valid {
		if u, ok := userMap[bug.DiscovererId.String]; ok {
			data.DiscovererName = u.Username
			data.DiscovererId = u.Id
			if u.AvatarURL.Valid {
				data.DiscovererAvatarURL = strings.TrimSpace(u.AvatarURL.String)
			}
		}
	}

	// Creator
	if bug.CreatedBy.Valid {
		data.CreatedById = bug.CreatedBy.String
		if u, ok := userMap[bug.CreatedBy.String]; ok {
			data.CreatedByName = u.Username
			if u.AvatarURL.Valid {
				data.CreatedByAvatarURL = strings.TrimSpace(u.AvatarURL.String)
			}
		}
	}

	// Assignees from work_items
	if len(workItemIDs) > 0 {
		assigneeIDSet := make(map[string]bool)
		for _, wiID := range workItemIDs {
			if wi, ok := wiMap[wiID]; ok && wi.AssigneeUserId.Valid {
				uid := wi.AssigneeUserId.String
				if assigneeIDSet[uid] {
					continue
				}
				assigneeIDSet[uid] = true
				data.AssigneeUserIds = append(data.AssigneeUserIds, uid)
				info := types.AssigneeInfo{UserId: uid}
				if u, ok := assigneeUserMap[uid]; ok {
					info.UserName = u.Username
					if u.AvatarURL.Valid {
						info.AvatarURL = strings.TrimSpace(u.AvatarURL.String)
					}
				}
				data.Assignees = append(data.Assignees, info)
			}
		}
	}

	// Business lines
	if bug.PrimaryBusinessId != "" {
		data.PrimaryBusinessId = bug.PrimaryBusinessId
		if pb, ok := parentBizMap[bug.PrimaryBusinessId]; ok {
			data.PrimaryBusinessName = pb.BusinessName
		}
	}
	if len(businessIDs) > 0 {
		data.CollaborationBusinessIds = businessIDs
		names := make([]string, 0, len(businessIDs))
		for _, bid := range businessIDs {
			if pb, ok := parentBizMap[bid]; ok {
				names = append(names, pb.BusinessName)
			}
		}
		data.CollaborationBusinessNames = names
	}

	// NOTE: intentionally omitting attachments (not needed for list)
	return data
}

func (l *BatchAPILogic) toBugDataBasic(bug *model.Bugs, workItemIds []string) *types.BugData {
	data := &types.BugData{
		Id:              bug.Id,
		BugNo:           bug.BugNo,
		Title:           bug.Title,
		Description:     bug.Description,
		Severity:        bug.Severity,
		BugType:         bug.BugType,
		ClientType:      parseBugClientType(bug.ClientType),
		DiscoveryMethod: bug.DiscoveryMethod,
		DiscoveryPhase:  bug.DiscoveryPhase,
		Reproducible:    bug.Reproducible,
		AutoSource:      bug.AutoSource,
		ExpectedResult:  bug.ExpectedResult,
		ActualResult:    bug.ActualResult,
		Status:          bug.Status,
		WorkItemIds:     workItemIds,
		Tags:            []types.Tag{},
		CreatedAt:       bug.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:       bug.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if bug.CreatedBy.Valid {
		data.CreatedById = bug.CreatedBy.String
	}
	data.IterationId = nullableStringOrNil(bug.IterationId)
	if bug.Resolution.Valid {
		data.Resolution = parseBugResolution(bug.Resolution.String)
	}
	if bug.Note.Valid {
		data.Note = bug.Note.String
	}
	return data
}

func parseBugClientType(s string) []string {
	if s == "" {
		return nil
	}
	// ClientType stored as comma-separated string
	var result []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			result = append(result, part)
		}
	}
	return result
}

func parseBugResolution(s string) *types.BugResolution {
	if s == "" {
		return nil
	}
	var resolution types.BugResolution
	if err := json.Unmarshal([]byte(s), &resolution); err != nil {
		return nil
	}
	return &resolution
}

// ===================================================================
// Project
// ===================================================================

func (l *BatchAPILogic) BatchGetProjects(ids []string) (map[string]any, error) {
	if len(ids) == 0 {
		return map[string]any{}, nil
	}

	projects, err := l.svcCtx.ProjectRepo.BatchGet(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(projects) == 0 {
		return map[string]any{}, nil
	}

	var ownerUserIDs []string
	for _, p := range projects {
		if p.OwnerUserID != "" {
			ownerUserIDs = append(ownerUserIDs, p.OwnerUserID)
		}
	}
	ownerUserIDs = dedupStrings(ownerUserIDs)

	var (
		users     []*model.Users
		bizMap    map[string][]string
		memberMap map[string][]repo.ProjectMemberRecord
		reqCounts map[string]int64
	)
	g, gCtx := errgroup.WithContext(l.ctx)

	g.Go(func() error {
		var err error
		users, err = l.svcCtx.UsersModel.FindByIDs(gCtx, ownerUserIDs)
		return err
	})

	if l.svcCtx.BusinessLinkRepo != nil {
		g.Go(func() error {
			var err error
			bizMap, err = l.svcCtx.BusinessLinkRepo.BatchGetProjectBusinessIDs(gCtx, ids)
			return err
		})
	}

	// Members batch fetch
	if l.svcCtx.ProjectRepo != nil {
		g.Go(func() error {
			var err error
			memberMap, err = l.svcCtx.ProjectRepo.BatchListMembers(gCtx, ids)
			return err
		})
	}

	// Requirement count per project
	if l.svcCtx.DefaultDB != nil {
		g.Go(func() error {
			type reqCountRow struct {
				ProjectID string `db:"project_id"`
				Count     int64  `db:"count"`
			}
			var rows []reqCountRow
			err := l.svcCtx.DefaultDB.WithContext(gCtx).Raw(`
				SELECT project_id, COUNT(*) AS count FROM requirements
				WHERE project_id IN ? AND deleted_at IS NULL
				GROUP BY project_id
			`, ids).Scan(&rows).Error
			if err != nil {
				return err
			}
			reqCounts = make(map[string]int64, len(rows))
			for _, r := range rows {
				reqCounts[r.ProjectID] = r.Count
			}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	userMap := make(map[string]*model.Users, len(users))
	for _, u := range users {
		userMap[u.Id] = u
	}

	result := make(map[string]any, len(projects))
	for _, p := range projects {
		item := l.assembleProjectList(p, userMap, bizMap, memberMap, reqCounts)
		result[p.ID] = item
	}
	return result, nil
}

func (l *BatchAPILogic) assembleProjectList(
	p repo.ProjectRecord,
	userMap map[string]*model.Users,
	bizMap map[string][]string,
	memberMap map[string][]repo.ProjectMemberRecord,
	reqCounts map[string]int64,
) *types.LifecycleProject {
	project := mapProjectRecord(p)

	// Owner
	ownerUserIDs := resolveProjectOwnerUserIDsFromRecord(p)
	if len(ownerUserIDs) > 0 {
		owners := make([]types.LifecycleProjectOwner, 0, len(ownerUserIDs))
		for _, uid := range ownerUserIDs {
			if u, ok := userMap[uid]; ok {
				avatarURL := ""
				if u.AvatarURL.Valid {
					avatarURL = strings.TrimSpace(u.AvatarURL.String)
				}
				owners = append(owners, types.LifecycleProjectOwner{
					ID:         u.Id,
					UserKey:    u.UserKey,
					Username:   u.Username,
					AvatarURL:  avatarURL,
					Department: nullableStringOrEmpty(u.Department),
				})
			}
		}
		project.Owners = owners
		if len(owners) > 0 {
			project.Owner = &types.LifecycleProjectOwner{
				ID:         owners[0].ID,
				UserKey:    owners[0].UserKey,
				Username:   owners[0].Username,
				AvatarURL:  owners[0].AvatarURL,
				Department: owners[0].Department,
			}
		}
	}

	// Business lines
	if bm, ok := bizMap[p.ID]; ok && len(bm) > 0 {
		// project_business 表的数据是用户明确配置的业务线，不应过滤
		project.BusinessIDs = bm
	} else if p.BusinessID != "" {
		// fallback 到 businessId 时才需要过滤（避免与发起/主导重复）
		project.BusinessIDs = filterCollaborativeBusinessIDs([]string{p.BusinessID}, p.BusinessID, p.LeadBusinessID)
	}

	// Members
	if members, ok := memberMap[p.ID]; ok {
		project.Members = aggregateProjectMembers(members)
	}

	// Requirement count
	if reqCounts != nil {
		project.RequirementCount = reqCounts[p.ID]
	}

	return &project
}

// ===================================================================
// WorkItem
// ===================================================================

func (l *BatchAPILogic) BatchGetWorkItems(ids []string) (map[string]any, error) {
	if len(ids) == 0 {
		return map[string]any{}, nil
	}

	wis, err := l.svcCtx.WorkItemsModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return nil, err
	}
	if len(wis) == 0 {
		return map[string]any{}, nil
	}

	var userIDs []string
	var nodeIDs []string
	for _, wi := range wis {
		if wi.AssigneeUserId.Valid {
			userIDs = append(userIDs, wi.AssigneeUserId.String)
		}
		if wi.RequirementNodeId != "" && wi.WorkItemType != "bug" {
			nodeIDs = append(nodeIDs, wi.RequirementNodeId)
		}
	}
	userIDs = dedupStrings(userIDs)
	nodeIDs = dedupStrings(nodeIDs)

	var (
		users []*model.Users
		nodes []*model.RequirementNodes
	)
	g, gCtx := errgroup.WithContext(l.ctx)

	g.Go(func() error {
		var err error
		users, err = l.svcCtx.UsersModel.FindByIDs(gCtx, userIDs)
		return err
	})
	if len(nodeIDs) > 0 {
		g.Go(func() error {
			var err error
			nodes, err = l.svcCtx.RequirementNodesModel.FindByIDs(gCtx, nodeIDs)
			return err
		})
	}

	if err := g.Wait(); err != nil {
		return nil, err
	}

	userMap := make(map[string]*model.Users, len(users))
	for _, u := range users {
		userMap[u.Id] = u
	}
	nodeMap := make(map[string]*model.RequirementNodes, len(nodes))
	for _, n := range nodes {
		nodeMap[n.Id] = n
	}

	result := make(map[string]any, len(wis))
	for _, wi := range wis {
		item := l.assembleWorkItemList(wi, userMap, nodeMap)
		result[wi.Id] = item
	}
	return result, nil
}

func (l *BatchAPILogic) assembleWorkItemList(
	wi *model.WorkItems,
	userMap map[string]*model.Users,
	nodeMap map[string]*model.RequirementNodes,
) *types.WorkItemResponse {
	var assigneeName string
	var assigneeAvatarURL string
	if wi.AssigneeUserId.Valid {
		if u, ok := userMap[wi.AssigneeUserId.String]; ok {
			assigneeName = u.Username
			if u.AvatarURL.Valid {
				assigneeAvatarURL = strings.TrimSpace(u.AvatarURL.String)
			}
		}
	}

	// For non-bug work items, get node info for role
	var nodeTitle string
	if wi.RequirementNodeId != "" {
		if n, ok := nodeMap[wi.RequirementNodeId]; ok {
			nodeTitle = n.Title
		}
	}

	// Readiness calculation (simplified for list)
	readiness := "unknown"
	if wi.WorkItemType != "bug" {
		// Simple readiness: if status is not started/unknown, mark as ready
		// Full computation requires traversing dependency graph which is complex
		if wi.Status != "" && wi.Status != "not_started" {
			readiness = "ready"
		} else {
			readiness = "not_ready"
		}
	}

	resp := &types.WorkItemResponse{
		TaskKind:          nullableRuleString(wi.TaskKind),
		TaskSubType:       nullableRuleString(wi.TaskSubType),
		ReviewResult:      nullableRuleString(wi.ReviewResult),
		SourceTaskRuleKey: nullableRuleString(wi.SourceTaskRuleKey),
		Id:                wi.Id,
		RequirementId:     wi.RequirementId,
		RequirementNodeId: wi.RequirementNodeId,
		SourceWorkItemId:  nullableString(wi.SourceWorkItemId),
		WorkItemType:      wi.WorkItemType,
		Title:             wi.Title,
		Priority:          agentWorkItemFieldsFromExtra(wi.Extra).Priority,
		AssigneeUserId:    nullableString(wi.AssigneeUserId),
		AssigneeName:      assigneeName,
		AssigneeAvatarURL: assigneeAvatarURL,
		Status:            wi.Status,
		Readiness:         readiness,
		CreatedAt:         types.FormatTime(wi.CreatedAt),
		UpdatedAt:         types.FormatTime(wi.UpdatedAt),
	}

	// Copy optional fields
	if wi.PlannedStartAt.Valid {
		resp.PlannedStartAt = types.FormatTimePtr(wi.PlannedStartAt.Time)
	}
	if wi.PlannedEndAt.Valid {
		resp.PlannedEndAt = types.FormatTimePtr(wi.PlannedEndAt.Time)
	}
	if wi.EstimateDays.Valid {
		var days float64
		fmt.Sscanf(wi.EstimateDays.String, "%f", &days)
		resp.EstimateDays = &days
	}
	if wi.StartedAt.Valid {
		resp.StartedAt = types.FormatTimePtr(wi.StartedAt.Time)
	}
	if wi.CompletedAt.Valid {
		resp.CompletedAt = types.FormatTimePtr(wi.CompletedAt.Time)
	}

	// Store nodeTitle in extra or a dedicated field if available
	// For list display, nodeTitle is typically shown separately
	// If WorkItemResponse has a NodeTitle field, set it here
	_ = nodeTitle // reserved for future use

	return resp
}

// ===================================================================
// Mission
// ===================================================================

func (l *BatchAPILogic) BatchGetMissions(ids []string) (map[string]any, error) {
	if len(ids) == 0 {
		return map[string]any{}, nil
	}
	if l.svcCtx == nil || l.svcCtx.DefaultDB == nil || l.svcCtx.MissionsModel == nil {
		return nil, fmt.Errorf("missions model not configured")
	}

	missions := make([]*model.Mission, 0, len(ids))
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Model(&model.Mission{}).
		Where("id IN ? AND deleted_at IS NULL", ids).
		Find(&missions).Error; err != nil {
		return nil, err
	}
	if len(missions) == 0 {
		return map[string]any{}, nil
	}

	missionIDs := make([]string, 0, len(missions))
	for _, mission := range missions {
		missionIDs = append(missionIDs, mission.ID)
	}

	bizMap, err := l.svcCtx.MissionsModel.FindBusinessesByMissionIDs(l.ctx, missionIDs)
	if err != nil {
		return nil, err
	}
	memberMap, err := l.svcCtx.MissionsModel.FindMembersByMissionIDs(l.ctx, missionIDs)
	if err != nil {
		return nil, err
	}

	memberUserIDs := make([]string, 0)
	for _, members := range memberMap {
		for _, member := range members {
			memberUserIDs = append(memberUserIDs, member.UserID)
		}
	}
	for _, mission := range missions {
		if mission != nil && mission.CreatedBy.Valid {
			memberUserIDs = append(memberUserIDs, strings.TrimSpace(mission.CreatedBy.String))
		}
	}
	memberUserIDs = dedupStrings(memberUserIDs)

	users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, memberUserIDs)
	if err != nil {
		return nil, err
	}
	userMap := make(map[string]*model.Users, len(users))
	for _, user := range users {
		userMap[user.Id] = user
	}

	results, err := loadPublishedMissionAcceptanceResults(l.ctx, l.svcCtx.DefaultDB, missions)
	if err != nil {
		return nil, err
	}
	result := make(map[string]any, len(missions))
	for _, mission := range missions {
		data := l.assembleMissionList(mission, bizMap[mission.ID], memberMap[mission.ID], userMap)
		data.AcceptanceResult = results[mission.ID]
		result[mission.ID] = data
	}
	return result, nil
}

func (l *BatchAPILogic) assembleMissionList(
	mission *model.Mission,
	businesses []model.MissionBusiness,
	members []model.MissionMember,
	userMap map[string]*model.Users,
) *types.MissionData {
	resp := &types.MissionData{
		TaskType:       mission.TaskType,
		ID:             mission.ID,
		SpaceID:        mission.SpaceID,
		MissionNo:      formatMissionNo(mission.MissionNo),
		Title:          mission.Title,
		Description:    mission.Description,
		Priority:       mission.Priority,
		Status:         mission.Status,
		IterationID:    missionNullString(mission.IterationID),
		CreatedBy:      missionNullString(mission.CreatedBy),
		UpdatedBy:      missionNullString(mission.UpdatedBy),
		CreatedAt:      types.FormatTime(mission.CreatedAt),
		UpdatedAt:      mission.UpdatedAt.UTC().Format(time.RFC3339Nano),
		PlannedStartAt: missionNullTimePtr(mission.PlannedStartAt),
		PlannedEndAt:   missionNullTimePtr(mission.PlannedEndAt),
		StartedAt:      missionNullTimePtr(mission.StartedAt),
		CompletedAt:    missionNullTimePtr(mission.CompletedAt),
		Businesses:     make([]types.MissionBusinessData, 0, len(businesses)),
		Members:        make([]types.LifecycleProjectRoleUser, 0, len(members)),
	}
	if resp.TaskType == "" {
		resp.TaskType = "normal"
	}
	if mission.EstimateDays.Valid {
		var value float64
		if _, err := fmt.Sscanf(strings.TrimSpace(mission.EstimateDays.String), "%f", &value); err == nil {
			resp.EstimateDays = &value
		}
	}

	for _, business := range businesses {
		resp.Businesses = append(resp.Businesses, types.MissionBusinessData{
			BusinessID:   business.BusinessID,
			BusinessType: business.BusinessType,
		})
	}

	for _, member := range members {
		item := types.LifecycleProjectRoleUser{
			ID:         member.ID,
			UserID:     member.UserID,
			IsPrimary:  member.MemberType == "OWNER",
			JoinedAt:   toUnixTimestamp(member.JoinedAt),
			MemberType: member.MemberType,
		}
		if user, ok := userMap[member.UserID]; ok {
			item.UserKey = user.UserKey
			item.Username = user.Username
			if user.AvatarURL.Valid {
				item.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
			if user.Department.Valid {
				item.Department = strings.TrimSpace(user.Department.String)
			}
		}
		resp.Members = append(resp.Members, item)
		if member.MemberType == "OWNER" {
			resp.AssigneeUserID = member.UserID
		}
	}
	creatorUserID := strings.TrimSpace(resp.CreatedBy)
	if creatorUserID != "" {
		resp.Creator = types.LifecycleProjectRoleUser{
			ID:         creatorUserID,
			UserID:     creatorUserID,
			IsPrimary:  false,
			JoinedAt:   toUnixTimestamp(mission.CreatedAt),
			MemberType: "",
		}
		if user, ok := userMap[creatorUserID]; ok {
			resp.Creator.UserKey = user.UserKey
			resp.Creator.Username = user.Username
			if user.AvatarURL.Valid {
				resp.Creator.AvatarURL = strings.TrimSpace(user.AvatarURL.String)
			}
			if user.Department.Valid {
				resp.Creator.Department = strings.TrimSpace(user.Department.String)
			}
		}
	}
	return resp
}

func missionNullString(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return strings.TrimSpace(value.String)
}

func missionNullTimePtr(value sql.NullTime) *string {
	if !value.Valid {
		return nil
	}
	return types.FormatTimePtr(value.Time)
}

// ===================================================================
// Helpers
// ===================================================================

func dedupStrings(ss []string) []string {
	if len(ss) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(ss))
	result := make([]string, 0, len(ss))
	for _, s := range ss {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
			result = append(result, s)
		}
	}
	return result
}

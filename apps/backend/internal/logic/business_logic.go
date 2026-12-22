package logic

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func (l *LifecycleAPILogic) ListBusinesses(q *types.LifecycleBusinessesQuery) (*types.LifecycleBusinessesResponse, error) {
	return l.listBusinesses(q, nil, q != nil && q.IncludeInactiveChildren)
}

// ListConfigurableBusinesses 返回当前用户在空间配置中可维护仓库的业务线。
// 系统管理员和目标空间管理员看空间全量；Owner 只看显式群组授权范围。
func (l *LifecycleAPILogic) ListConfigurableBusinesses(q *types.ConfigurableBusinessesQuery) (*types.ConfigurableBusinessesResponse, error) {
	if q == nil {
		q = &types.ConfigurableBusinessesQuery{}
	}
	spaceID := strings.TrimSpace(q.SpaceID)
	if spaceID == "" {
		return nil, fmt.Errorf("spaceId is required")
	}
	baseQuery := &types.LifecycleBusinessesQuery{
		SpaceID:  spaceID,
		Status:   q.Status,
		Keyword:  q.Keyword,
		ParentID: q.ParentID,
		Page:     q.Page,
		PageSize: q.PageSize,
	}
	if IsSystemAdminFromCtx(l.ctx) {
		return l.listBusinesses(baseQuery, nil, true)
	}
	if IsManagedSpaceFromCtx(l.ctx, spaceID) || !IsOwnerFromCtx(l.ctx) {
		return nil, ErrPermBusinessConfigList
	}
	permissionData, ok := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		empty := []string{}
		return l.listBusinesses(baseQuery, &empty, true)
	}
	ownerBusinessIDs, ok := permissionData["owner_authorized_business_ids"].([]string)
	if !ok {
		ownerBusinessIDs = []string{}
	}
	return l.listBusinesses(baseQuery, &ownerBusinessIDs, true)
}

// listBusinesses keeps the general list unrestricted when businessIDs is nil.
// A non-nil empty slice is an explicit deny-all scope.
func (l *LifecycleAPILogic) listBusinesses(q *types.LifecycleBusinessesQuery, businessIDs *[]string, includeInactiveChildren bool) (*types.LifecycleBusinessesResponse, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil || l.svcCtx.BusinessModuleRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if q == nil {
		q = &types.LifecycleBusinessesQuery{}
	}
	spaceID := strings.TrimSpace(q.SpaceID)
	if spaceID == "" {
		return nil, fmt.Errorf("spaceId is required")
	}
	status, err := normalizeBusinessStatus(q.Status, false)
	if err != nil {
		return nil, err
	}
	page := q.Page
	if page <= 0 {
		page = 1
	}
	pageSize := q.PageSize
	returnAll := pageSize <= 0 // pageSize=0 表示不传，返回全部
	if !returnAll && pageSize > 100 {
		pageSize = 100
	}

	// parentFilter 三态语义（由 handler 传入）：
	//   - nil       ：默认只查一级（已由 handler 转为空串），树形列表，children 批量补齐
	//   - *""       ：同上
	//   - *"一级ID" ：查该父级下的子级；改为返回「该父级 + 其子级」树形结构，而非平铺子级列表
	if q.ParentID == nil {
		empty := ""
		q.ParentID = &empty
	}
	parentID := strings.TrimSpace(*q.ParentID)
	isTreeByParent := parentID != ""

	filter := repo.BusinessListFilter{
		SpaceID:  spaceID,
		Status:   status,
		Keyword:  strings.TrimSpace(q.Keyword),
		ParentID: q.ParentID,
		Offset:   0,
		Limit:    10000,
	}
	if businessIDs != nil {
		allowed := uniqueNonEmptyStrings(*businessIDs)
		if len(allowed) == 0 {
			return &types.LifecycleBusinessesResponse{List: []types.LifecycleBusiness{}, Total: 0, Page: page, PageSize: pageSize}, nil
		}
		filter.BusinessIDs = allowed
	}
	if !isTreeByParent && !returnAll {
		filter.Offset = (page - 1) * pageSize
		filter.Limit = pageSize
	}

	rows, total, err := l.svcCtx.BusinessRepo.List(l.ctx, filter)
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}

	// 阶段二：树形结构处理
	list := make([]types.LifecycleBusiness, 0)
	if isTreeByParent {
		// 查父级详情
		parent, err := l.svcCtx.BusinessRepo.Get(l.ctx, parentID)
		if err != nil {
			return nil, mapBusinessRepoLogicError(err)
		}
		if businessIDs != nil && !containsTrimmedString(*businessIDs, parent.ID) {
			return &types.LifecycleBusinessesResponse{List: []types.LifecycleBusiness{}, Total: 0, Page: 1, PageSize: 0}, nil
		}
		wikiIDs := l.businessNexusWikiIDs()
		displayNames := l.resolveLifecycleUserDisplayNamesForBusinesses([]repo.BusinessRecord{parent}, rows)
		biz := l.lifecycleBusinessFromRecordWithDisplayNames(parent, displayNames)
		biz.WikiID = wikiIDs[biz.ID]
		biz.Children = make([]types.BusinessChild, 0, len(rows))
		biz.HasChildren = false
		repositoryBusinessIDs := append(businessRecordIDs(rows), parent.ID)
		repositoriesByBusiness, err := l.businessRepositoriesByBusinessIDs(repositoryBusinessIDs)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if businessIDs != nil && !containsTrimmedString(*businessIDs, row.ID) {
				continue
			}
			child := l.businessChildFromRecordWithDisplayNames(row, displayNames)
			child.WikiID = wikiIDs[child.ID]
			child.Repositories = repositoriesByBusiness[child.ID]
			biz.Children = append(biz.Children, child)
		}
		biz.HasChildren = len(biz.Children) > 0
		if includeInactiveChildren || !biz.HasChildren {
			biz.Repositories = repositoriesByBusiness[biz.ID]
		}
		list = append(list, biz)
		// total 语义：外层 list 节点数（=1 个父级），无论是否有子级
		total = int64(len(list))
		page = 1
		pageSize = len(rows)
	} else {
		wikiIDs := l.businessNexusWikiIDs()
		// 管理列表保留停用子级；通用列表仍只补充启用子级。
		childStatus := "ACTIVE"
		if includeInactiveChildren {
			childStatus = status
		}
		var childrenByParent map[string][]types.BusinessChild
		displayNames := map[string]string{}
		if len(rows) > 0 {
			childrenByParent, displayNames, err = l.fetchChildrenByParents(rows, childStatus)
			if err != nil {
				return nil, err
			}
		}
		parentRepositories, err := l.businessRepositoriesByBusinessIDs(businessRecordIDs(rows))
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			biz := l.lifecycleBusinessFromRecordWithDisplayNames(row, displayNames)
			biz.WikiID = wikiIDs[biz.ID]
			biz.Children = childrenByParent[row.ID]
			if biz.Children == nil {
				biz.Children = []types.BusinessChild{}
			}
			if businessIDs != nil {
				filteredChildren := make([]types.BusinessChild, 0, len(biz.Children))
				for _, child := range biz.Children {
					if containsTrimmedString(*businessIDs, child.ID) {
						filteredChildren = append(filteredChildren, child)
					}
				}
				biz.Children = filteredChildren
			}
			for i := range biz.Children {
				biz.Children[i].WikiID = wikiIDs[biz.Children[i].ID]
			}
			biz.HasChildren = len(biz.Children) > 0
			if includeInactiveChildren || !biz.HasChildren {
				biz.Repositories = parentRepositories[biz.ID]
			}
			list = append(list, biz)
		}
	}

	// 返回全部模式（仅默认模式）：响应中 page/pageSize 对齐实际数据
	if returnAll && !isTreeByParent {
		page = 1
		pageSize = len(list)
	}
	if err := l.attachBusinessModules(list); err != nil {
		return nil, err
	}

	return &types.LifecycleBusinessesResponse{
		List:     list,
		Total:    total,
		Page:     page,
		PageSize: pageSize,
	}, nil
}

// ListBusinessesTree 返回 Space -> 一级业务线 -> 二级业务线 的层级树。
func (l *LifecycleAPILogic) ListBusinessesTree(q *types.LifecycleBusinessesTreeQuery) (*types.LifecycleBusinessesTreeResponse, error) {
	if l.svcCtx == nil || l.svcCtx.SpaceRepo == nil || l.svcCtx.BusinessRepo == nil || l.svcCtx.BusinessModuleRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if q == nil {
		q = &types.LifecycleBusinessesTreeQuery{}
	}
	entrySpaceID := strings.TrimSpace(q.SpaceID)
	if entrySpaceID == "" {
		return nil, fmt.Errorf("space_id is required")
	}

	spaces, _, err := l.svcCtx.SpaceRepo.List(l.ctx, repo.SpaceListFilter{
		Status: "ACTIVE",
		Offset: 0,
		Limit:  10000,
	})
	if err != nil {
		return nil, mapSpaceRepoLogicError(err)
	}
	spaces = filterSpacesByAuthorizedScope(l.ctx, spaces)

	entryIsDefaultSpace := false
	visibleSpaces := make([]repo.SpaceRecord, 0, len(spaces))
	// 先判断入口 space_id 是否为试用空间（is_default=true）。
	for _, space := range spaces {
		if space.ID == entrySpaceID && space.IsDefault {
			entryIsDefaultSpace = true
		}
	}
	// 业务规则：
	// - 从非试用空间进入：隐藏所有试用空间
	// - 从试用空间进入：保留所有空间
	for _, space := range spaces {
		if !entryIsDefaultSpace && space.IsDefault {
			continue
		}
		visibleSpaces = append(visibleSpaces, space)
	}
	// 将当前空间固定置顶，其余空间保持原有顺序。
	for i := range visibleSpaces {
		if visibleSpaces[i].ID != entrySpaceID {
			continue
		}
		if i > 0 {
			current := visibleSpaces[i]
			copy(visibleSpaces[1:i+1], visibleSpaces[0:i])
			visibleSpaces[0] = current
		}
		break
	}
	if len(visibleSpaces) == 0 {
		return &types.LifecycleBusinessesTreeResponse{
			List: []types.LifecycleSpaceBusinessTree{},
		}, nil
	}

	// 1) 先收集可见空间，后续所有业务线查询都基于这个范围做批量过滤。
	spaceIDs := make([]string, 0, len(visibleSpaces))
	for _, space := range visibleSpaces {
		spaceIDs = append(spaceIDs, space.ID)
	}

	// 2) 批量查一级业务线（parent_id IS NULL）。
	emptyParent := ""
	parentRows, _, err := l.svcCtx.BusinessRepo.List(l.ctx, repo.BusinessListFilter{
		SpaceIDs: spaceIDs,
		ParentID: &emptyParent,
		Offset:   0,
		Limit:    10000,
	})
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}

	parentIDs := make([]string, 0, len(parentRows))
	for _, row := range parentRows {
		parentIDs = append(parentIDs, row.ID)
	}
	// 3) 基于一级 ID 一次性查出所有二级业务线，避免按父级循环查询。
	childRows, err := l.svcCtx.BusinessRepo.ListChildrenByParentIDs(l.ctx, parentIDs, "")
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}

	// 4) 批量解析用户展示名，避免 CreatedBy/UpdatedBy 的逐条 N+1 查询。
	displayNames := l.resolveLifecycleUserDisplayNamesForBusinesses(parentRows, childRows)
	childrenByParent := make(map[string][]types.BusinessChild, len(parentIDs))
	for _, childRow := range childRows {
		child := l.businessChildFromRecordWithDisplayNames(childRow, displayNames)
		childrenByParent[childRow.ParentID] = append(childrenByParent[childRow.ParentID], child)
	}

	parentsBySpace := make(map[string][]types.LifecycleBusiness, len(visibleSpaces))
	for _, parentRow := range parentRows {
		biz := l.lifecycleBusinessFromRecordWithDisplayNames(parentRow, displayNames)
		// 5) 组装树结构：一级节点挂载其二级 children，并回填 hasChildren。
		biz.Children = childrenByParent[parentRow.ID]
		if biz.Children == nil {
			biz.Children = []types.BusinessChild{}
		}
		biz.HasChildren = len(biz.Children) > 0
		parentsBySpace[parentRow.SpaceID] = append(parentsBySpace[parentRow.SpaceID], biz)
	}

	result := make([]types.LifecycleSpaceBusinessTree, 0, len(visibleSpaces))
	for _, space := range visibleSpaces {
		businesses := parentsBySpace[space.ID]
		if len(businesses) == 0 {
			// 无一级业务线的空间不返回，避免前端出现空壳空间节点。
			continue
		}
		result = append(result, types.LifecycleSpaceBusinessTree{
			ID:          space.ID,
			Name:        space.Name,
			Description: space.Description,
			Status:      space.Status,
			Businesses:  businesses,
		})
	}
	for i := range result {
		if err := l.attachBusinessModules(result[i].Businesses); err != nil {
			return nil, err
		}
	}
	return &types.LifecycleBusinessesTreeResponse{
		List: result,
	}, nil
}

// filterSpacesByAuthorizedScope 把组织树收进当前用户可查看空间。
// 系统管理员和未注入范围的调用保持原列表，试用空间显隐仍由后续规则处理。
func filterSpacesByAuthorizedScope(ctx context.Context, spaces []repo.SpaceRecord) []repo.SpaceRecord {
	if IsSystemAdminFromCtx(ctx) {
		return spaces
	}
	scope, hasScope := ctxkey.GetListScope(ctx)
	if !hasScope {
		return spaces
	}
	allowed := make(map[string]struct{}, len(scope.SpaceIDs))
	for _, spaceID := range scope.SpaceIDs {
		spaceID = strings.TrimSpace(spaceID)
		if spaceID != "" {
			allowed[spaceID] = struct{}{}
		}
	}
	filtered := make([]repo.SpaceRecord, 0, len(spaces))
	for _, space := range spaces {
		if _, ok := allowed[strings.TrimSpace(space.ID)]; ok {
			filtered = append(filtered, space)
		}
	}
	return filtered
}

func (l *LifecycleAPILogic) attachBusinessModules(businesses []types.LifecycleBusiness) error {
	ids := make([]string, 0, len(businesses)*2)
	seen := make(map[string]struct{}, len(businesses)*2)
	appendID := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, business := range businesses {
		appendID(business.ID)
		for _, child := range business.Children {
			appendID(child.ID)
		}
	}

	modulesByBusinessID := make(map[string][]types.BusinessModule, len(ids))
	for _, id := range ids {
		modulesByBusinessID[id] = []types.BusinessModule{}
	}
	if len(ids) == 0 {
		return nil
	}
	modules, err := l.svcCtx.BusinessModuleRepo.ListByBusinessIDs(l.ctx, ids)
	if err != nil {
		return err
	}
	for _, module := range modules {
		businessID := module.BusinessID.String()
		modulesByBusinessID[businessID] = append(modulesByBusinessID[businessID], moduleType(module))
	}
	for i := range businesses {
		businesses[i].Modules = modulesByBusinessID[businesses[i].ID]
		for j := range businesses[i].Children {
			businesses[i].Children[j].Modules = modulesByBusinessID[businesses[i].Children[j].ID]
		}
	}
	return nil
}

func (l *LifecycleAPILogic) resolveLifecycleUserDisplayNamesForBusinesses(parents, children []repo.BusinessRecord) map[string]string {
	ids := make([]string, 0, len(parents)*2+len(children))
	seen := make(map[string]struct{}, len(parents)*2+len(children))
	appendID := func(id string) {
		id = strings.TrimSpace(id)
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	for _, row := range parents {
		appendID(row.CreatedBy)
		appendID(row.UpdatedBy)
	}
	for _, row := range children {
		appendID(row.CreatedBy)
	}
	if len(ids) == 0 || l == nil || l.svcCtx == nil || l.svcCtx.UsersModel == nil {
		return map[string]string{}
	}

	users, err := l.svcCtx.UsersModel.FindByIDs(l.ctx, ids)
	if err != nil {
		return map[string]string{}
	}
	out := make(map[string]string, len(users))
	for _, user := range users {
		if user == nil {
			continue
		}
		id := strings.TrimSpace(user.Id)
		if id == "" {
			continue
		}
		if username := strings.TrimSpace(user.Username); username != "" {
			out[id] = username
			continue
		}
		if userKey := strings.TrimSpace(user.UserKey); userKey != "" {
			out[id] = userKey
		}
	}
	return out
}

func lifecycleUserDisplayNameFromMap(userID string, displayNames map[string]string) string {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return ""
	}
	if name := strings.TrimSpace(displayNames[userID]); name != "" {
		return name
	}
	return userID
}

func (l *LifecycleAPILogic) lifecycleBusinessFromRecordWithDisplayNames(row repo.BusinessRecord, displayNames map[string]string) types.LifecycleBusiness {
	return types.LifecycleBusiness{
		ID:                    row.ID,
		SpaceID:               row.SpaceID,
		SpaceName:             row.SpaceName,
		ParentID:              row.ParentID,
		Name:                  row.Name,
		Description:           row.Description,
		Status:                row.Status,
		IterationMode:         row.IterationMode,
		CreatedBy:             row.CreatedBy,
		CreatedByName:         lifecycleUserDisplayNameFromMap(row.CreatedBy, displayNames),
		UpdatedBy:             row.UpdatedBy,
		UpdatedByName:         lifecycleUserDisplayNameFromMap(row.UpdatedBy, displayNames),
		CreatedAt:             row.CreatedAt.UTC().Unix(),
		UpdatedAt:             row.UpdatedAt.UTC().Unix(),
		Children:              []types.BusinessChild{},
		Modules:               []types.BusinessModule{},
		HasChildren:           false,
		CanManageRepositories: l.canManageBusinessRepositories(row),
	}
}

func (l *LifecycleAPILogic) businessChildFromRecordWithDisplayNames(row repo.BusinessRecord, displayNames map[string]string) types.BusinessChild {
	return types.BusinessChild{
		ID:                    row.ID,
		SpaceID:               row.SpaceID,
		SpaceName:             row.SpaceName,
		Name:                  row.Name,
		Description:           row.Description,
		Status:                row.Status,
		IterationMode:         row.IterationMode,
		CreatedBy:             row.CreatedBy,
		CreatedByName:         lifecycleUserDisplayNameFromMap(row.CreatedBy, displayNames),
		CreatedAt:             row.CreatedAt.UTC().Unix(),
		UpdatedAt:             row.UpdatedAt.UTC().Unix(),
		Modules:               []types.BusinessModule{},
		CanManageRepositories: l.canManageBusinessRepositories(row),
	}
}

func uniqueNonEmptyStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func containsTrimmedString(values []string, target string) bool {
	target = strings.TrimSpace(target)
	for _, value := range values {
		if strings.TrimSpace(value) == target {
			return true
		}
	}
	return false
}

// fetchChildrenByParents 一次性批量查询多个一级业务线的子级，按状态筛选并按父级 ID 分组返回。
func (l *LifecycleAPILogic) fetchChildrenByParents(parents []repo.BusinessRecord, status string) (map[string][]types.BusinessChild, map[string]string, error) {
	parentIDs := make([]string, 0, len(parents))
	for _, p := range parents {
		if p.ID != "" {
			parentIDs = append(parentIDs, p.ID)
		}
	}
	if len(parentIDs) == 0 {
		return nil, map[string]string{}, nil
	}
	rows, err := l.svcCtx.BusinessRepo.ListChildrenByParentIDs(l.ctx, parentIDs, status)
	if err != nil {
		return nil, nil, mapBusinessRepoLogicError(err)
	}
	displayNames := l.resolveLifecycleUserDisplayNamesForBusinesses(parents, rows)
	repositoriesByBusiness, err := l.businessRepositoriesByBusinessIDs(businessRecordIDs(rows))
	if err != nil {
		return nil, nil, err
	}
	out := make(map[string][]types.BusinessChild, len(parentIDs))
	for _, row := range rows {
		child := l.businessChildFromRecordWithDisplayNames(row, displayNames)
		child.Repositories = repositoriesByBusiness[child.ID]
		out[row.ParentID] = append(out[row.ParentID], child)
	}
	return out, displayNames, nil
}

func (l *LifecycleAPILogic) CreateBusiness(req *types.CreateLifecycleBusinessRequest) (*types.LifecycleBusiness, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(req.Name)
	spaceID := strings.TrimSpace(req.SpaceID)
	parentID := strings.TrimSpace(req.ParentID)

	// 创建一级业务线必须显式传 spaceId；创建二级时 spaceId 由父级继承（repo 层兜底）。
	if parentID == "" && spaceID == "" {
		return nil, fmt.Errorf("spaceId is required")
	}
	if name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if len(name) > 128 {
		return nil, fmt.Errorf("name length must be <= 128")
	}
	description := strings.TrimSpace(req.Description)
	status, err := normalizeBusinessStatus(req.Status, true)
	if err != nil {
		return nil, err
	}
	iterationMode, err := normalizeBusinessIterationMode(req.IterationMode)
	if err != nil {
		return nil, err
	}
	actor := strings.TrimSpace(l.resolveActorUserID(""))

	// 同名校验：
	//   - 创建一级（parentID 空）：在该空间内的所有"一级业务线"间不允许重名
	//   - 创建二级（parentID 非空）：在同一父级下的"二级业务线"间不允许重名
	if err := l.checkBusinessNameDuplicate(spaceID, parentID, name, ""); err != nil {
		return nil, err
	}

	row, err := l.svcCtx.BusinessRepo.Create(l.ctx, repo.CreateBusinessInput{
		SpaceID:       spaceID,
		ParentID:      parentID,
		Name:          name,
		Description:   description,
		Status:        status,
		IterationMode: iterationMode,
		CreatedBy:     actor,
		UpdatedBy:     actor,
	})
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}
	resp := l.lifecycleBusinessFromRecord(row)
	if nexusWikiID, nexusErr := l.ensureBusinessNexusWikiOnCreate(row.ID, row.Name); nexusErr != nil {
		return nil, fmt.Errorf("create nexus wiki: %w", nexusErr)
	} else {
		resp.WikiID = nexusWikiID
	}
	resp.Children = []types.BusinessChild{}
	resp.HasChildren = false
	publishBusinessWebhookEventAsync(l.ctx, l.svcCtx, resp, "business.created")
	return &resp, nil
}

// checkBusinessNameDuplicate 在指定层级范围内做同名校验。
//   - parentID 空：在 space 内的"一级业务线"间校验
//   - parentID 非空：在同一父级下的"二级业务线"间校验
//   - excludeID 用于编辑场景排除自身
func (l *LifecycleAPILogic) checkBusinessNameDuplicate(spaceID, parentID, name, excludeID string) error {
	parentFilter := &parentID
	if parentID == "" {
		empty := ""
		parentFilter = &empty
	}
	filter := repo.BusinessListFilter{
		SpaceID:  spaceID,
		ParentID: parentFilter,
		Offset:   0,
		Limit:    1000,
	}
	// 一级业务线场景下 spaceID 必填；二级场景下 spaceID 可空，repo 层会通过 parent 反查 space
	if parentID != "" && spaceID == "" {
		// 通过先查父级所在空间，再做范围校验
		parent, err := l.svcCtx.BusinessRepo.Get(l.ctx, parentID)
		if err != nil {
			return mapBusinessRepoLogicError(err)
		}
		filter.SpaceID = parent.SpaceID
	}
	existing, _, err := l.svcCtx.BusinessRepo.List(l.ctx, filter)
	if err != nil {
		return mapBusinessRepoLogicError(err)
	}
	for _, biz := range existing {
		if excludeID != "" && biz.ID == excludeID {
			continue
		}
		if strings.EqualFold(biz.Name, name) {
			return fmt.Errorf("business already exists")
		}
	}
	return nil
}

func (l *LifecycleAPILogic) GetBusiness(id string) (*types.LifecycleBusiness, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("business id is required")
	}

	row, err := l.svcCtx.BusinessRepo.Get(l.ctx, id)
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}
	resp := l.lifecycleBusinessFromRecord(row)
	resp.WikiID = l.businessNexusWikiIDs()[resp.ID]
	resp.Children = []types.BusinessChild{}
	resp.HasChildren = false

	// 仅当查询的是一级业务线（parent_id 为空）时，再查一次补 ACTIVE children。
	// 二级业务线不会再有子级，children 始终为 []。
	if row.ParentID == "" {
		childRows, err := l.svcCtx.BusinessRepo.ListChildrenByParentIDs(l.ctx, []string{id}, "ACTIVE")
		if err != nil {
			return nil, mapBusinessRepoLogicError(err)
		}
		repositoriesByBusiness, err := l.businessRepositoriesByBusinessIDs(businessRecordIDs(childRows))
		if err != nil {
			return nil, err
		}
		resp.Children = make([]types.BusinessChild, 0, len(childRows))
		wikiIDs := l.businessNexusWikiIDs()
		for _, c := range childRows {
			child := l.businessChildFromRecord(c)
			child.WikiID = wikiIDs[child.ID]
			child.Repositories = repositoriesByBusiness[child.ID]
			resp.Children = append(resp.Children, child)
		}
		resp.HasChildren = len(resp.Children) > 0
	}
	if !resp.HasChildren {
		repositoriesByBusiness, err := l.businessRepositoriesByBusinessIDs([]string{resp.ID})
		if err != nil {
			return nil, err
		}
		resp.Repositories = repositoriesByBusiness[resp.ID]
	}
	return &resp, nil
}

func (l *LifecycleAPILogic) PatchBusiness(id string, req *types.PatchLifecycleBusinessRequest) (*types.LifecycleBusinessPatchResult, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("business id is required")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return nil, err
	}

	current, err := l.svcCtx.BusinessRepo.Get(l.ctx, id)
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}

	spaceID := current.SpaceID
	if req.SpaceID != nil {
		// 二级业务线的 spaceId 由父级决定，不可独立修改
		if current.ParentID != "" && strings.TrimSpace(*req.SpaceID) != current.SpaceID {
			return nil, fmt.Errorf("spaceId of sub-business cannot be changed")
		}
		spaceID = strings.TrimSpace(*req.SpaceID)
		if spaceID == "" {
			return nil, fmt.Errorf("spaceId is required")
		}
	}
	name := current.Name
	if req.Name != nil {
		name = strings.TrimSpace(*req.Name)
		if name == "" {
			return nil, fmt.Errorf("name is required")
		}
		if len(name) > 128 {
			return nil, fmt.Errorf("name length must be <= 128")
		}
		// 同名校验：若 name 变了，按当前层级（current.ParentID）做范围校验
		if !strings.EqualFold(name, current.Name) {
			if err := l.checkBusinessNameDuplicate(current.SpaceID, current.ParentID, name, current.ID); err != nil {
				return nil, err
			}
		}
	}
	description := current.Description
	if req.Description != nil {
		description = strings.TrimSpace(*req.Description)
	}
	status := current.Status
	if req.Status != nil {
		status, err = normalizeBusinessStatus(*req.Status, false)
		if err != nil {
			return nil, err
		}
	}
	iterationMode := current.IterationMode
	if req.IterationMode != nil {
		iterationMode, err = normalizeBusinessIterationMode(*req.IterationMode)
		if err != nil {
			return nil, err
		}
	}
	actor := strings.TrimSpace(l.resolveActorUserID(""))

	updated, err := l.svcCtx.BusinessRepo.Update(l.ctx, repo.UpdateBusinessInput{
		ID:            id,
		SpaceID:       spaceID,
		Name:          name,
		Description:   description,
		Status:        status,
		IterationMode: iterationMode,
		UpdatedBy:     actor,
	})
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}
	businessForWebhook := l.lifecycleBusinessFromRecord(updated)
	// Wiki ownership is projected by Nexus from every Business lifecycle
	// event. Keep edits equivalent to create/ensure so a normal edit can also
	// repair or advance the Domain -> Wiki projection.
	wikiIDs := l.businessNexusWikiIDs()
	businessForWebhook.WikiID = wikiIDs[updated.ID]
	publishBusinessWebhookEventAsync(l.ctx, l.svcCtx, businessForWebhook, "business.updated")

	return &types.LifecycleBusinessPatchResult{
		ID:            updated.ID,
		SpaceID:       updated.SpaceID,
		Name:          updated.Name,
		Description:   updated.Description,
		Status:        updated.Status,
		IterationMode: updated.IterationMode,
		WikiID:        wikiIDs[updated.ID],
		UpdatedBy:     updated.UpdatedBy,
		UpdatedByName: l.resolveLifecycleUserDisplayName(updated.UpdatedBy),
		UpdatedAt:     updated.UpdatedAt.UTC().Unix(),
	}, nil
}

func (l *LifecycleAPILogic) DeleteBusiness(id string) (map[string]any, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, fmt.Errorf("business id is required")
	}
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return nil, err
	}
	current, err := l.svcCtx.BusinessRepo.Get(l.ctx, id)
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}
	if err := l.svcCtx.BusinessRepo.Delete(l.ctx, id, strings.TrimSpace(l.resolveActorUserID(""))); err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}
	businessForWebhook := l.lifecycleBusinessFromRecord(current)
	businessForWebhook.Status = "deleted"
	businessForWebhook.UpdatedAt = time.Now().UTC().Unix()
	publishBusinessWebhookEventAsync(l.ctx, l.svcCtx, businessForWebhook, "business.deleted")
	return map[string]any{
		"id":      id,
		"message": "deleted successfully",
	}, nil
}

func (l *LifecycleAPILogic) GetBusinessDeleteConflictCounts(id string) (repo.BusinessDeleteConflictCounts, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return repo.BusinessDeleteConflictCounts{}, fmt.Errorf("database not configured")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return repo.BusinessDeleteConflictCounts{}, fmt.Errorf("business id is required")
	}
	if err := requireBusinessStructureMaintainer(l.ctx); err != nil {
		return repo.BusinessDeleteConflictCounts{}, err
	}
	if _, err := l.svcCtx.BusinessRepo.Get(l.ctx, id); err != nil {
		return repo.BusinessDeleteConflictCounts{}, mapBusinessRepoLogicError(err)
	}
	checker, ok := l.svcCtx.BusinessRepo.(repo.BusinessDeleteConflictChecker)
	if !ok {
		return repo.BusinessDeleteConflictCounts{}, fmt.Errorf("business delete check is not configured")
	}
	return checker.GetDeleteConflictCounts(l.ctx, id)
}

func normalizeBusinessStatus(raw string, allowDefault bool) (string, error) {
	status := strings.ToUpper(strings.TrimSpace(raw))
	if status == "" {
		if allowDefault {
			return spaceStatusActive, nil
		}
		return "", nil
	}
	if status != spaceStatusActive && status != spaceStatusInactive {
		return "", fmt.Errorf("status must be ACTIVE or INACTIVE")
	}
	return status, nil
}

// normalizeBusinessIterationMode 校验业务线迭代节奏；未传默认 none。
func normalizeBusinessIterationMode(raw string) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(raw))
	if mode == "" {
		return "none", nil
	}
	switch mode {
	case "week", "biweek", "none":
		return mode, nil
	default:
		return "", fmt.Errorf("iterationMode 无效，可选 week / biweek / none")
	}
}

func (l *LifecycleAPILogic) lifecycleBusinessFromRecord(row repo.BusinessRecord) types.LifecycleBusiness {
	return types.LifecycleBusiness{
		ID:                    row.ID,
		SpaceID:               row.SpaceID,
		SpaceName:             row.SpaceName,
		ParentID:              row.ParentID,
		Name:                  row.Name,
		Description:           row.Description,
		Status:                row.Status,
		IterationMode:         row.IterationMode,
		CreatedBy:             row.CreatedBy,
		CreatedByName:         l.resolveLifecycleUserDisplayName(row.CreatedBy),
		UpdatedBy:             row.UpdatedBy,
		UpdatedByName:         l.resolveLifecycleUserDisplayName(row.UpdatedBy),
		CreatedAt:             row.CreatedAt.UTC().Unix(),
		UpdatedAt:             row.UpdatedAt.UTC().Unix(),
		Children:              []types.BusinessChild{},
		HasChildren:           false,
		Repositories:          []types.BusinessRepository{},
		CanManageRepositories: l.canManageBusinessRepositories(row),
	}
}

// ValidateBusinessSelectable 校验给定 businessID 是否可作为项目/需求的归属业务线。
//
// 规则：一、二级业务线均可被选中，无层级互斥限制。
// 空值由各业务侧自行判断是否必填，本函数不拦截。
// 返回 nil 表示通过；返回错误时上层应作为 400 处理。
func (l *LifecycleAPILogic) ValidateBusinessSelectable(businessID string) error {
	id := strings.TrimSpace(businessID)
	if id == "" {
		return nil
	}
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil {
		return nil
	}
	// 仅校验 ID 是否存在且有效，不再限制一级/二级互斥
	_, err := l.svcCtx.BusinessRepo.Get(l.ctx, id)
	if err != nil {
		return mapBusinessRepoLogicError(err)
	}
	return nil
}

func (l *LifecycleAPILogic) businessChildFromRecord(row repo.BusinessRecord) types.BusinessChild {
	return types.BusinessChild{
		ID:                    row.ID,
		SpaceID:               row.SpaceID,
		SpaceName:             row.SpaceName,
		Name:                  row.Name,
		Description:           row.Description,
		Status:                row.Status,
		IterationMode:         row.IterationMode,
		CreatedBy:             row.CreatedBy,
		CreatedByName:         l.resolveLifecycleUserDisplayName(row.CreatedBy),
		CreatedAt:             row.CreatedAt.UTC().Unix(),
		UpdatedAt:             row.UpdatedAt.UTC().Unix(),
		Repositories:          []types.BusinessRepository{},
		CanManageRepositories: l.canManageBusinessRepositories(row),
	}
}

func (l *LifecycleAPILogic) canManageBusinessRepositories(row repo.BusinessRecord) bool {
	if l == nil {
		return false
	}
	if IsSystemAdminFromCtx(l.ctx) || IsManagedSpaceFromCtx(l.ctx, row.SpaceID) {
		return true
	}
	if !IsOwnerFromCtx(l.ctx) {
		return false
	}
	scope, hasScope := l.ownerRepositoryScope()
	if !hasScope {
		return false
	}
	for _, businessID := range scope.BusinessIDs {
		if strings.TrimSpace(businessID) == strings.TrimSpace(row.ID) {
			return true
		}
	}
	return false
}

func (l *LifecycleAPILogic) ownerRepositoryScope() (ctxkey.ListScope, bool) {
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	if !IsOwnerFromCtx(l.ctx) || IsSystemAdminFromCtx(l.ctx) {
		return scope, hasScope
	}
	permissionData, ok := l.ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return ctxkey.ListScope{}, false
	}
	ownerBusinessIDs, ok := permissionData["owner_authorized_business_ids"].([]string)
	if !ok {
		return ctxkey.ListScope{}, false
	}
	scope.BusinessIDs = ownerBusinessIDs
	return scope, true
}

func (l *LifecycleAPILogic) ownerHasRepositoryOnlyAccess() bool {
	return IsOwnerFromCtx(l.ctx) && !IsSystemAdminFromCtx(l.ctx) && !IsSpaceAdminFromCtx(l.ctx)
}

func businessRecordIDs(rows []repo.BusinessRecord) []string {
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.ID != "" {
			ids = append(ids, row.ID)
		}
	}
	return ids
}

func (l *LifecycleAPILogic) businessRepositoriesByBusinessIDs(businessIDs []string) (map[string][]types.BusinessRepository, error) {
	result := make(map[string][]types.BusinessRepository, len(businessIDs))
	for _, id := range businessIDs {
		result[id] = []types.BusinessRepository{}
	}
	if len(businessIDs) == 0 || l.svcCtx == nil || l.svcCtx.BusinessRepositoryBindingRepo == nil {
		return result, nil
	}
	rows, err := l.svcCtx.BusinessRepositoryBindingRepo.ListByBusinessIDs(l.ctx, businessIDs)
	if err != nil {
		return nil, mapBusinessRepositoryBindingLogicError(err)
	}
	for _, row := range rows {
		result[row.BusinessID] = append(result[row.BusinessID], businessRepositoryFromRecord(row))
	}
	return result, nil
}

func businessRepositoryFromRecord(row repo.BusinessRepositoryRecord) types.BusinessRepository {
	devTags := row.DevTags
	if normalized, err := normalizeBusinessRepositoryTags(row.DevTags); err == nil {
		devTags = normalized
	}
	return types.BusinessRepository{
		ID: row.ID, RepoName: row.RepoName, RepoURL: row.RepoURL, DevTags: devTags,
		CreatedBy: row.CreatedBy, CreatedAt: row.CreatedAt.UTC().Unix(), UpdatedAt: row.UpdatedAt.UTC().Unix(),
	}
}

func (l *LifecycleAPILogic) AddBusinessRepositories(businessID string, req *types.AddBusinessRepositoriesRequest) (*types.BusinessRepositoriesResponse, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil || l.svcCtx.BusinessRepositoryBindingRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	businessID = strings.TrimSpace(businessID)
	if businessID == "" {
		return nil, fmt.Errorf("business id is required")
	}
	if req == nil {
		return nil, fmt.Errorf("request body is required")
	}
	business, err := l.svcCtx.BusinessRepo.Get(l.ctx, businessID)
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}
	if !l.canManageBusinessRepositories(business) {
		return nil, ErrPermBusinessRepository
	}
	if strings.TrimSpace(business.ParentID) == "" {
		// 已停用的子级不影响一级业务线关联仓库，仅启用中的子级阻止一级业务线绑定。
		children, listErr := l.svcCtx.BusinessRepo.ListChildrenByParentIDs(l.ctx, []string{business.ID}, "ACTIVE")
		if listErr != nil {
			return nil, mapBusinessRepoLogicError(listErr)
		}
		if len(children) > 0 {
			return nil, fmt.Errorf("repositories can only be linked to a parent business without children")
		}
	}
	tags, err := normalizeBusinessRepositoryTags(req.DevTags)
	if err != nil {
		return nil, err
	}
	if err := l.validateBusinessRepositoryRoleTags(tags); err != nil {
		return nil, err
	}
	existing, err := l.svcCtx.BusinessRepositoryBindingRepo.ListByBusinessIDs(l.ctx, []string{businessID})
	if err != nil {
		return nil, mapBusinessRepositoryBindingLogicError(err)
	}
	existingURLs := make(map[string]struct{}, len(existing))
	for _, item := range existing {
		existingURLs[item.RepoURL] = struct{}{}
	}
	seen := make(map[string]struct{}, len(req.RepoURLs))
	inputs := make([]repo.CreateBusinessRepositoryInput, 0, len(req.RepoURLs))
	invalidCount := 0
	duplicateCount := 0
	hasNonEmptyURL := false
	for _, raw := range req.RepoURLs {
		if strings.TrimSpace(raw) != "" {
			hasNonEmptyURL = true
		}
		repoURL, repoName, valid := normalizeBusinessRepositoryURL(raw)
		if !valid {
			invalidCount++
			continue
		}
		if _, ok := existingURLs[repoURL]; ok {
			duplicateCount++
			continue
		}
		if _, ok := seen[repoURL]; ok {
			duplicateCount++
			continue
		}
		seen[repoURL] = struct{}{}
		inputs = append(inputs, repo.CreateBusinessRepositoryInput{
			BusinessID: businessID, RepoName: repoName, RepoURL: repoURL, DevTags: tags,
			CreatedBy: strings.TrimSpace(l.resolveActorUserID("")),
		})
	}
	if len(req.RepoURLs) == 0 || !hasNonEmptyURL {
		return nil, fmt.Errorf("at least one repository URL is required")
	}
	addedCount, err := l.svcCtx.BusinessRepositoryBindingRepo.CreateMany(l.ctx, inputs)
	if err != nil {
		return nil, mapBusinessRepositoryBindingLogicError(err)
	}
	if addedCount < len(inputs) {
		duplicateCount += len(inputs) - addedCount
	}
	return l.businessRepositoriesResponse(businessID, addedCount, duplicateCount, invalidCount)
}

func (l *LifecycleAPILogic) DeleteBusinessRepository(businessID, repositoryID string) (*types.BusinessRepositoriesResponse, error) {
	if l.svcCtx == nil || l.svcCtx.BusinessRepo == nil || l.svcCtx.BusinessRepositoryBindingRepo == nil {
		return nil, fmt.Errorf("database not configured")
	}
	businessID = strings.TrimSpace(businessID)
	repositoryID = strings.TrimSpace(repositoryID)
	if businessID == "" || repositoryID == "" {
		return nil, fmt.Errorf("business id and repository id are required")
	}
	business, err := l.svcCtx.BusinessRepo.Get(l.ctx, businessID)
	if err != nil {
		return nil, mapBusinessRepoLogicError(err)
	}
	if !l.canManageBusinessRepositories(business) {
		return nil, ErrPermBusinessRepository
	}
	if err := l.svcCtx.BusinessRepositoryBindingRepo.SoftDelete(l.ctx, businessID, repositoryID); err != nil {
		return nil, mapBusinessRepositoryBindingLogicError(err)
	}
	return l.businessRepositoriesResponse(businessID, 0, 0, 0)
}

func (l *LifecycleAPILogic) businessRepositoriesResponse(businessID string, added, duplicate, invalid int) (*types.BusinessRepositoriesResponse, error) {
	rows, err := l.svcCtx.BusinessRepositoryBindingRepo.ListByBusinessIDs(l.ctx, []string{businessID})
	if err != nil {
		return nil, mapBusinessRepositoryBindingLogicError(err)
	}
	repositories := make([]types.BusinessRepository, 0, len(rows))
	for _, row := range rows {
		repositories = append(repositories, businessRepositoryFromRecord(row))
	}
	return &types.BusinessRepositoriesResponse{
		Repositories: repositories, AddedCount: added, DuplicateCount: duplicate, InvalidCount: invalid,
	}, nil
}

func normalizeBusinessRepositoryTags(values []string) ([]string, error) {
	roleTagsByCategory := map[string][]string{
		"frontend": {"FE"},
		"backend":  {"WBE", "BE", "RD"},
		"app":      {"APP", "ANDROID", "IOS", "FLUTTER"},
	}
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values)*2)
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if expanded, ok := roleTagsByCategory[strings.ToLower(trimmed)]; ok {
			for _, roleTag := range expanded {
				if _, exists := seen[roleTag]; exists {
					continue
				}
				seen[roleTag] = struct{}{}
				result = append(result, roleTag)
			}
			continue
		}
		roleTag := strings.ToUpper(trimmed)
		if !businessRepositoryRoleTagPattern.MatchString(roleTag) {
			return nil, fmt.Errorf("devTags contains an invalid role key")
		}
		if _, ok := seen[roleTag]; ok {
			continue
		}
		seen[roleTag] = struct{}{}
		result = append(result, roleTag)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("devTags is required")
	}
	return result, nil
}

var businessRepositoryRoleTagPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_-]{0,63}$`)

func (l *LifecycleAPILogic) validateBusinessRepositoryRoleTags(tags []string) error {
	if l == nil || l.svcCtx == nil || l.svcCtx.RolesModel == nil {
		return nil
	}
	for _, tag := range tags {
		role, err := l.svcCtx.RolesModel.FindOneByRoleKey(l.ctx, tag)
		if errors.Is(err, model.ErrNotFound) {
			return fmt.Errorf("devTags contains an unknown role: %s", tag)
		}
		if err != nil {
			return err
		}
		if role == nil || !strings.EqualFold(strings.TrimSpace(role.Status), "ACTIVE") {
			return fmt.Errorf("devTags contains an inactive role: %s", tag)
		}
	}
	return nil
}

func normalizeBusinessRepositoryURL(raw string) (string, string, bool) {
	cleaned := strings.TrimSpace(raw)
	parsed, err := url.Parse(cleaned)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", "", false
	}
	parsed.Fragment = ""
	parsed.RawQuery = ""
	parsed.Path = strings.TrimSuffix(parsed.Path, "/")
	name := strings.TrimSuffix(path.Base(parsed.Path), ".git")
	if name == "" || name == "." || name == "/" {
		return "", "", false
	}
	return parsed.String(), name, true
}

func mapBusinessRepositoryBindingLogicError(err error) error {
	switch {
	case errors.Is(err, repo.ErrBusinessRepositoryBindingNotFound):
		return fmt.Errorf("business repository not found")
	case errors.Is(err, repo.ErrBusinessRepositoryBindingNotConfigured):
		return fmt.Errorf("database not configured")
	default:
		return err
	}
}

func mapBusinessRepoLogicError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, repo.ErrBusinessNotFound):
		return fmt.Errorf("business not found")
	case errors.Is(err, repo.ErrBusinessAlreadyExists):
		return fmt.Errorf("business already exists")
	case errors.Is(err, repo.ErrParentBusinessNotFound):
		return fmt.Errorf("parent business not found")
	case errors.Is(err, repo.ErrNestedSubBusinessNotAllowed):
		return fmt.Errorf("nested sub-business not allowed")
	case errors.Is(err, repo.ErrBusinessHasActiveChildren):
		return fmt.Errorf("business has active children")
	case errors.Is(err, repo.ErrBusinessInUse):
		return fmt.Errorf("business is in use")
	case errors.Is(err, repo.ErrBusinessRepositoryNotConfigured):
		return fmt.Errorf("database not configured")
	case errors.Is(err, repo.ErrSpaceNotFound):
		return fmt.Errorf("space not found")
	default:
		return err
	}
}

package logic

import (
	"fmt"
	"sort"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
)

func normalizeAgentReferenceListText(value *string, field string) (string, error) {
	return normalizeOptionalAgentRequirementListText(value, 200, field)
}

func normalizeAgentReferenceListID(value *string, field string) (string, error) {
	return normalizeOptionalAgentRequirementListText(value, 128, field)
}

func normalizeAgentReferenceStatus(value *string, field string) (string, error) {
	if value == nil {
		return "", nil
	}
	status := strings.ToUpper(strings.TrimSpace(*value))
	if status != "ACTIVE" && status != "INACTIVE" {
		return "", fmt.Errorf("%w: %s must be ACTIVE or INACTIVE", ErrAgentValidation, field)
	}
	return status, nil
}

// ListTemplates exposes the same globally shared published templates accepted
// by requirement.create, optionally scoped to a visible space and projected to
// stable basic fields.
// errSpaceOutOfScope 是 P0 的统一出口：**收到一个查不到/无权的 space_id，绝不静默当作"没有数据"**。
//
// 2026-08-30 真机实测：模型把 space_id 第 4 位 c 写成了 f（6c6c376f… → 6c6f376f…）。
// codrive.business.list 对这个不存在的空间返回 total:0，模型据此认定
// 「该空间没有配置任何业务线和项目」，然后一路推导出「需要管理员执行占位项目初始化脚本」——
// 排查方向被带到一个根本不存在的空间上，整轮 E2E 白跑。
//
// 空结果和「你给的 ID 不对」是两件完全不同的事，混在一起会让调用方（模型或人）
// 在错误的方向上越走越远。36 位 UUID 错一位肉眼几乎看不出来，必须由系统点名。
//
// 错误里列出当前可用的空间 ID，让模型能自行纠正——今晚实测这条设计有效，
// 模型据此自纠了 3 次（单条 2 次、批量 1 次），全程无需人工干预。
func errSpaceOutOfScope(spaceID string, authorized []string) error {
	return fmt.Errorf("space_id=%s 不在当前用户可访问的空间范围内。"+
		"最常见的原因是这个 ID 抄错了一位——请从会话上下文信封的 space.id 重新取值。"+
		"当前可用的空间 ID：%s", spaceID, strings.Join(authorized, ", "))
}

func (l *AgentMCPLogic) ListTemplates(req *types.AgentTemplateListRequest) (*types.AgentTemplateListResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.RequirementTemplateRepo == nil {
		return nil, fmt.Errorf("requirement template repository is not configured")
	}
	if req == nil {
		req = &types.AgentTemplateListRequest{}
	}
	keyword, err := normalizeAgentReferenceListText(req.Keyword, "keyword")
	if err != nil {
		return nil, err
	}
	templateID, err := normalizeAgentReferenceListID(req.TemplateID, "template_id")
	if err != nil {
		return nil, err
	}
	spaceID, err := normalizeAgentReferenceListID(req.SpaceID, "space_id")
	if err != nil {
		return nil, err
	}
	// P1a：模型没传 space_id 时用管道注入的当前空间收窄。这三个 list 是上次「一并补齐」
	// 漏掉的（2026-08-30 复盘 sysprompt 时发现——提示词里还写着"必须带上 space.id"，
	// 一查才知道这条工具确实没接管道，那句话当时是对的）。
	//
	// 注意 ListSpaces **故意不接**：它是"我能访问哪些空间"的发现入口，
	// 收窄到当前空间会把第三方 MCP 客户端（无 page context）选空间的路堵死。
	if spaceID == "" {
		if piped := pipedSpaceIDForRead(l.ctx); piped != "" {
			spaceID = piped
		}
	}
	if spaceID != "" {
		if l.svcCtx.SpaceRepo == nil {
			return nil, fmt.Errorf("space repository is not configured")
		}
		scope, hasScope := ctxkey.GetListScope(l.ctx)
		if hasScope && !containsAgentID(scope.SpaceIDs, spaceID) {
			return nil, errSpaceOutOfScope(spaceID, scope.SpaceIDs)
		}
		spaces, _, err := l.svcCtx.SpaceRepo.List(l.ctx, repo.SpaceListFilter{SpaceIDs: []string{spaceID}})
		if err != nil {
			return nil, err
		}
		if len(spaces) == 0 {
			return &types.AgentTemplateListResponse{Templates: []types.AgentTemplateListItem{}}, nil
		}
	}
	selectable := true
	rows, err := l.svcCtx.RequirementTemplateRepo.List(l.ctx, "PUBLISHED", &selectable)
	if err != nil {
		return nil, err
	}
	keyword = strings.ToLower(keyword)
	items := make([]types.AgentTemplateListItem, 0, len(rows))
	for _, row := range rows {
		if templateID != "" && row.ID != templateID {
			continue
		}
		if keyword != "" && !strings.Contains(strings.ToLower(row.Name), keyword) &&
			!strings.Contains(strings.ToLower(row.TemplateKey), keyword) {
			continue
		}
		items = append(items, types.AgentTemplateListItem{
			ID: row.ID, TemplateKey: row.TemplateKey, Name: row.Name,
			Version: row.Version, IsDefault: row.IsDefault,
		})
	}
	return &types.AgentTemplateListResponse{Total: len(items), Templates: items}, nil
}

// ListSpaces uses the same list scope and space repository as GET /api/spaces.
func (l *AgentMCPLogic) ListSpaces(req *types.AgentSpaceListRequest) (*types.AgentSpaceListResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.SpaceRepo == nil {
		return nil, fmt.Errorf("space repository is not configured")
	}
	if req == nil {
		req = &types.AgentSpaceListRequest{}
	}
	keyword, err := normalizeAgentReferenceListText(req.Keyword, "keyword")
	if err != nil {
		return nil, err
	}
	spaceID, err := normalizeAgentReferenceListID(req.SpaceID, "space_id")
	if err != nil {
		return nil, err
	}
	status, err := normalizeAgentReferenceStatus(req.Status, "status")
	if err != nil {
		return nil, err
	}
	scope, hasScope := ctxkey.GetListScope(l.ctx)
	spaceIDs := []string(nil)
	if hasScope {
		spaceIDs = scope.SpaceIDs
	}
	if spaceID != "" {
		if hasScope && !containsAgentID(scope.SpaceIDs, spaceID) {
			return nil, errSpaceOutOfScope(spaceID, scope.SpaceIDs)
		}
		spaceIDs = []string{spaceID}
	}
	rows, _, err := l.svcCtx.SpaceRepo.List(l.ctx, repo.SpaceListFilter{Status: status, SpaceIDs: spaceIDs})
	if err != nil {
		return nil, err
	}
	keyword = strings.ToLower(keyword)
	items := make([]types.AgentSpaceListItem, 0, len(rows))
	for _, row := range rows {
		if keyword != "" && !strings.Contains(strings.ToLower(row.Name), keyword) {
			continue
		}
		items = append(items, types.AgentSpaceListItem{ID: row.ID, Name: row.Name, Status: row.Status})
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)
		if left == right {
			return items[i].ID < items[j].ID
		}
		return left < right
	})
	return &types.AgentSpaceListResponse{Total: len(items), Spaces: items}, nil
}

// ListBusinesses lists creation choices within visible spaces, matching the
// ordinary business list/tree rather than document-level business read scope.
// agentBusinessListMaxItems 单次返回的业务线条数上限（F2）。
// 建单场景带上 space_id 后通常只有个位数到十几条，这个上限只用来兜住"忘了传 space_id"
// 的全量拉取，避免一次注入几万 token。
const agentBusinessListMaxItems = 50

func (l *AgentMCPLogic) ListBusinesses(req *types.AgentBusinessListRequest) (*types.AgentBusinessListResponse, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.SpaceRepo == nil || l.svcCtx.BusinessRepo == nil {
		return nil, fmt.Errorf("space or business repository is not configured")
	}
	if req == nil {
		req = &types.AgentBusinessListRequest{}
	}
	keyword, err := normalizeAgentReferenceListText(req.Keyword, "keyword")
	if err != nil {
		return nil, err
	}
	businessID, err := normalizeAgentReferenceListID(req.BusinessID, "business_id")
	if err != nil {
		return nil, err
	}
	spaceID, err := normalizeAgentReferenceListID(req.SpaceID, "space_id")
	if err != nil {
		return nil, err
	}
	// P1a：模型没传 space_id 时用管道注入的当前空间收窄。这三个 list 是上次「一并补齐」
	// 漏掉的（2026-08-30 复盘 sysprompt 时发现——提示词里还写着"必须带上 space.id"，
	// 一查才知道这条工具确实没接管道，那句话当时是对的）。
	//
	// 注意 ListSpaces **故意不接**：它是"我能访问哪些空间"的发现入口，
	// 收窄到当前空间会把第三方 MCP 客户端（无 page context）选空间的路堵死。
	if spaceID == "" {
		if piped := pipedSpaceIDForRead(l.ctx); piped != "" {
			spaceID = piped
		}
	}
	parentBusinessID, err := normalizeAgentReferenceListID(req.ParentBusinessID, "parent_business_id")
	if err != nil {
		return nil, err
	}
	status, err := normalizeAgentReferenceStatus(req.Status, "status")
	if err != nil {
		return nil, err
	}

	scope, hasScope := ctxkey.GetListScope(l.ctx)
	if hasScope && len(scope.SpaceIDs) == 0 {
		return &types.AgentBusinessListResponse{Businesses: []types.AgentBusinessListItem{}}, nil
	}
	spaceFilter := repo.SpaceListFilter{}
	if hasScope && len(scope.SpaceIDs) > 0 {
		spaceFilter.SpaceIDs = scope.SpaceIDs
	}
	if spaceID != "" {
		if hasScope && len(scope.SpaceIDs) > 0 && !containsAgentID(scope.SpaceIDs, spaceID) {
			return nil, errSpaceOutOfScope(spaceID, scope.SpaceIDs)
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
	// 与页面建单目录一致：可访问空间内的业务线均可供选择。
	// BusinessIDs 是单据读取范围，不能用于过滤建单候选目录。
	filter := repo.BusinessListFilter{SpaceIDs: spaceIDs, Status: status, Keyword: keyword}
	if parentBusinessID != "" {
		filter.ParentID = &parentBusinessID
	}
	rows, _, err := l.svcCtx.BusinessRepo.List(l.ctx, filter)
	if err != nil {
		return nil, err
	}
	items := make([]types.AgentBusinessListItem, 0, len(rows))
	for _, row := range rows {
		if businessID != "" && row.ID != businessID {
			continue
		}
		item := types.AgentBusinessListItem{
			ID: row.ID, Name: row.Name, Status: row.Status,
			Space: types.AgentObjectRef{ID: row.SpaceID, Name: row.SpaceName},
		}
		if row.ParentID != "" {
			parentID := row.ParentID
			item.ParentBusinessID = &parentID
		}
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Space.ID != items[j].Space.ID {
			return items[i].Space.ID < items[j].Space.ID
		}
		left, right := strings.ToLower(items[i].Name), strings.ToLower(items[j].Name)
		if left == right {
			return items[i].ID < items[j].ID
		}
		return left < right
	})
	// F2：返回条数封顶。此前无参调用会把平台上全部业务线一次性吐给模型
	// （实测 309 条 ≈ 6.1 万字符 ≈ 2.8 万 token），既拖垮响应也让模型无从选择，
	// 只能把问题甩回给用户。Total 仍报真实总数，让模型知道被截断了、该带 space_id 收窄。
	total := len(items)
	if total > agentBusinessListMaxItems {
		items = items[:agentBusinessListMaxItems]
	}
	return &types.AgentBusinessListResponse{Total: total, Businesses: items}, nil
}

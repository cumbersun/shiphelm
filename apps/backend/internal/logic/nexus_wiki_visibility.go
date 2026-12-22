package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/svc"

	"gorm.io/gorm"
)

var (
	ErrNexusWikiVisibilityMissingCtx = errors.New("nexus wiki visibility: missing service context")
	ErrNexusWikiVisibilityMissingDB  = errors.New("nexus wiki visibility: database is not configured")
	ErrNexusWikiReadAccessDenied     = errors.New("nexus wiki: caller has no read access to this wiki")
)

type nexusWikiVisibilityScope struct {
	db           *gorm.DB
	mappingRepo  repo.KnowledgeMappingRepository
	businessLink repo.BusinessLinkRepository
}

func newNexusWikiVisibilityScope(svcCtx *svc.ServiceContext) (*nexusWikiVisibilityScope, error) {
	if svcCtx == nil {
		return nil, ErrNexusWikiVisibilityMissingCtx
	}
	if svcCtx.DefaultDB == nil {
		return nil, ErrNexusWikiVisibilityMissingDB
	}
	return &nexusWikiVisibilityScope{
		db:           svcCtx.DefaultDB,
		mappingRepo:  svcCtx.KnowledgeMappingRepo,
		businessLink: svcCtx.BusinessLinkRepo,
	}, nil
}

// nexusWikiBusinessIDResolver 把 wiki_id 解析为业务线 ID 并集。
// 实现策略:从 knowledge_source_mappings 找到绑定该 wiki 的 project,
// 再从 project_business 取出每个 project 的业务线 ID 集合,合并去重。
// 对于"独立 wiki"(没有 project 绑定),从 retrieval_policy.standalone_business_ids JSONB 字段读取。
type nexusWikiBusinessIDResolver struct {
	db          *gorm.DB
	mappingRepo repo.KnowledgeMappingRepository
}

func (r *nexusWikiBusinessIDResolver) resolve(ctx context.Context, wikiIDs []string) (map[string][]string, error) {
	if r == nil || r.db == nil {
		return map[string][]string{}, nil
	}
	cleaned := dedupeStrings(wikiIDs)
	if len(cleaned) == 0 {
		return map[string][]string{}, nil
	}
	type projectBoundRow struct {
		WikiID     string
		BusinessID string
	}
	var projectRows []projectBoundRow
	err := r.db.WithContext(ctx).
		Table("knowledge_source_mappings AS ksm").
		Select("ksm.wiki_id AS wiki_id, pb.business_id AS business_id").
		Joins("JOIN project_business AS pb ON pb.project_id = ksm.project_id").
		Where("ksm.wiki_id IN ? AND ksm.enabled = TRUE", cleaned).
		Where("ksm.skill_id IS NULL").
		Where("ksm.project_id IS NOT NULL").
		Scan(&projectRows).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(cleaned))
	for _, row := range projectRows {
		biz := strings.TrimSpace(row.BusinessID)
		if biz == "" {
			continue
		}
		wiki := strings.TrimSpace(row.WikiID)
		if _, ok := out[wiki]; !ok {
			out[wiki] = make([]string, 0)
		}
		out[wiki] = append(out[wiki], biz)
	}
	var standaloneRows []struct {
		WikiID          string
		RetrievalPolicy []byte
	}
	err = r.db.WithContext(ctx).
		Table("knowledge_source_mappings").
		Select("wiki_id, retrieval_policy").
		Where("wiki_id IN ? AND enabled = TRUE", cleaned).
		Where("project_id IS NULL").
		Where("skill_id IS NULL").
		Scan(&standaloneRows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range standaloneRows {
		wiki := strings.TrimSpace(row.WikiID)
		ids := extractStandaloneBusinessIDs(row.RetrievalPolicy)
		if len(ids) == 0 {
			continue
		}
		if _, ok := out[wiki]; !ok {
			out[wiki] = make([]string, 0)
		}
		out[wiki] = append(out[wiki], ids...)
	}
	for wiki, ids := range out {
		out[wiki] = dedupeStrings(ids)
	}
	return out, nil
}

// extractStandaloneBusinessIDs 从 retrieval_policy JSONB 中读取 "standalone_business_ids" 数组。
// 当 JSON 解析失败或字段不存在时返回空切片。
func extractStandaloneBusinessIDs(raw []byte) []string {
	if len(raw) == 0 {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	raw2, ok := payload["standalone_business_ids"]
	if !ok {
		return nil
	}
	switch v := raw2.(type) {
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case []string:
		out := make([]string, 0, len(v))
		for _, s := range v {
			out = append(out, strings.TrimSpace(s))
		}
		return out
	}
	return nil
}

// resolveBusinessLineNames 把业务线 ID 解析为 {id, name} 字典,供 UI 展示。
// 单次批量查,避免 N+1。
func (r *nexusWikiBusinessIDResolver) resolveBusinessLineNames(ctx context.Context, businessIDs []string) (map[string]string, error) {
	if r == nil || r.db == nil {
		return map[string]string{}, nil
	}
	cleaned := dedupeStrings(businessIDs)
	if len(cleaned) == 0 {
		return map[string]string{}, nil
	}
	businessTable := resolveBusinessTableNameForJoin(r.db)
	var rows []struct {
		ID   string `gorm:"column:id"`
		Name string `gorm:"column:name"`
	}
	if err := r.db.WithContext(ctx).
		Table(businessTable).
		Select("id, name").
		Where("id IN ?", cleaned).
		Where("deleted_at IS NULL").
		Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, row := range rows {
		out[strings.TrimSpace(row.ID)] = strings.TrimSpace(row.Name)
	}
	return out, nil
}

// nexusCallerVisibility 描述当前调用方对 wiki 的可见性。
type nexusCallerVisibility struct {
	IsAdmin     bool
	BusinessIDs []string
}

func nexusCallerVisibilityFromContext(ctx context.Context) nexusCallerVisibility {
	out := nexusCallerVisibility{}
	if ctx == nil {
		return out
	}
	data, ok := ctx.Value(ctxkey.PermissionDataKey).(map[string]interface{})
	if !ok {
		return out
	}
	if ids, ok := data["authorized_business_ids"].([]string); ok {
		out.BusinessIDs = dedupeStrings(ids)
	}
	if admin, ok := data["is_system_admin"].(bool); ok {
		out.IsAdmin = admin
	}
	return out
}

// nexusWikiVisibleToCaller 判断单个 wiki 是否对调用方可见。
// 规则:admin 永远可见;否则 wiki 至少有一个业务线与 caller 业务线相交。
func nexusWikiVisibleToCaller(wikiBusinessIDs []string, caller nexusCallerVisibility) bool {
	if caller.IsAdmin {
		return true
	}
	if len(wikiBusinessIDs) == 0 {
		return false
	}
	return hasStringIntersection(wikiBusinessIDs, caller.BusinessIDs)
}

// RequireWikiReadAccess 实现 "读取时强制业务线命中" 规则:
// admin 直接放行;否则 wiki 必须有至少一个业务线与 caller 业务线相交。
// 当 wiki 在本地不存在任何项目绑定时(wikiBusinessIDs 为空),非 admin 拒绝。
func RequireWikiReadAccess(ctx context.Context, wikiID string, resolver *nexusWikiBusinessIDResolver) error {
	wikiID = strings.TrimSpace(wikiID)
	if wikiID == "" {
		return ErrNexusMappingWikiIDRequired
	}
	if resolver == nil {
		return ErrNexusWikiVisibilityMissingDB
	}
	caller := nexusCallerVisibilityFromContext(ctx)
	if caller.IsAdmin {
		return nil
	}
	wikiMap, err := resolver.resolve(ctx, []string{wikiID})
	if err != nil {
		return err
	}
	wikiBizes := wikiMap[wikiID]
	if !nexusWikiVisibleToCaller(wikiBizes, caller) {
		return ErrNexusWikiReadAccessDenied
	}
	return nil
}

// resolveBusinessTableNameForJoin 返回业务线表名,处理可能的 schema 前缀。
// 一些环境使用 public.business,另一些可能用其它 schema;这里使用 GORM 的 TableName 钩子,
//
//	如果模型没有自定义则默认 public.business。
func resolveBusinessTableNameForJoin(db *gorm.DB) string {
	return "business"
}

// hasStringIntersection 检查两个 string 切片是否有任何共同元素(大小写敏感、空白已 trim)。
func hasStringIntersection(a []string, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	set := make(map[string]struct{}, len(a))
	for _, v := range a {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		set[v] = struct{}{}
	}
	for _, v := range b {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if _, ok := set[v]; ok {
			return true
		}
	}
	return false
}

// nexusWikiVisibilityBuilder 把当前 wiki 列表查询需要的所有数据集中起来。
type nexusWikiVisibilityBuilder struct {
	resolver     *nexusWikiBusinessIDResolver
	caller       nexusCallerVisibility
	wikiBizIDs   map[string][]string
	bizLineNames map[string]string
}

func newNexusWikiVisibilityBuilder(ctx context.Context, svcCtx *svc.ServiceContext) (*nexusWikiVisibilityBuilder, error) {
	scope, err := newNexusWikiVisibilityScope(svcCtx)
	if err != nil {
		return nil, err
	}
	resolver := &nexusWikiBusinessIDResolver{db: scope.db, mappingRepo: scope.mappingRepo}
	return &nexusWikiVisibilityBuilder{
		resolver: resolver,
		caller:   nexusCallerVisibilityFromContext(ctx),
	}, nil
}

// loadForWikis 预加载给定 wiki IDs 的业务线 ID + 名称(批量查询,避免 N+1)。
func (b *nexusWikiVisibilityBuilder) loadForWikis(ctx context.Context, wikiIDs []string) error {
	cleaned := dedupeStrings(wikiIDs)
	if len(cleaned) == 0 {
		b.wikiBizIDs = map[string][]string{}
		b.bizLineNames = map[string]string{}
		return nil
	}
	wikiBiz, err := b.resolver.resolve(ctx, cleaned)
	if err != nil {
		return err
	}
	b.wikiBizIDs = wikiBiz
	allBiz := make([]string, 0)
	for _, ids := range wikiBiz {
		allBiz = append(allBiz, ids...)
	}
	names, err := b.resolver.resolveBusinessLineNames(ctx, allBiz)
	if err != nil {
		return err
	}
	b.bizLineNames = names
	return nil
}

// visibleToCaller 判断给定 wiki 对当前调用方是否可见。
func (b *nexusWikiVisibilityBuilder) visibleToCaller(wikiID string) bool {
	if b == nil {
		return false
	}
	return nexusWikiVisibleToCaller(b.wikiBizIDs[wikiID], b.caller)
}

// businessIDsFor 返回 wiki 关联的业务线 ID(去重)。
func (b *nexusWikiVisibilityBuilder) businessIDsFor(wikiID string) []string {
	if b == nil {
		return nil
	}
	return dedupeStrings(b.wikiBizIDs[wikiID])
}

// businessLinesFor 返回 wiki 关联的业务线 {id, name} 列表(按 name 排序,便于稳定展示)。
func (b *nexusWikiVisibilityBuilder) businessLinesFor(wikiID string) []typesBusinessLine {
	if b == nil {
		return nil
	}
	ids := b.businessIDsFor(wikiID)
	if len(ids) == 0 {
		return []typesBusinessLine{}
	}
	out := make([]typesBusinessLine, 0, len(ids))
	for _, id := range ids {
		out = append(out, typesBusinessLine{
			ID:   id,
			Name: strings.TrimSpace(b.bizLineNames[id]),
		})
	}
	sortBusinessLines(out)
	return out
}

// typesBusinessLine 是一个轻量业务线条目,供 nexus_knowledge_api_logic.go 装配到响应里。
type typesBusinessLine struct {
	ID   string
	Name string
}

func sortBusinessLines(items []typesBusinessLine) {
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && items[j-1].Name > items[j].Name; j-- {
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
}

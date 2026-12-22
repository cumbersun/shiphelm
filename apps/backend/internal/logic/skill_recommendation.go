package logic

import (
	"database/sql"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"gorm.io/gorm"
)

type skillRecommendationRow struct {
	ID                  string         `gorm:"column:id"`
	SkillKey            string         `gorm:"column:skill_key"`
	Name                string         `gorm:"column:name"`
	DisplayName         sql.NullString `gorm:"column:display_name"`
	Description         sql.NullString `gorm:"column:description"`
	Category            sql.NullString `gorm:"column:category"`
	Visibility          string         `gorm:"column:visibility"`
	FavoriteCount       int64          `gorm:"column:favorite_count"`
	IsFavorited         bool           `gorm:"column:is_favorited"`
	CallCount           int64          `gorm:"column:call_count"`
	NodeUseCount        int64          `gorm:"column:node_use_count"`
	LastUsedAt          sql.NullTime   `gorm:"column:last_used_at"`
	CategoryMatch       bool           `gorm:"column:category_match"`
	RecommendationScore float64        `gorm:"column:recommendation_score"`
	DefaultMatch        bool           `gorm:"column:default_match"`
	UpdatedAt           time.Time      `gorm:"column:updated_at"`
}

const skillRecommendationOrderSQL = `
	default_match DESC,
	(nu.last_used_at IS NOT NULL) DESC,
	nu.last_used_at DESC NULLS LAST,
	recommendation_score DESC,
	category_match DESC,
	(my_fav.user_id IS NOT NULL) DESC,
	normalized_call_score DESC,
	s.updated_at DESC,
	s.id ASC`

const normalizedSkillCallScoreSQL = `COALESCE(
	LN(1 + GREATEST(COALESCE(s.call_count, 0), 0)) /
	NULLIF(LN(1 + MAX(GREATEST(COALESCE(s.call_count, 0), 0)) OVER ()), 0),
	0
)`

var skillCategoryByNodeTitle = map[string]string{
	"竞品分析":      "竞品分析",
	"需求新建":      "需求设计",
	"需求方案设计":    "需求设计",
	"需求文档生成":    "需求设计",
	"PRD 持续精化":  "需求设计",
	"UI设计":      "UI设计",
	"高保真 UI 设计": "UI设计",
	"技术架构预研":    "技术方案设计",
	"技术方案确认":    "技术方案设计",
	"技术文档生成":    "技术方案设计",
	"需求开发":      "开发",
	"代码实现与审查":   "开发",
	"数据开发":      "开发",
	"规范检查":      "开发",
	"需求测试":      "测试",
	"测试用例详化":    "测试",
	"逐模块测试":     "测试",
	"最终回归测试":    "测试",
	"回归测试":      "测试",
	"数据测试":      "测试",
	"需求验收":      "测试",
	"PD 验收":     "测试",
	"PD验收":      "测试",
	"线上验收":      "测试",
}

var defaultSkillKeysByNodeTitle = map[string][]string{
	"需求开发": {"pipeline", "coder", "qa", "audit", "architect"},
}

func skillCategoryForNodeTitle(title string) string {
	normalized := strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
	return skillCategoryByNodeTitle[normalized]
}

func defaultSkillKeysForNodeTitle(title string) []string {
	normalized := strings.Join(strings.Fields(strings.TrimSpace(title)), "")
	return defaultSkillKeysByNodeTitle[normalized]
}

func skillUsageRecommendationJoin(userID, templateNodeID, requirementNodeID string) (string, []any) {
	join := `LEFT JOIN (
		SELECT skill_id,
		       COUNT(*) AS node_use_count,
		       MAX(created_at) FILTER (WHERE created_at >= NOW() - INTERVAL '1 month') AS last_used_at
		FROM public.skill_usage_events
		WHERE user_id = ? AND requirement_node_id = ?
		GROUP BY skill_id
	) nu ON nu.skill_id = s.id`
	args := []any{userID, requirementNodeID}
	if templateNodeID != "" {
		join = `LEFT JOIN (
			SELECT skill_id,
			       COUNT(*) AS node_use_count,
			       MAX(created_at) FILTER (WHERE created_at >= NOW() - INTERVAL '1 month') AS last_used_at
			FROM public.skill_usage_events
			WHERE user_id = ? AND template_node_id = ?
			GROUP BY skill_id
		) nu ON nu.skill_id = s.id`
		args = []any{userID, templateNodeID}
	}
	return join, args
}

func applySkillRecommendationPage(query *gorm.DB, excludeIDs []string, offset, limit int) *gorm.DB {
	if len(excludeIDs) > 0 {
		query = query.Where("s.id NOT IN ?", excludeIDs)
		offset = 0
	}
	return query.Order(skillRecommendationOrderSQL).Offset(offset).Limit(limit + 1)
}

func countSkillRecommendations(query *gorm.DB) (int64, error) {
	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return 0, err
	}
	return total, nil
}

func normalizeWorkItemSkillQuery(query types.WorkItemSkillQuery) types.WorkItemSkillQuery {
	query.Q = strings.TrimSpace(query.Q)
	if query.Offset < 0 {
		query.Offset = 0
	}
	if query.Limit <= 0 || query.Limit > 5 {
		query.Limit = 5
	}
	query.ExcludeIDs = sanitizeUUIDQueryList(query.ExcludeIDs)
	return query
}

func skillRecommendationReason(row skillRecommendationRow) string {
	switch {
	case row.LastUsedAt.Valid:
		return "NODE_USAGE"
	case row.CategoryMatch:
		return "CATEGORY_MATCH"
	case row.IsFavorited:
		return "FAVORITED"
	case row.CallCount > 0:
		return "POPULAR"
	default:
		return "GENERAL"
	}
}

func skillRecommendationSummaries(rows []skillRecommendationRow) []types.WorkItemSkillSummary {
	out := make([]types.WorkItemSkillSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, types.WorkItemSkillSummary{
			ID:              row.ID,
			SkillKey:        row.SkillKey,
			Name:            row.Name,
			DisplayName:     nullStringValOrDefault(row.DisplayName, row.Name),
			Description:     row.Description.String,
			Category:        row.Category.String,
			Visibility:      normalizeVisibility(row.Visibility),
			FavoriteCount:   row.FavoriteCount,
			IsFavorited:     row.IsFavorited,
			CallCount:       row.CallCount,
			NodeUseCount:    row.NodeUseCount,
			RecommendReason: skillRecommendationReason(row),
		})
	}
	return out
}

package logic

import (
	"database/sql"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/DATA-DOG/go-sqlmock"
	"gorm.io/gorm"
)

func TestNormalizeWorkItemSkillQueryCapsPageSizeAndOffset(t *testing.T) {
	cases := []struct {
		name string
		in   types.WorkItemSkillQuery
		want types.WorkItemSkillQuery
	}{
		{name: "defaults", in: types.WorkItemSkillQuery{}, want: types.WorkItemSkillQuery{Limit: 5}},
		{name: "caps limit", in: types.WorkItemSkillQuery{Q: "  prd  ", Offset: 7, Limit: 20}, want: types.WorkItemSkillQuery{Q: "prd", Offset: 7, Limit: 5}},
		{name: "normalizes negative offset", in: types.WorkItemSkillQuery{Offset: -1, Limit: 2}, want: types.WorkItemSkillQuery{Limit: 2}},
		{
			name: "sanitizes exclusions",
			in: types.WorkItemSkillQuery{
				Limit:      5,
				ExcludeIDs: []string{"00000000-0000-0000-0000-000000000001", "invalid", "00000000-0000-0000-0000-000000000001"},
			},
			want: types.WorkItemSkillQuery{Limit: 5, ExcludeIDs: []string{"00000000-0000-0000-0000-000000000001"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeWorkItemSkillQuery(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("normalizeWorkItemSkillQuery() = %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestApplySkillRecommendationPageUsesTwoStageDatabaseOrderAndPaging(t *testing.T) {
	expectedOrder := `ORDER BY default_match DESC, (nu.last_used_at IS NOT NULL) DESC, nu.last_used_at DESC NULLS LAST, recommendation_score DESC, category_match DESC, (my_fav.user_id IS NOT NULL) DESC, normalized_call_score DESC, s.updated_at DESC, s.id ASC`

	t.Run("offset_stage_orders_default_match_first_with_sentinel_limit", func(t *testing.T) {
		db, _ := newSkillFavoriteSQLMock(t)
		query := db.Session(&gorm.Session{DryRun: true}).Table("skills s")
		var rows []skillRecommendationRow
		statement := applySkillRecommendationPage(query, nil, 5, 5).Find(&rows).Statement
		normalized := strings.Join(strings.Fields(statement.SQL.String()), " ")

		if !strings.Contains(normalized, expectedOrder) {
			t.Fatalf("query order = %s, want %s", normalized, expectedOrder)
		}
		if strings.Index(normalized, "default_match DESC") >= strings.Index(normalized, "(nu.last_used_at IS NOT NULL) DESC") {
			t.Fatalf("default_match DESC must outrank node usage in ORDER BY: %s", normalized)
		}
		if !strings.HasSuffix(expectedOrder, "s.id ASC") || !strings.Contains(normalized, "s.id ASC LIMIT $1 OFFSET $2") {
			t.Fatalf("query paging = %s, want stable s.id ASC tie-breaker + LIMIT/OFFSET", normalized)
		}
		if len(statement.Vars) != 2 || statement.Vars[0] != 6 || statement.Vars[1] != 5 {
			t.Fatalf("paging vars = %#v, want [6 5] (limit+1 sentinel with offset)", statement.Vars)
		}
	})

	t.Run("exclusion_stage_resets_offset_preserves_default_match_order_and_sentinel", func(t *testing.T) {
		const loadedA = "00000000-0000-0000-0000-000000000001"
		const loadedB = "00000000-0000-0000-0000-000000000002"
		db, _ := newSkillFavoriteSQLMock(t)
		query := db.Session(&gorm.Session{DryRun: true}).Table("skills s")
		var rows []skillRecommendationRow
		statement := applySkillRecommendationPage(query, []string{loadedA, loadedB}, 10, 5).Find(&rows).Statement
		normalized := strings.Join(strings.Fields(statement.SQL.String()), " ")

		if !strings.Contains(normalized, "s.id NOT IN ($1,$2)") {
			t.Fatalf("query = %s, want loaded skill exclusion", normalized)
		}
		if !strings.Contains(normalized, expectedOrder) {
			t.Fatalf("exclusion query order = %s, want %s", normalized, expectedOrder)
		}
		if !strings.Contains(normalized, "LIMIT $3") || strings.Contains(normalized, "OFFSET") {
			t.Fatalf("exclusion query paging = %s, want LIMIT without OFFSET (offset reset to 0)", normalized)
		}
		if len(statement.Vars) != 3 || statement.Vars[0] != loadedA || statement.Vars[1] != loadedB || statement.Vars[2] != 6 {
			t.Fatalf("exclusion paging vars = %#v, want [%s %s 6]", statement.Vars, loadedA, loadedB)
		}
	})

	t.Run("default_skill_keys_prioritize_dev_node_defaults", func(t *testing.T) {
		got := defaultSkillKeysForNodeTitle(" 需求开发 ")
		want := []string{"pipeline", "coder", "qa", "audit", "architect"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("defaultSkillKeysForNodeTitle(需求开发) = %#v, want %#v", got, want)
		}
		if other := defaultSkillKeysForNodeTitle("未知节点"); len(other) != 0 {
			t.Fatalf("defaultSkillKeysForNodeTitle(未知节点) = %#v, want empty", other)
		}
	})
}

func TestApplySkillRecommendationPageExcludesLoadedAndFetchesSentinel(t *testing.T) {
	const loadedSkillID = "00000000-0000-0000-0000-000000000001"
	db, _ := newSkillFavoriteSQLMock(t)
	query := db.Session(&gorm.Session{DryRun: true}).Table("skills s")
	var rows []skillRecommendationRow
	statement := applySkillRecommendationPage(query, []string{loadedSkillID}, 5, 5).Find(&rows).Statement
	normalized := strings.Join(strings.Fields(statement.SQL.String()), " ")

	if !strings.Contains(normalized, "s.id NOT IN ($1)") {
		t.Fatalf("query = %s, want loaded skill exclusion", normalized)
	}
	if !strings.Contains(normalized, "LIMIT $2") || strings.Contains(normalized, "OFFSET") {
		t.Fatalf("query paging = %s, want LIMIT without OFFSET", normalized)
	}
	if len(statement.Vars) != 2 || statement.Vars[0] != loadedSkillID || statement.Vars[1] != 6 {
		t.Fatalf("paging vars = %#v, want [%s 6]", statement.Vars, loadedSkillID)
	}
}

func TestCountSkillRecommendationsUsesFilteredCandidateQuery(t *testing.T) {
	db, mock := newSkillFavoriteSQLMock(t)
	mock.ExpectQuery(regexp.QuoteMeta(`SELECT count(*) FROM skills s LEFT JOIN skill_favorites my_fav ON my_fav.skill_id = s.id AND my_fav.user_id = $1 WHERE s.status = $2`)).
		WithArgs("user-1", "ACTIVE").
		WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(12))

	query := db.Table("skills s").
		Select("s.id, s.name").
		Joins("LEFT JOIN skill_favorites my_fav ON my_fav.skill_id = s.id AND my_fav.user_id = ?", "user-1").
		Where("s.status = ?", "ACTIVE")
	total, err := countSkillRecommendations(query)
	if err != nil {
		t.Fatalf("countSkillRecommendations() error = %v", err)
	}
	if total != 12 {
		t.Fatalf("total = %d, want 12", total)
	}
}

func TestSkillRecommendationReasonUsesFirstAvailableSignal(t *testing.T) {
	recentlyUsedAt := sql.NullTime{Time: time.Now(), Valid: true}
	cases := []struct {
		row  skillRecommendationRow
		want string
	}{
		{row: skillRecommendationRow{LastUsedAt: recentlyUsedAt, CategoryMatch: true, IsFavorited: true, CallCount: 9}, want: "NODE_USAGE"},
		{row: skillRecommendationRow{CategoryMatch: true, IsFavorited: true, CallCount: 9}, want: "CATEGORY_MATCH"},
		{row: skillRecommendationRow{IsFavorited: true, CallCount: 9}, want: "FAVORITED"},
		{row: skillRecommendationRow{CallCount: 9}, want: "POPULAR"},
		{row: skillRecommendationRow{}, want: "GENERAL"},
	}
	for _, tc := range cases {
		if got := skillRecommendationReason(tc.row); got != tc.want {
			t.Fatalf("skillRecommendationReason(%#v) = %q, want %q", tc.row, got, tc.want)
		}
	}
}

func TestSkillCategoryForNodeTitleUsesProductMapping(t *testing.T) {
	cases := map[string]string{
		"需求方案设计":         "需求设计",
		"  高保真   UI 设计 ": "UI设计",
		"PD 验收":          "测试",
		"完成":             "",
		"未知节点":           "",
	}
	for title, want := range cases {
		if got := skillCategoryForNodeTitle(title); got != want {
			t.Fatalf("skillCategoryForNodeTitle(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestSkillUsageRecommendationJoinUsesRecentMonthAndPreferredNodeIdentity(t *testing.T) {
	templateJoin, templateArgs := skillUsageRecommendationJoin("user-1", "template-node-1", "runtime-node-1")
	templateNormalized := strings.Join(strings.Fields(templateJoin), " ")
	if !strings.Contains(templateNormalized, "created_at >= NOW() - INTERVAL '1 month'") {
		t.Fatalf("template join = %s, want recent-month filter", templateNormalized)
	}
	if !strings.Contains(templateNormalized, "template_node_id = ?") {
		t.Fatalf("template join = %s, want template node scope", templateNormalized)
	}
	if !reflect.DeepEqual(templateArgs, []any{"user-1", "template-node-1"}) {
		t.Fatalf("template args = %#v", templateArgs)
	}

	runtimeJoin, runtimeArgs := skillUsageRecommendationJoin("user-1", "", "runtime-node-1")
	runtimeNormalized := strings.Join(strings.Fields(runtimeJoin), " ")
	if !strings.Contains(runtimeNormalized, "requirement_node_id = ?") {
		t.Fatalf("runtime join = %s, want runtime node fallback", runtimeNormalized)
	}
	if !reflect.DeepEqual(runtimeArgs, []any{"user-1", "runtime-node-1"}) {
		t.Fatalf("runtime args = %#v", runtimeArgs)
	}
}

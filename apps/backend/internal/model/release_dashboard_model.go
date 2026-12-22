package model

import (
	"context"
	"database/sql"
	"strings"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/lib/pq"
	"gorm.io/gorm"
)

type ReleaseDashboardModel struct {
	db *gorm.DB
}

type ReleaseDashboardRow struct {
	ID                  string
	RequirementNo       string
	Title               string
	Priority            string
	RequirementStatus   string
	ReleasedDate        sql.NullTime
	BusinessID          string
	BusinessName        string
	TemplateName        string
	TemplateVersion     int
	ClientTypesJSON     string
	ProductManagersJSON string
}

type ReleaseDashboardBusinessRow struct {
	SpaceID  string
	ID       string
	Name     string
	ParentID string
}

func NewReleaseDashboardModel(db *gorm.DB) *ReleaseDashboardModel {
	return &ReleaseDashboardModel{db: db}
}

func (m *ReleaseDashboardModel) WithDB(db *gorm.DB) *ReleaseDashboardModel {
	return &ReleaseDashboardModel{db: db}
}

func (m *ReleaseDashboardModel) LoadRows(ctx context.Context, spaceIDs []string, filters types.ReleaseDashboardFilters) ([]ReleaseDashboardRow, error) {
	rows := make([]ReleaseDashboardRow, 0)
	if len(spaceIDs) == 0 {
		return rows, nil
	}

	keywordPattern := "%" + escapeDashboardLike(filters.Keyword) + "%"
	query := `
SELECT
    r.id::text AS id,
    r.requirement_no,
    r.title,
    COALESCE(r.priority, '') AS priority,
    COALESCE(r.status, '') AS requirement_status,
    r.released_date,
    COALESCE(r.lead_business_id::text, '') AS business_id,
    COALESCE(b.name, '') AS business_name,
    COALESCE(rt.name, r.template_name_snapshot, '') AS template_name,
    COALESCE(r.template_version_snapshot, rt.version, 0) AS template_version,
    COALESCE(client_types.items, '[]'::jsonb)::text AS client_types_json,
    COALESCE(product_managers.items, '[]'::jsonb)::text AS product_managers_json
FROM public.requirements r
JOIN public.projects p ON p.id = r.project_id AND p.deleted_at IS NULL
LEFT JOIN public.business b ON b.id = r.lead_business_id AND b.deleted_at IS NULL
LEFT JOIN public.requirement_templates rt ON rt.id = r.template_id AND rt.deleted_at IS NULL
LEFT JOIN LATERAL (
    SELECT jsonb_agg(normalized.client_type ORDER BY normalized.client_type) AS items
    FROM (
        SELECT DISTINCT CASE
            WHEN UPPER(TRIM(raw.client_type)) IN ('APP', 'IOS', 'ANDROID', 'MOBILE') THEN 'APP'
            WHEN UPPER(TRIM(raw.client_type)) IN ('WEB', 'PC', 'DESKTOP') THEN 'WEB'
            WHEN UPPER(TRIM(raw.client_type)) = 'H5' THEN 'H5'
            WHEN UPPER(TRIM(raw.client_type)) = 'BE' THEN 'BE'
        END AS client_type
        FROM unnest(COALESCE(r.info_review_client_types, ARRAY[]::text[])) raw(client_type)
    ) normalized
    WHERE normalized.client_type IS NOT NULL
) client_types ON true
LEFT JOIN LATERAL (
    SELECT jsonb_agg(jsonb_build_object(
        'userId', people.user_id,
        'username', people.username,
        'avatarUrl', people.avatar_url
    ) ORDER BY people.sort_order, people.username) AS items
    FROM (
        SELECT u.id::text AS user_id,
               u.username,
               COALESCE(to_jsonb(u)->>'avatar_url', '') AS avatar_url,
               rp.sort_order
        FROM public.requirement_participants rp
        JOIN public.roles role ON role.id = rp.role_id AND role.deleted_at IS NULL
        JOIN public.users u ON u.id = rp.user_id AND u.deleted_at IS NULL
        WHERE rp.requirement_id = r.id
          AND rp.deleted_at IS NULL
          AND UPPER(role.role_key) = 'PD'
        UNION ALL
        SELECT u.id::text, u.username, COALESCE(to_jsonb(u)->>'avatar_url', ''), 2147483647
        FROM public.users u
        WHERE u.id = r.pm_user_id
          AND u.deleted_at IS NULL
          AND NOT EXISTS (
              SELECT 1
              FROM public.requirement_participants fallback_rp
              JOIN public.roles fallback_role ON fallback_role.id = fallback_rp.role_id AND fallback_role.deleted_at IS NULL
              WHERE fallback_rp.requirement_id = r.id
                AND fallback_rp.deleted_at IS NULL
                AND UPPER(fallback_role.role_key) = 'PD'
          )
    ) people
) product_managers ON true
WHERE r.deleted_at IS NULL
  AND UPPER(COALESCE(r.status, '')) NOT IN ('TERMINATED', 'CANCELLED', 'ARCHIVED')
  AND p.space_id::text = ANY(?::text[])
  AND (? = '' OR EXISTS (
      SELECT 1 FROM jsonb_array_elements_text(COALESCE(client_types.items, '[]'::jsonb)) item
      WHERE item = ?
  ))
  AND (cardinality(?::text[]) = 0 OR r.lead_business_id::text IN (
      WITH RECURSIVE business_tree AS (
          SELECT id FROM public.business WHERE id::text = ANY(?::text[]) AND deleted_at IS NULL
          UNION ALL
          SELECT child.id FROM public.business child
          JOIN business_tree parent ON child.parent_id = parent.id
          WHERE child.deleted_at IS NULL
      )
      SELECT id::text FROM business_tree
  ))
  AND (? = '' OR r.title ILIKE ? ESCAPE '~' OR r.requirement_no ILIKE ? ESCAPE '~')
ORDER BY
  CASE UPPER(COALESCE(r.priority, '')) WHEN 'P0' THEN 0 WHEN 'P1' THEN 1 WHEN 'P2' THEN 2 WHEN 'P3' THEN 3 ELSE 4 END,
  r.released_date ASC NULLS LAST,
  r.requirement_no ASC,
  r.id ASC`

	err := m.db.WithContext(ctx).Raw(
		query,
		pq.Array(spaceIDs),
		filters.ClientType, filters.ClientType,
		pq.Array(filters.BusinessIDs), pq.Array(filters.BusinessIDs),
		filters.Keyword, keywordPattern, keywordPattern,
	).Scan(&rows).Error
	return rows, err
}

func (m *ReleaseDashboardModel) LoadBusinessRows(ctx context.Context, spaceIDs []string) ([]ReleaseDashboardBusinessRow, error) {
	rows := make([]ReleaseDashboardBusinessRow, 0)
	if len(spaceIDs) == 0 {
		return rows, nil
	}
	err := m.db.WithContext(ctx).Raw(`
SELECT DISTINCT sb.space_id::text AS space_id, b.id::text AS id, b.name, COALESCE(b.parent_id::text, '') AS parent_id
FROM public.business b
JOIN public.space_business sb ON sb.business_id = b.id AND sb.deleted_at IS NULL
WHERE b.deleted_at IS NULL
  AND sb.space_id::text = ANY(?::text[])
ORDER BY sb.space_id::text, b.name, b.id::text`, pq.Array(spaceIDs)).Scan(&rows).Error
	return rows, err
}

func escapeDashboardLike(value string) string {
	replacer := strings.NewReplacer(`~`, `~~`, `%`, `~%`, `_`, `~_`)
	return replacer.Replace(strings.TrimSpace(value))
}

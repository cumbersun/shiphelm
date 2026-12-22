package handler

import (
	"fmt"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
)

// Opening the workspace creates an instance automatically. Count only instances
// with a committed execution request or confirmation, across all publications.
// EXISTS prevents retries, multiple conversations and reprocessing from multiplying usage.
const workflowUsageCountSQL = `(SELECT COUNT(*) FROM workflow_execution_instances i
 JOIN work_items wi ON wi.id=i.work_item_id
 JOIN workflow_publications p ON p.id=wi.workflow_publication_id
 WHERE p.workflow_id=w.id AND (
   EXISTS (SELECT 1 FROM workflow_execution_steps s
     JOIN local_conversations c ON c.workflow_step_id=s.id
     JOIN local_conversation_runs r ON r.conversation_id=c.id
     WHERE s.instance_id=i.id AND r.workflow_input_revision IS NOT NULL)
   OR EXISTS (SELECT 1 FROM workflow_execution_confirmations cf WHERE cf.instance_id=i.id)
 ))`

type workflowListOptions struct {
	Paged                                         bool
	Page, PageSize                                int
	Search, Scene, Scope, View, SortBy, SortOrder string
}

func parseWorkflowListOptions(r *http.Request) (workflowListOptions, error) {
	q := r.URL.Query()
	options := workflowListOptions{Paged: q.Has("page") || q.Has("pageSize"), Page: 1, PageSize: 20,
		Search: strings.TrimSpace(q.Get("q")), Scene: q.Get("scene"), Scope: q.Get("scopeType"), View: q.Get("view"), SortBy: q.Get("sortBy"), SortOrder: q.Get("sortOrder")}
	for _, entry := range []struct {
		key    string
		target *int
		max    int
	}{{"page", &options.Page, 1000000000}, {"pageSize", &options.PageSize, 100}} {
		if q.Has(entry.key) {
			value, err := strconv.Atoi(q.Get(entry.key))
			if err != nil || value < 1 || value > entry.max {
				return options, fmt.Errorf("invalid %s", entry.key)
			}
			*entry.target = value
		}
	}
	if options.SortBy == "" {
		options.SortBy = "updatedAt"
	}
	if options.SortOrder == "" {
		options.SortOrder = "desc"
	}
	if options.SortBy != "updatedAt" && options.SortBy != "callCount" && options.SortBy != "favoriteCount" {
		return options, fmt.Errorf("invalid sortBy")
	}
	if options.SortOrder != "asc" && options.SortOrder != "desc" {
		return options, fmt.Errorf("invalid sortOrder")
	}
	if options.View != "" && options.View != "all" && options.View != "mine" && options.View != "favorites" {
		return options, fmt.Errorf("invalid view")
	}
	if options.Scope != "" && options.Scope != "PERSONAL" && options.Scope != "ORGANIZATION" {
		return options, fmt.Errorf("invalid scopeType")
	}
	return options, nil
}

func queryWorkflowList(db *gorm.DB, r *http.Request, userID string, o workflowListOptions) (rows []workflowRow, total int64, page int, err error) {
	visibility, args := workflowVisibilitySQL(r, userID)
	where := "(" + visibility + ") AND w.deleted_at IS NULL"
	if o.View == "mine" {
		where += " AND w.owner_user_id = ?"
		args = append(args, userID)
	}
	if o.View == "favorites" {
		where += " AND EXISTS (SELECT 1 FROM workflow_favorites vf WHERE vf.workflow_id=w.id AND vf.user_id=?)"
		args = append(args, userID)
	}
	if o.Scope != "" {
		where += " AND w.scope_type = ?"
		args = append(args, o.Scope)
	}
	if o.Scene != "" {
		where += " AND w.scene = ?"
		args = append(args, o.Scene)
	}
	if o.Search != "" {
		term := "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(o.Search) + "%"
		where += " AND (w.name ILIKE ? OR w.description ILIKE ?)"
		args = append(args, term, term)
	}
	page = o.Page
	if o.Paged {
		if err = db.Raw("SELECT COUNT(*) FROM public.workflows w WHERE "+where, args...).Scan(&total).Error; err != nil {
			return
		}
		last := int((total + int64(o.PageSize) - 1) / int64(o.PageSize))
		if last < 1 {
			last = 1
		}
		if page > last {
			page = last
		}
	}
	order := map[string]string{"updatedAt": "w.updated_at", "callCount": "usage_count", "favoriteCount": "favorite_count"}[o.SortBy] + " " + strings.ToUpper(o.SortOrder)
	// Stable tie breakers keep rows from crossing pages when primary values tie.
	if o.SortBy != "updatedAt" {
		order += ", w.updated_at DESC"
	}
	order += ", w.id ASC"
	query := `SELECT w.*, u.username AS owner_name, u.avatar_url AS owner_avatar_url, ` + workflowUsageCountSQL + ` AS usage_count,
      (SELECT COUNT(*) FROM workflow_favorites f WHERE f.workflow_id=w.id) AS favorite_count,
      EXISTS(SELECT 1 FROM workflow_favorites f WHERE f.workflow_id=w.id AND f.user_id=?) AS is_favorited
      FROM public.workflows w LEFT JOIN public.users u ON u.id=w.owner_user_id AND u.deleted_at IS NULL
      WHERE ` + where + ` ORDER BY ` + order
	params := append([]any{userID}, args...)
	if o.Paged {
		query += " LIMIT ? OFFSET ?"
		params = append(params, o.PageSize, (page-1)*o.PageSize)
	}
	err = db.Raw(query, params...).Scan(&rows).Error
	if !o.Paged {
		total = int64(len(rows))
	}
	return
}

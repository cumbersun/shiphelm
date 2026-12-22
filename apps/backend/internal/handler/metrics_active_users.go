package handler

import (
	"context"
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/svc"
)

// countMetricsActiveUsers counts recorded human mutations at the time of the
// action. It deliberately does not infer an operator from the current owner,
// latest editor, login timestamp, or a downstream snapshot's author.
func countMetricsActiveUsers(ctx context.Context, svcCtx *svc.ServiceContext, f metricsFilter) (int64, bool, string, error) {
	if svcCtx == nil || svcCtx.DefaultDB == nil {
		return 0, false, "", fmt.Errorf("metrics operation database is not configured")
	}
	var sources metricsActiveUserSources
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(`SELECT
		exists (select 1 from pg_attribute where attrelid = to_regclass('request_events')
			and attname = 'user_id' and not attisdropped) as request_events_available,
		exists (select 1 from pg_attribute where attrelid = to_regclass('nexus_outbox')
			and attname = 'request_event_id' and not attisdropped) as nexus_outbox_available,
		to_regclass('activity_outbox') is not null as activity_outbox_available`).Scan(&sources).Error; err != nil {
		return 0, false, "", err
	}
	if !sources.RequestEventsAvailable && !sources.ActivityOutboxAvailable {
		return 0, false, "操作记录未配置，无法统计平台使用人数", nil
	}
	query, args := metricsActiveUsersQuery(f, sources)
	var count int64
	if err := svcCtx.DefaultDB.WithContext(ctx).Raw(query, args...).Scan(&count).Error; err != nil {
		return 0, false, "", err
	}
	note := "按成功写操作和用户动态事件去重，不含登录、浏览和只读查询；历史未记录的动作无法补计。空间、项目和业务线筛选仅统计可解析归属的动作。"
	if !sources.RequestEventsAvailable {
		note += "请求操作记录未配置，当前仅统计用户动态事件。"
	} else if !svcCtx.Config.RequestEventEnabled() {
		note += "当前请求操作采集未启用，仅展示已保存的历史请求和动态记录。"
	}
	return count, true, note, nil
}

type metricsActiveUserSources struct {
	RequestEventsAvailable  bool `gorm:"column:request_events_available"`
	NexusOutboxAvailable    bool `gorm:"column:nexus_outbox_available"`
	ActivityOutboxAvailable bool `gorm:"column:activity_outbox_available"`
}

func metricsActiveUsersQuery(f metricsFilter, sources metricsActiveUserSources) (string, []any) {
	var actions []string
	var args []any
	placeholder := func(value any) string {
		args = append(args, value)
		return fmt.Sprintf("$%d", len(args))
	}
	timeWhere := func(column string) string {
		var conditions []string
		if f.From != nil {
			conditions = append(conditions, column+" >= "+placeholder(*f.From))
		}
		if f.To != nil {
			conditions = append(conditions, column+" < "+placeholder(*f.To))
		}
		if len(conditions) == 0 {
			return "true"
		}
		return strings.Join(conditions, " and ")
	}
	if sources.RequestEventsAvailable {
		nexusJoin := `left join (select null::bigint as request_event_id, null::text as object_type,
			null::text as object_id, null::text as aggregate_type, null::text as aggregate_id,
			'{}'::jsonb as payload) no on false`
		if sources.NexusOutboxAvailable {
			nexusJoin = `left join nexus_outbox no on no.request_event_id = re.id and no.lane <> 'backfill'`
		}
		actions = append(actions, `select re.user_id::text as actor_id, re.completed_at as occurred_at,
			lower(coalesce(
				case when no.object_type = 'activity_comment' then nullif(no.payload #>> '{payload,objectType}', '') end,
				nullif(no.object_type, ''), nullif(no.aggregate_type, ''),
				nullif(re.request_body ->> 'objectType', ''),
				case split_part(regexp_replace(re.path, '^/api/agent/', '/api/'), '/', 3)
					when 'requirements' then 'requirement' when 'projects' then 'project'
					when 'bugs' then 'bug' when 'work-items' then 'work_item'
					when 'requirement-nodes' then 'node'
					when 'tasks' then 'task' when 'spaces' then 'space'
					when 'businesses' then 'business' end)) as resource_type,
			coalesce(
				case when no.object_type = 'activity_comment' then nullif(no.payload #>> '{payload,objectId}', '') end,
				nullif(no.object_id, ''), nullif(no.aggregate_id, ''),
				nullif(re.request_body ->> 'objectId', ''),
				substring(regexp_replace(re.path, '^/api/agent/', '/api/') from '^/api/[^/]+/([^/:]+)'),
				nullif(re.response_body #>> '{data,id}', '')) as resource_id,
			coalesce(nullif(no.payload #>> '{scope,requirementId}', ''), nullif(no.payload #>> '{payload,requirementId}', ''),
				nullif(re.request_body ->> 'requirementId', ''),
				substring(regexp_replace(re.path, '^/api/agent/', '/api/') from '^/api/requirements/([^/:]+)')) as requirement_id,
			coalesce(nullif(no.payload #>> '{scope,projectId}', ''), nullif(no.payload #>> '{payload,projectId}', ''),
				nullif(re.request_body ->> 'projectId', ''),
				substring(regexp_replace(re.path, '^/api/agent/', '/api/') from '^/api/projects/([^/:]+)')) as project_id,
			coalesce(nullif(no.payload #>> '{scope,spaceId}', ''), nullif(no.payload #>> '{payload,spaceId}', ''),
				nullif(re.request_body ->> 'spaceId', ''),
				substring(regexp_replace(re.path, '^/api/agent/', '/api/') from '^/api/spaces/([^/:]+)')) as space_id,
			coalesce(nullif(no.payload #>> '{scope,businessId}', ''), nullif(no.payload #>> '{payload,businessId}', ''),
				nullif(re.request_body ->> 'leadBusinessId', ''), nullif(re.request_body ->> 'businessId', '')) as business_id
		from request_events re `+nexusJoin+`
		where re.status = 'completed' and re.status_code >= 200 and re.status_code < 300
			and re.method in ('POST', 'PATCH', 'PUT', 'DELETE') and re.user_id is not null
			and re.path not like '/api/auth/%'
			and re.path !~ ':(search|resolve|list|run|query)$'
			and re.path !~ '^/api/agent/context/'
			and re.path not in ('/api/query', '/api/query/batch', '/api/query/search', '/api/query/groups',
				'/api/abee/limen/threads/search', '/api/workbench/board/query',
				'/api/workbench/work-items/query', '/api/workbench/work-items/counts',
				'/api/iteration-calendars/preview')
			and `+timeWhere("re.completed_at"))
	}
	if sources.ActivityOutboxAvailable {
		// Outbox rows represent a committed business mutation even if delivery to
		// Mongo is pending/failed. Their user actor and original time are durable.
		actions = append(actions, `select ao.event_payload #>> '{actor,userId}' as actor_id,
			coalesce(nullif(ao.event_payload ->> 'occurredAt', '')::timestamptz, ao.created_at) as occurred_at,
			lower(ao.event_payload ->> 'objectType') as resource_type,
			ao.event_payload ->> 'objectId' as resource_id,
			null::text as requirement_id, null::text as project_id,
			null::text as space_id, null::text as business_id
		from activity_outbox ao
		where ao.event_payload #>> '{actor,type}' = 'user'
			and ao.event_payload ->> 'source' in ('web', 'mcp')
			and `+timeWhere("coalesce(nullif(ao.event_payload ->> 'occurredAt', '')::timestamptz, ao.created_at)"))
	}
	conditions := []string{
		"nullif(trim(a.actor_id), '') is not null",
		"a.space_id is distinct from " + placeholder(metricsExcludedTestSpaceID),
		metricsBusinessAllowedSQL("a.business_id"),
	}
	if f.SpaceID != "" {
		conditions = append(conditions, "a.space_id = "+placeholder(f.SpaceID))
	}
	if f.ProjectID != "" {
		conditions = append(conditions, "a.project_id = "+placeholder(f.ProjectID))
	}
	if f.BusinessID == metricsUnassignedBusinessID {
		conditions = append(conditions, `not exists (select 1 from business owned_business
			where owned_business.id::text = a.business_id and owned_business.deleted_at is null)`)
	} else if f.BusinessID != "" {
		businessPlaceholder := placeholder(f.BusinessID)
		conditions = append(conditions, `exists (select 1 from business owned_business
			where owned_business.id::text = a.business_id and owned_business.deleted_at is null
				and (owned_business.id::text = `+businessPlaceholder+` or owned_business.parent_id::text = `+businessPlaceholder+`))`)
	}
	return `with recorded_actions as (` + strings.Join(actions, "\nunion all\n") + `), resolved_actions as (
		select a.actor_id, a.occurred_at,
			coalesce(a.project_id, case when a.resource_type = 'project' then a.resource_id end,
				b.project_id::text, r.project_id::text) as project_id,
			coalesce(a.space_id, case when a.resource_type = 'space' then a.resource_id end,
				p.space_id::text, b.space_id::text) as space_id,
			coalesce(r.lead_business_id::text, p.lead_business_id::text, b.primary_business_id::text,
				a.business_id, case when a.resource_type = 'business' then a.resource_id end) as business_id
		from recorded_actions a
		left join requirement_nodes rn on a.resource_type = 'node' and rn.id::text = a.resource_id
		left join work_items wi on a.resource_type in ('task', 'work_item') and wi.id::text = a.resource_id
		left join requirement_tasks rt on a.resource_type = 'task' and rt.id::text = a.resource_id
		left join bugs b on a.resource_type = 'bug' and b.id::text = a.resource_id
		left join requirements r on r.id::text = coalesce(a.requirement_id,
			case when a.resource_type = 'requirement' then a.resource_id end,
			rn.requirement_id::text, wi.requirement_id::text, rt.requirement_id::text, b.requirement_id::text)
		left join projects p on p.id::text = coalesce(a.project_id,
			case when a.resource_type = 'project' then a.resource_id end,
			b.project_id::text, r.project_id::text)
	)
	select count(distinct a.actor_id) from resolved_actions a where ` + strings.Join(conditions, " and "), args
}

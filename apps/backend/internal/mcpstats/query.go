package mcpstats

import (
	"context"
	"encoding/json"
	"gorm.io/gorm"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const filters = `WITH f AS (SELECT ?::timestamptz AS lo,?::timestamptz AS hi,?::text AS uid,?::text AS tool,?::text AS client,?::text AS outcome,?::text AS error,?::text AS biz,?::text AS q,?::text AS objtype,?::text AS objid,?::text AS scope,?::text AS op,?::text AS primary_group), c AS (
 SELECT c.* FROM mcp_stat_calls c,f WHERE started_at>=lo AND started_at<hi AND (uid='' OR user_id=nullif(uid,'')::uuid) AND (tool='' OR tool_key=tool)
 AND (client='' OR client_kind=client) AND (f.outcome='' OR c.outcome=f.outcome) AND (f.error='' OR error_code=f.error)
 AND (biz='' OR EXISTS(SELECT 1 FROM resource_pool_businesses rb WHERE rb.user_id=c.user_id AND rb.business_id=nullif(biz,'')::uuid))),
 e AS (SELECT e.* FROM mcp_stat_object_changes e,f WHERE changed_at>=lo AND changed_at<hi AND (uid='' OR actor_id=nullif(uid,'')::uuid)
 AND (objtype='' OR object_type=objtype) AND (objid='' OR object_id=objid) AND (f.scope='' OR scope_key=f.scope)
 AND (f.op='' OR operation=f.op)), days AS (SELECT generate_series((lo AT TIME ZONE 'Asia/Taipei')::date,((hi-interval '1 microsecond') AT TIME ZONE 'Asia/Taipei')::date,'1 day')::date AS day FROM f) `
const counts = `count(*) AS calls,count(DISTINCT user_id) AS users,count(DISTINCT tool_key) FILTER(WHERE tool_key<>'unknown') AS tools,count(DISTINCT (started_at AT TIME ZONE 'Asia/Taipei')::date) AS days,count(*) FILTER(WHERE outcome='failed') AS failures,count(*) FILTER(WHERE outcome='success') AS successes,count(*) FILTER(WHERE outcome IN ('success','failed')) AS samples,count(duration_ms) AS timed,sum(duration_ms) AS total_duration_ms,round((percentile_cont(0.5) WITHIN GROUP(ORDER BY duration_ms))::numeric) AS p50,round((percentile_cont(0.95) WITHIN GROUP(ORDER BY duration_ms))::numeric) AS p95`
const callCoverage = `(SELECT count(*)=extract(epoch FROM (f.hi-f.lo))/3600 AND coalesce(bool_and(status='complete'),false) FROM mcp_stat_coverage WHERE stream='calls' AND scope='all' AND hour_start>=f.lo AND hour_start<f.hi)`
const objectsCount = "count(DISTINCT (scope_key,object_type,object_id))"

const primaryClients = `, votes AS (SELECT user_id,client_kind,count(*) AS n FROM c WHERE user_id IS NOT NULL GROUP BY 1,2), totals AS (SELECT user_id,coalesce(max(n) FILTER(WHERE client_kind='unknown'),0) AS missing,coalesce(max(n) FILTER(WHERE client_kind<>'unknown'),0) AS best FROM votes GROUP BY 1), ranked AS (
 SELECT t.user_id,CASE WHEN t.best=0 OR (t.missing>0 AND (count(*) FILTER(WHERE v.n=t.best AND client_kind<>'unknown')>1 OR coalesce(max(n) FILTER(WHERE n<t.best AND client_kind<>'unknown'),0)+t.missing>=t.best)) THEN 'unknown' WHEN count(*) FILTER(WHERE v.n=t.best AND client_kind<>'unknown')>1 THEN 'tie' ELSE max(client_kind) FILTER(WHERE n=t.best AND client_kind<>'unknown') END AS name FROM totals t JOIN votes v USING(user_id) GROUP BY t.user_id,t.best,t.missing)
 `

var views = map[string]string{
	"actors": `SELECT e.actor_id AS id,coalesce(u.username,e.actor_id::text) AS name,u.avatar_url,count(*) AS changes FROM e LEFT JOIN users u ON u.id=e.actor_id WHERE e.actor_id IS NOT NULL GROUP BY 1,2,3 ORDER BY changes DESC,1`,

	"summary": `SELECT ` + counts + `,count(DISTINCT user_id) FILTER(WHERE outcome='failed') AS affected,(SELECT ` + objectsCount + ` FROM e) AS objects,(SELECT count(*) FROM e) AS changes,(SELECT count(DISTINCT actor_id) FROM e) AS actors,
 (SELECT count(DISTINCT tool_key) FROM mcp_stat_tool_periods,f WHERE available_from<hi AND (available_to IS NULL OR available_to>lo)) AS available,
 (SELECT count(*)=extract(epoch FROM (max(f.hi)-max(f.lo)))/3600 AND bool_and(status='complete') FROM mcp_stat_coverage,f WHERE stream='calls' AND mcp_stat_coverage.scope='all' AND hour_start>=lo AND hour_start<hi) AS complete,
 (SELECT count(*)=extract(epoch FROM (max(f.hi)-max(f.lo)))/3600 AND bool_and(status='complete') FROM mcp_stat_coverage,f WHERE stream='changes' AND mcp_stat_coverage.scope='all' AND hour_start>=lo AND hour_start<hi) AS objects_complete FROM c`,
	"daily": `SELECT days.day::text AS day,coalesce(a.calls,0) calls,coalesce(a.tools,0) tools,coalesce(a.users,0) users,coalesce(a.failures,0) failures,coalesce(a.successes,0) successes,coalesce(a.affected,0) affected,coalesce(b.objects,0) objects,coalesce(a.timed,0) timed,a.total_duration_ms,a.p50,a.p95,
 COALESCE(coverage.complete,false) AS complete,coalesce(changes_coverage.complete,false) AS objects_complete FROM days LEFT JOIN (SELECT (started_at AT TIME ZONE 'Asia/Taipei')::date AS day,` + counts + `,count(DISTINCT user_id) FILTER(WHERE outcome='failed') affected FROM c GROUP BY 1)a USING(day)
 LEFT JOIN (SELECT (changed_at AT TIME ZONE 'Asia/Taipei')::date AS day,` + objectsCount + ` objects FROM e GROUP BY 1)b USING(day)
 LEFT JOIN (SELECT (hour_start AT TIME ZONE 'Asia/Taipei')::date AS day,count(DISTINCT hour_start)=24 AND bool_and(status='complete') AS complete FROM mcp_stat_coverage,f WHERE stream='calls' AND mcp_stat_coverage.scope='all' AND hour_start>=lo AND hour_start<hi GROUP BY 1)coverage USING(day)
 LEFT JOIN (SELECT (hour_start AT TIME ZONE 'Asia/Taipei')::date AS day,count(*)=24 AND bool_and(status='complete') AS complete FROM mcp_stat_coverage,f WHERE stream='changes' AND mcp_stat_coverage.scope='all' AND hour_start>=lo AND hour_start<hi GROUP BY 1)changes_coverage USING(day) ORDER BY days.day`,
	"results":       `SELECT outcome AS name,count(*) AS calls FROM c GROUP BY 1 ORDER BY 2 DESC,1`,
	"clients":       `SELECT client_kind AS name,` + counts + `,round(count(user_id)::numeric/nullif(count(DISTINCT user_id),0),1) AS average FROM c GROUP BY 1 ORDER BY calls DESC,1`,
	"primary":       primaryClients + `/*list*/ SELECT name,count(*) AS users FROM ranked GROUP BY name ORDER BY users DESC,name`,
	"primary-users": primaryClients + `/*list*/ SELECT r.user_id AS id,coalesce(u.username,r.user_id::text) AS name,u.avatar_url,sum(v.n) AS calls FROM ranked r JOIN votes v USING(user_id) LEFT JOIN users u ON u.id=r.user_id CROSS JOIN f WHERE r.name=f.primary_group GROUP BY 1,2,3 ORDER BY calls DESC,1`,
	"users": `, usage AS(SELECT user_id,` + counts + ` FROM c WHERE user_id IS NOT NULL GROUP BY user_id) /*list*/ SELECT s.user_id AS id,coalesce(u.username,s.user_id::text) AS name,u.avatar_url,s.first_call_at,s.last_call_at,` + callCoverage + ` AS complete,coalesce(a.timed,0) timed,a.total_duration_ms,coalesce(a.calls,0) calls,coalesce(a.days,0) days,coalesce(a.tools,0) tools,coalesce(a.failures,0) failures
 FROM mcp_stat_users s LEFT JOIN users u ON u.id=s.user_id LEFT JOIN usage a USING(user_id) CROSS JOIN f WHERE (f.uid='' OR s.user_id=nullif(f.uid,'')::uuid) AND (f.q='' OR strpos(lower(coalesce(u.username,'')),lower(f.q))>0)
 AND ((f.biz='' AND f.outcome='' AND f.tool='' AND f.client='' AND f.error='') OR a.calls>0) ORDER BY calls DESC,last_call_at DESC,s.user_id`,
	"active": `SELECT c.user_id AS id,coalesce(u.username,c.user_id::text) AS name,u.avatar_url,count(*) calls FROM c LEFT JOIN users u ON u.id=c.user_id WHERE c.user_id IS NOT NULL GROUP BY 1,2,3 ORDER BY calls DESC,1`,
	"tools": `, usage AS(SELECT tool_key,` + counts + ` FROM c GROUP BY tool_key), catalog AS(SELECT DISTINCT ON(tool_key) tool_key,domain,access_kind FROM mcp_stat_tool_periods,f WHERE available_from<hi AND (available_to IS NULL OR available_to>lo) ORDER BY tool_key,available_from DESC)
 /*list*/ SELECT coalesce(t.tool_key,a.tool_key) AS name,n.title AS tool_title,t.domain,t.access_kind,` + callCoverage + ` AS complete,coalesce(a.timed,0) timed,a.total_duration_ms,coalesce(a.calls,0) calls,coalesce(a.users,0) users,coalesce(a.days,0) days,coalesce(a.failures,0) failures,coalesce(a.samples,0) samples,a.p50,a.p95 FROM catalog t FULL JOIN usage a USING(tool_key) LEFT JOIN mcp_stat_tool_titles n USING(tool_key) CROSS JOIN f WHERE (f.q='' OR strpos(lower(coalesce(t.tool_key,a.tool_key)),lower(f.q))>0 OR strpos(lower(n.title),lower(f.q))>0) AND (f.uid='' OR a.calls>0) ORDER BY users DESC,calls DESC,name`,
	"domains":     `SELECT coalesce(p.domain,'unknown') name,count(*) calls FROM c LEFT JOIN mcp_stat_tool_periods p ON c.tool_key=p.tool_key AND c.started_at>=p.available_from AND (p.available_to IS NULL OR c.started_at<p.available_to) GROUP BY 1 ORDER BY 2 DESC,1`,
	"credentials": `SELECT created_at, id FROM agent_api_credentials,f WHERE user_id=nullif(f.uid,'')::uuid AND credential_type='personal' ORDER BY created_at DESC,id`,
	"business":    `, members AS (SELECT DISTINCT business_id,user_id FROM resource_pool_businesses) /*list*/ SELECT b.id,b.name,count(DISTINCT m.user_id) AS members,count(DISTINCT c.user_id) AS users,count(c.call_id) AS calls,count(DISTINCT (c.started_at AT TIME ZONE 'Asia/Taipei')::date) AS days FROM business b LEFT JOIN members m ON m.business_id=b.id LEFT JOIN c ON c.user_id=m.user_id CROSS JOIN f WHERE b.deleted_at IS NULL AND b.status='ACTIVE' AND (f.q='' OR strpos(lower(b.name),lower(f.q))>0) GROUP BY b.id,b.name ORDER BY users DESC,b.name,b.id`,
	"objects":     `SELECT scope_key,object_type,object_id AS id,coalesce((array_agg(title_at_change ORDER BY changed_at DESC,audit_id DESC) FILTER(WHERE title_at_change<>''))[1],'') AS name,coalesce((array_agg(object_number ORDER BY changed_at DESC,audit_id DESC) FILTER(WHERE object_number<>''))[1],'') AS number,count(*) AS changes,count(DISTINCT actor_id) AS actors,max(changed_at) AS latest FROM e GROUP BY 1,2,3 ORDER BY latest DESC,1,2,3`,
	"types":       `SELECT object_type AS name,` + objectsCount + ` AS objects FROM e GROUP BY 1 ORDER BY 2 DESC,1`,
	"changes":     `SELECT e.*,coalesce(u.username,e.actor_id::text) AS actor,u.avatar_url FROM e LEFT JOIN users u ON u.id=e.actor_id ORDER BY changed_at DESC,action_id,scope_key,object_type,object_id`,
	"errors":      `SELECT tool_key AS name,error_code,n.title AS tool_title,count(*) failures,count(DISTINCT user_id) affected,max(started_at) AS latest,t.calls FROM c LEFT JOIN mcp_stat_tool_titles n USING(tool_key) JOIN (SELECT tool_key,count(*) AS calls FROM c GROUP BY 1) t USING(tool_key) WHERE outcome='failed' GROUP BY 1,2,3,t.calls ORDER BY affected DESC,failures DESC,1,2`,
	"performance": `SELECT tool_key AS name,n.title AS tool_title,` + counts + ` FROM c LEFT JOIN mcp_stat_tool_titles n USING(tool_key) GROUP BY 1,2 ORDER BY p95 DESC NULLS LAST,1`,
	"calls":       `SELECT c.*,n.title AS tool_title,coalesce(u.username,c.user_id::text) AS actor,u.avatar_url FROM c LEFT JOIN mcp_stat_tool_titles n USING(tool_key) LEFT JOIN users u ON u.id=c.user_id ORDER BY started_at DESC,call_id`,
	"slow":        `SELECT c.*,n.title AS tool_title,coalesce(u.username,c.user_id::text) AS actor,u.avatar_url FROM c LEFT JOIN mcp_stat_tool_titles n USING(tool_key) LEFT JOIN users u ON u.id=c.user_id WHERE duration_ms IS NOT NULL ORDER BY duration_ms DESC,call_id`,
}

func positiveInt(value string, fallback int) (int, error) {
	if value == "" {
		return fallback, nil
	}
	return strconv.Atoi(value)
}

func Query(db *gorm.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if db == nil {
			http.Error(w, "统计库未配置", 503)
			return
		}
		q := r.URL.Query()
		statement, ok := views[q.Get("view")]
		if q.Get("view") == "active-days" {
			statement = strings.Replace(views["daily"], "ORDER BY days.day", "WHERE coalesce(a.calls,0)>0 ORDER BY days.day DESC", 1)
			ok = true
		}
		if q.Get("view") == "daily" && q.Get("user") != "" && q.Get("size") == "20" {
			statement = strings.Replace(statement, "ORDER BY days.day", "ORDER BY days.day DESC", 1)
		}
		start, e1 := time.Parse("2006-01-02", q.Get("from"))
		end, e2 := time.Parse("2006-01-02", q.Get("to"))
		page, e3 := positiveInt(q.Get("page"), 1)
		size, e4 := positiveInt(q.Get("size"), 20)
		for _, values := range q {
			for _, value := range values {
				if !utf8.ValidString(value) || strings.ContainsRune(value, 0) {
					http.Error(w, "invalid statistics filter", http.StatusBadRequest)
					return
				}
			}
		}
		for _, key := range []string{"user", "business"} {
			if id := q.Get(key); id != "" && (len(id) != 36 || !validID(id)) {
				http.Error(w, "invalid statistics filter", http.StatusBadRequest)
				return
			}
		}
		if !ok || e1 != nil || e2 != nil || e3 != nil || e4 != nil || start.After(end) || end.Sub(start) > 90*24*time.Hour || page < 1 || page > 1000000 || size < 1 || size > 100 || len(q.Get("q")) > 256 {
			http.Error(w, "invalid statistics query", 400)
			return
		}
		args := []any{start.Add(-8 * time.Hour), end.Add(16 * time.Hour)}
		for _, key := range []string{"user", "tool", "client", "result", "error", "business", "q", "type", "object", "scope", "operation", "primary"} {
			args = append(args, q.Get(key))
		}
		if q.Get("view") == "tools" && q.Get("used") == "1" {
			statement = strings.Replace(statement, "ORDER BY users DESC", "AND a.calls>0 ORDER BY users DESC", 1)
		}
		if q.Get("view") == "tools" {
			if sort := map[string]string{"calls": "calls DESC,users DESC", "days": "days DESC,calls DESC", "name": "tool_title ASC NULLS LAST", "users": "users DESC,calls DESC"}[q.Get("sort")]; sort != "" {
				statement = strings.Replace(statement, "ORDER BY users DESC,calls DESC,name", "ORDER BY "+sort+",name", 1)
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		prefix, report, extra := strings.Cut(statement, "/*list*/")
		if !extra {
			report = statement
			prefix = ""
		}
		sql := filters + prefix + ", list AS (" + report + ")"
		sql += ` SELECT json_build_object('items',coalesce((SELECT json_agg(t) FROM (SELECT * FROM list LIMIT ? OFFSET ?) t),'[]'::json),'total',(SELECT count(*) FROM list),'page',?::integer)::text`
		args = append(args, size, (page-1)*size, page)
		var data string
		if err := db.WithContext(ctx).Raw(sql, args...).Scan(&data).Error; err != nil {
			http.Error(w, "统计查询暂时不可用", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": json.RawMessage(data)})
	}
}

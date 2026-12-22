package mcpstats

import (
	"context"
	"gorm.io/gorm"
	"os"
	"strconv"
	"time"
)

// Completeness needs a deployment-side replica count. Without it we can show observations,
// but cannot prove that all producers reported a zero. Restarted or partial hours stay unknown.
func reconcile(ctx context.Context, db *gorm.DB) error {
	replicas, _ := strconv.Atoi(os.Getenv("MCP_STATS_EXPECTED_PRODUCERS"))
	err := db.WithContext(ctx).Exec(`INSERT INTO mcp_stat_coverage(stream,scope,hour_start,status,expected_count,stored_count,reason)
 SELECT 'calls','all',hour_start,CASE WHEN bool_or(status='gap') THEN 'gap'
 WHEN ?::int>0 AND count(*)=? AND bool_and(status='complete') THEN 'complete'
 WHEN bool_or(status='delayed') THEN 'delayed' ELSE 'unknown' END,sum(expected_count),sum(stored_count),'producer reconciliation'
 FROM mcp_stat_coverage WHERE stream='calls' AND scope<>'all' AND hour_start IN (SELECT hour_start FROM mcp_stat_coverage WHERE stream='calls' AND scope<>'all' AND checked_at>=now()-interval '2 hours')
 GROUP BY hour_start ON CONFLICT(stream,scope,hour_start) DO UPDATE SET status=excluded.status,expected_count=excluded.expected_count,stored_count=excluded.stored_count,checked_at=now()`, replicas, replicas).Error
	if err != nil {
		return err
	}
	// Reconcile writes against original committed audits; successful calls without matching
	// audit evidence keep the hour unknown. One call may legitimately change zero or many objects.
	return db.WithContext(ctx).Exec(`WITH hours AS (
 SELECT hour_start,status FROM mcp_stat_coverage WHERE stream='calls' AND scope='all' AND hour_start>=now()-interval '92 days' AND checked_at>=now()-interval '2 hours'
 UNION SELECT date_trunc('hour',created_at),'unknown' FROM audit_logs WHERE context->>'mcpOrigin'='external' AND created_at>=now()-interval '2 hours'
 ), source AS (SELECT DISTINCT hour_start FROM hours), totals AS (
 SELECT s.hour_start,(SELECT status FROM mcp_stat_coverage WHERE stream='calls' AND scope='all' AND hour_start=s.hour_start) AS calls_status,
 (SELECT count(*) FROM mcp_stat_object_changes e WHERE e.changed_at>=s.hour_start AND e.changed_at<s.hour_start+interval '1 hour') stored,
 (SELECT sum(jsonb_array_length(a.context->'objectEffects')) FROM audit_logs a WHERE a.context->>'mcpOrigin'='external' AND a.created_at>=s.hour_start AND a.created_at<s.hour_start+interval '1 hour') expected,
 EXISTS(SELECT 1 FROM audit_logs a WHERE (a.mcp_stats_state IN ('repair','pending') OR (a.context->>'mcpOrigin'='external' AND a.context->>'mcpCallId' IS NOT NULL AND a.mcp_stats_state IS NULL)) AND a.created_at>=s.hour_start AND a.created_at<s.hour_start+interval '1 hour') pending,
 EXISTS(SELECT 1 FROM mcp_stat_calls c JOIN mcp_stat_tool_periods p ON p.tool_key=c.tool_key AND p.access_kind='write' AND p.available_from<=c.started_at AND (p.available_to IS NULL OR p.available_to>c.started_at) WHERE c.outcome='success' AND c.started_at>=s.hour_start AND c.started_at<s.hour_start+interval '1 hour' AND NOT EXISTS(SELECT 1 FROM audit_logs a WHERE a.context->>'mcpCallId'=c.call_id::text)) unverified
 FROM source s)
 INSERT INTO mcp_stat_coverage(stream,scope,hour_start,status,expected_count,stored_count,reason)
 SELECT 'changes','all',hour_start,CASE WHEN pending OR unverified THEN 'unknown' WHEN stored=coalesce(expected,0) AND calls_status='complete' THEN 'complete' ELSE 'delayed' END,expected,stored,'audit reconciliation' FROM totals
 ON CONFLICT(stream,scope,hour_start) DO UPDATE SET status=excluded.status,expected_count=excluded.expected_count,stored_count=excluded.stored_count,checked_at=now()`).Error
}
func clean(ctx context.Context, db *gorm.DB) error {
	for _, pair := range [][2]string{{"mcp_stat_calls", "started_at"}, {"mcp_stat_object_changes", "changed_at"}} {
		if e := db.WithContext(ctx).Exec("DELETE FROM " + pair[0] + " WHERE ctid IN (SELECT ctid FROM " + pair[0] + " WHERE " + pair[1] + " < (date_trunc('day',now() AT TIME ZONE 'Asia/Taipei')-interval '90 days') AT TIME ZONE 'Asia/Taipei' LIMIT 5000)").Error; e != nil {
			return e
		}
	}
	return nil
}
func maintain(ctx context.Context, db *gorm.DB, last *time.Time) {
	if time.Since(*last) < time.Minute {
		return
	}
	short, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if reconcile(short, db) == nil {
		_ = clean(short, db)
	}
	*last = time.Now()
}

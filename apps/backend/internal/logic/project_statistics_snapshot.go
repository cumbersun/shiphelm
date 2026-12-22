package logic

import (
	"context"
	"encoding/json"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"gateai_aicp/apps/backend/internal/ctxkey"
)

// Read entity fields from one SQL snapshot. Its visible Bug IDs also scope the Mongo event query.
func (l *SearchQueryLogic) ProjectStatisticsSnapshot(project, space string) (json.RawMessage, error) {
	if _, ok := ctxkey.GetListScope(l.ctx); !ok && !IsSystemAdminFromCtx(l.ctx) {
		return nil, ErrPermSpaceRead
	}
	q := &QuerySearchRequest{SpaceID: space}
	reqIDs, err := l.visibleEntityIDs("requirement", q)
	if err != nil {
		return nil, err
	}
	bugIDs, err := l.visibleEntityIDs("bug", q)
	if err != nil {
		return nil, err
	}
	var result []byte
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Raw(`
WITH req AS MATERIALIZED (
 SELECT r.id,r.requirement_no AS code,r.title,r.priority,upper(r.status) AS status,
 r.created_at AS created,r.completed_at AS completed,r.released_date AS plan,r.released_at AS released,
 r.template_id AS "templateId", coalesce(nullif(r.template_name_snapshot,''),rt.name) AS template,
 r.info_review_client_types AS clients,r.lead_business_id AS "leadBusinessId",
 coalesce(nullif(lb.name,''), (SELECT p.business_name FROM parent_business_info p WHERE r.lead_business_id IS NOT NULL AND (p.business_id::text=r.lead_business_id::text OR p.id::text=r.lead_business_id::text) ORDER BY p.date_updated DESC LIMIT 1)) AS "leadBusiness",
 ARRAY(SELECT DISTINCT ro.name FROM requirement_participants rp JOIN roles ro ON ro.id=rp.role_id AND ro.deleted_at IS NULL
       WHERE rp.requirement_id=r.id AND rp.deleted_at IS NULL AND upper(coalesce(rp.member_type,'')) <> 'WATCHER' ORDER BY ro.name) AS roles,
 coalesce(n.title,r.current_phase_code,'') AS phase
 FROM requirements r LEFT JOIN requirement_templates rt ON rt.id=r.template_id AND rt.deleted_at IS NULL
 LEFT JOIN business lb ON lb.id=r.lead_business_id AND lb.deleted_at IS NULL
 LEFT JOIN requirement_nodes n ON n.requirement_id=r.id AND n.id::text=r.current_visible_node_id::text AND n.deleted_at IS NULL
 WHERE r.project_id=? AND r.deleted_at IS NULL AND r.id IN (?)
), task AS (
 SELECT w.id,w.work_item_no::text AS code,w.title,w.status,w.requirement_id AS requirement,
 w.estimate_days AS estimate,w.started_at AS started,w.completed_at AS completed,coalesce(ph.phase_name,tn.title) AS phase,
 w.assignee_user_id AS owner,u.username AS name,u.avatar_url AS avatar,
 (w.planned_start_at AT TIME ZONE 'Asia/Shanghai')::date AS start,
 (w.planned_end_at AT TIME ZONE 'Asia/Shanghai')::date AS due
 FROM work_items w JOIN req ON req.id::text=w.requirement_id::text
 LEFT JOIN requirement_nodes tn ON tn.requirement_id=req.id AND tn.id::text=w.requirement_node_id AND tn.deleted_at IS NULL
 LEFT JOIN requirement_phases ph ON ph.id=tn.requirement_phase_id AND ph.deleted_at IS NULL
 LEFT JOIN users u ON u.id::text=w.assignee_user_id::text AND u.deleted_at IS NULL
 WHERE w.deleted_at IS NULL AND w.work_item_type='requirement'
), bug AS MATERIALIZED (
 SELECT b.id,b.bug_no AS code,b.title,b.status,b.created_at AS created,b.resolved_at AS resolved,b.discovery_phase AS phase,
 b.discoverer_id AS finder,fu.username AS "finderName",fu.avatar_url AS "finderAvatar",
 coalesce(ec.cn_value,b.bug_type) AS type,b.primary_business_id AS "businessId",
 coalesce(nullif(biz.name,''), (SELECT p.business_name FROM parent_business_info p WHERE p.business_id::text=b.primary_business_id::text OR p.id::text=b.primary_business_id::text ORDER BY p.date_updated DESC LIMIT 1)) AS business,
 b.severity,req.id AS requirement,(b.requirement_id IS NOT NULL) AS linked
 FROM bugs b LEFT JOIN users fu ON fu.id::text=b.discoverer_id::text AND fu.deleted_at IS NULL
 LEFT JOIN business biz ON biz.id::text=b.primary_business_id::text AND biz.deleted_at IS NULL
 LEFT JOIN enum_configs ec ON ec.entity_type='bug' AND ec.field_key='bugType' AND ec.item_key=b.bug_type
 LEFT JOIN req ON req.id=b.requirement_id
 WHERE b.deleted_at IS NULL AND (b.project_id=? OR (b.project_id IS NULL AND req.id IS NOT NULL)) AND b.id IN (?)
), handlers AS (
 SELECT DISTINCT bw.bug_id AS bug,w.assignee_user_id AS owner,u.username AS name,u.avatar_url AS avatar
 FROM bug JOIN bug_work_items bw ON bw.bug_id=bug.id
 JOIN work_items w ON w.id=bw.work_item_id AND w.deleted_at IS NULL
 LEFT JOIN users u ON u.id::text=w.assignee_user_id::text AND u.deleted_at IS NULL
 WHERE w.assignee_user_id IS NOT NULL
)
SELECT json_build_object('today',(now() AT TIME ZONE 'Asia/Shanghai')::date,'space',?::text,
 'requirements',coalesce((SELECT json_agg(req ORDER BY code,id) FROM req),'[]'),
 'tasks',coalesce((SELECT json_agg(task ORDER BY code,id) FROM task WHERE lower(status) IN ('pending','in_progress')),'[]'),
 'otherTasks',coalesce((SELECT json_agg(task ORDER BY code,id) FROM task WHERE lower(status) NOT IN ('pending','in_progress')),'[]'),
 'bugs',coalesce((SELECT json_agg(bug ORDER BY code,id) FROM bug),'[]'),
 'handlers',coalesce((SELECT json_agg(handlers ORDER BY bug,owner) FROM handlers),'[]'))`, project, reqIDs, project, bugIDs, space).Row().Scan(&result)
	if err != nil {
		return nil, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(result, &fields); err != nil {
		return nil, err
	}
	var bugs []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(fields["bugs"], &bugs); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(bugs))
	for _, b := range bugs {
		ids = append(ids, b.ID)
	}
	var today string
	if len(ids) > 0 {
		if err := json.Unmarshal(fields["today"], &today); err != nil {
			return nil, err
		}
	}
	events, err := projectResolutionEvents(l.ctx, l.svcCtx.MongoDB, ids, today)
	if err != nil {
		logx.WithContext(l.ctx).Errorf("read project statistics resolution events: %v", err)
	}
	// null signals unavailable history. An empty array means a successful read.
	fields["resolutionEvents"], err = json.Marshal(events)
	if err != nil {
		return nil, err
	}
	return json.Marshal(fields)
}

type projectResolutionEvent struct {
	ID  string    `bson:"event_id" json:"id"`
	Bug string    `bson:"object_id" json:"bug"`
	At  time.Time `bson:"occurred_at" json:"at"`
}

func projectResolutionEvents(ctx context.Context, db *mongo.Database, bugIDs []string, today string) ([]projectResolutionEvent, error) {
	events := []projectResolutionEvent{}
	if len(bugIDs) == 0 {
		return events, nil
	}
	if db == nil {
		return nil, ErrActivityStoreNotConfigured
	}
	day, err := time.ParseInLocation(time.DateOnly, today, time.FixedZone("UTC+8", 8*60*60))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	query := bson.M{
		"object_type": "bug", "object_id": bson.M{"$in": bugIDs}, "event_type": "bug_status_changed",
		"occurred_at":    bson.M{"$gte": day.AddDate(0, 0, -29), "$lt": day.AddDate(0, 0, 1)},
		"detail.changes": bson.M{"$elemMatch": bson.M{"field": "status", "new_value": "resolved", "old_value": bson.M{"$ne": "resolved"}}},
	}
	projection := bson.M{"_id": 0, "event_id": 1, "object_id": 1, "occurred_at": 1}
	cur, err := db.Collection(activityEventsCollection).Find(ctx, query, options.Find().SetProjection(projection))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	if err = cur.All(ctx, &events); err != nil {
		return nil, err
	}
	return events, nil
}

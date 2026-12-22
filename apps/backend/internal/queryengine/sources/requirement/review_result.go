package requirement

import (
	"fmt"
	"strings"

	"gateai_aicp/apps/backend/internal/queryengine"
)

// ReviewResultResolver projects the same visible external-review tasks as
// logic.resolveRequirementReviewResult. Search, groups and list DTOs share this
// one-row-per-requirement projection; it never changes lifecycle state.
type ReviewResultResolver struct{}

func (ReviewResultResolver) Resolve(ctx queryengine.ResolveContext) (*queryengine.ResolvedField, error) {
	alias := strings.TrimSpace(ctx.ResourceAlias)
	if alias == "" {
		alias = "r"
	}
	return &queryengine.ResolvedField{
		Expression: "req_review_result.value",
		Joins: []queryengine.Join{{
			Type: "LEFT", Alias: "req_review_result", On: "TRUE",
			Table: fmt.Sprintf(`LATERAL (
 WITH active_roles AS (
   SELECT UPPER(BTRIM(value)) AS role_key
   FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof(%[1]s.extra #> '{lifecycle,enabledRoleKeys}') = 'array'
     THEN %[1]s.extra #> '{lifecycle,enabledRoleKeys}' ELSE '[]'::jsonb END) enabled(value)
   WHERE BTRIM(value) <> ''
   UNION
   SELECT UPPER(BTRIM(ro.role_key)) FROM requirement_participants participant
   JOIN roles ro ON ro.id = participant.role_id
   WHERE participant.requirement_id = %[1]s.id AND participant.deleted_at IS NULL
     AND COALESCE(participant.user_id::text, '') <> '' AND COALESCE(participant.member_type, '') <> 'WATCHER'
     AND BTRIM(ro.role_key) <> ''
 ), review_nodes AS (
   SELECT rn.id, rn.status FROM requirement_nodes rn
   JOIN requirement_phases phase ON phase.id = rn.requirement_phase_id AND phase.deleted_at IS NULL
   WHERE rn.requirement_id = %[1]s.id AND rn.deleted_at IS NULL AND phase.phase_code = 'REVIEW'
     AND (COALESCE(rn.skip_task_generation, false) OR NOT EXISTS (SELECT 1 FROM active_roles)
       OR EXISTS (
         SELECT 1 FROM roles node_role JOIN active_roles active ON active.role_key = UPPER(BTRIM(node_role.role_key))
         WHERE node_role.id = rn.role_id OR node_role.id::text IN (
           SELECT rule ->> 'roleId' FROM jsonb_array_elements(CASE WHEN jsonb_typeof(rn.default_task_rules) = 'array'
             THEN rn.default_task_rules ELSE '[]'::jsonb END) rule
         )
       ))
 )
 SELECT CASE WHEN BOOL_OR(wi.review_result = 'failed') THEN 'failed'
   WHEN COUNT(*) = 0 OR BOOL_OR(wi.id IS NULL OR wi.review_result IS DISTINCT FROM 'passed') THEN 'unreviewed'
   ELSE 'passed' END AS value
 FROM review_nodes rn LEFT JOIN work_items wi ON wi.requirement_node_id = rn.id::text
   AND wi.requirement_id = %[1]s.id::text AND wi.deleted_at IS NULL
   AND wi.work_item_type = 'requirement' AND wi.task_kind = 'operation' AND wi.task_sub_type = 'review'
   AND LOWER(BTRIM(COALESCE(rn.status, ''))) <> 'skipped'
 )`, alias),
		}},
	}, nil
}

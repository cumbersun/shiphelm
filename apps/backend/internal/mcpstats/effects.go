package mcpstats

import (
	"context"
	"reflect"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
)

type callKey struct{}

func WithCall(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, callKey{}, id)
}
func CallID(ctx context.Context) string { s, _ := ctx.Value(callKey{}).(string); return s }

type Effect struct {
	Scope     string                    `json:"scope_key"`
	Type      string                    `json:"object_type"`
	ID        string                    `json:"object_id"`
	Number    string                    `json:"object_number"`
	Title     string                    `json:"title_at_change"`
	Operation string                    `json:"operation"`
	Fields    []types.AgentChangeRecord `json:"field_changes"`
}

func Effects(kind, id, intent, action string, r *types.AgentActionResponse) ([]Effect, bool) {
	effects := []Effect{}
	makeEffect := func(kind, id, num, title, op string) Effect {
		return Effect{"platform", kind, id, num, title, op, []types.AgentChangeRecord{}}
	}
	switch result := r.Result.(type) {
	case types.AgentBugBatchCreateResult:
		for _, v := range result.Created {
			effects = append(effects, makeEffect("BUG", v.ID, v.BugNo, v.Title, "create"))
		}
		return effects, true
	case types.AgentRequirementBatchCreateResult:
		for _, v := range result.Created {
			effects = append(effects, makeEffect("REQUIREMENT", v.ID, v.RequirementNo, v.Title, "create"))
		}
		return effects, true
	}
	// Numeric and UUID entity IDs of these resources are platform-wide. Unknown namespaces require explicit identity.
	if id == "" || kind == "" {
		return nil, false
	}
	values, _ := r.Result.(map[string]any)
	title, _ := values["title"].(string)
	number := ""
	if key := map[string]string{"REQUIREMENT": "requirement_no", "BUG": "bug_no"}[kind]; key != "" {
		number, _ = values[key].(string)
	}
	// Intents such as activity.create or artifact.delete act on something attached to this object.
	// Their result describes the attachment, and the object itself is only edited.
	owner, _, _ := strings.Cut(intent, ".")
	attached := false
	switch owner {
	case "activity", "artifact", "comment", "document", "message":
		attached = !strings.EqualFold(owner, kind)
	}
	if attached {
		title, number = "", ""
	}
	op := "edit"
	for _, name := range []string{"create", "delete", "archive", "transition"} {
		if intent == strings.ToLower(kind)+"."+name || action == "AGENT_"+kind+"_"+strings.ToUpper(name) {
			op = name
			break
		}
	}
	verb := intent[strings.LastIndex(intent, ".")+1:]
	attachedWrite := attached && (verb == "create" || verb == "delete" || verb == "archive" || verb == "transition")
	if strings.Contains(intent, "remind") || strings.Contains(intent, "notify") {
		return effects, true
	}
	effect := makeEffect(kind, id, number, title, op)
	children := make(map[string]int)
	for _, v := range r.ChangeRecords {
		if reflect.DeepEqual(v.Before, v.After) {
			continue
		}
		parts := strings.Split(v.Field, ".")
		field := parts[len(parts)-1]
		switch field {
		case "status", "priority", "assignee", "assignee_id", "owner_id", "owner_user_id", "assignee_user_id", "owner_user_ids", "title", "stage", "severity":
		default:
			v.Before = nil
			v.After = nil // record only the field name for descriptions and complex values
		}
		if len(parts) == 3 && parts[0] == "work_items" && validID(parts[1]) {
			pos, exists := children[parts[1]]
			if !exists {
				pos = len(effects)
				children[parts[1]] = pos
				effects = append(effects, makeEffect("WORK_ITEM", parts[1], "", "", "edit"))
			}
			effects[pos].Fields = append(effects[pos].Fields, v)
			continue
		}
		effect.Fields = append(effect.Fields, v)
	}
	if len(effect.Fields) == 0 && op == "edit" && !attachedWrite {
		return effects, len(effects) > 0 || (r.ChangeRecords != nil && (intent == "bug.update" || intent == "requirement.update"))
	}
	return append(effects, effect), true
}

const unclaimed = "context->>'mcpOrigin'='external' AND context->>'mcpCallId' IS NOT NULL AND mcp_stats_state IS NULL"

// Process claims, locks and projects the same source rows in one transaction; a crash leaves them eligible.
func Process(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// New external audits carry no state yet. Feedback receipts are immutable and never external.
		if e := tx.Exec(`UPDATE audit_logs SET mcp_stats_state=CASE WHEN jsonb_typeof(context->'objectEffects')='array' THEN 'pending' ELSE 'repair' END,
 mcp_stats_next_at=now(),mcp_stats_attempts=0 WHERE id IN (SELECT id FROM audit_logs WHERE ` + unclaimed + `
 AND NOT (resource_type='FEEDBACK' AND coalesce(context->>'recordKind','')='feedback_mutation') ORDER BY created_at LIMIT 256 FOR UPDATE SKIP LOCKED)`).Error; e != nil {
			return e
		}
		var rows []struct{ ID string }
		if e := tx.Raw("SELECT id FROM audit_logs WHERE mcp_stats_state='pending' AND mcp_stats_next_at<=now() ORDER BY mcp_stats_next_at,id LIMIT 64 FOR UPDATE SKIP LOCKED").Scan(&rows).Error; e != nil {
			return e
		}
		for _, row := range rows {
			err := tx.Transaction(func(tx *gorm.DB) error {
				if e := tx.Exec(`INSERT INTO mcp_stat_object_changes(action_id,scope_key,object_type,object_id,call_id,audit_id,actor_id,changed_at,operation,object_number,title_at_change,field_changes)
 SELECT a.context->>'actionId',e.scope_key,e.object_type,e.object_id,(a.context->>'mcpCallId')::uuid,a.id,a.actor_id,a.created_at,e.operation,e.object_number,e.title_at_change,e.field_changes
 FROM audit_logs a CROSS JOIN LATERAL jsonb_to_recordset(a.context->'objectEffects') e(scope_key text,object_type text,object_id text,operation text,object_number text,title_at_change text,field_changes jsonb)
 WHERE a.id=? ON CONFLICT DO NOTHING`, row.ID).Error; e != nil {
					return e
				}
				if e := tx.Exec("UPDATE audit_logs SET mcp_stats_state='complete' WHERE id=?", row.ID).Error; e != nil {
					return e
				}
				return nil
			})
			if err != nil {
				if e := tx.Exec(`UPDATE audit_logs SET mcp_stats_attempts=coalesce(mcp_stats_attempts,0)+1,
                 mcp_stats_state=CASE WHEN coalesce(mcp_stats_attempts,0)>=4 THEN 'repair' ELSE 'pending' END,
                 mcp_stats_next_at=now()+interval '30 seconds'*(1+coalesce(mcp_stats_attempts,0)) WHERE id=?`, row.ID).Error; e != nil {
					return e
				}
			}
		}
		return nil
	})
}
func Run(ctx context.Context, db *gorm.DB) {
	if db == nil {
		return
	}
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	var last time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			var ready bool
			if db.WithContext(ctx).Raw("SELECT to_regclass('mcp_stat_calls') IS NOT NULL").Scan(&ready).Error == nil && ready {
				_ = Process(ctx, db)
				maintain(ctx, db, &last)
			}
		}
	}
}

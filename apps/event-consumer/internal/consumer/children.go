package consumer

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"gateai_aicp/apps/event-consumer/internal/model"
	"gateai_aicp/apps/event-consumer/internal/topology"

	"gorm.io/gorm"
)

// EmitChildrenHandler handles emitChildren: after processing a parent event,
// queries child tables and generates child events.
type EmitChildrenHandler struct {
	db           *gorm.DB
	topology     *topology.Topology
	processEvent func(context.Context, model.RequestEvent, *topology.RouteMatch) error
}

// NewEmitChildrenHandler creates a new handler.
func NewEmitChildrenHandler(
	db *gorm.DB,
	t *topology.Topology,
	processEvent func(context.Context, model.RequestEvent, *topology.RouteMatch) error,
) *EmitChildrenHandler {
	return &EmitChildrenHandler{db: db, topology: t, processEvent: processEvent}
}

// Process checks if a route has emitChildren and generates child events.
func (h *EmitChildrenHandler) Process(ctx context.Context, parentEvent WriteParams) error {
	if len(parentEvent.RouteCfg.EmitChildren) == 0 {
		return nil
	}

	var firstErr error
	for _, childType := range parentEvent.RouteCfg.EmitChildren {
		if err := h.emitChildEvents(ctx, parentEvent, childType); err != nil {
			log.Printf("emit children for %s (%s): %v", parentEvent.AggregateType, childType, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}

	return firstErr
}

func (h *EmitChildrenHandler) emitChildEvents(ctx context.Context, parent WriteParams, childType string) error {
	// Find the child resource config.
	resCfg, ok := h.topology.Resources[childType]
	if !ok {
		return nil
	}

	// Find the children config in the parent resource.
	for _, child := range parent.ResourceCfg.Children {
		if child.EntityType != childType {
			continue
		}
		emitProfile := parent.RouteCfg.EmitProfile
		if emitProfile == "" {
			emitProfile = parent.RouteCfg.PayloadProfile
		}
		if child.WhenProfile != "" && child.WhenProfile != emitProfile {
			continue
		}
		if child.WhenRequestField != "" &&
			!requestHasField(parent.RequestEvent.RequestBody, child.WhenRequestField) {
			continue
		}

		// Build WHERE clause from child.Where expression.
		whereClause, whereVal := resolveChildWhere(child.Where, parent)
		if whereClause == "" {
			continue
		}

		// Query child records.
		var records []map[string]any
		query := h.db.Table(child.Table).Where(whereClause, whereVal)
		orderColumn := "created_at"
		if child.Relation != nil {
			relation := child.Relation
			query = query.
				Distinct(child.Table + ".*").
				Joins(
					"JOIN " + relation.Table + " ON " + relation.Table + "." + relation.ChildColumn +
						" = " + child.Table + ".id",
				)
			if relation.ActiveOnly {
				query = query.Where(relation.Table + ".deleted_at IS NULL")
			}
			orderColumn = child.Table + ".created_at"
		}
		query = query.Order(orderColumn + " ASC")
		if child.ChangedAt != "" &&
			!parent.RequestEvent.CreatedAt.IsZero() &&
			!parent.RequestEvent.CompletedAt.IsZero() {
			query = query.Where(
				child.ChangedAt+" BETWEEN ? AND ?",
				parent.RequestEvent.CreatedAt,
				parent.RequestEvent.CompletedAt,
			)
		}

		if err := query.Find(&records).Error; err != nil {
			return err
		}

		if len(records) == 0 {
			continue
		}

		log.Printf("emitting %d %s children events for %s %s",
			len(records), childType, parent.AggregateType, parent.AggregateID)

		for _, record := range records {
			// Build child response body from forwardFields.
			// Empty forwardFields = forward entire record.
			childResp := buildChildResponseBody(record, child.ForwardFields)
			// Synthetic parent fields let child resources expose why a full
			// snapshot was rebuilt without coupling their builders to HTTP paths.
			childResp["parent_aggregate_type"] = parent.AggregateType
			childResp["parent_aggregate_id"] = parent.AggregateID
			childRespJSON := ""
			if len(childResp) > 0 {
				b, _ := json.Marshal(childResp)
				childRespJSON = string(b)
			}

			// Extract child aggregate_id from the constructed response body
			// using the child resource's extractor config.
			childEvt := model.RequestEvent{ResponseBody: childRespJSON}
			childRoute := &topology.RouteConfig{
				Event:          child.Event,
				VersionSource:  child.VersionSource,
				PayloadProfile: child.PayloadProfile,
			}
			if child.EventByChange {
				childRoute.Event, childRoute.PayloadProfile = childChangeEvent(
					record,
					parent.RequestEvent.CreatedAt,
					parent.RequestEvent.CompletedAt,
				)
			}
			childID, err := ExtractResourceID(childEvt, childRoute, resCfg)
			if err != nil || childID == "" {
				// Fallback: try "id" column directly.
				childID = toString(record["id"])
				if childID == "" {
					continue
				}
			}
			if _, ok := childResp["id"]; !ok {
				childResp["id"] = childID
				b, _ := json.Marshal(childResp)
				childRespJSON = string(b)
			}

			// Re-run the complete child pipeline with the child row as response:
			// extraction -> payload/lookups -> builder -> objects -> outbox.
			childRequestEvent := parent.RequestEvent
			childRequestEvent.Method = "POST"
			childRequestEvent.ResponseBody = childRespJSON
			match := &topology.RouteMatch{
				Resource:    childType,
				ResourceCfg: resCfg,
				RouteCfg:    childRoute,
			}
			if err := h.processEvent(ctx, childRequestEvent, match); err != nil {
				log.Printf("write child outbox %s %s: %v", childType, childID, err)
				return err
			}
		}
	}

	return nil
}

func requestHasField(raw, field string) bool {
	if raw == "" || field == "" {
		return false
	}
	var values map[string]any
	if json.Unmarshal([]byte(raw), &values) != nil {
		return false
	}
	if arguments, isAgent := agentEnvelopeArguments(values); isAgent {
		values = arguments
	}
	_, ok := values[field]
	return ok
}

// childChangeEvent reconstructs the operation for rows touched by one request.
// It is used for APIs (for example bug assignee changes) that create, restore,
// update, and soft-delete related rows in a single call.
func childChangeEvent(record map[string]any, requestStarted, requestCompleted time.Time) (string, string) {
	if hasValue(record["deleted_at"]) {
		return "deleted", "deleted"
	}
	if createdAt, ok := valueTime(record["created_at"]); ok &&
		!requestStarted.IsZero() &&
		!requestCompleted.IsZero() &&
		!createdAt.Before(requestStarted) &&
		!createdAt.After(requestCompleted) {
		return "created", ""
	}
	return "updated", ""
}

func hasValue(value any) bool {
	if value == nil {
		return false
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) != ""
	case []byte:
		return len(typed) > 0
	case time.Time:
		return !typed.IsZero()
	default:
		return true
	}
}

func valueTime(value any) (time.Time, bool) {
	switch typed := value.(type) {
	case time.Time:
		return typed, true
	case *time.Time:
		return *typed, typed != nil
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00"} {
			if parsed, err := time.Parse(layout, typed); err == nil {
				return parsed, true
			}
		}
	}
	return time.Time{}, false
}

// buildChildResponseBody builds a response body map for a child record.
// If forwardFields is empty, the entire record is returned.
// Otherwise only the specified fields are included.
func buildChildResponseBody(child map[string]any, forwardFields []string) map[string]any {
	if len(forwardFields) == 0 {
		return child
	}
	result := make(map[string]any, len(forwardFields))
	for _, f := range forwardFields {
		if v, ok := child[f]; ok {
			result[f] = v
		}
	}
	return result
}

func toString(v any) string {
	switch value := v.(type) {
	case string:
		return value
	case []byte:
		return string(value)
	case int, int32, int64, uint, uint32, uint64:
		return fmt.Sprint(value)
	default:
		return ""
	}
}

// resolveChildWhere parses a child.Where expression and returns (sqlClause, value).
// Supports: "column = @aggregateId", "column = $.field", "column = ? AND status != 'deleted'".
func resolveChildWhere(expr string, parent WriteParams) (string, any) {
	if expr == "" {
		return "", nil
	}

	// Parse simple expressions: "column = @target" or "column = $.field".
	// Split on first '=' to get left (column) and right (reference).
	parts := strings.SplitN(expr, "=", 2)
	if len(parts) != 2 {
		return expr, nil
	}

	col := strings.TrimSpace(parts[0])
	ref := strings.TrimSpace(parts[1])

	// @xxx → extract target variable from parent context.
	// The target name comes from extractor.target (default "aggregateId").
	if strings.HasPrefix(ref, "@") {
		targetName := strings.TrimPrefix(ref, "@")
		if v, ok := parent.ContextVars[targetName]; ok {
			return col + " = ?", v
		}
		return "", nil
	}

	// $.field → extract from payload.
	if strings.HasPrefix(ref, "$.") {
		fieldName := strings.TrimPrefix(ref, "$.")
		if v, ok := parent.Payload[fieldName]; ok {
			return col + " = ?", v
		}
		return "", nil
	}

	// Fallback: treat ref as literal value.
	return col + " = ?", ref
}

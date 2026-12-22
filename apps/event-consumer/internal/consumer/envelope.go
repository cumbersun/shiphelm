package consumer

import "gateai_aicp/apps/event-consumer/internal/model"
import (
	"strings"
	"time"

	"gateai_aicp/apps/event-consumer/internal/topology"
)

type eventEnvelope struct {
	EventID    string         `json:"eventId"`
	EventType  string         `json:"eventType"`
	OccurredAt string         `json:"occurredAt"`
	Source     map[string]any `json:"source"`
	Actor      map[string]any `json:"actor"`
	Scope      map[string]any `json:"scope"`
	Object     map[string]any `json:"object"`
	Payload    map[string]any `json:"payload"`
	Links      map[string]any `json:"links,omitempty"`
}

func buildEnvelope(
	eventID string,
	eventType string,
	aggregateType string,
	aggregateID string,
	objectType string,
	objectID string,
	version int64,
	occurredAt time.Time,
	env string,
	payload map[string]any,
	resource *topology.ResourceConfig,
	requestEvent model.RequestEvent,
) eventEnvelope {
	scope := buildScope(aggregateType, aggregateID, payload)
	links := make(map[string]any)
	for _, field := range []string{"artifactUrl", "downloadUrl", "sourceUrl", "requirementUrl", "projectUrl"} {
		if value := nonEmptyString(payload[field]); value != "" {
			links[field] = value
		}
	}
	if resource != nil {
		for _, field := range resource.ScopeFields {
			if value, exists := payload[field]; exists && value != nil {
				scope[field] = value
			}
		}
		for _, link := range resource.Links {
			if id := nonEmptyString(payload[link.IDField]); id != "" {
				links[link.Name] = map[string]any{"type": link.Type, "id": id}
			}
		}
	}
	actor := map[string]any{"type": "system", "name": "Codrive 系统"}
	if requestEvent.UserID != "" {
		actor = map[string]any{"type": "user", "id": requestEvent.UserID, "name": requestEvent.Username}
	}
	return eventEnvelope{
		EventID:    eventID,
		EventType:  eventType,
		OccurredAt: occurredAt.UTC().Format(time.RFC3339Nano),
		Source: map[string]any{
			"provider":    "codrive",
			"environment": env,
			"version":     "1",
		},
		Actor: actor,
		Scope: scope,
		Object: map[string]any{
			"type":    objectType,
			"id":      objectID,
			"version": version,
		},
		Payload: payload,
		Links:   links,
	}
}

func buildScope(aggregateType, aggregateID string, payload map[string]any) map[string]any {
	scope := make(map[string]any)
	fieldNames := []string{
		"spaceId",
		"projectId",
		"requirementId",
		"nodeId",
		"taskId",
		"workItemId",
		"bugId",
		"artifactId",
	}
	for _, field := range fieldNames {
		if value := nonEmptyString(payload[field]); value != "" {
			scope[field] = value
		}
	}
	if value := nonEmptyString(payload["requirementNodeId"]); value != "" {
		scope["nodeId"] = value
	}
	if metadata, ok := payload["metadata"].(map[string]any); ok {
		metadataFields := map[string]string{
			"codriveSpaceId":       "spaceId",
			"codriveProjectId":     "projectId",
			"codriveRequirementId": "requirementId",
			"codriveNodeId":        "nodeId",
			"codriveTaskId":        "taskId",
			"codriveWorkItemId":    "workItemId",
			"codriveBugId":         "bugId",
			"codriveArtifactId":    "artifactId",
		}
		for source, target := range metadataFields {
			if _, exists := scope[target]; exists {
				continue
			}
			if value := nonEmptyString(metadata[source]); value != "" {
				scope[target] = value
			}
		}
	}
	if field := scopeFieldForAggregate(aggregateType); field != "" && aggregateID != "" {
		scope[field] = aggregateID
	}
	return scope
}

func scopeFieldForAggregate(aggregateType string) string {
	switch aggregateType {
	case "space":
		return "spaceId"
	case "project":
		return "projectId"
	case "requirement":
		return "requirementId"
	case "node":
		return "nodeId"
	case "task":
		return "taskId"
	case "work_item":
		return "workItemId"
	case "bug":
		return "bugId"
	case "artifact":
		return "artifactId"
	default:
		return ""
	}
}

func primaryScope(scope map[string]any) (string, string) {
	for _, item := range []struct {
		field     string
		scopeType string
	}{
		{"projectId", "project"},
		{"spaceId", "space"},
		{"requirementId", "requirement"},
	} {
		if value := nonEmptyString(scope[item.field]); value != "" {
			return item.scopeType, value
		}
	}
	return "global", ""
}

func nonEmptyString(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(text)
}

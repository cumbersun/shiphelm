package consumer

import (
	"encoding/json"
	"strings"
	"unicode"

	"gateai_aicp/apps/event-consumer/internal/topology"
)

// DetermineEventType determines the event type from the HTTP method and route config.
func DetermineEventType(method string, route *topology.RouteConfig, res *topology.ResourceConfig) string {
	// 1. Route-level event override.
	if route.Event != "" {
		if eventType, ok := res.Events[route.Event]; ok {
			return eventType
		}
		if strings.Contains(route.Event, ".") {
			return route.Event
		}
		return res.EntityType + "." + camelToSnake(route.Event)
	}

	// 2. Default convention: POST → created, PATCH → updated, DELETE → deleted.
	switch strings.ToUpper(method) {
	case "POST":
		if evt, ok := res.Events["created"]; ok {
			return evt
		}
	case "PATCH", "PUT":
		if evt, ok := res.Events["updated"]; ok {
			return evt
		}
	case "DELETE":
		if evt, ok := res.Events["deleted"]; ok {
			return evt
		}
	}

	// 3. Fallback: construct from resource events map.
	if len(res.Events) == 1 {
		for _, evt := range res.Events {
			return evt
		}
	}

	return "unknown.event"
}

// EventSelectorPayload chooses the source used only for operation selection.
// Payload construction still uses response/request/database fallbacks.
func EventSelectorPayload(
	route *topology.RouteConfig,
	requestBody string,
	responseBody string,
	payload map[string]any,
) map[string]any {
	if route == nil || route.EventSelector == nil {
		return payload
	}
	raw := ""
	switch route.EventSelector.Source {
	case "request":
		raw = requestBody
	case "response":
		raw = responseBody
	default:
		return payload
	}
	var values map[string]any
	if json.Unmarshal([]byte(raw), &values) != nil {
		return map[string]any{}
	}
	if data, ok := values["data"].(map[string]any); ok {
		return data
	}
	if arguments, ok := agentEnvelopeArguments(values); ok {
		return arguments
	}
	return values
}

// agentEnvelopeArguments 解开 Agent（MCP）写请求的信封。
//
// Agent 的请求体外层只有 arguments 与 mcp_context 两个键，业务字段全在 arguments 里。
// 不解这一层，"传了 status 才算状态变更"这类按字段存在性判断的规则在 Agent 路由上
// 永远读不到字段，状态变更会被降级成普通 updated——同一次变更在两条链路上事件名不一致。
// 必须同时看到 mcp_context 才下钻，避免误伤恰好带 arguments 字段的人工请求体。
func agentEnvelopeArguments(values map[string]any) (map[string]any, bool) {
	arguments, ok := values["arguments"].(map[string]any)
	if !ok {
		return nil, false
	}
	if _, isAgentEnvelope := values["mcp_context"]; !isAgentEnvelope {
		return nil, false
	}
	return arguments, true
}

// DetermineEventTypeFromPayload applies the optional declarative event selector
// after the response/request/DB payload has been assembled.
func DetermineEventTypeFromPayload(method string, route *topology.RouteConfig, res *topology.ResourceConfig, payload map[string]any) string {
	if route.EventSelector == nil {
		return DetermineEventType(method, route, res)
	}
	selector := route.EventSelector
	value, present := nestedEventSelectorValue(payload, selector.Field)
	if present {
		text := strings.TrimSpace(toString(value))
		if selected, ok := selector.Values[text]; ok {
			return resolveConfiguredEvent(selected, res)
		}
		if selector.WhenPresent != "" {
			return resolveConfiguredEvent(selector.WhenPresent, res)
		}
	}
	if selector.Default != "" {
		return resolveConfiguredEvent(selector.Default, res)
	}
	return DetermineEventType(method, route, res)
}

func resolveConfiguredEvent(configured string, res *topology.ResourceConfig) string {
	if eventType, ok := res.Events[configured]; ok {
		return eventType
	}
	if strings.Contains(configured, ".") {
		return configured
	}
	return res.EntityType + "." + camelToSnake(configured)
}

func camelToSnake(value string) string {
	var result strings.Builder
	for i, r := range value {
		if unicode.IsUpper(r) {
			if i > 0 {
				result.WriteByte('_')
			}
			result.WriteRune(unicode.ToLower(r))
			continue
		}
		result.WriteRune(r)
	}
	return result.String()
}

// A selector may address a partial-save patch without flattening business data.
func nestedEventSelectorValue(payload map[string]any, field string) (any, bool) {
	parts := strings.Split(field, ".")
	var current any = payload
	for _, part := range parts {
		object, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		value, present := object[part]
		if !present {
			return nil, false
		}
		current = value
	}
	return current, true
}

package consumer

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"gateai_aicp/apps/event-consumer/internal/topology"

	"gorm.io/gorm"
)

// BuildPayloadFromYAML constructs the payload using YAML columns/lookups/objects.
// Falls back to simple buildPayload when no columns are configured.
func BuildPayloadFromYAML(db *gorm.DB, params WriteParams) (map[string]any, error) {
	cfg := params.ResourceCfg
	if cfg == nil || len(cfg.Payload.Columns) == 0 {
		return buildPayload(params), nil
	}

	// Resolve effective column config (profile override).
	columns := cfg.Payload.Columns
	lookups := cfg.Payload.Lookups
	if profileName := params.RouteCfg.PayloadProfile; profileName != "" {
		if profile, ok := cfg.PayloadProfiles[profileName]; ok {
			if len(profile.Columns) > 0 {
				columns = profile.Columns
			}
			if len(profile.Lookups) > 0 {
				lookups = profile.Lookups
			}
		}
	}

	var payload map[string]any
	var err error
	if cfg.Payload.Builder == "activity" {
		payload = map[string]any{
			"_requestBody":  params.RequestEvent.RequestBody,
			"_responseBody": params.RequestEvent.ResponseBody,
			"_resource":     cfg.EntityType,
		}
	} else {
		payload, err = extractColumns(db, params, columns)
		if err != nil {
			return nil, err
		}
	}
	if cfg.Payload.Builder != "activity" {
		if err := applyLookups(db, payload, lookups); err != nil {
			return nil, err
		}
	}

	// Apply static fields from profile.
	if profileName := params.RouteCfg.PayloadProfile; profileName != "" {
		if profile, ok := cfg.PayloadProfiles[profileName]; ok {
			for _, sf := range profile.Static {
				payload[sf.Name] = sf.Value
			}
		}
	}

	return payload, nil
}

// extractColumns extracts specified fields from request/response data using column mappings.
func extractColumns(db *gorm.DB, params WriteParams, columns []topology.ColumnConfig) (map[string]any, error) {
	if len(columns) == 0 {
		return buildPayload(params), nil
	}

	var respData map[string]any
	if params.RequestEvent.ResponseBody != "" {
		if err := json.Unmarshal([]byte(params.RequestEvent.ResponseBody), &respData); err != nil {
			return nil, fmt.Errorf("decode response body: %w", err)
		}
	}
	respPayload := respData
	if nested, ok := respData["data"].(map[string]any); ok {
		respPayload = nested
		// Agent（MCP）写操作的响应体 data 不是对象本身，而是一层 action 信封：
		//   { ok, status, action_id, result_ref, result, change_records }
		// 对象快照在 result 里。信封自己的 status 是**这次 action 的执行状态**（succeeded/failed），
		// 与业务对象的 status 同名——直接把信封当快照，取列时 status 就会命中 "succeeded"。
		//
		// 2026-09-16 实测：经 MCP 改需求，推给下游的 requirement.updated 里
		// payload.status = "succeeded"（库里其实是 in_progress）。只有 status 中招，
		// 因为它是信封与对象之间唯一的同名字段，其余列在信封里取不到、回落查库所以都对。
		// 影响面：requirement.updated / work_item.created / bug.created，2026-09-10 起共 49 条。
		if result, ok := agentEnvelopeResult(nested); ok {
			respPayload = result
		}
	}

	var reqData map[string]any
	if params.RequestEvent.RequestBody != "" {
		if err := json.Unmarshal([]byte(params.RequestEvent.RequestBody), &reqData); err != nil {
			return nil, fmt.Errorf("decode request body: %w", err)
		}
	}

	var dbData map[string]any
	if params.ResourceCfg != nil && params.ResourceCfg.Table != "" && params.AggregateID != "" {
		err := db.Table(params.ResourceCfg.Table).
			Where("id = ?", params.AggregateID).
			Take(&dbData).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, fmt.Errorf("load %s %s: %w", params.ResourceCfg.Table, params.AggregateID, err)
		}
	}

	payload := make(map[string]any)
	for _, col := range columns {
		source := col.From
		if source == "" {
			source = col.Name
		}

		// Try response body first.
		if v, ok := respPayload[source]; ok {
			converted, err := convertColumnValue(v, col.Type)
			if err != nil {
				return nil, fmt.Errorf("convert response field %s: %w", source, err)
			}
			payload[col.Name] = converted
			continue
		}
		// Try request body fallback.
		if v, ok := reqData[source]; ok {
			converted, err := convertColumnValue(v, col.Type)
			if err != nil {
				return nil, fmt.Errorf("convert request field %s: %w", source, err)
			}
			payload[col.Name] = converted
			continue
		}
		// Fall back to the current database row. This is essential for partial
		// PATCH responses and keeps declarative resources complete.
		if v, ok := dbData[source]; ok {
			converted, err := convertColumnValue(v, col.Type)
			if err != nil {
				return nil, fmt.Errorf("convert database field %s: %w", source, err)
			}
			payload[col.Name] = converted
		}
	}

	return payload, nil
}

func convertColumnValue(value any, targetType string) (any, error) {
	switch targetType {
	case "":
		return value, nil
	case "string":
		switch typed := value.(type) {
		case nil:
			return "", nil
		case string:
			return typed, nil
		case []byte:
			return string(typed), nil
		default:
			return nil, fmt.Errorf("expected string, got %T", value)
		}
	case "stringArray":
		return convertStringArray(value)
	case "json":
		return convertJSONValue(value)
	default:
		return nil, fmt.Errorf("unsupported column type %q", targetType)
	}
}

func convertJSONValue(value any) (any, error) {
	switch typed := value.(type) {
	case nil:
		return nil, nil
	case []byte:
		return decodeJSONValue(typed)
	case string:
		return decodeJSONValue([]byte(typed))
	default:
		return value, nil
	}
}

func decodeJSONValue(value []byte) (any, error) {
	var decoded any
	if err := json.Unmarshal(value, &decoded); err != nil {
		return nil, fmt.Errorf("decode json: %w", err)
	}
	return decoded, nil
}

func convertStringArray(value any) ([]string, error) {
	switch typed := value.(type) {
	case nil:
		return []string{}, nil
	case []string:
		return append([]string(nil), typed...), nil
	case []any:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("expected string array item, got %T", item)
			}
			result = append(result, text)
		}
		return result, nil
	case []byte:
		return parsePostgresStringArray(string(typed))
	case string:
		return parsePostgresStringArray(typed)
	default:
		return nil, fmt.Errorf("expected string array, got %T", value)
	}
}

func parsePostgresStringArray(value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "{}" || value == "" {
		return []string{}, nil
	}
	if len(value) < 2 || value[0] != '{' || value[len(value)-1] != '}' {
		return nil, fmt.Errorf("invalid PostgreSQL array %q", value)
	}

	// This converter is used for uuid[] columns. UUID values cannot contain
	// commas or PostgreSQL array escape sequences, so splitting is unambiguous.
	items := strings.Split(value[1:len(value)-1], ",")
	result := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			return nil, fmt.Errorf("invalid empty PostgreSQL array item")
		}
		result = append(result, item)
	}
	return result, nil
}

// applyLookups runs SQL lookups and injects results into the payload.
// Lookups are executed in order; later lookups can reference earlier results.
func applyLookups(db *gorm.DB, payload map[string]any, lookups []topology.LookupConfig) error {
	for _, lk := range lookups {
		if lk.Table == "" || len(lk.Select) == 0 || lk.Where == "" {
			continue
		}
		if !fieldConditionMatches(payload, lk.When) {
			continue
		}

		whereVal := resolveLookupRef(lk.Where, payload)
		if isEmptyPayloadValue(whereVal) {
			continue
		}
		query := db.Table(lk.Table).Where(whereTemplate(lk.Where), whereVal)
		for _, filter := range lk.Filters {
			switch {
			case filter.IsNull:
				query = query.Where(filter.Column + " IS NULL")
			case filter.NotNull:
				query = query.Where(filter.Column + " IS NOT NULL")
			case filter.Equals != nil:
				query = query.Where(filter.Column+" = ?", filter.Equals)
			}
		}
		if lk.OrderBy != "" {
			order := strings.ToUpper(strings.TrimSpace(lk.Order))
			if order == "" {
				order = "ASC"
			}
			query = query.Order(lk.OrderBy + " " + order)
		}
		if lk.Limit > 0 {
			query = query.Limit(lk.Limit)
		}

		if lk.AsObjects {
			columns := uniqueLookupColumns(lk.Select)
			var records []map[string]any
			if err := query.Select(strings.Join(columns, ", ")).Find(&records).Error; err != nil {
				return fmt.Errorf("lookup %s: %w", lk.Table, err)
			}
			items := make([]map[string]any, 0, len(records))
			for _, record := range records {
				item, err := buildLookupObject(record, lk.Select)
				if err != nil {
					return fmt.Errorf("lookup %s: %w", lk.Table, err)
				}
				items = append(items, item)
			}
			payload[lk.Output] = items
			continue
		}

		if lk.AsArray {
			// Array lookup: use the first select field's From column.
			col := lk.Select[0].From
			if col == "" {
				col = lk.Select[0].Name
			}
			var results []string
			if err := query.
				Select(col).
				Pluck(col, &results).Error; err != nil {
				return fmt.Errorf("lookup %s: %w", lk.Table, err)
			}
			if len(results) > 0 {
				payload[lk.Select[0].Name] = results
			}
		} else if len(lk.Select) == 1 {
			// Single-field lookup.
			col := lk.Select[0].From
			if col == "" {
				col = lk.Select[0].Name
			}
			var result any
			err := query.
				Select(col).
				Row().Scan(&result)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("lookup %s: %w", lk.Table, err)
			}
			if result != nil {
				converted, err := convertColumnValue(result, lk.Select[0].Type)
				if err != nil {
					return fmt.Errorf("lookup %s: convert field %s: %w", lk.Table, col, err)
				}
				payload[lk.Select[0].Name] = converted
			}
		} else {
			// Multi-field lookup: SELECT col1, col2, ... WHERE ...
			cols := make([]string, len(lk.Select))
			for i, f := range lk.Select {
				c := f.From
				if c == "" {
					c = f.Name
				}
				cols[i] = c
			}
			rowResult := make([]any, len(lk.Select))
			destinations := make([]any, len(lk.Select))
			for i := range rowResult {
				destinations[i] = &rowResult[i]
			}
			err := query.
				Select(strings.Join(cols, ", ")).
				Row().Scan(destinations...)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("lookup %s: %w", lk.Table, err)
			}
			if err == nil {
				for i, f := range lk.Select {
					if i < len(rowResult) && rowResult[i] != nil {
						converted, convertErr := convertColumnValue(rowResult[i], f.Type)
						if convertErr != nil {
							return fmt.Errorf("lookup %s: convert field %s: %w", lk.Table, cols[i], convertErr)
						}
						payload[f.Name] = converted
					}
				}
			}
		}
	}
	return nil
}

func buildLookupObject(record map[string]any, fields []topology.SelectField) (map[string]any, error) {
	item := make(map[string]any, len(fields))
	for _, field := range fields {
		source := field.From
		if source == "" {
			source = field.Name
		}
		value, ok := record[source]
		if !ok {
			continue
		}
		converted, err := convertColumnValue(value, field.Type)
		if err != nil {
			return nil, fmt.Errorf("convert field %s: %w", source, err)
		}
		item[field.Name] = converted
	}
	return item, nil
}

func uniqueLookupColumns(fields []topology.SelectField) []string {
	seen := make(map[string]bool)
	result := make([]string, 0, len(fields))
	for _, field := range fields {
		column := field.From
		if column == "" {
			column = field.Name
		}
		if !seen[column] {
			seen[column] = true
			result = append(result, column)
		}
	}
	return result
}

// resolveLookupRef extracts the reference value from the WHERE clause.
// e.g. "id = $.projectId" → looks up payload["projectId"].
func resolveLookupRef(whereClause string, payload map[string]any) any {
	parts := strings.SplitN(whereClause, "=", 2)
	if len(parts) != 2 {
		return nil
	}
	ref := strings.TrimSpace(parts[1])
	if !strings.HasPrefix(ref, "$.") {
		return nil
	}
	fieldName := strings.TrimPrefix(ref, "$.")
	value, _ := resolvePayloadPath(payload, fieldName)
	return value
}

// applyObjects builds nested objects from specified payload fields.
func applyObjects(payload map[string]any, objects []topology.ObjectConfig) {
	for _, obj := range objects {
		if obj.Name == "" || len(obj.Fields) == 0 {
			continue
		}
		sub := make(map[string]any)
		for _, f := range obj.Fields {
			if !fieldConditionMatches(payload, f.When) {
				continue
			}
			value := f.Value
			found := f.Value != nil
			if f.From != "" {
				value, found = resolvePayloadPath(payload, f.From)
			}
			if (!found || isEmptyPayloadValue(value)) && f.Default != nil {
				value = f.Default
				found = true
			}
			if found {
				sub[f.Name] = value
			}
		}
		if len(sub) > 0 {
			payload[obj.Name] = sub
		}
	}
}

// ApplyFinalPayloadConfig runs declarative transformations after the optional
// custom builder. This lets YAML own aliases, defaults, metadata, snapshots,
// and cleanup while builders remain focused on irreducible aggregations.
func ApplyFinalPayloadConfig(
	payload map[string]any,
	resource *topology.ResourceConfig,
	route *topology.RouteConfig,
) {
	if resource == nil {
		return
	}
	fields := resource.Payload.Fields
	objects := resource.Payload.Objects
	snapshot := resource.Payload.Snapshot
	omit := resource.Payload.Omit
	if route != nil && route.PayloadProfile != "" {
		if profile, ok := resource.PayloadProfiles[route.PayloadProfile]; ok {
			fields = append(append([]topology.DerivedFieldConfig(nil), fields...), profile.Fields...)
			if len(profile.Objects) > 0 {
				objects = profile.Objects
			}
			if profile.Snapshot != nil {
				snapshot = profile.Snapshot
			}
			omit = append(append([]string(nil), omit...), profile.Omit...)
		}
	}
	applyDerivedFields(payload, fields)
	applyObjects(payload, objects)
	for _, field := range omit {
		delete(payload, field)
	}
	applySnapshot(payload, snapshot)
}

func applyDerivedFields(payload map[string]any, fields []topology.DerivedFieldConfig) {
	for _, field := range fields {
		if !fieldConditionMatches(payload, field.When) {
			continue
		}

		var value any
		found := false
		switch {
		case len(field.Coalesce) > 0:
			for _, source := range field.Coalesce {
				candidate, ok := resolvePayloadPath(payload, source)
				if ok && !isEmptyPayloadValue(candidate) {
					value, found = candidate, true
					break
				}
			}
		case field.Template != "":
			value = renderPayloadTemplate(field.Template, payload)
			found = true
		case field.From != "":
			value, found = resolvePayloadPath(payload, field.From)
		case field.Value != nil:
			value, found = field.Value, true
		default:
			value, found = payload[field.Name]
		}

		if (!found || isEmptyPayloadValue(value)) && field.Default != nil {
			value, found = field.Default, true
		}
		if field.Op != "" {
			value = applyDerivedOperation(field.Op, value)
			found = true
		}
		if found {
			payload[field.Name] = value
		}
	}
}

func applyDerivedOperation(operation string, value any) any {
	switch operation {
	case "", "copy":
		return value
	case "sha256":
		return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprint(value))))
	case "lower":
		return strings.ToLower(strings.TrimSpace(fmt.Sprint(value)))
	case "basename":
		return filepath.Base(strings.TrimSpace(fmt.Sprint(value)))
	case "extension":
		return strings.TrimPrefix(strings.ToLower(filepath.Ext(strings.TrimSpace(fmt.Sprint(value)))), ".")
	case "empty":
		return isEmptyPayloadValue(value)
	case "nonEmpty":
		return !isEmptyPayloadValue(value)
	case "hasItems":
		switch typed := value.(type) {
		case []any:
			return len(typed) > 0
		case []map[string]any:
			return len(typed) > 0
		case []string:
			return len(typed) > 0
		case map[string]any:
			return len(typed) > 0
		default:
			return !isEmptyPayloadValue(value)
		}
	default:
		return value
	}
}

func fieldConditionMatches(payload map[string]any, condition *topology.FieldCondition) bool {
	if condition == nil {
		return true
	}
	value, _ := resolvePayloadPath(payload, condition.Field)
	if condition.Empty && !isEmptyPayloadValue(value) {
		return false
	}
	if condition.NotEmpty && isEmptyPayloadValue(value) {
		return false
	}
	if condition.Equals != nil && fmt.Sprint(value) != fmt.Sprint(condition.Equals) {
		return false
	}
	return true
}

func resolvePayloadPath(payload map[string]any, path string) (any, bool) {
	path = strings.TrimPrefix(strings.TrimSpace(path), "$.")
	if value, ok := payload[path]; ok {
		return value, true
	}
	parts := strings.Split(path, ".")
	var current any = payload
	for _, part := range parts {
		switch typed := current.(type) {
		case map[string]any:
			value, ok := typed[part]
			if !ok {
				return nil, false
			}
			current = value
		case string:
			var decoded any
			if json.Unmarshal([]byte(typed), &decoded) != nil {
				return nil, false
			}
			current = decoded
			object, ok := current.(map[string]any)
			if !ok {
				return nil, false
			}
			value, ok := object[part]
			if !ok {
				return nil, false
			}
			current = value
		case []byte:
			var decoded any
			if json.Unmarshal(typed, &decoded) != nil {
				return nil, false
			}
			current = decoded
			object, ok := current.(map[string]any)
			if !ok {
				return nil, false
			}
			value, ok := object[part]
			if !ok {
				return nil, false
			}
			current = value
		default:
			return nil, false
		}
	}
	return current, true
}

var payloadTemplatePattern = regexp.MustCompile(`\$\{([A-Za-z0-9_.]+)\}`)

func renderPayloadTemplate(template string, payload map[string]any) string {
	return payloadTemplatePattern.ReplaceAllStringFunc(template, func(match string) string {
		parts := payloadTemplatePattern.FindStringSubmatch(match)
		if len(parts) != 2 {
			return ""
		}
		value, _ := resolvePayloadPath(payload, parts[1])
		return fmt.Sprint(value)
	})
}

func isEmptyPayloadValue(value any) bool {
	if value == nil {
		return true
	}
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed) == ""
	case []byte:
		return len(typed) == 0
	case []any:
		return len(typed) == 0
	case []string:
		return len(typed) == 0
	case []map[string]any:
		return len(typed) == 0
	case map[string]any:
		return len(typed) == 0
	default:
		return false
	}
}

func applySnapshot(payload map[string]any, cfg *topology.SnapshotConfig) {
	if cfg == nil {
		return
	}
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		name = "snapshot"
	}
	excluded := make(map[string]bool, len(cfg.Exclude)+1)
	excluded[name] = true
	for _, field := range cfg.Exclude {
		excluded[field] = true
	}
	snapshot := make(map[string]any, len(payload))
	for key, value := range payload {
		if !excluded[key] {
			snapshot[key] = value
		}
	}
	payload[name] = snapshot
}

// whereTemplate converts "column = $.ref" → "column = ?".
func whereTemplate(whereClause string) string {
	parts := strings.SplitN(whereClause, "=", 2)
	if len(parts) != 2 {
		return whereClause
	}
	return strings.TrimSpace(parts[0]) + " = ?"
}

// agentEnvelopeResult 识别 Agent（MCP）写操作的 action 信封，返回其中真正的对象快照。
//
// 判据要同时满足 action_id 与 result 两个键：只看 result 会误伤本来就有 result 字段的业务响应，
// 只看 action_id 则拿不到快照。两者同时出现是 AgentActionResponse 独有的形状
// （见 backend internal/types.AgentActionResponse）。
func agentEnvelopeResult(data map[string]any) (map[string]any, bool) {
	if len(data) == 0 {
		return nil, false
	}
	if _, ok := data["action_id"]; !ok {
		return nil, false
	}
	result, ok := data["result"].(map[string]any)
	if !ok || len(result) == 0 {
		return nil, false
	}
	return result, true
}

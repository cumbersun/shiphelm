package topology

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var sqlIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.]*$`)
var lookupWherePattern = regexp.MustCompile(`^\s*[A-Za-z_][A-Za-z0-9_.]*\s*=\s*\$\.[A-Za-z_][A-Za-z0-9_.]*\s*$`)

// Topology holds the parsed nexus topology configuration.
type Topology struct {
	Resources  map[string]*ResourceConfig
	routeIndex map[string]*RouteMatch
}

// ResourceConfig is a single resource entry from YAML.
type ResourceConfig struct {
	Table            string                          `yaml:"table"`
	EntityType       string                          `yaml:"entityType"`
	AggregateType    string                          `yaml:"aggregateType"`
	AggregateIDField string                          `yaml:"aggregateIdField"`
	ObjectType       string                          `yaml:"objectType"`
	ObjectIDField    string                          `yaml:"objectIdField"`
	ScopeFields      []string                        `yaml:"scopeFields"`
	Links            []LinkConfig                    `yaml:"links"`
	Group            string                          `yaml:"group"`
	ChildOnly        bool                            `yaml:"childOnly"`
	RealtimeDisabled bool                            `yaml:"realtimeDisabled"`
	Extractor        *ExtractorConfig                `yaml:"extractor"`
	Routes           []RouteConfig                   `yaml:"routes"`
	Children         []ChildConfig                   `yaml:"children"`
	Events           map[string]string               `yaml:"events"`
	Backfill         *BackfillConfig                 `yaml:"backfill"`
	Payload          PayloadConfig                   `yaml:"payload"`
	PayloadProfiles  map[string]PayloadProfileConfig `yaml:"payloadProfiles"`
}

// ExtractorTarget returns the target variable name, defaulting to "aggregateId".
func (r *ResourceConfig) ExtractorTarget() string {
	if r.Extractor != nil && r.Extractor.Target != "" {
		return r.Extractor.Target
	}
	return "aggregateId"
}

// ExtractorRules returns the extraction rules.
func (r *ResourceConfig) ExtractorRules() []ExtractorRule {
	if r.Extractor != nil {
		return r.Extractor.Rules
	}
	// Default rules.
	return []ExtractorRule{
		{From: "path", Param: "id"},
		{From: "response", Path: "$.data.id"},
		{From: "response", Path: "$.id"},
	}
}

// Normalize fills in backfill defaults from top-level fields.
func (r *ResourceConfig) Normalize(resourceName string) {
	if r.EntityType == "" {
		r.EntityType = resourceName
	}
	if r.AggregateType == "" {
		r.AggregateType = r.EntityType
	}
	if r.ObjectType == "" {
		r.ObjectType = r.AggregateType
	}
	if r.Events == nil {
		r.Events = make(map[string]string)
	}
	if _, ok := r.Events["created"]; !ok {
		r.Events["created"] = r.EntityType + ".created"
	}
	if _, ok := r.Events["updated"]; !ok {
		r.Events["updated"] = r.EntityType + ".updated"
	}
	if _, ok := r.Events["deleted"]; !ok {
		r.Events["deleted"] = r.EntityType + ".deleted"
	}
	if r.Backfill == nil {
		r.Backfill = &BackfillConfig{Table: r.Table}
	}
	if r.Backfill.Table == "" {
		r.Backfill.Table = r.Table
	}
	if r.Backfill.UpdatedAt == "" {
		r.Backfill.UpdatedAt = "updated_at"
	}
	if r.Backfill.BatchSize <= 0 {
		r.Backfill.BatchSize = 100
	}
}

// RouteConfig is a single route entry.
type RouteConfig struct {
	Pattern        string               `yaml:"pattern"`
	Event          string               `yaml:"event"`
	VersionSource  string               `yaml:"versionSource"`
	EventSelector  *EventSelectorConfig `yaml:"eventSelector"`
	PayloadProfile string               `yaml:"payloadProfile"`
	EmitProfile    string               `yaml:"emitProfile"`
	ChangedAt      string               `yaml:"changedAt"`
	EmitChildren   []string             `yaml:"emitChildren"`
}

// EventSelectorConfig selects an event from the constructed payload. Values
// and fallbacks may reference an events-map alias or a fully-qualified type.
type EventSelectorConfig struct {
	Field       string            `yaml:"field"`
	Source      string            `yaml:"source"`
	Values      map[string]string `yaml:"values"`
	WhenPresent string            `yaml:"whenPresent"`
	Default     string            `yaml:"default"`
}

// LinkConfig defines a typed relationship in the event envelope.
type LinkConfig struct {
	Name    string `yaml:"name"`
	Type    string `yaml:"type"`
	IDField string `yaml:"idField"`
}

// RouteMatch is the result of matching a request to a route.
type RouteMatch struct {
	Resource    string
	ResourceCfg *ResourceConfig
	RouteCfg    *RouteConfig
}

// ExtractorConfig defines how to extract the resource ID.
type ExtractorConfig struct {
	Rules  []ExtractorRule `yaml:"rules"`
	Target string          `yaml:"target"` // variable name, default "aggregateId"
}

// ExtractorRule is a single extraction rule.
type ExtractorRule struct {
	From   string           `yaml:"from"`  // "path", "response", "request", "database"
	Param  string           `yaml:"param"` // for from=path
	Path   string           `yaml:"path"`  // for from=response/request, JSONPath
	Select string           `yaml:"select"`
	Match  []ExtractorMatch `yaml:"match"`
}

// ExtractorMatch binds a business-table column to one route path parameter.
type ExtractorMatch struct {
	Column    string `yaml:"column"`
	PathParam string `yaml:"pathParam"`
}

// BackfillConfig defines backfill scanning behavior.
type BackfillConfig struct {
	Table     string `yaml:"table"`
	UpdatedAt string `yaml:"updatedAt"`
	Enabled   *bool  `yaml:"enabled"`
	BatchSize int    `yaml:"batchSize"`
}

// ChildConfig defines a child resource for emitChildren.
type ChildConfig struct {
	EntityType       string               `yaml:"entityType"`
	Table            string               `yaml:"table"`
	Relation         *ChildRelationConfig `yaml:"relation"`
	Where            string               `yaml:"where"`
	Event            string               `yaml:"event"`
	VersionSource    string               `yaml:"versionSource"`
	EventByChange    bool                 `yaml:"eventByChange"`
	ChangedAt        string               `yaml:"changedAt"`
	PayloadProfile   string               `yaml:"payloadProfile"`
	WhenProfile      string               `yaml:"whenProfile"`
	WhenRequestField string               `yaml:"whenRequestField"`
	ForwardFields    []string             `yaml:"forwardFields"` // empty = forward entire record
}

// ChildRelationConfig joins an association table without allowing arbitrary
// SQL fragments in resource YAML.
type ChildRelationConfig struct {
	Table        string `yaml:"table"`
	ParentColumn string `yaml:"parentColumn"`
	ChildColumn  string `yaml:"childColumn"`
	ActiveOnly   bool   `yaml:"activeOnly"`
}

// ColumnConfig defines a payload column with optional source mapping.
// Name is the output field name in the payload.
// From is the source field name in the API response/DB. If empty, defaults to Name.
// Type optionally converts database-native values into stable JSON types.
type ColumnConfig struct {
	Name string `yaml:"name"`
	From string `yaml:"from,omitempty"`
	Type string `yaml:"type,omitempty"`
}

// PayloadConfig defines the payload extraction configuration.
type PayloadConfig struct {
	Columns  []ColumnConfig       `yaml:"columns"`
	Prepare  []DerivedFieldConfig `yaml:"prepare"`
	Lookups  []LookupConfig       `yaml:"lookups"`
	Fields   []DerivedFieldConfig `yaml:"fields"`
	Objects  []ObjectConfig       `yaml:"objects"`
	Snapshot *SnapshotConfig      `yaml:"snapshot"`
	Omit     []string             `yaml:"omit"`
	Builder  string               `yaml:"builder"`
}

// LookupConfig defines a lookup query.
type LookupConfig struct {
	Table     string          `yaml:"table"`
	Select    []SelectField   `yaml:"select"`
	Where     string          `yaml:"where"`
	When      *FieldCondition `yaml:"when"`
	AsArray   bool            `yaml:"asArray"`
	AsObjects bool            `yaml:"asObjects"`
	Output    string          `yaml:"output"`
	OrderBy   string          `yaml:"orderBy"`
	Order     string          `yaml:"order"`
	Limit     int             `yaml:"limit"`
	Filters   []LookupFilter  `yaml:"filters"`
}

// LookupFilter adds a static, structured predicate without embedding raw SQL.
type LookupFilter struct {
	Column  string `yaml:"column"`
	Equals  any    `yaml:"equals"`
	IsNull  bool   `yaml:"isNull"`
	NotNull bool   `yaml:"notNull"`
}

// SelectField maps a DB column to a payload output key within a lookup.
type SelectField struct {
	Name string `yaml:"name"`
	From string `yaml:"from"`
	Type string `yaml:"type,omitempty"`
}

// SelectColumnName returns the DB column for single-field lookups (backward compat).
func (l *LookupConfig) SelectColumnName() string {
	if len(l.Select) == 0 {
		return ""
	}
	f := l.Select[0]
	if f.From != "" {
		return f.From
	}
	return f.Name
}

// SelectOutputName returns the payload output key for single-field lookups.
func (l *LookupConfig) SelectOutputName() string {
	if len(l.Select) == 0 {
		return ""
	}
	return l.Select[0].Name
}

// ObjectConfig defines a nested object in the payload.
type ObjectConfig struct {
	Name   string        `yaml:"name"`
	Fields []ObjectField `yaml:"fields"`
}

// ObjectField maps a payload field to its source key within the payload.
type ObjectField struct {
	Name    string          `yaml:"name"`
	From    string          `yaml:"from,omitempty"`
	Value   any             `yaml:"value,omitempty"`
	Default any             `yaml:"default,omitempty"`
	When    *FieldCondition `yaml:"when,omitempty"`
}

// DerivedFieldConfig declares a deterministic payload transformation. Rules
// run in order and intentionally support only a small, auditable operation set.
type DerivedFieldConfig struct {
	Name     string          `yaml:"name"`
	From     string          `yaml:"from"`
	Coalesce []string        `yaml:"coalesce"`
	Value    any             `yaml:"value"`
	Default  any             `yaml:"default"`
	Template string          `yaml:"template"`
	Op       string          `yaml:"op"`
	When     *FieldCondition `yaml:"when"`
}

// FieldCondition gates a lookup, derived field, or nested object field.
type FieldCondition struct {
	Field    string `yaml:"field"`
	Equals   any    `yaml:"equals"`
	Empty    bool   `yaml:"empty"`
	NotEmpty bool   `yaml:"notEmpty"`
}

// SnapshotConfig copies the final payload into a named nested snapshot.
type SnapshotConfig struct {
	Name    string   `yaml:"name"`
	Exclude []string `yaml:"exclude"`
}

// RawLookupConfig is used for YAML unmarshaling (select can be string or array).
type rawLookupConfig struct {
	Table     string          `yaml:"table"`
	Select    any             `yaml:"select"`
	Where     string          `yaml:"where"`
	When      *FieldCondition `yaml:"when"`
	AsArray   bool            `yaml:"asArray"`
	AsObjects bool            `yaml:"asObjects"`
	Output    string          `yaml:"output"`
	OrderBy   string          `yaml:"orderBy"`
	Order     string          `yaml:"order"`
	Limit     int             `yaml:"limit"`
	Filters   []LookupFilter  `yaml:"filters"`
}

func (l *LookupConfig) UnmarshalYAML(value *yaml.Node) error {
	var raw rawLookupConfig
	if err := value.Decode(&raw); err != nil {
		return err
	}
	l.Table = raw.Table
	l.Where = raw.Where
	l.When = raw.When
	l.AsArray = raw.AsArray
	l.AsObjects = raw.AsObjects
	l.Output = raw.Output
	l.OrderBy = raw.OrderBy
	l.Order = raw.Order
	l.Limit = raw.Limit
	l.Filters = raw.Filters

	// Parse select: string or [{name, from}]
	switch v := raw.Select.(type) {
	case string:
		l.Select = []SelectField{{Name: v, From: v}}
	case []any:
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				sf := SelectField{}
				if n, ok := m["name"].(string); ok {
					sf.Name = n
				}
				if f, ok := m["from"].(string); ok {
					sf.From = f
				}
				if fieldType, ok := m["type"].(string); ok {
					sf.Type = fieldType
				}
				if sf.Name != "" && sf.From == "" {
					sf.From = sf.Name
				}
				l.Select = append(l.Select, sf)
			}
		}
	}
	return nil
}

// RawObjectConfig is used for YAML unmarshaling (fields can be []string or []{name,from}).
type rawObjectConfig struct {
	Name   string `yaml:"name"`
	Fields any    `yaml:"fields"`
}

func (o *ObjectConfig) UnmarshalYAML(value *yaml.Node) error {
	var raw rawObjectConfig
	if err := value.Decode(&raw); err != nil {
		return err
	}
	o.Name = raw.Name

	switch v := raw.Fields.(type) {
	case []any:
		for _, item := range v {
			switch val := item.(type) {
			case string:
				o.Fields = append(o.Fields, ObjectField{Name: val, From: val})
			case map[string]any:
				of := ObjectField{}
				if n, ok := val["name"].(string); ok {
					of.Name = n
				}
				if f, ok := val["from"].(string); ok {
					of.From = f
				}
				if value, ok := val["value"]; ok {
					of.Value = value
				}
				if defaultValue, ok := val["default"]; ok {
					of.Default = defaultValue
				}
				if when, ok := val["when"].(map[string]any); ok {
					condition := FieldCondition{}
					if field, ok := when["field"].(string); ok {
						condition.Field = field
					}
					condition.Equals = when["equals"]
					if empty, ok := when["empty"].(bool); ok {
						condition.Empty = empty
					}
					if notEmpty, ok := when["notEmpty"].(bool); ok {
						condition.NotEmpty = notEmpty
					}
					of.When = &condition
				}
				if of.Name != "" && of.From == "" && of.Value == nil {
					of.From = of.Name
				}
				o.Fields = append(o.Fields, of)
			}
		}
	}
	return nil
}

// ParseResource parses a bare resource YAML document.
func ParseResource(data []byte) (*ResourceConfig, error) {
	var cfg ResourceConfig
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// ParseResources parses a resource file. Resource files use a top-level map,
// for example "requirement: {table: requirements, ...}".
func ParseResources(data []byte) (map[string]*ResourceConfig, error) {
	var resources map[string]*ResourceConfig
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&resources); err != nil {
		return nil, err
	}
	if len(resources) == 0 {
		return nil, fmt.Errorf("resource file is empty")
	}
	for name, cfg := range resources {
		if cfg == nil {
			return nil, fmt.Errorf("resource %q has no configuration", name)
		}
		cfg.Normalize(name)
		if err := validateResource(name, cfg); err != nil {
			return nil, err
		}
	}
	return resources, nil
}

func validateResource(name string, cfg *ResourceConfig) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("resource name is required")
	}
	if strings.TrimSpace(cfg.Table) == "" {
		return fmt.Errorf("resource %q: table is required", name)
	}
	if !sqlIdentifierPattern.MatchString(cfg.Table) {
		return fmt.Errorf("resource %q: invalid table %q", name, cfg.Table)
	}
	if strings.TrimSpace(cfg.Group) == "" {
		return fmt.Errorf("resource %q: group is required", name)
	}
	for i, link := range cfg.Links {
		if link.Name == "" || link.Type == "" || link.IDField == "" {
			return fmt.Errorf("resource %q link %d: name, type and idField are required", name, i)
		}
	}
	if cfg.RealtimeDisabled && len(cfg.Routes) > 0 {
		return fmt.Errorf("resource %q: realtimeDisabled cannot be combined with routes", name)
	}
	if len(cfg.Routes) == 0 && !cfg.ChildOnly && !cfg.RealtimeDisabled {
		return fmt.Errorf("resource %q: at least one route is required", name)
	}
	for i := range cfg.Routes {
		route := &cfg.Routes[i]
		if normalizePattern(route.Pattern) == "" {
			return fmt.Errorf("resource %q route %d: invalid pattern %q", name, i, route.Pattern)
		}
		if route.PayloadProfile != "" {
			if _, ok := cfg.PayloadProfiles[route.PayloadProfile]; !ok {
				return fmt.Errorf("resource %q route %q: unknown payload profile %q", name, route.Pattern, route.PayloadProfile)
			}
		}
		if route.ChangedAt != "" && !sqlIdentifierPattern.MatchString(route.ChangedAt) {
			return fmt.Errorf("resource %q route %q: invalid changedAt %q", name, route.Pattern, route.ChangedAt)
		}
		switch route.VersionSource {
		case "", "payload", "occurredAt":
		default:
			return fmt.Errorf("resource %q route %q: unsupported versionSource %q", name, route.Pattern, route.VersionSource)
		}
		if route.EventSelector != nil {
			if strings.TrimSpace(route.EventSelector.Field) == "" {
				return fmt.Errorf("resource %q route %q: eventSelector.field is required", name, route.Pattern)
			}
			if len(route.EventSelector.Values) == 0 &&
				strings.TrimSpace(route.EventSelector.WhenPresent) == "" &&
				strings.TrimSpace(route.EventSelector.Default) == "" {
				return fmt.Errorf("resource %q route %q: eventSelector requires values, whenPresent, or default", name, route.Pattern)
			}
			switch route.EventSelector.Source {
			case "", "payload", "request", "response":
			default:
				return fmt.Errorf(
					"resource %q route %q: unsupported eventSelector.source %q",
					name,
					route.Pattern,
					route.EventSelector.Source,
				)
			}
		}
	}
	for i, rule := range cfg.ExtractorRules() {
		switch rule.From {
		case "path":
			if rule.Param == "" {
				return fmt.Errorf("resource %q extractor rule %d: param is required for path", name, i)
			}
		case "event":
			if rule.Param != "requestId" && rule.Param != "traceId" {
				return fmt.Errorf("resource %q extractor rule %d: event param must be requestId or traceId", name, i)
			}
		case "request", "response":
			if rule.Path == "" {
				return fmt.Errorf("resource %q extractor rule %d: path is required for %s", name, i, rule.From)
			}
		case "database":
			if len(rule.Match) == 0 {
				return fmt.Errorf("resource %q extractor rule %d: database match is required", name, i)
			}
			if rule.Select != "" && !sqlIdentifierPattern.MatchString(rule.Select) {
				return fmt.Errorf("resource %q extractor rule %d: invalid select %q", name, i, rule.Select)
			}
			for _, match := range rule.Match {
				if !sqlIdentifierPattern.MatchString(match.Column) || strings.TrimSpace(match.PathParam) == "" {
					return fmt.Errorf("resource %q extractor rule %d: invalid database match", name, i)
				}
			}
		default:
			return fmt.Errorf("resource %q extractor rule %d: unsupported source %q", name, i, rule.From)
		}
	}
	for i, child := range cfg.Children {
		if child.EntityType == "" || child.Table == "" || child.Where == "" {
			return fmt.Errorf("resource %q child %d: entityType, table and where are required", name, i)
		}
		if !sqlIdentifierPattern.MatchString(child.Table) {
			return fmt.Errorf("resource %q child %d: invalid table %q", name, i, child.Table)
		}
		if child.Relation != nil {
			if !sqlIdentifierPattern.MatchString(child.Relation.Table) ||
				!sqlIdentifierPattern.MatchString(child.Relation.ParentColumn) ||
				!sqlIdentifierPattern.MatchString(child.Relation.ChildColumn) {
				return fmt.Errorf("resource %q child %d: invalid relation configuration", name, i)
			}
		}
		switch child.VersionSource {
		case "", "payload", "occurredAt":
		default:
			return fmt.Errorf("resource %q child %d: unsupported versionSource %q", name, i, child.VersionSource)
		}
	}
	if !sqlIdentifierPattern.MatchString(cfg.Backfill.UpdatedAt) {
		return fmt.Errorf("resource %q: invalid backfill.updatedAt %q", name, cfg.Backfill.UpdatedAt)
	}
	if err := validateColumns(name, "payload", cfg.Payload.Columns); err != nil {
		return err
	}
	if err := validateLookups(name, "payload", cfg.Payload.Lookups); err != nil {
		return err
	}
	if err := validateDerivedFields(name, "payload.prepare", cfg.Payload.Prepare); err != nil {
		return err
	}
	if err := validateDerivedFields(name, "payload.fields", cfg.Payload.Fields); err != nil {
		return err
	}
	for profileName, profile := range cfg.PayloadProfiles {
		if err := validateColumns(name, "payloadProfiles."+profileName, profile.Columns); err != nil {
			return err
		}
		if err := validateLookups(name, "payloadProfiles."+profileName, profile.Lookups); err != nil {
			return err
		}
		if err := validateDerivedFields(name, "payloadProfiles."+profileName+".fields", profile.Fields); err != nil {
			return err
		}
	}
	return nil
}

func validateColumns(resourceName, location string, columns []ColumnConfig) error {
	for i, column := range columns {
		if strings.TrimSpace(column.Name) == "" {
			return fmt.Errorf("resource %q %s column %d: name is required", resourceName, location, i)
		}
		if !isSupportedColumnType(column.Type) {
			return fmt.Errorf("resource %q %s column %d: unsupported type %q", resourceName, location, i, column.Type)
		}
	}
	return nil
}

func isSupportedColumnType(columnType string) bool {
	return map[string]bool{"": true, "string": true, "stringArray": true, "json": true}[columnType]
}

func validateLookups(resourceName, location string, lookups []LookupConfig) error {
	for i, lookup := range lookups {
		if !sqlIdentifierPattern.MatchString(lookup.Table) {
			return fmt.Errorf("resource %q %s lookup %d: invalid table %q", resourceName, location, i, lookup.Table)
		}
		if !lookupWherePattern.MatchString(lookup.Where) {
			return fmt.Errorf("resource %q %s lookup %d: where must use column = $.payloadField", resourceName, location, i)
		}
		if len(lookup.Select) == 0 {
			return fmt.Errorf("resource %q %s lookup %d: select is required", resourceName, location, i)
		}
		if lookup.AsArray && lookup.AsObjects {
			return fmt.Errorf("resource %q %s lookup %d: asArray and asObjects are mutually exclusive", resourceName, location, i)
		}
		if lookup.AsObjects && strings.TrimSpace(lookup.Output) == "" {
			return fmt.Errorf("resource %q %s lookup %d: output is required for asObjects", resourceName, location, i)
		}
		if lookup.OrderBy != "" && !sqlIdentifierPattern.MatchString(lookup.OrderBy) {
			return fmt.Errorf("resource %q %s lookup %d: invalid orderBy %q", resourceName, location, i, lookup.OrderBy)
		}
		switch strings.ToLower(lookup.Order) {
		case "", "asc", "desc":
		default:
			return fmt.Errorf("resource %q %s lookup %d: invalid order %q", resourceName, location, i, lookup.Order)
		}
		for j, filter := range lookup.Filters {
			if !sqlIdentifierPattern.MatchString(filter.Column) {
				return fmt.Errorf("resource %q %s lookup %d filter %d: invalid column %q", resourceName, location, i, j, filter.Column)
			}
			if filter.IsNull && filter.NotNull {
				return fmt.Errorf("resource %q %s lookup %d filter %d: isNull and notNull are mutually exclusive", resourceName, location, i, j)
			}
		}
		for j, field := range lookup.Select {
			if !isSupportedColumnType(field.Type) {
				return fmt.Errorf(
					"resource %q %s lookup %d field %d: unsupported type %q",
					resourceName,
					location,
					i,
					j,
					field.Type,
				)
			}
			column := field.From
			if column == "" {
				column = field.Name
			}
			if !sqlIdentifierPattern.MatchString(column) {
				return fmt.Errorf(
					"resource %q %s lookup %d field %d: invalid column %q",
					resourceName,
					location,
					i,
					j,
					column,
				)
			}
		}
	}
	return nil
}

func validateDerivedFields(resourceName, location string, fields []DerivedFieldConfig) error {
	allowedOps := map[string]bool{
		"": true, "copy": true, "sha256": true, "lower": true,
		"basename": true, "extension": true, "empty": true,
		"nonEmpty": true, "hasItems": true,
	}
	for i, field := range fields {
		if strings.TrimSpace(field.Name) == "" {
			return fmt.Errorf("resource %q %s field %d: name is required", resourceName, location, i)
		}
		if !allowedOps[field.Op] {
			return fmt.Errorf("resource %q %s field %d: unsupported op %q", resourceName, location, i, field.Op)
		}
	}
	return nil
}

// PayloadProfileConfig defines a payload profile override.
type PayloadProfileConfig struct {
	Columns  []ColumnConfig       `yaml:"columns"`
	Lookups  []LookupConfig       `yaml:"lookups"`
	Fields   []DerivedFieldConfig `yaml:"fields"`
	Objects  []ObjectConfig       `yaml:"objects"`
	Snapshot *SnapshotConfig      `yaml:"snapshot"`
	Omit     []string             `yaml:"omit"`
	Static   []StaticField        `yaml:"static"`
}

// StaticField is a static value injected into the payload.
type StaticField struct {
	Name  string `yaml:"name"`
	Value any    `yaml:"value"`
}

// AddResource adds a parsed resource to the topology.
func (t *Topology) AddResource(name string, cfg *ResourceConfig) {
	if t.Resources == nil {
		t.Resources = make(map[string]*ResourceConfig)
	}
	t.Resources[name] = cfg
}

// BuildIndex builds a route→resource index for fast matching.
func (t *Topology) BuildIndex() error {
	t.routeIndex = make(map[string]*RouteMatch)
	for name, res := range t.Resources {
		for i := range res.Routes {
			route := &res.Routes[i]
			key := normalizePattern(route.Pattern)
			if existing, ok := t.routeIndex[key]; ok {
				return fmt.Errorf("duplicate route %q in resources %q and %q", route.Pattern, existing.Resource, name)
			}
			t.routeIndex[key] = &RouteMatch{
				Resource:    name,
				ResourceCfg: res,
				RouteCfg:    route,
			}
		}
	}
	return nil
}

// MatchRoute matches a method + path to a route.
func (t *Topology) MatchRoute(method, path string) *RouteMatch {
	// Direct match first.
	key := strings.ToUpper(method) + " " + path
	if match, ok := t.routeIndex[key]; ok {
		return match
	}
	// Template match.
	for pattern, match := range t.routeIndex {
		if matchPathPattern(pattern, key) {
			return match
		}
	}
	return nil
}

// MatchRouteForResource matches a request only when it belongs to resource.
func (t *Topology) MatchRouteForResource(resource, method, path string) *RouteMatch {
	res, ok := t.Resources[resource]
	if !ok || res == nil {
		return nil
	}
	requestKey := strings.ToUpper(method) + " " + path
	for i := range res.Routes {
		route := &res.Routes[i]
		if matchPathPattern(normalizePattern(route.Pattern), requestKey) {
			return &RouteMatch{
				Resource:    resource,
				ResourceCfg: res,
				RouteCfg:    route,
			}
		}
	}
	return nil
}

// normalizePattern converts "METHOD /path/{id}" → "METHOD /path/{*}".
func normalizePattern(pattern string) string {
	parts := strings.SplitN(strings.TrimSpace(pattern), " ", 2)
	if len(parts) != 2 {
		return ""
	}
	return strings.ToUpper(parts[0]) + " " + normalizePathParams(parts[1])
}

// normalizePathParams replaces all {xxx} with {*} for matching.
func normalizePathParams(path string) string {
	var b strings.Builder
	inBrace := false
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c == '{' {
			inBrace = true
			b.WriteString("{*}")
		} else if c == '}' {
			inBrace = false
		} else if !inBrace {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// matchPathPattern checks if a request key matches a pattern with {*} wildcards.
func matchPathPattern(pattern, requestKey string) bool {
	pParts := strings.SplitN(pattern, " ", 2)
	rParts := strings.SplitN(requestKey, " ", 2)
	if len(pParts) != 2 || len(rParts) != 2 {
		return false
	}
	if pParts[0] != rParts[0] {
		return false
	}
	return matchPath(pParts[1], rParts[1])
}

// matchPath checks if a path matches a pattern path with {*} wildcards.
func matchPath(patternPath, requestPath string) bool {
	pParts := strings.Split(patternPath, "/")
	rParts := strings.Split(requestPath, "/")
	if len(pParts) != len(rParts) {
		return false
	}
	for i := range pParts {
		if !matchPathSegment(pParts[i], rParts[i]) {
			return false
		}
	}
	return true
}

// matchPathSegment 匹配单个路径段。整段就是 {*} 时通配（既有行为不变）；
// REQ-3560 起还支持段内通配加字面后缀，例如 {*}:complete 匹配 upload-1:complete——
// 这类"参数 + :动作"的路径在 Agent 侧是既有形状（/nodes/{nodeId}:complete 同族）。
// 通配部分必须至少吃掉一个字符，避免 ":complete" 这种空参数被当成合法请求。
func matchPathSegment(pattern, actual string) bool {
	if pattern == actual {
		return true
	}
	prefix, suffix, found := strings.Cut(pattern, "{*}")
	if !found || strings.Contains(suffix, "{*}") {
		return false
	}
	if len(actual) <= len(prefix)+len(suffix) {
		return false
	}
	return strings.HasPrefix(actual, prefix) && strings.HasSuffix(actual, suffix)
}

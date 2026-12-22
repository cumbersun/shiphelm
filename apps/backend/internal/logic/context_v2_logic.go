package logic

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

const (
	contextV2DefaultLimit = 10
	contextV2MaxLimit     = 20
	contextV2MaxVariants  = 5
	contextV2MaxSources   = 20
	contextV2RRFK         = 60.0
)

var (
	ErrContextV2SearchNotReady      = errors.New("context v2 search is not ready")
	ErrContextV2SearchCursorInvalid = errors.New("context v2 search cursor is invalid")
	ErrContextV2SearchCursorExpired = errors.New("context v2 search cursor has expired")
	ErrContextV2EvidenceInvalid     = errors.New("context v2 evidence handle is invalid")
	ErrContextV2EvidenceExpired     = errors.New("context v2 evidence handle has expired")
	ErrContextV2RangeInvalid        = errors.New("context v2 evidence range is invalid")
)

var contextV2PublicObjectTypes = map[string]struct{}{
	"project": {}, "requirement": {}, "bug": {}, "phase": {}, "node": {},
	"work_item": {}, "requirement_task": {}, "document": {}, "external_file": {},
	"artifact": {}, "comment": {},
}

var contextV2StatusFilterTypes = map[string]struct{}{
	"project": {}, "requirement": {}, "bug": {}, "phase": {}, "node": {},
	"work_item": {}, "requirement_task": {},
}

var contextV2AssigneeFilterTypes = map[string]struct{}{
	"bug": {}, "node": {}, "work_item": {}, "requirement_task": {},
}

type ContextV2Logic struct {
	ctx       context.Context
	svcCtx    *svc.ServiceContext
	now       func() time.Time
	namespace string
}

func NewContextV2Logic(ctx context.Context, svcCtx *svc.ServiceContext) *ContextV2Logic {
	namespace := "default"
	if svcCtx != nil {
		namespace = svcCtx.ConfPtr().ContextV2NamespaceID()
	}
	return &ContextV2Logic{
		ctx: ctx, svcCtx: svcCtx, now: time.Now, namespace: namespace,
	}
}

type normalizedContextV2SearchRequest struct {
	Query         string
	QueryVariants []string
	Scope         types.ContextV2Ref
	Sources       []types.ContextV2Ref
	ObjectTypes   []string
	Statuses      []string
	Assignee      string
	CreatedAtFrom *time.Time
	CreatedAtTo   *time.Time
	Limit         int
	Cursor        string
}

type contextV2Candidate struct {
	Lane              string
	Reader            string
	PublicObjectType  string
	PublicObjectID    string
	SourceType        string
	SourceID          string
	Title             string
	PathText          string
	Content           string
	RequirementID     string
	RoomID            string
	TopicID           string
	RoomScoped        bool
	SourcesMatched    bool
	ParseID           string
	SourceFingerprint string
	Revision          string
	ContentHash       string
	StartLine         int
	EndLine           int
	LineMap           []int
	AllowedStartLine  int
	AllowedEndLine    int
	ChunkNo           int
	LocalRank         int
	LocalScore        float64
	MatchTier         int
	RRFScore          float64
}

type contextV2SearchPlan struct {
	Request        *normalizedContextV2SearchRequest
	UserID         string
	QueryHash      string
	RequirementIDs []string
	RequirementSet map[string]struct{}
	ActivityRefs   []contextV2ActivityObjectRef
	ActivityRefSet map[string]struct{}
	ActivityReady  bool
	AssigneeID     string
	AssigneeReady  bool
	ExactEnabled   bool
	LastMatchTier  int
	LastRankScore  float64
	LastRankKey    string
}

func (l *ContextV2Logic) ensureEnabled() error {
	if l == nil || l.svcCtx == nil || !l.svcCtx.Conf().ContextMCP.V2Enabled {
		return ErrContextV2SearchNotReady
	}
	return nil
}

func normalizeContextV2SearchRequest(req *types.ContextV2SearchRequest) (*normalizedContextV2SearchRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	query := strings.TrimSpace(req.Query)
	if size := utf8.RuneCountInString(query); size < 1 || size > 500 {
		return nil, fmt.Errorf("%w: query must contain between 1 and 500 characters", ErrAgentValidation)
	}
	if len(req.QueryVariants) > contextV2MaxVariants {
		return nil, fmt.Errorf("%w: query_variants must contain at most %d values", ErrAgentValidation, contextV2MaxVariants)
	}
	variants := make([]string, 0, len(req.QueryVariants))
	seenVariants := map[string]struct{}{query: {}}
	for _, raw := range req.QueryVariants {
		value := strings.TrimSpace(raw)
		if size := utf8.RuneCountInString(value); size < 1 || size > 200 {
			return nil, fmt.Errorf("%w: each query variant must contain between 1 and 200 characters", ErrAgentValidation)
		}
		if _, exists := seenVariants[value]; exists {
			continue
		}
		seenVariants[value] = struct{}{}
		variants = append(variants, value)
	}

	// Reuse V1's frozen scope normalization rules without inheriting its browse
	// object projection. V2 only consumes the normalized scope selector.
	v1Scope, err := normalizeContextV1BrowseRequest(&types.ContextV1BrowseRequest{
		Scope:   types.ContextV1InputRef{ObjectType: req.Scope.ObjectType, ObjectID: req.Scope.ObjectID},
		Filters: types.ContextV1BrowseFilters{ObjectTypes: []string{"document"}}, Limit: 1,
	})
	if err != nil {
		return nil, err
	}
	scope := types.ContextV2Ref{ObjectType: v1Scope.Scope.ObjectType, ObjectID: v1Scope.Scope.ObjectID}

	if len(req.Sources) > contextV2MaxSources {
		return nil, fmt.Errorf("%w: sources must contain at most %d values", ErrAgentValidation, contextV2MaxSources)
	}
	sources := make([]types.ContextV2Ref, 0, len(req.Sources))
	seenSources := make(map[string]struct{}, len(req.Sources))
	for _, raw := range req.Sources {
		objectType := strings.ToLower(strings.TrimSpace(raw.ObjectType))
		objectID := strings.TrimSpace(raw.ObjectID)
		if _, ok := contextV2PublicObjectTypes[objectType]; !ok || objectID == "" {
			return nil, fmt.Errorf("%w: sources contains an unsupported object reference", ErrAgentValidation)
		}
		key := objectType + "\x00" + objectID
		if _, duplicate := seenSources[key]; duplicate {
			return nil, fmt.Errorf("%w: sources must not contain duplicate references", ErrAgentValidation)
		}
		seenSources[key] = struct{}{}
		sources = append(sources, types.ContextV2Ref{ObjectType: objectType, ObjectID: objectID})
	}

	objectTypes := req.Filters.ObjectTypes
	if objectTypes == nil {
		objectTypes = []string{"project", "requirement", "bug", "phase", "node", "work_item", "requirement_task", "document", "external_file", "artifact"}
		for _, source := range sources {
			if source.ObjectType == "comment" {
				objectTypes = append(objectTypes, "comment")
				break
			}
		}
	}
	if len(objectTypes) == 0 {
		return nil, fmt.Errorf("%w: filters.object_types must not be empty", ErrAgentValidation)
	}
	normalizedTypes := make([]string, 0, len(objectTypes))
	seenTypes := make(map[string]struct{}, len(objectTypes))
	for _, raw := range objectTypes {
		value := strings.ToLower(strings.TrimSpace(raw))
		if _, ok := contextV2PublicObjectTypes[value]; !ok {
			return nil, fmt.Errorf("%w: filters.object_types contains unsupported value %q", ErrAgentValidation, raw)
		}
		if _, duplicate := seenTypes[value]; duplicate {
			continue
		}
		seenTypes[value] = struct{}{}
		normalizedTypes = append(normalizedTypes, value)
	}
	sort.Strings(normalizedTypes)

	statuses := normalizeContextV2Strings(req.Filters.Statuses)
	assignee := strings.TrimSpace(req.Filters.Assignee)
	if len(statuses) > 0 || assignee != "" {
		if len(normalizedTypes) != 1 {
			return nil, fmt.Errorf("%w: status or assignee filters require exactly one object type", ErrAgentValidation)
		}
		if len(statuses) > 0 {
			if _, ok := contextV2StatusFilterTypes[normalizedTypes[0]]; !ok {
				return nil, fmt.Errorf("%w: statuses is not supported for %s", ErrAgentValidation, normalizedTypes[0])
			}
		}
		if assignee != "" {
			if _, ok := contextV2AssigneeFilterTypes[normalizedTypes[0]]; !ok {
				return nil, fmt.Errorf("%w: assignee is not supported for %s", ErrAgentValidation, normalizedTypes[0])
			}
		}
	}
	from, err := parseOptionalContextV2Time(req.Filters.CreatedAtFrom, "filters.created_at_from")
	if err != nil {
		return nil, err
	}
	to, err := parseOptionalContextV2Time(req.Filters.CreatedAtTo, "filters.created_at_to")
	if err != nil {
		return nil, err
	}
	if from != nil && to != nil && !from.Before(*to) {
		return nil, fmt.Errorf("%w: created_at_from must be before created_at_to", ErrAgentValidation)
	}
	limit := req.Limit
	if limit == 0 {
		limit = contextV2DefaultLimit
	}
	if limit < 1 || limit > contextV2MaxLimit {
		return nil, fmt.Errorf("%w: limit must be between 1 and %d", ErrAgentValidation, contextV2MaxLimit)
	}
	cursor := ""
	if req.Cursor != nil {
		cursor = strings.TrimSpace(*req.Cursor)
		if cursor != "" && !strings.HasPrefix(cursor, contextV2SearchCursorPrefix) {
			return nil, ErrContextV2SearchCursorInvalid
		}
	}
	return &normalizedContextV2SearchRequest{
		Query: query, QueryVariants: variants, Scope: scope, Sources: sources,
		ObjectTypes: normalizedTypes, Statuses: statuses, Assignee: assignee,
		CreatedAtFrom: from, CreatedAtTo: to, Limit: limit, Cursor: cursor,
	}, nil
}

func normalizeContextV2Strings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.ToLower(strings.TrimSpace(raw))
		if value == "" {
			continue
		}
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	sort.Strings(result)
	return result
}

func parseOptionalContextV2Time(raw, field string) (*time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	value, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return nil, fmt.Errorf("%w: %s must be RFC3339", ErrAgentValidation, field)
	}
	return &value, nil
}

func contextV2Contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

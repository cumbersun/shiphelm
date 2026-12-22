package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	contextV1BrowseDefaultLimit      = 20
	contextV1BrowseMaxLimit          = 50
	contextV1ReadPageBytes           = 32 * 1024
	contextV1MaxRequirementsPerScope = 2000
	contextV1MaxBrowseCandidates     = 10000
	contextV1MaxRequirementTreeDepth = 64
)

const contextV1RequirementTreeCondition = `r.id IN (WITH RECURSIVE context_req_tree(id, path, depth) AS (
	SELECT root.id, ARRAY[root.id], 1
	FROM requirements root
	WHERE root.id = ? AND root.deleted_at IS NULL
	UNION ALL
	SELECT child.id, array_append(parent.path, child.id), parent.depth + 1
	FROM requirements child
	JOIN context_req_tree parent ON child.parent_requirement_id = parent.id
	WHERE child.deleted_at IS NULL
	  AND parent.depth < ?
	  AND NOT (child.id = ANY(parent.path))
) SELECT id FROM context_req_tree)`

var (
	ErrContextObjectNotFoundOrForbidden = errors.New("context object was not found or is not accessible")
	ErrContextCursorInvalid             = errors.New("context cursor is invalid")
	ErrContextCursorExpired             = errors.New("context cursor has expired")
	ErrContextContentUnsupported        = errors.New("context content type is not supported in v1 http preview")
	ErrContextStaleEvidence             = errors.New("context content changed; restart reading from the first page")
	ErrContextSourceUnavailable         = errors.New("context content source is unavailable")
)

var contextV1BrowseScopeTypes = map[string]struct{}{
	"workspace": {}, "business": {}, "space": {}, "project": {},
	"requirement": {}, "bug": {}, "phase": {}, "node": {},
	"work_item": {}, "requirement_task": {},
}

var contextV1BrowseUUIDScopeTypes = map[string]struct{}{
	"business": {}, "space": {}, "project": {}, "requirement": {},
	"bug": {}, "phase": {}, "node": {}, "requirement_task": {},
}

var contextV1BrowseObjectTypes = map[string]struct{}{
	"document": {}, "external_file": {}, "artifact": {}, "comment": {},
}

var contextV1ReadObjectTypes = map[string]struct{}{
	"business": {}, "space": {}, "project": {}, "requirement": {},
	"bug": {}, "phase": {}, "node": {}, "document": {},
	"external_file": {}, "artifact": {}, "comment": {},
}

type ContextV1Logic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	agent  *AgentMCPLogic
	now    func() time.Time
}

func NewContextV1Logic(ctx context.Context, svcCtx *svc.ServiceContext) *ContextV1Logic {
	return &ContextV1Logic{
		ctx: ctx, svcCtx: svcCtx, agent: NewAgentMCPLogic(ctx, svcCtx), now: time.Now,
	}
}

type normalizedContextV1BrowseRequest struct {
	Scope       types.ContextV1InputRef
	ObjectTypes []string
	Limit       int
	Cursor      string
}

func normalizeContextV1BrowseRequest(req *types.ContextV1BrowseRequest) (*normalizedContextV1BrowseRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	objectType := strings.ToLower(strings.TrimSpace(req.Scope.ObjectType))
	objectID := strings.TrimSpace(req.Scope.ObjectID)
	if _, ok := contextV1BrowseScopeTypes[objectType]; !ok {
		return nil, fmt.Errorf("%w: scope.object_type is not supported", ErrAgentValidation)
	}
	if objectID == "" {
		return nil, fmt.Errorf("%w: scope.object_id is required", ErrAgentValidation)
	}
	if objectType == "workspace" && objectID != "current" {
		return nil, fmt.Errorf("%w: workspace scope.object_id must be current", ErrAgentValidation)
	}
	if _, requiresUUID := contextV1BrowseUUIDScopeTypes[objectType]; requiresUUID {
		canonicalID, err := normalizeContextV1UUID(objectID, "scope.object_id")
		if err != nil {
			return nil, err
		}
		objectID = canonicalID
	} else if objectType == "work_item" {
		canonicalID, err := normalizeContextV1OpaqueID(objectID, "scope.object_id")
		if err != nil {
			return nil, err
		}
		objectID = canonicalID
	}
	limit := req.Limit
	if limit == 0 {
		limit = contextV1BrowseDefaultLimit
	}
	if limit < 1 || limit > contextV1BrowseMaxLimit {
		return nil, fmt.Errorf("%w: limit must be between 1 and %d", ErrAgentValidation, contextV1BrowseMaxLimit)
	}
	objectTypes := req.Filters.ObjectTypes
	if objectTypes == nil {
		objectTypes = []string{"document", "external_file", "artifact"}
	}
	if len(objectTypes) == 0 {
		return nil, fmt.Errorf("%w: filters.object_types must not be empty", ErrAgentValidation)
	}
	seen := make(map[string]struct{}, len(objectTypes))
	normalizedTypes := make([]string, 0, len(objectTypes))
	for _, raw := range objectTypes {
		value := strings.ToLower(strings.TrimSpace(raw))
		if _, ok := contextV1BrowseObjectTypes[value]; !ok {
			return nil, fmt.Errorf("%w: filters.object_types contains unsupported value %q", ErrAgentValidation, raw)
		}
		if _, duplicate := seen[value]; duplicate {
			continue
		}
		seen[value] = struct{}{}
		normalizedTypes = append(normalizedTypes, value)
	}
	sort.Strings(normalizedTypes)
	cursor := strings.TrimSpace(req.Cursor)
	if cursor != "" && !strings.HasPrefix(cursor, contextV1BrowseCursorPrefix) {
		return nil, ErrContextCursorInvalid
	}
	return &normalizedContextV1BrowseRequest{
		Scope:       types.ContextV1InputRef{ObjectType: objectType, ObjectID: objectID},
		ObjectTypes: normalizedTypes, Limit: limit, Cursor: cursor,
	}, nil
}

func normalizeContextV1ReadRequest(req *types.ContextV1ReadRequest) (*types.ContextV1ReadRequest, error) {
	if req == nil {
		return nil, fmt.Errorf("%w: request is required", ErrAgentValidation)
	}
	cursor := strings.TrimSpace(req.Cursor)
	if cursor != "" {
		if req.Target != nil {
			return nil, fmt.Errorf("%w: target and cursor cannot be supplied together", ErrAgentValidation)
		}
		if !strings.HasPrefix(cursor, contextV1ReadCursorPrefix) {
			return nil, ErrContextCursorInvalid
		}
		return &types.ContextV1ReadRequest{Cursor: cursor}, nil
	}
	if req.Target == nil {
		return nil, fmt.Errorf("%w: target is required for the first page", ErrAgentValidation)
	}
	objectType := strings.ToLower(strings.TrimSpace(req.Target.ObjectType))
	objectID := strings.TrimSpace(req.Target.ObjectID)
	if _, ok := contextV1ReadObjectTypes[objectType]; !ok {
		return nil, fmt.Errorf("%w: target.object_type is not supported", ErrAgentValidation)
	}
	if objectID == "" {
		return nil, fmt.Errorf("%w: target.object_id is required", ErrAgentValidation)
	}
	canonicalID, err := normalizeContextV1ObjectID(objectType, objectID)
	if err != nil {
		return nil, err
	}
	return &types.ContextV1ReadRequest{Target: &types.ContextV1InputRef{ObjectType: objectType, ObjectID: canonicalID}}, nil
}

func normalizeContextV1ObjectID(objectType, objectID string) (string, error) {
	objectID = strings.TrimSpace(objectID)
	if objectType == "external_file" {
		for _, prefix := range []string{"requirement_asset:", "activity_attachment:"} {
			if strings.HasPrefix(objectID, prefix) {
				rawID := strings.TrimSpace(strings.TrimPrefix(objectID, prefix))
				canonicalID, err := normalizeContextV1UUID(rawID, "target.object_id")
				if err != nil {
					return "", err
				}
				return prefix + canonicalID, nil
			}
		}
		return "", fmt.Errorf("%w: target.object_id must use requirement_asset: or activity_attachment: prefix", ErrAgentValidation)
	}
	prefixes := map[string]string{
		"document": "document:",
		"artifact": "artifact:", "comment": "comment:",
	}
	prefix, namespaced := prefixes[objectType]
	if !namespaced {
		if objectType == "work_item" {
			return normalizeContextV1OpaqueID(objectID, "target.object_id")
		}
		return normalizeContextV1UUID(objectID, "target.object_id")
	}
	if !strings.HasPrefix(objectID, prefix) || strings.TrimSpace(strings.TrimPrefix(objectID, prefix)) == "" {
		return "", fmt.Errorf("%w: target.object_id must use %s prefix", ErrAgentValidation, prefix)
	}
	// Document IDs are stable doc_key values rather than UUIDs.
	if objectType == "document" {
		rawID := strings.TrimSpace(strings.TrimPrefix(objectID, prefix))
		canonicalID, err := normalizeContextV1OpaqueID(rawID, "target.object_id")
		if err != nil {
			return "", err
		}
		return prefix + canonicalID, nil
	}
	rawID := strings.TrimSpace(strings.TrimPrefix(objectID, prefix))
	canonicalID, err := normalizeContextV1UUID(rawID, "target.object_id")
	if err != nil {
		return "", err
	}
	return prefix + canonicalID, nil
}

func normalizeContextV1UUID(value, field string) (string, error) {
	parsed, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return "", fmt.Errorf("%w: %s must be a valid UUID", ErrAgentValidation, field)
	}
	return parsed.String(), nil
}

func normalizeContextV1OpaqueID(value, field string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > 256 || !utf8.ValidString(value) {
		return "", fmt.Errorf("%w: %s is invalid", ErrAgentValidation, field)
	}
	for _, char := range value {
		if unicode.IsControl(char) {
			return "", fmt.Errorf("%w: %s is invalid", ErrAgentValidation, field)
		}
	}
	return value, nil
}

func contextV1RawID(objectType, objectID string) string {
	if objectType == "external_file" {
		objectID = strings.TrimPrefix(objectID, "requirement_asset:")
		return strings.TrimPrefix(objectID, "activity_attachment:")
	}
	prefixes := map[string]string{
		"document": "document:",
		"artifact": "artifact:", "comment": "comment:",
	}
	return strings.TrimPrefix(objectID, prefixes[objectType])
}

type contextV1RequirementRow struct {
	ID                  string         `gorm:"column:id"`
	Title               string         `gorm:"column:title"`
	Status              string         `gorm:"column:status"`
	ParentRequirementID sql.NullString `gorm:"column:parent_requirement_id"`
	ProjectID           sql.NullString `gorm:"column:project_id"`
	ProjectName         sql.NullString `gorm:"column:project_name"`
	SpaceID             sql.NullString `gorm:"column:space_id"`
	SpaceName           sql.NullString `gorm:"column:space_name"`
	BusinessID          sql.NullString `gorm:"column:business_id"`
	BusinessName        sql.NullString `gorm:"column:business_name"`
	UpdatedAt           time.Time      `gorm:"column:updated_at"`
}

type contextV1PhaseRow struct {
	ID            string    `gorm:"column:id"`
	RequirementID string    `gorm:"column:requirement_id"`
	Name          string    `gorm:"column:phase_name"`
	Code          string    `gorm:"column:phase_code"`
	Status        string    `gorm:"column:status"`
	Order         int64     `gorm:"column:phase_order"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

type contextV1NodeRow struct {
	ID            string    `gorm:"column:id"`
	RequirementID string    `gorm:"column:requirement_id"`
	PhaseID       string    `gorm:"column:requirement_phase_id"`
	Title         string    `gorm:"column:title"`
	Status        string    `gorm:"column:status"`
	Order         int64     `gorm:"column:sort_order"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

type contextV1WorkItemRow struct {
	ID            string    `gorm:"column:id"`
	RequirementID string    `gorm:"column:requirement_id"`
	NodeID        string    `gorm:"column:requirement_node_id"`
	Title         string    `gorm:"column:title"`
	Status        string    `gorm:"column:status"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

type contextV1TaskRow struct {
	ID            string         `gorm:"column:id"`
	RequirementID sql.NullString `gorm:"column:requirement_id"`
	NodeID        sql.NullString `gorm:"column:requirement_node_id"`
	WorkItemID    sql.NullString `gorm:"column:work_item_id"`
	TaskNo        string         `gorm:"column:task_no"`
	Status        string         `gorm:"column:status"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
}

type contextV1ScopeTree struct {
	Scope            types.ContextV1ObjectRef
	Requirements     []contextV1RequirementRow
	Phases           []contextV1PhaseRow
	Nodes            []contextV1NodeRow
	WorkItems        []contextV1WorkItemRow
	Tasks            []contextV1TaskRow
	BugID            string
	BugTitle         string
	BugRequirementID string

	requirementsByID map[string]contextV1RequirementRow
	phasesByID       map[string]contextV1PhaseRow
	nodesByID        map[string]contextV1NodeRow
	workItemsByID    map[string]contextV1WorkItemRow
	tasksByID        map[string]contextV1TaskRow

	childHierarchyLoaded bool
}

type contextV1ScopeAnchor struct {
	ScopeRequirementID string
	BugID              string
	BugRequirementID   string
}

func (l *ContextV1Logic) loadContextV1ScopeTree(scope types.ContextV1InputRef, loadChildHierarchy bool) (*contextV1ScopeTree, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, ErrContextSourceUnavailable
	}
	anchor, scopeRef, err := l.resolveContextV1Scope(scope)
	if err != nil {
		return nil, err
	}
	tree := &contextV1ScopeTree{Scope: scopeRef, BugID: anchor.BugID, BugRequirementID: anchor.BugRequirementID}
	if anchor.BugID != "" {
		tree.BugTitle = scopeRef.Title
		tree.index()
		return tree, nil
	}

	query := l.svcCtx.DefaultDB.WithContext(l.ctx).
		Table("requirements AS r").
		Select(`r.id, r.title, r.status, r.parent_requirement_id, r.project_id,
			p.name AS project_name, p.space_id, s.name AS space_name,
			coalesce(r.business_id, p.business_id) AS business_id,
			b.name AS business_name, r.updated_at`).
		Joins("LEFT JOIN projects p ON p.id = r.project_id AND p.deleted_at IS NULL").
		Joins("LEFT JOIN spaces s ON s.id = p.space_id AND s.deleted_at IS NULL").
		Joins("LEFT JOIN business b ON b.id = coalesce(r.business_id, p.business_id) AND b.deleted_at IS NULL").
		Where("r.deleted_at IS NULL")

	switch scope.ObjectType {
	case "workspace":
	case "business":
		query = query.Where(`(r.business_id = ? OR p.business_id = ? OR
			EXISTS (SELECT 1 FROM requirement_business rb WHERE rb.requirement_id = r.id AND rb.business_id = ?) OR
			EXISTS (SELECT 1 FROM project_business pb WHERE pb.project_id = p.id AND pb.business_id = ?))`,
			scope.ObjectID, scope.ObjectID, scope.ObjectID, scope.ObjectID)
	case "space":
		query = query.Where("p.space_id = ?", scope.ObjectID)
	case "project":
		query = query.Where("r.project_id = ?", scope.ObjectID)
	case "requirement":
		query = query.Where(contextV1RequirementTreeCondition, anchor.ScopeRequirementID, contextV1MaxRequirementTreeDepth)
	case "phase", "node", "work_item", "requirement_task":
		query = query.Where("r.id = ?", anchor.ScopeRequirementID)
	}

	if !IsAdminFromCtx(l.ctx) {
		condition, args, condErr := l.agent.directReadableRequirementConditionWithoutSpaceScope("r")
		if condErr != nil {
			return nil, condErr
		}
		query = query.Where(condition, args...)
	}
	if err := query.Order("r.updated_at DESC, r.id ASC").Limit(contextV1MaxRequirementsPerScope + 1).Scan(&tree.Requirements).Error; err != nil {
		return nil, err
	}
	if len(tree.Requirements) > contextV1MaxRequirementsPerScope {
		return nil, ErrAgentResponseTooLarge
	}
	if scope.ObjectType == "business" {
		for index := range tree.Requirements {
			tree.Requirements[index].BusinessID = sql.NullString{String: scope.ObjectID, Valid: true}
			tree.Requirements[index].BusinessName = sql.NullString{String: scopeRef.Title, Valid: true}
		}
	}
	if anchor.ScopeRequirementID != "" && !containsContextV1Requirement(tree.Requirements, anchor.ScopeRequirementID) {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	if len(tree.Requirements) == 0 {
		tree.index()
		return tree, nil
	}
	// Requirement comments are requirement-scoped, so a comment-only browse
	// does not need phase/node/work-item/task rows. Avoid rejecting that request
	// merely because an unrelated child table exceeds the hierarchy cap.
	if !loadChildHierarchy {
		tree.index()
		return tree, nil
	}
	if err := l.loadContextV1ScopeTreeChildren(tree); err != nil {
		return nil, err
	}
	return tree, nil
}

func (l *ContextV1Logic) loadContextV1ScopeTreeChildren(tree *contextV1ScopeTree) error {
	if tree == nil || l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return ErrContextSourceUnavailable
	}
	if tree.childHierarchyLoaded {
		return nil
	}
	if tree.BugID != "" || len(tree.Requirements) == 0 {
		tree.childHierarchyLoaded = true
		tree.index()
		return nil
	}
	requirementIDs := make([]string, 0, len(tree.Requirements))
	for _, row := range tree.Requirements {
		requirementIDs = append(requirementIDs, row.ID)
	}
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	if err := db.Table("requirement_phases").
		Select("id, requirement_id, phase_name, phase_code, status, phase_order, updated_at").
		Where("requirement_id IN ? AND deleted_at IS NULL", requirementIDs).
		Order("phase_order ASC, id ASC").
		Limit(contextV1MaxBrowseCandidates + 1).
		Scan(&tree.Phases).Error; err != nil {
		return err
	}
	if len(tree.Phases) > contextV1MaxBrowseCandidates {
		return ErrAgentResponseTooLarge
	}
	if err := db.Table("requirement_nodes").
		Select("id, requirement_id, requirement_phase_id, title, status, sort_order, updated_at").
		Where("requirement_id IN ? AND deleted_at IS NULL", requirementIDs).
		Order("sort_order ASC, id ASC").
		Limit(contextV1MaxBrowseCandidates + 1).
		Scan(&tree.Nodes).Error; err != nil {
		return err
	}
	if len(tree.Nodes) > contextV1MaxBrowseCandidates {
		return ErrAgentResponseTooLarge
	}
	if err := db.Table("work_items").
		Select("id, requirement_id, requirement_node_id, title, status, updated_at").
		Where("requirement_id IN ? AND deleted_at IS NULL", requirementIDs).
		Order("updated_at DESC, id ASC").
		Limit(contextV1MaxBrowseCandidates + 1).
		Scan(&tree.WorkItems).Error; err != nil {
		return err
	}
	if len(tree.WorkItems) > contextV1MaxBrowseCandidates {
		return ErrAgentResponseTooLarge
	}
	if err := db.Table("requirement_tasks").
		Select("id, requirement_id, requirement_node_id, work_item_id, task_no, status, updated_at").
		Where("requirement_id IN ? AND deleted_at IS NULL", requirementIDs).
		Order("updated_at DESC, id ASC").
		Limit(contextV1MaxBrowseCandidates + 1).
		Scan(&tree.Tasks).Error; err != nil {
		return err
	}
	if len(tree.Tasks) > contextV1MaxBrowseCandidates {
		return ErrAgentResponseTooLarge
	}
	tree.childHierarchyLoaded = true
	tree.index()
	return nil
}

func (l *ContextV1Logic) resolveContextV1Scope(scope types.ContextV1InputRef) (contextV1ScopeAnchor, types.ContextV1ObjectRef, error) {
	db := l.svcCtx.DefaultDB.WithContext(l.ctx)
	ref := types.ContextV1ObjectRef{ObjectType: scope.ObjectType, ObjectID: scope.ObjectID}
	anchor := contextV1ScopeAnchor{}
	switch scope.ObjectType {
	case "workspace":
		ref.Title = "Current workspace"
		return anchor, ref, nil
	case "business":
		var row struct{ Name string }
		if err := db.Table("business").Select("name").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		if !l.contextV1BusinessAllowed(scope.ObjectID) {
			return anchor, ref, ErrContextObjectNotFoundOrForbidden
		}
		ref.Title = row.Name
		return anchor, ref, nil
	case "space":
		var row struct{ Name string }
		if err := db.Table("spaces").Select("name").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		if !l.contextV1SpaceAllowed(scope.ObjectID) {
			return anchor, ref, ErrContextObjectNotFoundOrForbidden
		}
		ref.Title = row.Name
		return anchor, ref, nil
	case "project":
		var row struct{ Name string }
		if err := db.Table("projects").Select("name").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		if allowed, err := l.contextV1ProjectReadable(scope.ObjectID); err != nil {
			return anchor, ref, err
		} else if !allowed {
			return anchor, ref, ErrContextObjectNotFoundOrForbidden
		}
		ref.Title = row.Name
		return anchor, ref, nil
	case "requirement":
		anchor.ScopeRequirementID = scope.ObjectID
		var row struct{ Title string }
		if err := db.Table("requirements").Select("title").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		ref.Title = row.Title
	case "phase":
		var row struct {
			RequirementID string `gorm:"column:requirement_id"`
			Title         string `gorm:"column:phase_name"`
		}
		if err := db.Table("requirement_phases").Select("requirement_id, phase_name").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		anchor.ScopeRequirementID, ref.Title = row.RequirementID, row.Title
	case "node":
		var row struct {
			RequirementID string `gorm:"column:requirement_id"`
			Title         string `gorm:"column:title"`
		}
		if err := db.Table("requirement_nodes").Select("requirement_id, title").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		anchor.ScopeRequirementID, ref.Title = row.RequirementID, row.Title
	case "work_item":
		var row struct {
			RequirementID string `gorm:"column:requirement_id"`
			Title         string `gorm:"column:title"`
		}
		if err := db.Table("work_items").Select("requirement_id, title").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		anchor.ScopeRequirementID, ref.Title = row.RequirementID, row.Title
	case "requirement_task":
		var row struct {
			RequirementID sql.NullString `gorm:"column:requirement_id"`
			TaskNo        string         `gorm:"column:task_no"`
		}
		if err := db.Table("requirement_tasks").Select("requirement_id, task_no").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		anchor.ScopeRequirementID, ref.Title = strings.TrimSpace(row.RequirementID.String), row.TaskNo
		if anchor.ScopeRequirementID == "" {
			return anchor, ref, ErrContextObjectNotFoundOrForbidden
		}
	case "bug":
		var row struct {
			ID            string         `gorm:"column:id"`
			Title         string         `gorm:"column:title"`
			RequirementID sql.NullString `gorm:"column:requirement_id"`
		}
		if err := db.Table("bugs").Select("id, title, requirement_id").Where("id = ? AND deleted_at IS NULL", scope.ObjectID).Take(&row).Error; err != nil {
			return anchor, ref, contextV1NotFound(err)
		}
		if allowed, err := l.contextV1BugReadable(scope.ObjectID); err != nil {
			return anchor, ref, err
		} else if !allowed {
			return anchor, ref, ErrContextObjectNotFoundOrForbidden
		}
		anchor.BugID, anchor.BugRequirementID = row.ID, strings.TrimSpace(row.RequirementID.String)
		ref.Title = row.Title
		return anchor, ref, nil
	}
	if anchor.ScopeRequirementID != "" {
		allowed, err := l.contextV1RequirementReadable(anchor.ScopeRequirementID)
		if err != nil {
			return anchor, ref, err
		}
		if !allowed {
			return anchor, ref, ErrContextObjectNotFoundOrForbidden
		}
	}
	return anchor, ref, nil
}

func (l *ContextV1Logic) contextV1RequirementReadable(requirementID string) (bool, error) {
	query := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements AS r").Where("r.id = ? AND r.deleted_at IS NULL", requirementID)
	if !IsAdminFromCtx(l.ctx) {
		condition, args, err := l.agent.directReadableRequirementConditionWithoutSpaceScope("r")
		if err != nil {
			return false, err
		}
		query = query.Where(condition, args...)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

func (l *ContextV1Logic) contextV1ProjectReadable(projectID string) (bool, error) {
	if IsAdminFromCtx(l.ctx) {
		return true, nil
	}
	condition, args, err := l.contextV1ProjectReadableCondition()
	if err != nil {
		return false, err
	}
	var count int64
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Table("projects AS p").
		Where("p.id = ? AND p.deleted_at IS NULL", projectID).
		Where(condition, args...).Count(&count).Error
	return count > 0, err
}

func (l *ContextV1Logic) contextV1ProjectReadableCondition() (string, []any, error) {
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return "", nil, err
	}
	parts := []string{
		"p.created_by = ?", "p.owner_user_id = ?",
		"EXISTS (SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = ? AND pm.deleted_at IS NULL)",
	}
	args := []any{userID, userID, userID}
	if scope, ok := ctxkey.GetListScope(l.ctx); ok {
		if len(scope.BusinessIDs) > 0 {
			parts = append(parts, "(p.business_id IN ? OR EXISTS (SELECT 1 FROM project_business pb WHERE pb.project_id = p.id AND pb.business_id IN ?))")
			args = append(args, scope.BusinessIDs, scope.BusinessIDs)
		}
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

func (l *ContextV1Logic) contextV1BugReadable(bugID string) (bool, error) {
	if IsAdminFromCtx(l.ctx) {
		return true, nil
	}
	condition, args, err := l.contextV1BugReadableCondition()
	if err != nil {
		return false, err
	}
	var count int64
	err = l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bugs AS b").
		Where("b.id = ? AND b.deleted_at IS NULL", bugID).
		Where(condition, args...).Count(&count).Error
	return count > 0, err
}

// contextV1BugReadableCondition mirrors the authenticated Bug Query/List
// visibility contract. Neither project membership nor a direct relationship to
// the parent requirement grants Bug access by itself; the caller must have a
// direct Bug relationship or an authorized Bug/requirement business scope.
func (l *ContextV1Logic) contextV1BugReadableCondition() (string, []any, error) {
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return "", nil, err
	}
	parts := []string{
		`(b.assignee_user_id = ? OR EXISTS (
			SELECT 1
			FROM bug_work_items bw_auth
			JOIN work_items wi_auth ON wi_auth.id = bw_auth.work_item_id AND wi_auth.deleted_at IS NULL
			WHERE bw_auth.bug_id = b.id AND wi_auth.assignee_user_id = ?
		))`,
		"b.discoverer_id = ?",
		"b.created_by = ?",
		"b.watchers @> to_jsonb(CAST(? AS text))",
	}
	args := []any{userID, userID, userID, userID, userID}
	if scope, ok := ctxkey.GetListScope(l.ctx); ok && len(scope.BusinessIDs) > 0 {
		parts = append(parts, `(b.primary_business_id IN ?
			OR EXISTS (SELECT 1 FROM bug_business bb_auth WHERE bb_auth.bug_id = b.id AND bb_auth.business_id IN ?)
			OR EXISTS (
				SELECT 1
				FROM requirements r_auth
				WHERE r_auth.id = b.requirement_id
					AND r_auth.deleted_at IS NULL
					AND (r_auth.business_id IN ? OR EXISTS (
						SELECT 1 FROM requirement_business rb_auth
						WHERE rb_auth.requirement_id = r_auth.id AND rb_auth.business_id IN ?
					))
			))`)
		args = append(args, scope.BusinessIDs, scope.BusinessIDs, scope.BusinessIDs, scope.BusinessIDs)
	}
	return "(" + strings.Join(parts, " OR ") + ")", args, nil
}

func (l *ContextV1Logic) contextV1BusinessAllowed(id string) bool {
	if IsAdminFromCtx(l.ctx) {
		return true
	}
	scope, ok := ctxkey.GetListScope(l.ctx)
	return ok && containsContextV1String(scope.BusinessIDs, id)
}

func (l *ContextV1Logic) contextV1SpaceAllowed(id string) bool {
	if IsAdminFromCtx(l.ctx) {
		return true
	}
	scope, ok := ctxkey.GetListScope(l.ctx)
	return ok && containsContextV1String(scope.SpaceIDs, id)
}

func (tree *contextV1ScopeTree) index() {
	tree.requirementsByID = make(map[string]contextV1RequirementRow, len(tree.Requirements))
	tree.phasesByID = make(map[string]contextV1PhaseRow, len(tree.Phases))
	tree.nodesByID = make(map[string]contextV1NodeRow, len(tree.Nodes))
	tree.workItemsByID = make(map[string]contextV1WorkItemRow, len(tree.WorkItems))
	tree.tasksByID = make(map[string]contextV1TaskRow, len(tree.Tasks))
	for _, row := range tree.Requirements {
		tree.requirementsByID[row.ID] = row
	}
	for _, row := range tree.Phases {
		tree.phasesByID[row.ID] = row
	}
	for _, row := range tree.Nodes {
		tree.nodesByID[row.ID] = row
	}
	for _, row := range tree.WorkItems {
		tree.workItemsByID[row.ID] = row
	}
	for _, row := range tree.Tasks {
		tree.tasksByID[row.ID] = row
	}
}

func containsContextV1Requirement(rows []contextV1RequirementRow, id string) bool {
	for _, row := range rows {
		if row.ID == id {
			return true
		}
	}
	return false
}

func containsContextV1String(values []string, target string) bool {
	for _, value := range values {
		if strings.TrimSpace(value) == target {
			return true
		}
	}
	return false
}

func contextV1NotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrContextObjectNotFoundOrForbidden
	}
	return err
}

package logic

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	contextsearch "gateai_aicp/packages/context-search"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type contextV2MongoActivityLane struct{ logic *ContextV2Logic }

func (*contextV2MongoActivityLane) Name() string { return "mongo-activity" }

type contextV2ActivityObjectRef struct {
	ObjectType    string `gorm:"column:object_type"`
	ObjectID      string `gorm:"column:object_id"`
	RequirementID string `gorm:"column:requirement_id"`
	Title         string `gorm:"column:title"`
}

type contextV2ActivityCommentRow struct {
	activityCommentDocument `bson:",inline"`
	Score                   float64 `bson:"score"`
}

func (lane *contextV2MongoActivityLane) Search(ctx context.Context, plan *contextV2SearchPlan, query string, limit int) ([]contextV2Candidate, error) {
	l := lane.logic
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil || l.svcCtx.DefaultDB == nil {
		return nil, ErrContextSourceUnavailable
	}
	if !contextV2Contains(plan.Request.ObjectTypes, "comment") || len(plan.RequirementIDs) == 0 {
		return []contextV2Candidate{}, nil
	}
	refs, err := l.contextV2ActivityRefsForPlan(ctx, plan)
	if err != nil {
		return nil, err
	}
	scopedRefs, commentIDs := contextV2FilterActivitySources(refs, plan.Request.Sources)
	if len(scopedRefs) == 0 {
		return []contextV2Candidate{}, nil
	}

	scopeClauses := contextV2ActivityObjectClauses(refs)
	filter := bson.M{
		"$and":                  bson.A{bson.M{"$or": scopeClauses}},
		"item_type":             bson.M{"$in": bson.A{types.ActivityItemTypeComment, types.ActivityItemTypeReply}},
		"deleted_at":            bson.M{"$exists": false},
		"contextSearch.version": contextsearch.TokenizerVersion,
		"$expr":                 bson.M{"$eq": bson.A{"$contextSearch.sourceUpdatedAt", "$updated_at"}},
	}
	if len(plan.Request.Sources) > 0 {
		sourceClauses := make([]bson.M, 0, len(scopeClauses)+1)
		if len(commentIDs) > 0 {
			sourceClauses = append(sourceClauses, bson.M{"id": bson.M{"$in": commentIDs}})
		}
		if len(commentIDs) == 0 || len(scopedRefs) < len(refs) {
			sourceClauses = append(sourceClauses, bson.M{"$or": contextV2ActivityObjectClauses(scopedRefs)})
		}
		if len(sourceClauses) == 0 {
			return []contextV2Candidate{}, nil
		}
		filter["$and"] = append(filter["$and"].(bson.A), bson.M{"$or": sourceClauses})
	}
	contextV2ApplyTimeRangeFilter(filter, "created_at", plan.Request)

	terms := contextsearch.Tokenizer{}.Terms(query)
	if terms == "" {
		return []contextV2Candidate{}, nil
	}
	mongoQuery := contextV2MongoQueryPlan(query, terms, plan.ExactEnabled)
	projection := bson.M{
		"id": 1, "object_type": 1, "object_id": 1, "item_type": 1, "author": 1,
		"content": 1, "created_at": 1, "updated_at": 1, "deleted_at": 1, "contextSearch": 1,
	}
	opts := options.Find().SetLimit(int64(limit)).SetProjection(projection)
	if mongoQuery.ExactTerm != "" {
		filter["contextSearch.exactVersion"] = contextsearch.ExactExtractorVersion
		filter["contextSearch.exactTerms"] = mongoQuery.ExactTerm
		opts.SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "id", Value: 1}})
	} else {
		filter["$text"] = bson.M{"$search": mongoQuery.TextSearch}
		projection["score"] = bson.M{"$meta": "textScore"}
		opts.SetSort(bson.D{{Key: "score", Value: bson.M{"$meta": "textScore"}}})
	}
	cursor, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	rows := make([]contextV2ActivityCommentRow, 0)
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}

	requirementByObject := make(map[string]string, len(refs))
	titleByObject := make(map[string]string, len(refs))
	for _, ref := range refs {
		key := contextV2ActivityObjectKey(ref.ObjectType, ref.ObjectID)
		requirementByObject[key] = ref.RequirementID
		titleByObject[key] = ref.Title
	}
	result := make([]contextV2Candidate, 0, len(rows))
	for index, row := range rows {
		doc := row.activityCommentDocument
		if doc.ContextSearch == nil || doc.ContextSearch.Version != contextsearch.TokenizerVersion ||
			!doc.ContextSearch.SourceUpdatedAt.Equal(doc.UpdatedAt) ||
			(mongoQuery.ExactTerm != "" && doc.ContextSearch.ExactVersion != contextsearch.ExactExtractorVersion) {
			continue
		}
		content, title := contextV2ActivityCommentContent(doc)
		if content == "" {
			continue
		}
		objectKey := contextV2ActivityObjectKey(doc.ObjectType, doc.ObjectID)
		requirementID := requirementByObject[objectKey]
		if requirementID == "" {
			continue
		}
		pathText := strings.TrimSpace(titleByObject[objectKey])
		if pathText == "" {
			pathText = doc.ObjectType + " / " + doc.ObjectID
		}
		result = append(result, contextV2Candidate{
			Lane: lane.Name(), Reader: "mongo-activity-comment", PublicObjectType: "comment", PublicObjectID: doc.ID,
			SourceType: activityCommentsCollection, SourceID: doc.ID, Title: title, PathText: pathText,
			Content: content, RequirementID: requirementID,
			Revision: doc.UpdatedAt.UTC().Format(time.RFC3339Nano), ContentHash: contextV2SHA256(content),
			LocalScore: contextV2LocalRelevance(row.Score, title, pathText, content, query),
			StartLine:  1, EndLine: contextV2LineCount(content), AllowedStartLine: 1, AllowedEndLine: contextV2LineCount(content),
			LocalRank: index + 1, SourcesMatched: len(plan.Request.Sources) > 0,
		})
	}
	return contextV2RankLocalCandidates(result), nil
}

func (l *ContextV2Logic) contextV2LoadActivityObjectRefs(ctx context.Context, requirementIDs []string) ([]contextV2ActivityObjectRef, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil || len(requirementIDs) == 0 {
		return []contextV2ActivityObjectRef{}, nil
	}
	refs := make([]contextV2ActivityObjectRef, 0, len(requirementIDs))
	for _, requirementID := range requirementIDs {
		refs = append(refs, contextV2ActivityObjectRef{ObjectType: "requirement", ObjectID: requirementID, RequirementID: requirementID})
	}
	queries := []string{
		`SELECT 'task' AS object_type, id::text AS object_id, requirement_id::text AS requirement_id, COALESCE(title, '') AS title FROM work_items WHERE requirement_id IN ? AND deleted_at IS NULL`,
		`SELECT 'task' AS object_type, id::text AS object_id, requirement_id::text AS requirement_id, COALESCE(task_no, '') AS title FROM requirement_tasks WHERE requirement_id IN ? AND deleted_at IS NULL`,
		`SELECT 'bug' AS object_type, id::text AS object_id, requirement_id::text AS requirement_id, COALESCE(title, '') AS title FROM bugs WHERE requirement_id IN ? AND deleted_at IS NULL`,
	}
	for _, query := range queries {
		var rows []contextV2ActivityObjectRef
		if err := l.svcCtx.DefaultDB.WithContext(ctx).Raw(query, requirementIDs).Scan(&rows).Error; err != nil {
			return nil, err
		}
		refs = append(refs, rows...)
	}
	dedup := make(map[string]contextV2ActivityObjectRef, len(refs))
	for _, ref := range refs {
		if ref.ObjectID == "" || ref.RequirementID == "" {
			continue
		}
		key := contextV2ActivityObjectKey(ref.ObjectType, ref.ObjectID)
		if _, exists := dedup[key]; !exists {
			dedup[key] = ref
		}
	}
	result := make([]contextV2ActivityObjectRef, 0, len(dedup))
	for _, ref := range dedup {
		result = append(result, ref)
	}
	sort.Slice(result, func(i, j int) bool {
		return contextV2ActivityObjectKey(result[i].ObjectType, result[i].ObjectID) < contextV2ActivityObjectKey(result[j].ObjectType, result[j].ObjectID)
	})
	return result, nil
}

func (l *ContextV2Logic) contextV2ActivityRefsForPlan(ctx context.Context, plan *contextV2SearchPlan) ([]contextV2ActivityObjectRef, error) {
	if plan == nil || plan.Request == nil {
		return nil, ErrContextV2SearchCursorInvalid
	}
	if plan.ActivityReady {
		return plan.ActivityRefs, nil
	}
	refs, err := l.contextV2LoadActivityObjectRefs(ctx, plan.RequirementIDs)
	if err != nil {
		return nil, err
	}
	tree, err := NewContextV1Logic(ctx, l.svcCtx).loadContextV1ScopeTree(types.ContextV1InputRef{
		ObjectType: plan.Request.Scope.ObjectType, ObjectID: plan.Request.Scope.ObjectID,
	}, true)
	if err != nil {
		return nil, err
	}
	plan.ActivityRefs = contextV2ActivityRefsWithinScope(tree, plan.Request.Scope, refs)
	plan.ActivityRefSet = make(map[string]struct{}, len(plan.ActivityRefs))
	for _, ref := range plan.ActivityRefs {
		plan.ActivityRefSet[contextV2ActivityObjectKey(ref.ObjectType, ref.ObjectID)] = struct{}{}
	}
	plan.ActivityReady = true
	return plan.ActivityRefs, nil
}

func contextV2ActivityRefsWithinScope(tree *contextV1ScopeTree, scope types.ContextV2Ref, refs []contextV2ActivityObjectRef) []contextV2ActivityObjectRef {
	if tree == nil {
		return []contextV2ActivityObjectRef{}
	}
	result := make([]contextV2ActivityObjectRef, 0, len(refs))
	if scope.ObjectType == "bug" {
		for _, ref := range refs {
			if ref.ObjectType == "bug" && ref.ObjectID == scope.ObjectID {
				result = append(result, ref)
			}
		}
		return result
	}
	v1Scope := types.ContextV1InputRef{ObjectType: scope.ObjectType, ObjectID: scope.ObjectID}
	for _, ref := range refs {
		path := tree.contextV1ActivityObjectPath(ref)
		if len(path) > 0 && contextV1PathInScope(path, v1Scope) {
			result = append(result, ref)
		}
	}
	return result
}

func contextV2FilterActivitySources(refs []contextV2ActivityObjectRef, sources []types.ContextV2Ref) ([]contextV2ActivityObjectRef, []string) {
	if len(sources) == 0 {
		return append([]contextV2ActivityObjectRef(nil), refs...), nil
	}
	commentIDs := make([]string, 0)
	allowedObjects := make(map[string]struct{})
	allowedRequirements := make(map[string]struct{})
	commentOnly := true
	for _, source := range sources {
		switch source.ObjectType {
		case "comment":
			commentIDs = append(commentIDs, source.ObjectID)
		case "requirement":
			commentOnly = false
			allowedRequirements[source.ObjectID] = struct{}{}
		case "work_item", "requirement_task":
			commentOnly = false
			allowedObjects[contextV2ActivityObjectKey("task", source.ObjectID)] = struct{}{}
		case "bug":
			commentOnly = false
			allowedObjects[contextV2ActivityObjectKey("bug", source.ObjectID)] = struct{}{}
		}
	}
	if commentOnly && len(commentIDs) > 0 {
		return append([]contextV2ActivityObjectRef(nil), refs...), commentIDs
	}
	filtered := make([]contextV2ActivityObjectRef, 0)
	for _, ref := range refs {
		_, direct := allowedObjects[contextV2ActivityObjectKey(ref.ObjectType, ref.ObjectID)]
		_, byRequirement := allowedRequirements[ref.RequirementID]
		if direct || byRequirement {
			filtered = append(filtered, ref)
		}
	}
	return filtered, commentIDs
}

func contextV2ActivityObjectClauses(refs []contextV2ActivityObjectRef) []bson.M {
	idsByType := make(map[string][]string)
	for _, ref := range refs {
		idsByType[ref.ObjectType] = append(idsByType[ref.ObjectType], ref.ObjectID)
	}
	typesSorted := make([]string, 0, len(idsByType))
	for objectType := range idsByType {
		typesSorted = append(typesSorted, objectType)
	}
	sort.Strings(typesSorted)
	clauses := make([]bson.M, 0, len(typesSorted))
	for _, objectType := range typesSorted {
		clauses = append(clauses, bson.M{"object_type": objectType, "object_id": bson.M{"$in": idsByType[objectType]}})
	}
	return clauses
}

func contextV2ActivityObjectKey(objectType, objectID string) string {
	return strings.TrimSpace(objectType) + "\x00" + strings.TrimSpace(objectID)
}

func contextV2ActivityCommentContent(doc activityCommentDocument) (string, string) {
	content := strings.TrimSpace(doc.Content.Raw)
	if doc.Content.Format == types.ActivityContentFormatHTML {
		content = strings.TrimSpace(contextsearch.HTMLText(content))
	}
	prefix := "评论"
	if doc.ItemType == types.ActivityItemTypeReply {
		prefix = "回复"
	}
	author := strings.TrimSpace(doc.Author.Name)
	if author == "" {
		author = "未知用户"
	}
	return content, prefix + " · " + author
}

type contextV2MongoActivityEvidenceReader struct{ logic *ContextV2Logic }

func (reader *contextV2MongoActivityEvidenceReader) Read(ctx context.Context, locator contextV2EvidenceLocator, lineRange types.ContextV2LineRange) (string, error) {
	l := reader.logic
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil || l.svcCtx.DefaultDB == nil || locator.SourceType != activityCommentsCollection {
		return "", ErrContextSourceUnavailable
	}
	var doc activityCommentDocument
	err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).FindOne(ctx, bson.M{
		"id": locator.SourceID, "item_type": bson.M{"$in": bson.A{types.ActivityItemTypeComment, types.ActivityItemTypeReply}},
		"deleted_at": bson.M{"$exists": false},
	}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", ErrContextStaleEvidence
	}
	if err != nil {
		return "", err
	}
	content, _ := contextV2ActivityCommentContent(doc)
	if content == "" || doc.ContextSearch == nil || doc.ContextSearch.Version != contextsearch.TokenizerVersion ||
		!doc.ContextSearch.SourceUpdatedAt.Equal(doc.UpdatedAt) {
		return "", ErrContextStaleEvidence
	}
	if doc.UpdatedAt.UTC().Format(time.RFC3339Nano) != locator.Revision || contextV2SHA256(content) != locator.ContentHash {
		return "", ErrContextStaleEvidence
	}
	requirementIDs, _, err := l.contextV2ScopeRequirements(ctx, types.ContextV2Ref{ObjectType: locator.ScopeObjectType, ObjectID: locator.ScopeObjectID})
	if err != nil {
		return "", err
	}
	refs, err := l.contextV2LoadActivityObjectRefs(ctx, requirementIDs)
	if err != nil {
		return "", err
	}
	tree, err := NewContextV1Logic(ctx, l.svcCtx).loadContextV1ScopeTree(types.ContextV1InputRef{
		ObjectType: locator.ScopeObjectType, ObjectID: locator.ScopeObjectID,
	}, true)
	if err != nil {
		return "", err
	}
	refs = contextV2ActivityRefsWithinScope(tree, types.ContextV2Ref{ObjectType: locator.ScopeObjectType, ObjectID: locator.ScopeObjectID}, refs)
	currentRequirementID := ""
	key := contextV2ActivityObjectKey(doc.ObjectType, doc.ObjectID)
	for _, ref := range refs {
		if contextV2ActivityObjectKey(ref.ObjectType, ref.ObjectID) == key {
			currentRequirementID = ref.RequirementID
			break
		}
	}
	if currentRequirementID == "" || currentRequirementID != locator.RequirementID || locator.PublicObjectID != doc.ID {
		return "", ErrContextStaleEvidence
	}
	return contextV2SliceLines(content, lineRange)
}

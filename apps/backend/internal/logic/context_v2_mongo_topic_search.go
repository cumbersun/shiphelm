package logic

import (
	"context"
	"sort"
	"strings"
	"time"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/types"
	"gateai_aicp/packages/context-search"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type contextV2MongoTopicLane struct{ logic *ContextV2Logic }

func (*contextV2MongoTopicLane) Name() string { return "mongo-topic" }

func (lane *contextV2MongoTopicLane) Search(ctx context.Context, plan *contextV2SearchPlan, query string, limit int) ([]contextV2Candidate, error) {
	l := lane.logic
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil || l.svcCtx.RoomRepo == nil {
		return nil, ErrContextSourceUnavailable
	}
	topicScope, err := l.contextV2AllowedTopicScope(ctx, plan)
	if err != nil || topicScope.empty() {
		return nil, err
	}
	terms := contextsearch.Tokenizer{}.Terms(query)
	if terms == "" {
		return []contextV2Candidate{}, nil
	}
	result := make([]contextV2Candidate, 0, limit*2)
	if contextV2Contains(plan.Request.ObjectTypes, "document") {
		docs, findErr := l.contextV2FindTopicDocuments(ctx, topicScope, query, terms, limit, plan)
		if findErr != nil {
			return nil, findErr
		}
		for index, doc := range docs {
			content := strings.TrimSpace(doc.Content)
			if content == "" {
				continue
			}
			result = append(result, contextV2Candidate{
				Lane: lane.Name(), Reader: "mongo-topic-document", PublicObjectType: "document", PublicObjectID: doc.DocID,
				SourceType: mtopic.CollDocuments, SourceID: doc.DocID, Title: doc.Title, PathText: topicScope.RoomNames[doc.RoomID],
				Content: content, RoomID: doc.RoomID, TopicID: doc.TopicID, RoomScoped: true,
				SourcesMatched: len(plan.Request.Sources) > 0,
				RequirementID:  topicScope.requirementID(doc.RoomID, doc.TopicID),
				Revision:       doc.UpdatedAt.UTC().Format(time.RFC3339Nano), ContentHash: contextV2SHA256(content),
				LocalScore: contextV2LocalRelevance(doc.Score, doc.Title, topicScope.RoomNames[doc.RoomID], content, query),
				StartLine:  1, EndLine: contextV2LineCount(content), AllowedStartLine: 1, AllowedEndLine: contextV2LineCount(content), LocalRank: index + 1,
			})
		}
	}
	if contextV2Contains(plan.Request.ObjectTypes, "artifact") {
		artifacts, findErr := l.contextV2FindTopicArtifacts(ctx, topicScope, query, terms, limit, plan)
		if findErr != nil {
			return nil, findErr
		}
		for index, artifact := range artifacts {
			content := strings.TrimSpace(contextsearch.HTMLText(artifact.Content))
			if content == "" {
				continue
			}
			result = append(result, contextV2Candidate{
				Lane: lane.Name(), Reader: "mongo-topic-artifact", PublicObjectType: "artifact", PublicObjectID: artifact.ArtifactID,
				SourceType: mtopic.CollArtifacts, SourceID: artifact.ArtifactID, Title: artifact.Title, PathText: topicScope.RoomNames[artifact.RoomID],
				Content: content, RoomID: artifact.RoomID, TopicID: artifact.TopicID, RoomScoped: true,
				SourcesMatched: len(plan.Request.Sources) > 0,
				RequirementID:  topicScope.requirementID(artifact.RoomID, artifact.TopicID),
				Revision:       artifact.UpdatedAt.UTC().Format(time.RFC3339Nano), ContentHash: contextV2SHA256(content),
				LocalScore: contextV2LocalRelevance(artifact.Score, artifact.Title, topicScope.RoomNames[artifact.RoomID], content, query),
				StartLine:  1, EndLine: contextV2LineCount(content), AllowedStartLine: 1, AllowedEndLine: contextV2LineCount(content), LocalRank: index + 1,
			})
		}
	}
	return contextV2RankLocalCandidates(result), nil
}

type contextV2TopicScope struct {
	Workspace              bool
	AccessibleRoomIDs      []string
	DirectRoomRequirements map[string]string
	TopicRequirements      map[string]string
	RoomNames              map[string]string
}

func (scope contextV2TopicScope) empty() bool {
	if len(scope.AccessibleRoomIDs) == 0 {
		return true
	}
	return !scope.Workspace && len(scope.DirectRoomRequirements) == 0 && len(scope.TopicRequirements) == 0
}

func (scope contextV2TopicScope) requirementID(roomID, topicID string) string {
	if requirementID := scope.TopicRequirements[topicID]; requirementID != "" {
		return requirementID
	}
	return scope.DirectRoomRequirements[roomID]
}

func (l *ContextV2Logic) contextV2AllowedTopicScope(ctx context.Context, plan *contextV2SearchPlan) (contextV2TopicScope, error) {
	result := contextV2TopicScope{
		Workspace:              plan.Request.Scope.ObjectType == "workspace",
		DirectRoomRequirements: make(map[string]string),
		TopicRequirements:      make(map[string]string),
		RoomNames:              make(map[string]string),
	}
	rooms, err := l.svcCtx.RoomRepo.ListByUser(ctx, plan.UserID)
	if err != nil {
		return result, err
	}
	for _, room := range rooms {
		result.AccessibleRoomIDs = append(result.AccessibleRoomIDs, room.RoomID)
		result.RoomNames[room.RoomID] = room.Name
		if result.Workspace {
			result.DirectRoomRequirements[room.RoomID] = room.OriginRequirementID
			continue
		}
		if _, ok := plan.RequirementSet[room.OriginRequirementID]; ok && room.OriginRequirementID != "" {
			result.DirectRoomRequirements[room.RoomID] = room.OriginRequirementID
		}
	}
	sort.Strings(result.AccessibleRoomIDs)
	threadRequirementIDs := plan.RequirementIDs
	if result.Workspace {
		threadRequirementIDs = contextV2SourceRequirementIDs(plan.Request.Sources)
	}
	if len(threadRequirementIDs) > 0 && len(result.AccessibleRoomIDs) > 0 {
		filter := bson.M{"roomId": bson.M{"$in": result.AccessibleRoomIDs}, "origin.requirementId": bson.M{"$in": threadRequirementIDs}}
		cursor, findErr := l.svcCtx.MongoDB.Collection(mtopic.CollThreads).Find(ctx, filter, options.Find().SetProjection(bson.M{"topicId": 1, "roomId": 1, "origin.requirementId": 1}))
		if findErr != nil {
			return result, findErr
		}
		defer cursor.Close(ctx)
		var rows []struct {
			TopicID string `bson:"topicId"`
			RoomID  string `bson:"roomId"`
			Origin  struct {
				RequirementID string `bson:"requirementId"`
			} `bson:"origin"`
		}
		if decodeErr := cursor.All(ctx, &rows); decodeErr != nil {
			return result, decodeErr
		}
		for _, row := range rows {
			if row.TopicID != "" && row.Origin.RequirementID != "" {
				result.TopicRequirements[row.TopicID] = row.Origin.RequirementID
			}
		}
	}
	return result, nil
}

type contextV2TopicDocumentRow struct {
	mtopic.Doc `bson:",inline"`
	Score      float64 `bson:"score"`
}

func (l *ContextV2Logic) contextV2FindTopicDocuments(ctx context.Context, topicScope contextV2TopicScope, query, terms string, limit int, plan *contextV2SearchPlan) ([]contextV2TopicDocumentRow, error) {
	filter := bson.M{
		"visibility": "shared", "contextSearch.version": contextsearch.TokenizerVersion,
		"$expr": bson.M{"$eq": bson.A{"$contextSearch.sourceUpdatedAt", "$updatedAt"}},
	}
	mongoQuery := contextV2MongoQueryPlan(query, terms, plan.ExactEnabled)
	if mongoQuery.ExactTerm != "" {
		filter["contextSearch.exactVersion"] = contextsearch.ExactExtractorVersion
		filter["contextSearch.exactTerms"] = mongoQuery.ExactTerm
	} else {
		filter["$text"] = bson.M{"$search": mongoQuery.TextSearch}
	}
	contextV2ApplyTopicScopeFilter(filter, topicScope)
	if !contextV2ApplyTopicSourceFilter(filter, plan.Request, topicScope, "document", "docId") {
		return []contextV2TopicDocumentRow{}, nil
	}
	contextV2ApplyCreatedAtFilter(filter, plan.Request)
	projection := bson.M{"docId": 1, "topicId": 1, "roomId": 1,
		"visibility": 1, "title": 1, "content": 1, "createdAt": 1, "updatedAt": 1, "contextSearch": 1,
	}
	opts := options.Find().SetLimit(int64(limit)).SetProjection(projection)
	if mongoQuery.ExactTerm != "" {
		opts.SetSort(bson.D{{Key: "updatedAt", Value: -1}, {Key: "docId", Value: 1}})
	} else {
		projection["score"] = bson.M{"$meta": "textScore"}
		opts.SetSort(bson.D{{Key: "score", Value: bson.M{"$meta": "textScore"}}})
	}
	cursor, err := l.svcCtx.MongoDB.Collection(mtopic.CollDocuments).Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	rows := make([]contextV2TopicDocumentRow, 0)
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	result := rows[:0]
	for _, row := range rows {
		if row.ContextSearch == nil || row.ContextSearch.Version != contextsearch.TokenizerVersion || !row.ContextSearch.SourceUpdatedAt.Equal(row.UpdatedAt) {
			continue
		}
		result = append(result, row)
	}
	return result, nil
}

type contextV2TopicArtifactRow struct {
	mtopic.Artifact `bson:",inline"`
	Score           float64 `bson:"score"`
}

func (l *ContextV2Logic) contextV2FindTopicArtifacts(ctx context.Context, topicScope contextV2TopicScope, query, terms string, limit int, plan *contextV2SearchPlan) ([]contextV2TopicArtifactRow, error) {
	filter := bson.M{
		"visibility": "shared", "status": "ready", "contextSearch.version": contextsearch.TokenizerVersion,
		"$expr": bson.M{"$eq": bson.A{"$contextSearch.sourceUpdatedAt", "$updatedAt"}},
	}
	mongoQuery := contextV2MongoQueryPlan(query, terms, plan.ExactEnabled)
	if mongoQuery.ExactTerm != "" {
		filter["contextSearch.exactVersion"] = contextsearch.ExactExtractorVersion
		filter["contextSearch.exactTerms"] = mongoQuery.ExactTerm
	} else {
		filter["$text"] = bson.M{"$search": mongoQuery.TextSearch}
	}
	contextV2ApplyTopicScopeFilter(filter, topicScope)
	if !contextV2ApplyTopicSourceFilter(filter, plan.Request, topicScope, "artifact", "artifactId") {
		return []contextV2TopicArtifactRow{}, nil
	}
	contextV2ApplyCreatedAtFilter(filter, plan.Request)
	projection := bson.M{"artifactId": 1, "topicId": 1, "roomId": 1,
		"visibility": 1, "status": 1, "title": 1, "content": 1, "createdAt": 1, "updatedAt": 1, "contextSearch": 1,
	}
	opts := options.Find().SetLimit(int64(limit)).SetProjection(projection)
	if mongoQuery.ExactTerm != "" {
		opts.SetSort(bson.D{{Key: "updatedAt", Value: -1}, {Key: "artifactId", Value: 1}})
	} else {
		projection["score"] = bson.M{"$meta": "textScore"}
		opts.SetSort(bson.D{{Key: "score", Value: bson.M{"$meta": "textScore"}}})
	}
	cursor, err := l.svcCtx.MongoDB.Collection(mtopic.CollArtifacts).Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	rows := make([]contextV2TopicArtifactRow, 0)
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	result := rows[:0]
	for _, row := range rows {
		if row.ContextSearch == nil || row.ContextSearch.Version != contextsearch.TokenizerVersion || !row.ContextSearch.SourceUpdatedAt.Equal(row.UpdatedAt) {
			continue
		}
		result = append(result, row)
	}
	return result, nil
}

func contextV2ApplyTopicScopeFilter(filter bson.M, scope contextV2TopicScope) {
	filter["roomId"] = bson.M{"$in": scope.AccessibleRoomIDs}
	if scope.Workspace {
		return
	}
	clauses := make([]bson.M, 0, 2)
	if roomIDs := contextV2StringMapKeys(scope.DirectRoomRequirements); len(roomIDs) > 0 {
		clauses = append(clauses, bson.M{"roomId": bson.M{"$in": roomIDs}})
	}
	if topicIDs := contextV2StringMapKeys(scope.TopicRequirements); len(topicIDs) > 0 {
		clauses = append(clauses, bson.M{"topicId": bson.M{"$in": topicIDs}})
	}
	filter["$or"] = clauses
}

func contextV2ApplyTopicSourceFilter(filter bson.M, req *normalizedContextV2SearchRequest, scope contextV2TopicScope, publicType, idField string) bool {
	if len(req.Sources) == 0 {
		return true
	}
	clauses := make([]bson.M, 0, 3)
	exactIDs := make([]string, 0)
	requirementSet := make(map[string]struct{})
	for _, source := range req.Sources {
		switch source.ObjectType {
		case publicType:
			exactIDs = append(exactIDs, source.ObjectID)
		case "requirement":
			requirementSet[source.ObjectID] = struct{}{}
		}
	}
	if len(exactIDs) > 0 {
		clauses = append(clauses, bson.M{idField: bson.M{"$in": exactIDs}})
	}
	if len(requirementSet) > 0 {
		roomIDs := make([]string, 0)
		for roomID, requirementID := range scope.DirectRoomRequirements {
			if _, ok := requirementSet[requirementID]; ok {
				roomIDs = append(roomIDs, roomID)
			}
		}
		if len(roomIDs) > 0 {
			clauses = append(clauses, bson.M{"roomId": bson.M{"$in": roomIDs}})
		}
		topicIDs := make([]string, 0)
		for topicID, requirementID := range scope.TopicRequirements {
			if _, ok := requirementSet[requirementID]; ok {
				topicIDs = append(topicIDs, topicID)
			}
		}
		if len(topicIDs) > 0 {
			clauses = append(clauses, bson.M{"topicId": bson.M{"$in": topicIDs}})
		}
	}
	if len(clauses) == 0 {
		return false
	}
	filter["$and"] = []bson.M{{"$or": clauses}}
	return true
}

func contextV2SourceRequirementIDs(sources []types.ContextV2Ref) []string {
	result := make([]string, 0)
	for _, source := range sources {
		if source.ObjectType == "requirement" {
			result = append(result, source.ObjectID)
		}
	}
	return result
}

func contextV2StringMapKeys(values map[string]string) []string {
	result := make([]string, 0, len(values))
	for key := range values {
		result = append(result, key)
	}
	sort.Strings(result)
	return result
}

func contextV2ApplyCreatedAtFilter(filter bson.M, req *normalizedContextV2SearchRequest) {
	contextV2ApplyTimeRangeFilter(filter, "createdAt", req)
}

func contextV2ApplyTimeRangeFilter(filter bson.M, field string, req *normalizedContextV2SearchRequest) {
	if req.CreatedAtFrom == nil && req.CreatedAtTo == nil {
		return
	}
	rangeFilter := bson.M{}
	if req.CreatedAtFrom != nil {
		rangeFilter["$gte"] = *req.CreatedAtFrom
	}
	if req.CreatedAtTo != nil {
		rangeFilter["$lt"] = *req.CreatedAtTo
	}
	filter[field] = rangeFilter
}

func contextV2LineCount(content string) int {
	if content == "" {
		return 0
	}
	return strings.Count(content, "\n") + 1
}

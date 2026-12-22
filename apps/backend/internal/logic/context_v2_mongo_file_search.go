package logic

import (
	"context"
	"time"

	"gateai_aicp/apps/backend/internal/types"
	"gateai_aicp/packages/context-search"

	"github.com/zeromicro/go-zero/core/logx"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

const (
	contextV2FileParsesCollection    = "ctx_file_parses"
	contextV2FileChunksCollection    = "ctx_file_chunks"
	contextV2LegacyFileParserVersion = 5
	contextV2FileNormalizerVersion   = 2
)

type contextV2FileParse struct {
	ID                string    `bson:"_id"`
	NamespaceID       string    `bson:"namespaceId"`
	SourceType        string    `bson:"sourceType"`
	SourceID          string    `bson:"sourceId"`
	RequirementID     string    `bson:"requirementId"`
	SourceFingerprint string    `bson:"sourceFingerprint"`
	Status            string    `bson:"status"`
	ActiveParseID     string    `bson:"activeParseId"`
	TokenizerVersion  int       `bson:"tokenizerVersion"`
	ParserVersion     int       `bson:"parserVersion"`
	NormalizerVersion int       `bson:"normalizerVersion"`
	LineCount         int       `bson:"lineCount"`
	UpdatedAt         time.Time `bson:"updatedAt"`
}

type contextV2FileChunk struct {
	ID                string `bson:"_id"`
	NamespaceID       string `bson:"namespaceId"`
	SourceType        string `bson:"sourceType"`
	SourceID          string `bson:"sourceId"`
	RequirementID     string `bson:"requirementId"`
	ParseID           string `bson:"parseId"`
	ChunkNo           int    `bson:"chunkNo"`
	Title             string `bson:"title"`
	PathText          string `bson:"pathText"`
	Text              string `bson:"text"`
	StartLine         int    `bson:"startLine"`
	EndLine           int    `bson:"endLine"`
	LineMap           []int  `bson:"lineMap"`
	SourceFingerprint string `bson:"sourceFingerprint"`
	ContextSearch     struct {
		Version      int      `bson:"version"`
		ExactVersion int      `bson:"exactVersion"`
		ExactTerms   []string `bson:"exactTerms"`
	} `bson:"contextSearch"`
	Score float64 `bson:"score"`
}

type contextV2MongoFileLane struct{ logic *ContextV2Logic }

func (*contextV2MongoFileLane) Name() string { return "mongo-file" }

func (lane *contextV2MongoFileLane) Search(ctx context.Context, plan *contextV2SearchPlan, query string, limit int) ([]contextV2Candidate, error) {
	l := lane.logic
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil {
		return nil, ErrContextSourceUnavailable
	}
	sourceTypes := contextV2RequestedFileSourceTypes(plan.Request.ObjectTypes)
	if len(sourceTypes) == 0 || len(plan.RequirementIDs) == 0 {
		return []contextV2Candidate{}, nil
	}
	terms := contextsearch.Tokenizer{}.Terms(query)
	if terms == "" {
		return []contextV2Candidate{}, nil
	}
	filter := bson.M{
		"namespaceId":   l.namespace,
		"requirementId": bson.M{"$in": plan.RequirementIDs}, "sourceType": bson.M{"$in": sourceTypes},
		"contextSearch.version": contextsearch.TokenizerVersion, "lineMap.0": bson.M{"$exists": true},
	}
	mongoQuery := contextV2MongoQueryPlan(query, terms, plan.ExactEnabled)
	if mongoQuery.ExactTerm != "" {
		filter["contextSearch.exactVersion"] = contextsearch.ExactExtractorVersion
		filter["contextSearch.exactTerms"] = mongoQuery.ExactTerm
	} else {
		filter["$text"] = bson.M{"$search": mongoQuery.TextSearch}
	}
	if !contextV2ApplyFileSourceFilter(filter, plan.Request.Sources) {
		return []contextV2Candidate{}, nil
	}
	contextV2ApplyTimeRangeFilter(filter, "sourceCreatedAt", plan.Request)
	opts := options.Find().SetLimit(int64(limit)).SetProjection(bson.M{
		"namespaceId": 1, "sourceType": 1, "sourceId": 1, "requirementId": 1,
		"parseId": 1, "chunkNo": 1, "title": 1, "pathText": 1, "text": 1,
		"startLine": 1, "endLine": 1, "lineMap": 1, "sourceFingerprint": 1, "contextSearch": 1,
	})
	if mongoQuery.ExactTerm != "" {
		opts.SetSort(bson.D{{Key: "sourceId", Value: 1}, {Key: "chunkNo", Value: 1}})
	} else {
		opts.SetSort(bson.D{{Key: "score", Value: bson.M{"$meta": "textScore"}}})
		opts.SetProjection(bson.M{
			"score":       bson.M{"$meta": "textScore"},
			"namespaceId": 1, "sourceType": 1, "sourceId": 1, "requirementId": 1,
			"parseId": 1, "chunkNo": 1, "title": 1, "pathText": 1, "text": 1,
			"startLine": 1, "endLine": 1, "lineMap": 1, "sourceFingerprint": 1, "contextSearch": 1,
		})
	}
	cursor, err := l.svcCtx.MongoDB.Collection(contextV2FileChunksCollection).Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	chunks := make([]contextV2FileChunk, 0)
	if err := cursor.All(ctx, &chunks); err != nil {
		return nil, err
	}
	parseIDs := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		parseIDs = append(parseIDs, chunk.ParseID)
	}
	parses, err := l.contextV2LoadActiveFileParses(ctx, parseIDs)
	if err != nil {
		return nil, err
	}
	diagnostics := struct {
		ParseRejected       int
		IneligibleRejected  int
		RequirementRejected int
		FingerprintRejected int
	}{}
	result := make([]contextV2Candidate, 0, len(chunks))
	currentSources := make(map[string]contextV2CurrentFileSource)
	for index, chunk := range chunks {
		parse, ok := parses[chunk.ParseID]
		if !ok || parse.NamespaceID != chunk.NamespaceID || parse.SourceType != chunk.SourceType || parse.SourceID != chunk.SourceID ||
			parse.RequirementID != chunk.RequirementID || parse.SourceFingerprint != chunk.SourceFingerprint || chunk.ContextSearch.Version != contextsearch.TokenizerVersion ||
			(mongoQuery.ExactTerm != "" && chunk.ContextSearch.ExactVersion != contextsearch.ExactExtractorVersion) {
			diagnostics.ParseRejected++
			continue
		}
		currentKey := chunk.SourceType + "\x00" + chunk.SourceID
		current, loaded := currentSources[currentKey]
		if !loaded {
			current, err = l.contextV2CurrentFileSource(ctx, chunk.SourceType, chunk.SourceID)
			if err != nil {
				return nil, err
			}
			currentSources[currentKey] = current
		}
		if !current.Eligible {
			diagnostics.IneligibleRejected++
			continue
		}
		if current.RequirementID != chunk.RequirementID {
			diagnostics.RequirementRejected++
			continue
		}
		if current.Fingerprint != chunk.SourceFingerprint {
			diagnostics.FingerprintRejected++
			continue
		}
		if chunk.SourceType == "activity_attachment" {
			if _, err := l.contextV2ActivityRefsForPlan(ctx, plan); err != nil {
				return nil, err
			}
			if _, allowed := plan.ActivityRefSet[contextV2ActivityObjectKey(current.ActivityObjectType, current.ActivityObjectID)]; !allowed {
				continue
			}
		}
		publicType := "artifact"
		if chunk.SourceType == "requirement_asset" || chunk.SourceType == "activity_attachment" {
			publicType = "external_file"
		}
		result = append(result, contextV2Candidate{
			Lane: lane.Name(), Reader: "mongo-file", PublicObjectType: publicType, PublicObjectID: chunk.SourceID,
			SourceType: chunk.SourceType, SourceID: chunk.SourceID, Title: current.Title, PathText: current.PathText,
			Content: chunk.Text, RequirementID: chunk.RequirementID, ParseID: chunk.ParseID,
			SourceFingerprint: chunk.SourceFingerprint, Revision: parse.UpdatedAt.UTC().Format(time.RFC3339Nano),
			LocalScore:  contextV2LocalRelevance(chunk.Score, current.Title, current.PathText, chunk.Text, query),
			ContentHash: contextV2SHA256(chunk.Text), StartLine: chunk.StartLine, EndLine: chunk.EndLine,
			LineMap:          append([]int(nil), chunk.LineMap...),
			AllowedStartLine: 1, AllowedEndLine: parse.LineCount, ChunkNo: chunk.ChunkNo, LocalRank: index + 1,
			SourcesMatched: len(plan.Request.Sources) > 0,
		})
	}
	logx.WithContext(ctx).Infof(
		"[context_v2] mongo-file lane completed source_type_count=%d requirement_count=%d source_filter_count=%d chunk_count=%d active_parse_count=%d accepted_count=%d parse_rejected=%d ineligible_rejected=%d requirement_rejected=%d fingerprint_rejected=%d",
		len(sourceTypes), len(plan.RequirementIDs), len(plan.Request.Sources), len(chunks), len(parses), len(result),
		diagnostics.ParseRejected, diagnostics.IneligibleRejected, diagnostics.RequirementRejected, diagnostics.FingerprintRejected,
	)
	return contextV2RankLocalCandidates(result), nil
}

func contextV2ApplyFileSourceFilter(filter bson.M, sources []types.ContextV2Ref) bool {
	if len(sources) == 0 {
		return true
	}
	assetIDs := make([]string, 0)
	artifactIDs := make([]string, 0)
	requirementIDs := make([]string, 0)
	for _, source := range sources {
		switch source.ObjectType {
		case "external_file":
			assetIDs = append(assetIDs, source.ObjectID)
		case "artifact":
			artifactIDs = append(artifactIDs, source.ObjectID)
		case "requirement":
			requirementIDs = append(requirementIDs, source.ObjectID)
		}
	}
	clauses := make([]bson.M, 0, 3)
	if len(assetIDs) > 0 {
		clauses = append(clauses, bson.M{"sourceType": bson.M{"$in": bson.A{"requirement_asset", "activity_attachment"}}, "sourceId": bson.M{"$in": assetIDs}})
	}
	if len(artifactIDs) > 0 {
		clauses = append(clauses, bson.M{"sourceType": "task_artifact", "sourceId": bson.M{"$in": artifactIDs}})
	}
	if len(requirementIDs) > 0 {
		clauses = append(clauses, bson.M{"requirementId": bson.M{"$in": requirementIDs}})
	}
	if len(clauses) == 0 {
		return false
	}
	filter["$or"] = clauses
	return true
}

func (l *ContextV2Logic) contextV2LoadActiveFileParses(ctx context.Context, parseIDs []string) (map[string]contextV2FileParse, error) {
	result := make(map[string]contextV2FileParse)
	if len(parseIDs) == 0 {
		return result, nil
	}
	filter := contextV2ActiveFileParsesFilter(l.namespace, parseIDs)
	cursor, err := l.svcCtx.MongoDB.Collection(contextV2FileParsesCollection).Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)
	var parses []contextV2FileParse
	if err := cursor.All(ctx, &parses); err != nil {
		return nil, err
	}
	for _, parse := range parses {
		if parse.ActiveParseID != "" && parse.SourceFingerprint != "" {
			result[parse.ActiveParseID] = parse
		}
	}
	return result, nil
}

func contextV2ReadableFileParserVersions() []int {
	if contextV2LegacyFileParserVersion == contextsearch.FileParserVersion {
		return []int{contextsearch.FileParserVersion}
	}
	return []int{contextV2LegacyFileParserVersion, contextsearch.FileParserVersion}
}

func contextV2ActiveFileParsesFilter(namespace string, parseIDs []string) bson.M {
	return bson.M{
		"namespaceId": namespace, "status": "READY", "activeParseId": bson.M{"$in": parseIDs},
		"parserVersion":     bson.M{"$in": contextV2ReadableFileParserVersions()},
		"normalizerVersion": contextV2FileNormalizerVersion,
		"tokenizerVersion":  contextsearch.TokenizerVersion,
	}
}

func contextV2EvidenceFileParseFilter(namespace string, locator contextV2EvidenceLocator) bson.M {
	return bson.M{
		"namespaceId": namespace, "sourceType": locator.SourceType, "sourceId": locator.SourceID,
		"status": "READY", "activeParseId": locator.ParseID,
		"parserVersion":     bson.M{"$in": contextV2ReadableFileParserVersions()},
		"normalizerVersion": contextV2FileNormalizerVersion,
		"tokenizerVersion":  contextsearch.TokenizerVersion,
	}
}

func contextV2RequestedFileSourceTypes(objectTypes []string) []string {
	result := make([]string, 0, 3)
	if contextV2Contains(objectTypes, "external_file") {
		result = append(result, "requirement_asset", "activity_attachment")
	}
	if contextV2Contains(objectTypes, "artifact") {
		result = append(result, "task_artifact")
	}
	return result
}

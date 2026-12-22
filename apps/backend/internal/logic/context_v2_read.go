package logic

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	mtopic "gateai_aicp/apps/backend/internal/model/topic"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/types"
	"gateai_aicp/packages/context-search"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type EvidenceReader interface {
	Read(context.Context, contextV2EvidenceLocator, types.ContextV2LineRange) (string, error)
}

func (l *ContextV2Logic) Read(req *types.ContextV2ReadRequest) (*types.ContextV2ReadResponse, error) {
	if err := l.ensureEnabled(); err != nil {
		return nil, err
	}
	if req == nil || strings.TrimSpace(req.EvidenceHandle) == "" {
		return nil, fmt.Errorf("%w: evidence_handle is required", ErrAgentValidation)
	}
	if !strings.HasPrefix(strings.TrimSpace(req.EvidenceHandle), contextV2EvidencePrefix) {
		return nil, ErrContextV2EvidenceInvalid
	}
	maxLines := l.svcCtx.ConfPtr().ContextV2ReadMaxLines()
	if req.Range.StartLine < 1 || req.Range.EndLine < req.Range.StartLine || req.Range.EndLine-req.Range.StartLine+1 > maxLines {
		return nil, ErrContextV2RangeInvalid
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	key, err := contextV2TokenKey(l.svcCtx.ConfPtr().ContextV2CursorSecret(), "evidence")
	if err != nil {
		return nil, fmt.Errorf("%w: evidence token key", ErrContextSourceUnavailable)
	}
	var locator contextV2EvidenceLocator
	if err := decodeContextV2Token(strings.TrimSpace(req.EvidenceHandle), contextV2EvidencePrefix, key, &locator, l.now(), ErrContextV2EvidenceInvalid, ErrContextV2EvidenceExpired); err != nil {
		return nil, err
	}
	if locator.Purpose != "context-v2-evidence" || locator.Version != 2 || locator.UserID != userID ||
		locator.NamespaceID != l.namespace || locator.Reader == "" || locator.SourceID == "" ||
		locator.ScopeObjectType == "" || locator.ScopeObjectID == "" || locator.RendererVersion != 1 ||
		locator.AllowedStartLine < 1 || locator.AllowedEndLine < locator.AllowedStartLine {
		return nil, ErrContextV2EvidenceInvalid
	}
	if req.Range.StartLine < locator.AllowedStartLine || req.Range.EndLine > locator.AllowedEndLine {
		return nil, ErrContextV2RangeInvalid
	}
	reader := l.contextV2EvidenceReader(locator.Reader)
	if reader == nil {
		return nil, ErrContextV2EvidenceInvalid
	}
	readCtx, cancel := context.WithTimeout(
		l.ctx,
		time.Duration(l.svcCtx.ConfPtr().ContextV2QueryTimeoutSeconds())*time.Second,
	)
	defer cancel()
	content, err := reader.Read(readCtx, locator, req.Range)
	if err != nil {
		if contextV2IsPublicReadError(err) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: %s reader (%T)", ErrContextSourceUnavailable, locator.Reader, err)
	}
	if content == "" {
		return nil, ErrContextV2RangeInvalid
	}
	if len([]byte(content)) > l.svcCtx.ConfPtr().ContextV2ReadMaxBytes() {
		return nil, ErrAgentResponseTooLarge
	}
	return &types.ContextV2ReadResponse{EvidenceHandle: strings.TrimSpace(req.EvidenceHandle), Content: content}, nil
}

func contextV2IsPublicReadError(err error) bool {
	return errors.Is(err, ErrContextV2EvidenceInvalid) ||
		errors.Is(err, ErrContextV2RangeInvalid) ||
		errors.Is(err, ErrContextObjectNotFoundOrForbidden) ||
		errors.Is(err, ErrContextStaleEvidence) ||
		errors.Is(err, ErrContextContentUnsupported) ||
		errors.Is(err, ErrContextSourceUnavailable) ||
		errors.Is(err, ErrAgentResponseTooLarge)
}

func (l *ContextV2Logic) newContextV2EvidenceHandle(candidate contextV2Candidate, scope types.ContextV2Ref) (string, error) {
	key, err := contextV2TokenKey(l.svcCtx.ConfPtr().ContextV2CursorSecret(), "evidence")
	if err != nil {
		return "", fmt.Errorf("%w: evidence token key", ErrContextSourceUnavailable)
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return "", err
	}
	now := l.now()
	locator := contextV2EvidenceLocator{
		Purpose: "context-v2-evidence", Version: 2, UserID: userID, NamespaceID: l.namespace,
		Reader: candidate.Reader, PublicObjectType: candidate.PublicObjectType, PublicObjectID: candidate.PublicObjectID,
		SourceType: candidate.SourceType, SourceID: candidate.SourceID, RequirementID: candidate.RequirementID,
		RoomID: candidate.RoomID, TopicID: candidate.TopicID,
		ScopeObjectType: scope.ObjectType, ScopeObjectID: scope.ObjectID,
		ParseID: candidate.ParseID, ChunkNo: candidate.ChunkNo, SourceFingerprint: candidate.SourceFingerprint,
		Revision: candidate.Revision, ContentHash: candidate.ContentHash, RendererVersion: 1,
		AllowedStartLine: candidate.AllowedStartLine, AllowedEndLine: candidate.AllowedEndLine,
		IssuedAt: now.Unix(), ExpiresAt: now.Add(time.Duration(l.svcCtx.ConfPtr().ContextV2EvidenceTTLSeconds()) * time.Second).Unix(),
	}
	return encodeContextV2Token(contextV2EvidencePrefix, locator, key)
}

func (l *ContextV2Logic) contextV2EvidenceReader(reader string) EvidenceReader {
	switch reader {
	case "postgres":
		return &contextV2PostgresEvidenceReader{logic: l}
	case "mongo-topic-document", "mongo-topic-artifact":
		return &contextV2MongoTopicEvidenceReader{logic: l}
	case "mongo-file":
		return &contextV2MongoFileEvidenceReader{logic: l}
	case "mongo-activity-comment":
		return &contextV2MongoActivityEvidenceReader{logic: l}
	default:
		return nil
	}
}

type contextV2MongoTopicEvidenceReader struct{ logic *ContextV2Logic }

func (reader *contextV2MongoTopicEvidenceReader) Read(ctx context.Context, locator contextV2EvidenceLocator, lineRange types.ContextV2LineRange) (string, error) {
	l := reader.logic
	if l == nil || l.svcCtx == nil || l.svcCtx.RoomRepo == nil {
		return "", ErrContextSourceUnavailable
	}
	userID, err := GetUserIDFromCtx(ctx)
	if err != nil {
		return "", err
	}
	room, err := l.svcCtx.RoomRepo.Get(ctx, locator.RoomID)
	if err != nil {
		if errors.Is(err, repo.ErrTopicNotFound) {
			return "", ErrContextStaleEvidence
		}
		return "", err
	}
	if !contextV2CanAccessRoom(room, userID) {
		return "", ErrContextObjectNotFoundOrForbidden
	}
	var content string
	var updatedAt time.Time
	var topicID string
	switch locator.Reader {
	case "mongo-topic-document":
		if l.svcCtx.TopicDocRepo == nil {
			return "", ErrContextSourceUnavailable
		}
		doc, getErr := l.svcCtx.TopicDocRepo.Get(ctx, locator.SourceID)
		if getErr != nil {
			if errors.Is(getErr, repo.ErrTopicNotFound) {
				return "", ErrContextStaleEvidence
			}
			return "", getErr
		}
		if doc.RoomID != locator.RoomID || doc.TopicID != locator.TopicID || doc.Visibility != "shared" {
			return "", ErrContextStaleEvidence
		}
		content, updatedAt, topicID = strings.TrimSpace(doc.Content), doc.UpdatedAt, doc.TopicID
	case "mongo-topic-artifact":
		if l.svcCtx.TopicArtifactRepo == nil {
			return "", ErrContextSourceUnavailable
		}
		artifact, getErr := l.svcCtx.TopicArtifactRepo.Get(ctx, locator.SourceID)
		if getErr != nil {
			if errors.Is(getErr, repo.ErrTopicNotFound) {
				return "", ErrContextStaleEvidence
			}
			return "", getErr
		}
		if artifact.RoomID != locator.RoomID || artifact.TopicID != locator.TopicID || artifact.Visibility != "shared" || artifact.Status != "ready" {
			return "", ErrContextStaleEvidence
		}
		content, updatedAt, topicID = strings.TrimSpace(contextsearch.HTMLText(artifact.Content)), artifact.UpdatedAt, artifact.TopicID
	default:
		return "", ErrContextV2EvidenceInvalid
	}
	if content == "" {
		return "", ErrContextContentUnsupported
	}
	if updatedAt.UTC().Format(time.RFC3339Nano) != locator.Revision || contextV2SHA256(content) != locator.ContentHash {
		return "", ErrContextStaleEvidence
	}
	if err := l.contextV2RevalidateTopicScope(ctx, locator, room, topicID); err != nil {
		return "", err
	}
	return contextV2SliceLines(content, lineRange)
}

func (l *ContextV2Logic) contextV2RevalidateTopicScope(ctx context.Context, locator contextV2EvidenceLocator, room mtopic.Room, topicID string) error {
	if locator.ScopeObjectType == "workspace" && locator.ScopeObjectID == "current" {
		return nil
	}
	_, requirementSet, err := l.contextV2ScopeRequirements(ctx, types.ContextV2Ref{
		ObjectType: locator.ScopeObjectType, ObjectID: locator.ScopeObjectID,
	})
	if err != nil {
		return err
	}
	if room.OriginRequirementID != "" && room.OriginRequirementID == locator.RequirementID {
		if _, ok := requirementSet[room.OriginRequirementID]; ok {
			return nil
		}
	}
	if topicID == "" {
		return ErrContextStaleEvidence
	}
	if l.svcCtx.ThreadRepo == nil {
		return ErrContextSourceUnavailable
	}
	thread, err := l.svcCtx.ThreadRepo.Get(ctx, topicID)
	if err != nil {
		if errors.Is(err, repo.ErrTopicNotFound) {
			return ErrContextStaleEvidence
		}
		return err
	}
	if thread.RoomID != room.RoomID || thread.Origin == nil || thread.Origin.RequirementID == "" ||
		thread.Origin.RequirementID != locator.RequirementID {
		return ErrContextStaleEvidence
	}
	if _, ok := requirementSet[thread.Origin.RequirementID]; !ok {
		return ErrContextStaleEvidence
	}
	return nil
}

type contextV2MongoFileEvidenceReader struct{ logic *ContextV2Logic }

func (reader *contextV2MongoFileEvidenceReader) Read(ctx context.Context, locator contextV2EvidenceLocator, lineRange types.ContextV2LineRange) (string, error) {
	l := reader.logic
	if l == nil || l.svcCtx == nil || l.svcCtx.MongoDB == nil {
		return "", ErrContextSourceUnavailable
	}
	allowed, err := NewContextV1Logic(ctx, l.svcCtx).contextV1RequirementReadable(locator.RequirementID)
	if err != nil {
		return "", err
	}
	if !allowed {
		return "", ErrContextObjectNotFoundOrForbidden
	}
	if locator.ScopeObjectType != "workspace" || locator.ScopeObjectID != "current" {
		_, requirementSet, err := l.contextV2ScopeRequirements(ctx, types.ContextV2Ref{
			ObjectType: locator.ScopeObjectType, ObjectID: locator.ScopeObjectID,
		})
		if err != nil {
			return "", err
		}
		if _, ok := requirementSet[locator.RequirementID]; !ok {
			return "", ErrContextStaleEvidence
		}
	}
	current, err := l.contextV2CurrentFileSource(ctx, locator.SourceType, locator.SourceID)
	if err != nil {
		return "", err
	}
	if !current.Eligible || current.RequirementID != locator.RequirementID || current.Fingerprint != locator.SourceFingerprint {
		return "", ErrContextStaleEvidence
	}
	if locator.SourceType == "activity_attachment" && (locator.ScopeObjectType != "workspace" || locator.ScopeObjectID != "current") {
		refs, err := l.contextV2LoadActivityObjectRefs(ctx, []string{current.RequirementID})
		if err != nil {
			return "", err
		}
		tree, err := NewContextV1Logic(ctx, l.svcCtx).loadContextV1ScopeTree(types.ContextV1InputRef{
			ObjectType: locator.ScopeObjectType, ObjectID: locator.ScopeObjectID,
		}, true)
		if err != nil {
			return "", err
		}
		allowedRefs := contextV2ActivityRefsWithinScope(tree, types.ContextV2Ref{
			ObjectType: locator.ScopeObjectType, ObjectID: locator.ScopeObjectID,
		}, refs)
		allowed := false
		for _, ref := range allowedRefs {
			if ref.ObjectType == current.ActivityObjectType && ref.ObjectID == current.ActivityObjectID {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", ErrContextStaleEvidence
		}
	}
	var parse contextV2FileParse
	parseFilter := contextV2EvidenceFileParseFilter(l.namespace, locator)
	if err := l.svcCtx.MongoDB.Collection(contextV2FileParsesCollection).FindOne(ctx, parseFilter).Decode(&parse); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return "", ErrContextStaleEvidence
		}
		return "", err
	}
	if parse.SourceFingerprint != locator.SourceFingerprint || parse.RequirementID != locator.RequirementID ||
		parse.UpdatedAt.UTC().Format(time.RFC3339Nano) != locator.Revision {
		return "", ErrContextStaleEvidence
	}
	var evidenceChunk contextV2FileChunk
	evidenceFilter := bson.M{"namespaceId": l.namespace, "parseId": locator.ParseID, "chunkNo": locator.ChunkNo, "lineMap.0": bson.M{"$exists": true}}
	if err := l.svcCtx.MongoDB.Collection(contextV2FileChunksCollection).FindOne(ctx, evidenceFilter).Decode(&evidenceChunk); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return "", ErrContextStaleEvidence
		}
		return "", err
	}
	if evidenceChunk.SourceType != locator.SourceType || evidenceChunk.SourceID != locator.SourceID ||
		evidenceChunk.SourceFingerprint != locator.SourceFingerprint || contextV2SHA256(evidenceChunk.Text) != locator.ContentHash {
		return "", ErrContextStaleEvidence
	}
	chunkFilter := bson.M{
		"namespaceId": l.namespace, "parseId": locator.ParseID,
		"startLine": bson.M{"$lte": lineRange.EndLine}, "endLine": bson.M{"$gte": lineRange.StartLine},
	}
	cursor, err := l.svcCtx.MongoDB.Collection(contextV2FileChunksCollection).Find(ctx, chunkFilter, options.Find().SetSort(bson.D{{Key: "chunkNo", Value: 1}}))
	if err != nil {
		return "", err
	}
	defer cursor.Close(ctx)
	var builder strings.Builder
	lastLine := 0
	wrote := false
	for cursor.Next(ctx) {
		var chunk contextV2FileChunk
		if err := cursor.Decode(&chunk); err != nil {
			return "", err
		}
		if chunk.SourceType != locator.SourceType || chunk.SourceID != locator.SourceID || chunk.SourceFingerprint != locator.SourceFingerprint {
			return "", ErrContextStaleEvidence
		}
		chunkWrote, appendErr := contextV2AppendChunkRange(&builder, &lastLine, chunk, lineRange)
		if appendErr != nil {
			return "", appendErr
		}
		wrote = wrote || chunkWrote
		if builder.Len() > l.svcCtx.ConfPtr().ContextV2ReadMaxBytes() {
			return "", ErrAgentResponseTooLarge
		}
	}
	if err := cursor.Err(); err != nil {
		return "", err
	}
	content := builder.String()
	if !wrote || content == "" {
		return "", ErrContextV2RangeInvalid
	}
	return content, nil
}

func contextV2CanAccessRoom(room mtopic.Room, userID string) bool {
	if room.OwnerID == userID {
		return true
	}
	for _, collaborator := range room.Collaborators {
		if collaborator.UserID == userID {
			return true
		}
	}
	return false
}

func contextV2SliceLines(content string, lineRange types.ContextV2LineRange) (string, error) {
	lines := strings.Split(content, "\n")
	if lineRange.StartLine < 1 || lineRange.EndLine > len(lines) || lineRange.StartLine > lineRange.EndLine {
		return "", ErrContextV2RangeInvalid
	}
	return strings.Join(lines[lineRange.StartLine-1:lineRange.EndLine], "\n"), nil
}

func contextV2AppendChunkRange(builder *strings.Builder, lastLine *int, chunk contextV2FileChunk, lineRange types.ContextV2LineRange) (bool, error) {
	lines := strings.Split(chunk.Text, "\n")
	if len(chunk.LineMap) == 0 || len(chunk.LineMap) != len(lines) {
		return false, ErrContextStaleEvidence
	}
	wrote := false
	for index, sourceLine := range chunk.LineMap {
		if sourceLine < lineRange.StartLine || sourceLine > lineRange.EndLine {
			continue
		}
		if *lastLine > sourceLine {
			return false, ErrContextStaleEvidence
		}
		if wrote || *lastLine > 0 {
			if sourceLine > *lastLine {
				builder.WriteByte('\n')
			}
		}
		builder.WriteString(lines[index])
		*lastLine = sourceLine
		wrote = true
	}
	if wrote {
		if chunk.LineMap[0] != chunk.StartLine || chunk.LineMap[len(chunk.LineMap)-1] != chunk.EndLine {
			return false, ErrContextStaleEvidence
		}
	}
	return wrote, nil
}

package contextrepo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	contextv1 "gateai_aicp/packages/data-platform-contract/context/v1"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type FileRepository struct {
	parses *mongo.Collection
	chunks *mongo.Collection
}

func NewFileRepository(database *mongo.Database) (*FileRepository, error) {
	if database == nil {
		return nil, fmt.Errorf("MongoDB database is required")
	}
	return &FileRepository{
		parses: database.Collection(CollectionFileParses),
		chunks: database.Collection(CollectionFileChunks),
	}, nil
}

func (r *FileRepository) Get(ctx context.Context, key FileKey) (FileParse, bool, error) {
	if err := key.Validate(); err != nil {
		return FileParse{}, false, err
	}
	var parse FileParse
	err := r.parses.FindOne(ctx, bson.M{"_id": key.ID()}).Decode(&parse)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return FileParse{}, false, nil
	}
	if err != nil {
		return FileParse{}, false, fmt.Errorf("get file parse %s: %w", key.SourceID, err)
	}
	return parse, true, nil
}

func (r *FileRepository) ListFailures(ctx context.Context, query FileFailureQuery) (FileFailurePage, error) {
	if r == nil || r.parses == nil || r.chunks == nil {
		return FileFailurePage{}, fmt.Errorf("file repository is not initialized")
	}
	query.NamespaceID = strings.TrimSpace(query.NamespaceID)
	query.SourceID = strings.TrimSpace(query.SourceID)
	if query.NamespaceID == "" {
		return FileFailurePage{}, fmt.Errorf("file failure namespace ID is required")
	}
	if len(query.Statuses) == 0 {
		return FileFailurePage{}, fmt.Errorf("at least one file status is required")
	}
	for _, status := range query.Statuses {
		if !diagnosticFileStatus(status) {
			return FileFailurePage{}, fmt.Errorf("unsupported file status %q", status)
		}
	}
	if sourceType := strings.TrimSpace(string(query.SourceType)); sourceType != "" && !query.SourceType.Valid() {
		return FileFailurePage{}, fmt.Errorf("unsupported file source type %q", query.SourceType)
	}
	if query.Limit < 1 || query.Limit > 500 {
		return FileFailurePage{}, fmt.Errorf("file failure limit must be between 1 and 500")
	}
	if query.Offset < 0 {
		return FileFailurePage{}, fmt.Errorf("file failure offset cannot be negative")
	}
	filter := bson.M{
		"namespaceId": query.NamespaceID,
		"status":      bson.M{"$in": query.Statuses},
	}
	if strings.TrimSpace(string(query.SourceType)) != "" {
		filter["sourceType"] = query.SourceType
	}
	if query.SourceID != "" {
		filter["sourceId"] = query.SourceID
	}
	total, err := r.parses.CountDocuments(ctx, filter)
	if err != nil {
		return FileFailurePage{}, fmt.Errorf("count file diagnostics: %w", err)
	}
	cursor, err := r.parses.Find(ctx, filter, options.Find().
		SetSort(bson.D{{Key: "updatedAt", Value: -1}, {Key: "_id", Value: -1}}).
		SetSkip(query.Offset).SetLimit(int64(query.Limit)))
	if err != nil {
		return FileFailurePage{}, fmt.Errorf("list file diagnostics: %w", err)
	}
	defer cursor.Close(ctx)
	var parses []FileParse
	if err := cursor.All(ctx, &parses); err != nil {
		return FileFailurePage{}, fmt.Errorf("decode file diagnostics: %w", err)
	}
	activeChunkCounts, err := r.activeChunkCounts(ctx, parses)
	if err != nil {
		return FileFailurePage{}, err
	}
	items := make([]FileFailure, 0, len(parses))
	for _, parse := range parses {
		activeCount := activeChunkCounts[parse.ActiveParseID]
		items = append(items, FileFailure{
			NamespaceID: parse.NamespaceID, SourceType: parse.SourceType, SourceID: parse.SourceID,
			RequirementID: parse.RequirementID, Title: parse.Title, Status: parse.Status,
			ErrorCode: parse.ErrorCode, ErrorMessage: parse.ErrorMessage,
			ActiveParseID: parse.ActiveParseID, ProcessingParseID: parse.ProcessingParseID,
			ParserVersion: parse.ParserVersion, NormalizerVersion: parse.NormalizerVersion,
			TokenizerVersion: parse.TokenizerVersion, ChunkCount: parse.ChunkCount,
			ActiveChunkCount:  activeCount,
			ChunkCountMatches: parse.ActiveParseID != "" && int64(parse.ChunkCount) == activeCount,
			LineCount:         parse.LineCount, UpdatedAt: parse.UpdatedAt,
		})
	}
	return FileFailurePage{
		Items: items, Limit: query.Limit, Offset: query.Offset, Total: total,
		HasMore: query.Offset+int64(len(items)) < total,
	}, nil
}

func (r *FileRepository) activeChunkCounts(ctx context.Context, parses []FileParse) (map[string]int64, error) {
	parseIDs := make([]string, 0, len(parses))
	seen := make(map[string]struct{}, len(parses))
	for _, parse := range parses {
		parseID := strings.TrimSpace(parse.ActiveParseID)
		if parseID == "" {
			continue
		}
		if _, exists := seen[parseID]; exists {
			continue
		}
		seen[parseID] = struct{}{}
		parseIDs = append(parseIDs, parseID)
	}
	counts := make(map[string]int64, len(parseIDs))
	if len(parseIDs) == 0 {
		return counts, nil
	}
	pipeline := mongo.Pipeline{
		bson.D{{Key: "$match", Value: bson.M{"parseId": bson.M{"$in": parseIDs}}}},
		bson.D{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$parseId"}, {Key: "count", Value: bson.M{"$sum": 1}}}}},
	}
	cursor, err := r.chunks.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, fmt.Errorf("count active file chunks: %w", err)
	}
	defer cursor.Close(ctx)
	var rows []struct {
		ParseID string `bson:"_id"`
		Count   int64  `bson:"count"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("decode active file chunk counts: %w", err)
	}
	for _, row := range rows {
		counts[row.ParseID] = row.Count
	}
	return counts, nil
}

func diagnosticFileStatus(status FileStatus) bool {
	switch status {
	case FileStatusProcessing, FileStatusReady, FileStatusFailed, FileStatusDeleted, FileStatusUnsupported:
		return true
	default:
		return false
	}
}

func (r *FileRepository) ListKeys(ctx context.Context, afterID string, limit int) ([]FileCursor, error) {
	if r == nil || r.parses == nil {
		return nil, fmt.Errorf("file repository is not initialized")
	}
	if limit <= 0 || limit > 1000 {
		return nil, fmt.Errorf("file key batch limit must be between 1 and 1000")
	}
	filter := bson.M{}
	if afterID = strings.TrimSpace(afterID); afterID != "" {
		filter["_id"] = bson.M{"$gt": afterID}
	}
	cursor, err := r.parses.Find(ctx, filter, options.Find().
		SetProjection(bson.M{"_id": 1, "namespaceId": 1, "sourceType": 1, "sourceId": 1}).
		SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, fmt.Errorf("list Context file keys: %w", err)
	}
	defer cursor.Close(ctx)
	items := make([]FileCursor, 0, limit)
	for cursor.Next(ctx) {
		var row struct {
			ID          string               `bson:"_id"`
			NamespaceID string               `bson:"namespaceId"`
			SourceType  contextv1.ObjectType `bson:"sourceType"`
			SourceID    string               `bson:"sourceId"`
		}
		if err := cursor.Decode(&row); err != nil {
			return nil, fmt.Errorf("decode Context file key: %w", err)
		}
		key := FileKey{NamespaceID: row.NamespaceID, SourceType: row.SourceType, SourceID: row.SourceID}
		if err := key.Validate(); err != nil {
			return nil, fmt.Errorf("invalid stored Context file key %s: %w", row.ID, err)
		}
		items = append(items, FileCursor{ID: row.ID, Key: key})
	}
	if err := cursor.Err(); err != nil {
		return nil, fmt.Errorf("iterate Context file keys: %w", err)
	}
	return items, nil
}

func (r *FileRepository) StartProcessing(ctx context.Context, parse FileParse) (bool, error) {
	if err := validateProcessingParse(parse); err != nil {
		return false, err
	}
	now := time.Now().UTC()
	parse.ID = parse.Key().ID()
	parse.Status = FileStatusProcessing
	parse.UpdatedAt = now
	// Do not overwrite a READY parse for the exact same source and processing
	// versions. Without this primary-side CAS, another replica can publish READY
	// between the pipeline's Get and this claim, then be regressed by a duplicate.
	readyMatch := bson.M{
		"status":            FileStatusReady,
		"activeParseId":     parse.ProcessingParseID,
		"sourceFingerprint": parse.SourceFingerprint,
		"parserVersion":     parse.ParserVersion,
		"normalizerVersion": parse.NormalizerVersion,
		"tokenizerVersion":  parse.TokenizerVersion,
		"exactVersion":      parse.ExactVersion,
	}
	result, err := r.parses.UpdateOne(ctx, bson.M{
		"_id":  parse.ID,
		"$nor": bson.A{readyMatch},
	}, bson.M{
		"$set": bson.M{
			"namespaceId":       parse.NamespaceID,
			"sourceType":        parse.SourceType,
			"sourceId":          parse.SourceID,
			"requirementId":     parse.RequirementID,
			"storageObjectId":   parse.StorageObjectID,
			"sourceFingerprint": parse.SourceFingerprint,
			"checksum":          parse.Checksum,
			"mimeType":          parse.MIMEType,
			"sizeBytes":         parse.SizeBytes,
			"title":             parse.Title,
			"pathText":          parse.PathText,
			"status":            parse.Status,
			"processingParseId": parse.ProcessingParseID,
			"parserVersion":     parse.ParserVersion,
			"normalizerVersion": parse.NormalizerVersion,
			"tokenizerVersion":  parse.TokenizerVersion,
			"exactVersion":      parse.ExactVersion,
			"sourceCreatedAt":   parse.SourceCreatedAt,
			"updatedAt":         parse.UpdatedAt,
		},
		"$unset": bson.M{"errorCode": "", "errorMessage": ""},
	}, options.Update().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		// The _id exists but no longer matches the claim filter: a concurrent
		// worker has already published the desired READY parse.
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("start processing file %s: %w", parse.SourceID, err)
	}
	return result.MatchedCount == 1 || result.UpsertedCount == 1, nil
}

func (r *FileRepository) Publish(ctx context.Context, parse FileParse, chunks []FileChunk) (bool, error) {
	if err := validatePublish(parse, chunks); err != nil {
		return false, err
	}
	models := make([]mongo.WriteModel, 0, len(chunks))
	for i := range chunks {
		chunk := chunks[i]
		chunk.ID = ChunkID(chunk.ParseID, chunk.ChunkNo)
		if chunk.CreatedAt.IsZero() {
			chunk.CreatedAt = time.Now().UTC()
		}
		models = append(models, mongo.NewReplaceOneModel().
			SetFilter(bson.M{"_id": chunk.ID}).
			SetReplacement(chunk).
			SetUpsert(true))
	}
	if len(models) > 0 {
		if _, err := r.chunks.BulkWrite(ctx, models, options.BulkWrite().SetOrdered(false)); err != nil {
			return false, fmt.Errorf("write file chunks for parse %s: %w", parse.ProcessingParseID, err)
		}
	}
	now := time.Now().UTC()
	result, err := r.parses.UpdateOne(ctx, bson.M{
		"_id":               parse.Key().ID(),
		"sourceFingerprint": parse.SourceFingerprint,
		"processingParseId": parse.ProcessingParseID,
		"status":            FileStatusProcessing,
	}, bson.M{
		"$set": bson.M{
			"activeParseId": parse.ProcessingParseID,
			"status":        FileStatusReady,
			"chunkCount":    len(chunks),
			"lineCount":     parse.LineCount,
			"updatedAt":     now,
			"readyAt":       now,
		},
		"$unset": bson.M{"processingParseId": "", "errorCode": "", "errorMessage": ""},
	})
	if err != nil {
		return false, fmt.Errorf("publish file parse %s: %w", parse.ProcessingParseID, err)
	}
	if result.MatchedCount == 0 {
		var current FileParse
		findErr := r.parses.FindOne(ctx, bson.M{"_id": parse.Key().ID()}).Decode(&current)
		if findErr == nil {
			// Another consumer may have completed the same deterministic parse, or
			// may still be publishing it. Never delete chunks that are active or
			// owned by that in-flight parse.
			if current.ActiveParseID == parse.ProcessingParseID {
				return current.Status == FileStatusReady, nil
			}
			if current.SourceFingerprint == parse.SourceFingerprint &&
				current.ProcessingParseID == parse.ProcessingParseID {
				return false, nil
			}
		} else if !errors.Is(findErr, mongo.ErrNoDocuments) {
			return false, fmt.Errorf("verify file parse %s after publish race: %w", parse.ProcessingParseID, findErr)
		}
		if _, deleteErr := r.chunks.DeleteMany(ctx, bson.M{"parseId": parse.ProcessingParseID}); deleteErr != nil {
			return false, fmt.Errorf("delete stale staging chunks for parse %s: %w", parse.ProcessingParseID, deleteErr)
		}
		return false, nil
	}
	return true, nil
}

func (r *FileRepository) MarkFailed(ctx context.Context, key FileKey, fingerprint, parseID string, status FileStatus, code, message string) (bool, error) {
	if err := key.Validate(); err != nil {
		return false, err
	}
	if status != FileStatusFailed && status != FileStatusUnsupported {
		return false, fmt.Errorf("invalid terminal file status %q", status)
	}
	result, err := r.parses.UpdateOne(ctx, bson.M{
		"_id":               key.ID(),
		"sourceFingerprint": strings.TrimSpace(fingerprint),
		"processingParseId": strings.TrimSpace(parseID),
	}, bson.M{
		"$set": bson.M{
			"status":       status,
			"errorCode":    strings.TrimSpace(code),
			"errorMessage": truncateError(message),
			"updatedAt":    time.Now().UTC(),
		},
		"$unset": bson.M{
			"activeParseId": "", "processingParseId": "", "chunkCount": "",
			"lineCount": "", "readyAt": "",
		},
	})
	if err != nil {
		return false, fmt.Errorf("mark file %s as %s: %w", key.SourceID, status, err)
	}
	return result.MatchedCount == 1, nil
}

func (r *FileRepository) MarkDeleted(ctx context.Context, key FileKey) error {
	if err := key.Validate(); err != nil {
		return err
	}
	now := time.Now().UTC()
	_, err := r.parses.UpdateOne(ctx, bson.M{"_id": key.ID()}, bson.M{
		"$set": bson.M{
			"namespaceId": key.NamespaceID,
			"sourceType":  key.SourceType,
			"sourceId":    key.SourceID,
			"status":      FileStatusDeleted,
			"updatedAt":   now,
		},
		"$unset": bson.M{
			"activeParseId": "", "processingParseId": "", "chunkCount": "", "lineCount": "",
			"readyAt": "", "errorCode": "", "errorMessage": "",
		},
	}, options.Update().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("mark file %s deleted: %w", key.SourceID, err)
	}
	return nil
}

func (r *FileRepository) DeleteInactiveChunks(ctx context.Context, key FileKey, activeParseID string) (int64, error) {
	if err := key.Validate(); err != nil {
		return 0, err
	}
	filter := bson.M{
		"namespaceId": key.NamespaceID,
		"sourceType":  key.SourceType,
		"sourceId":    key.SourceID,
	}
	if activeParseID = strings.TrimSpace(activeParseID); activeParseID != "" {
		filter["parseId"] = bson.M{"$ne": activeParseID}
	}
	result, err := r.chunks.DeleteMany(ctx, filter)
	if err != nil {
		return 0, fmt.Errorf("delete inactive chunks for file %s: %w", key.SourceID, err)
	}
	return result.DeletedCount, nil
}

func validateProcessingParse(parse FileParse) error {
	if err := parse.Key().Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(parse.SourceFingerprint) == "" || strings.TrimSpace(parse.ProcessingParseID) == "" {
		return fmt.Errorf("source fingerprint and processing parse ID are required")
	}
	if parse.ParserVersion <= 0 || parse.NormalizerVersion <= 0 || parse.TokenizerVersion <= 0 {
		return fmt.Errorf("file processing versions must be positive")
	}
	return nil
}

func validatePublish(parse FileParse, chunks []FileChunk) error {
	if err := validateProcessingParse(parse); err != nil {
		return err
	}
	for i, chunk := range chunks {
		if chunk.NamespaceID != parse.NamespaceID || chunk.SourceType != parse.SourceType || chunk.SourceID != parse.SourceID {
			return fmt.Errorf("chunk %d source does not match file parse", i)
		}
		if chunk.ParseID != parse.ProcessingParseID || chunk.ChunkNo != i {
			return fmt.Errorf("chunk %d has invalid parse ID or sequence", i)
		}
		if chunk.StartLine <= 0 || chunk.EndLine < chunk.StartLine || strings.TrimSpace(chunk.Text) == "" {
			return fmt.Errorf("chunk %d has invalid text or line range", i)
		}
		textLines := strings.Split(chunk.Text, "\n")
		if len(chunk.LineMap) != len(textLines) || len(chunk.LineMap) == 0 {
			return fmt.Errorf("chunk %d line map does not match text lines", i)
		}
		for lineIndex, lineNumber := range chunk.LineMap {
			if lineNumber <= 0 || (lineIndex > 0 && lineNumber < chunk.LineMap[lineIndex-1]) {
				return fmt.Errorf("chunk %d line map is invalid", i)
			}
		}
		if chunk.LineMap[0] != chunk.StartLine || chunk.LineMap[len(chunk.LineMap)-1] != chunk.EndLine {
			return fmt.Errorf("chunk %d line map does not match its range", i)
		}
		if i > 0 && chunk.StartLine < chunks[i-1].EndLine {
			return fmt.Errorf("chunk %d line range moves backwards", i)
		}
		if chunk.ContextSearch.Version <= 0 {
			return fmt.Errorf("chunk %d tokenizer version must be positive", i)
		}
		if chunk.SourceFingerprint != parse.SourceFingerprint {
			return fmt.Errorf("chunk %d fingerprint does not match file parse", i)
		}
	}
	return nil
}

func truncateError(message string) string {
	const max = 1024
	message = strings.TrimSpace(message)
	runes := []rune(message)
	if len(runes) <= max {
		return message
	}
	return string(runes[:max])
}

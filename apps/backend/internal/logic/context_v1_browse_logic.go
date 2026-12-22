package logic

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/types"

	"github.com/lib/pq"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type contextV1AssetRow struct {
	ID            string         `gorm:"column:id"`
	RequirementID string         `gorm:"column:requirement_id"`
	PhaseID       sql.NullString `gorm:"column:requirement_phase_id"`
	NodeID        sql.NullString `gorm:"column:requirement_node_id"`
	TaskID        sql.NullString `gorm:"column:requirement_task_id"`
	DocumentID    sql.NullString `gorm:"column:document_id"`
	AssetType     string         `gorm:"column:asset_type"`
	Title         string         `gorm:"column:title"`
	Description   sql.NullString `gorm:"column:description"`
	MIMEType      sql.NullString `gorm:"column:mime_type"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
}

type contextV1DocumentRow struct {
	ID        string         `gorm:"column:id"`
	DocKey    string         `gorm:"column:doc_key"`
	VersionNo int64          `gorm:"column:version_no"`
	BizType   string         `gorm:"column:biz_type"`
	BizID     string         `gorm:"column:biz_id"`
	DocType   string         `gorm:"column:doc_type"`
	Title     string         `gorm:"column:title"`
	Format    string         `gorm:"column:format"`
	Summary   sql.NullString `gorm:"column:summary"`
	UpdatedAt time.Time      `gorm:"column:updated_at"`
}

type contextV1ArtifactRow struct {
	ID            string         `gorm:"column:id"`
	TaskID        sql.NullString `gorm:"column:task_id"`
	NodeID        sql.NullString `gorm:"column:requirement_node_id"`
	WorkItemID    sql.NullString `gorm:"column:work_item_id"`
	Title         sql.NullString `gorm:"column:title"`
	FileName      sql.NullString `gorm:"column:file_name"`
	Format        string         `gorm:"column:format"`
	MIMEType      string         `gorm:"column:mime_type"`
	Status        string         `gorm:"column:status"`
	UpdatedAt     time.Time      `gorm:"column:updated_at"`
	RequirementID string         `gorm:"column:requirement_id"`
}

type contextV1CommentRow struct {
	ID            string    `gorm:"column:id"`
	RequirementID string    `gorm:"column:entity_id"`
	UpdatedAt     time.Time `gorm:"column:updated_at"`
}

type contextV1ActivityAttachmentRow struct {
	ID              string    `gorm:"column:id"`
	ItemType        string    `gorm:"column:item_type"`
	ItemID          string    `gorm:"column:item_id"`
	FileName        string    `gorm:"column:file_name"`
	ContentType     string    `gorm:"column:content_type"`
	CreatedAt       time.Time `gorm:"column:created_at"`
	StorageObjectID string    `gorm:"column:storage_object_id"`
}

type contextV1BrowseCandidate struct {
	item    types.ContextV1BrowseItem
	sortKey string
}

func (l *ContextV1Logic) Browse(req *types.ContextV1BrowseRequest) (*types.ContextV1BrowseResponse, error) {
	normalized, err := normalizeContextV1BrowseRequest(req)
	if err != nil {
		return nil, err
	}
	userID, err := GetUserIDFromCtx(l.ctx)
	if err != nil {
		return nil, err
	}
	key, err := contextV1CursorKey(l.svcCtx.ConfPtr().ContextV1CursorSecret())
	if err != nil {
		return nil, ErrContextSourceUnavailable
	}
	queryHash, err := contextV1QueryHash(struct {
		Scope       types.ContextV1InputRef `json:"scope"`
		ObjectTypes []string                `json:"object_types"`
		Limit       int                     `json:"limit"`
	}{normalized.Scope, normalized.ObjectTypes, normalized.Limit})
	if err != nil {
		return nil, err
	}
	lastKey := ""
	expectedSnapshotHash := ""
	if normalized.Cursor != "" {
		var cursor contextV1BrowseCursor
		if err := decodeContextV1Cursor(normalized.Cursor, contextV1BrowseCursorPrefix, key, &cursor, l.now().UTC()); err != nil {
			return nil, err
		}
		if cursor.Purpose != "browse" || cursor.UserID != userID || cursor.QueryHash != queryHash || cursor.SnapshotHash == "" || cursor.LastKey == "" {
			return nil, ErrContextCursorInvalid
		}
		lastKey = cursor.LastKey
		expectedSnapshotHash = cursor.SnapshotHash
	}
	wanted := make(map[string]struct{}, len(normalized.ObjectTypes))
	for _, objectType := range normalized.ObjectTypes {
		wanted[objectType] = struct{}{}
	}
	loadChildHierarchy := contextV1BrowseNeedsInitialChildHierarchy(normalized.ObjectTypes)
	tree, err := l.loadContextV1ScopeTree(normalized.Scope, loadChildHierarchy)
	if err != nil {
		return nil, err
	}
	candidates, err := l.loadContextV1BrowseCandidates(tree, normalized.Scope, wanted)
	if err != nil {
		return nil, err
	}
	if len(candidates) > contextV1MaxBrowseCandidates {
		return nil, ErrAgentResponseTooLarge
	}
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].sortKey < candidates[j].sortKey })
	snapshotHash := contextV1BrowseSnapshotHash(candidates)
	if expectedSnapshotHash != "" && expectedSnapshotHash != snapshotHash {
		return nil, ErrContextStaleEvidence
	}
	start := sort.Search(len(candidates), func(index int) bool { return candidates[index].sortKey > lastKey })
	end := start + normalized.Limit
	if end > len(candidates) {
		end = len(candidates)
	}
	pageRows := candidates[start:end]
	items := make([]types.ContextV1BrowseItem, 0, len(pageRows))
	for _, candidate := range pageRows {
		items = append(items, candidate.item)
	}
	hasMore := end < len(candidates)
	var nextCursor *string
	if hasMore && len(pageRows) > 0 {
		encoded, encodeErr := encodeContextV1Cursor(contextV1BrowseCursorPrefix, contextV1BrowseCursor{
			Purpose: "browse", UserID: userID, QueryHash: queryHash,
			SnapshotHash: snapshotHash, LastKey: pageRows[len(pageRows)-1].sortKey,
			ExpiresAt: l.now().UTC().Add(contextV1CursorTTL).Unix(),
		}, key)
		if encodeErr != nil {
			return nil, encodeErr
		}
		nextCursor = &encoded
	}
	return &types.ContextV1BrowseResponse{
		Scope: tree.Scope, Items: items,
		Page: types.ContextV1BrowsePage{
			Limit: normalized.Limit, ReturnedCount: len(items), HasMore: hasMore, NextCursor: nextCursor,
		},
	}, nil
}

func contextV1BrowseNeedsInitialChildHierarchy(objectTypes []string) bool {
	for _, objectType := range objectTypes {
		if objectType != "comment" {
			return true
		}
	}
	return false
}

func (l *ContextV1Logic) loadContextV1BrowseCandidates(tree *contextV1ScopeTree, scope types.ContextV1InputRef, wanted map[string]struct{}) ([]contextV1BrowseCandidate, error) {
	if tree.BugID != "" {
		return l.loadContextV1BugBrowseCandidates(tree, wanted)
	}
	requirementIDs := make([]string, 0, len(tree.Requirements))
	for _, row := range tree.Requirements {
		requirementIDs = append(requirementIDs, row.ID)
	}
	if len(requirementIDs) == 0 {
		return []contextV1BrowseCandidate{}, nil
	}
	var assets []contextV1AssetRow
	_, wantsDocuments := wanted["document"]
	_, wantsExternalFiles := wanted["external_file"]
	if wantsDocuments || wantsExternalFiles {
		var err error
		assets, err = l.loadContextV1Assets(requirementIDs)
		if err != nil {
			return nil, err
		}
	}
	documentPaths := map[string][]types.ContextV1ObjectRef{}
	if wantsDocuments {
		var err error
		documentPaths, err = l.contextV1AssetDocumentPaths(tree, scope, assets)
		if err != nil {
			return nil, err
		}
	}
	candidates := make([]contextV1BrowseCandidate, 0)
	var activityDocs []activityCommentDocument
	var activityRefs []contextV2ActivityObjectRef
	wantsComments := contextV2Wanted(wanted, "comment")
	activityBrowseEnabled := (wantsExternalFiles || wantsComments) && l.contextV1ActivityBrowseEnabled()
	if activityBrowseEnabled && wantsComments {
		var loadErr error
		activityRefs, activityDocs, loadErr = l.loadContextV1ActivityDocuments(requirementIDs)
		if loadErr != nil {
			return nil, loadErr
		}
		if !tree.childHierarchyLoaded && contextV1ActivityDocumentsNeedChildHierarchy(activityDocs) {
			if loadErr = l.loadContextV1ScopeTreeChildren(tree); loadErr != nil {
				return nil, loadErr
			}
		}
	} else if activityBrowseEnabled {
		var loadErr error
		activityRefs, loadErr = l.loadContextV1ActivityObjectRefs(requirementIDs)
		if loadErr != nil {
			return nil, loadErr
		}
	}
	if wantsDocuments {
		documents, loadErr := l.loadContextV1Documents(tree, assets)
		if loadErr != nil {
			return nil, loadErr
		}
		for _, document := range documents {
			path := documentPaths[document.DocKey]
			if len(path) == 0 {
				path = tree.contextV1DocumentPath(document.BizType, document.BizID)
			}
			if len(path) == 0 || !contextV1PathInScope(path, scope) {
				continue
			}
			candidate := contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "document", ObjectID: "document:" + document.DocKey,
				Title: document.Title, DescriptionPreview: contextV1Preview(document.Summary.String),
				Path: path, PathText: contextV1PathText(path, document.Title), Status: "ACTIVE",
				DocumentType: document.DocType, Format: strings.ToUpper(strings.TrimSpace(document.Format)),
				UpdatedAt: document.UpdatedAt.UTC().Format(time.RFC3339Nano),
			})
			candidates = append(candidates, candidate)
		}
		if len(candidates) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
	}
	if wantsExternalFiles {
		for _, asset := range assets {
			if asset.DocumentID.Valid && strings.TrimSpace(asset.DocumentID.String) != "" {
				continue
			}
			path := tree.contextV1AssetPath(asset)
			if len(path) == 0 || !contextV1PathInScope(path, scope) {
				continue
			}
			candidates = append(candidates, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "external_file", ObjectID: "requirement_asset:" + asset.ID,
				Title: asset.Title, DescriptionPreview: contextV1Preview(asset.Description.String),
				Path: path, PathText: contextV1PathText(path, asset.Title), Status: "ACTIVE",
				Format:    contextV1FormatFromMIME(asset.MIMEType.String),
				UpdatedAt: asset.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
		var attachmentCandidates []contextV1BrowseCandidate
		var loadErr error
		if activityBrowseEnabled && !wantsComments {
			attachmentCandidates, loadErr = l.loadContextV1ActivityAttachmentCandidatesFromMongo(tree, scope, activityRefs)
		} else {
			attachmentCandidates, loadErr = l.loadContextV1ActivityAttachmentCandidates(tree, scope, activityRefs, activityDocs)
		}
		if loadErr != nil {
			return nil, loadErr
		}
		candidates = append(candidates, attachmentCandidates...)
		if len(candidates) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
	}
	if _, ok := wanted["artifact"]; ok {
		artifacts, loadErr := l.loadContextV1Artifacts(requirementIDs)
		if loadErr != nil {
			return nil, loadErr
		}
		for _, artifact := range artifacts {
			path := tree.contextV1ArtifactPath(artifact)
			if len(path) == 0 || !contextV1PathInScope(path, scope) {
				continue
			}
			title := strings.TrimSpace(artifact.Title.String)
			if title == "" {
				title = strings.TrimSpace(artifact.FileName.String)
			}
			if title == "" {
				title = "Artifact " + artifact.ID
			}
			candidates = append(candidates, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "artifact", ObjectID: "artifact:" + artifact.ID, Title: title,
				DescriptionPreview: nil, Path: path, PathText: contextV1PathText(path, title),
				Status: artifact.Status, Format: strings.ToUpper(strings.TrimSpace(artifact.Format)),
				UpdatedAt: artifact.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
		if len(candidates) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
	}
	if _, ok := wanted["comment"]; ok {
		var comments []contextV1CommentRow
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_comments").
			Select("id, entity_id, updated_at").
			Where("entity_type = 'requirement' AND entity_id IN ? AND deleted_at IS NULL", requirementIDs).
			Order("updated_at DESC, id ASC").Limit(contextV1MaxBrowseCandidates + 1).Scan(&comments).Error; err != nil {
			return nil, err
		}
		if len(comments) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
		for _, comment := range comments {
			path := tree.contextV1RequirementPath(comment.RequirementID)
			if len(path) == 0 || !contextV1PathInScope(path, scope) {
				continue
			}
			title := "Comment " + comment.ID
			candidates = append(candidates, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "comment", ObjectID: "comment:" + comment.ID, Title: title,
				DescriptionPreview: nil, Path: path, PathText: contextV1PathText(path, title),
				Status: "ACTIVE", Format: "TEXT", UpdatedAt: comment.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
		refByObject := make(map[string]contextV2ActivityObjectRef, len(activityRefs))
		for _, ref := range activityRefs {
			refByObject[contextV2ActivityObjectKey(ref.ObjectType, ref.ObjectID)] = ref
		}
		for _, doc := range activityDocs {
			ref, ok := refByObject[contextV2ActivityObjectKey(doc.ObjectType, doc.ObjectID)]
			if !ok {
				continue
			}
			path := tree.contextV1ActivityObjectPath(ref)
			if len(path) == 0 || !contextV1PathInScope(path, scope) {
				continue
			}
			_, title := contextV2ActivityCommentContent(doc)
			candidates = append(candidates, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "comment", ObjectID: "comment:" + doc.ID, Title: title,
				DescriptionPreview: nil, Path: path, PathText: contextV1PathText(path, title),
				Status: "ACTIVE", Format: "TEXT", UpdatedAt: doc.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
		if len(candidates) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
	}
	return contextV1DedupeCandidates(candidates), nil
}

func contextV2Wanted(wanted map[string]struct{}, objectType string) bool {
	_, ok := wanted[objectType]
	return ok
}

func (l *ContextV1Logic) contextV1ActivityBrowseEnabled() bool {
	return l != nil && l.svcCtx != nil && l.svcCtx.MongoDB != nil && l.svcCtx.Conf().ContextMCP.MongoActivityLaneEnabled
}

func contextV1ActivityDocumentsNeedChildHierarchy(docs []activityCommentDocument) bool {
	for _, doc := range docs {
		if doc.ObjectType == "task" {
			return true
		}
	}
	return false
}

func contextV1BugSupportsActivityContext(tree *contextV1ScopeTree) bool {
	return tree != nil && strings.TrimSpace(tree.BugRequirementID) != ""
}

func (l *ContextV1Logic) loadContextV1ActivityObjectRefs(requirementIDs []string) ([]contextV2ActivityObjectRef, error) {
	return NewContextV2Logic(l.ctx, l.svcCtx).contextV2LoadActivityObjectRefs(l.ctx, requirementIDs)
}

func (l *ContextV1Logic) loadContextV1ActivityDocuments(requirementIDs []string) ([]contextV2ActivityObjectRef, []activityCommentDocument, error) {
	refs, err := l.loadContextV1ActivityObjectRefs(requirementIDs)
	if err != nil || len(refs) == 0 {
		return refs, []activityCommentDocument{}, err
	}
	filter := bson.M{
		"$or":        contextV2ActivityObjectClauses(refs),
		"item_type":  bson.M{"$in": bson.A{types.ActivityItemTypeComment, types.ActivityItemTypeReply}},
		"deleted_at": bson.M{"$exists": false},
	}
	findOptions := options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "id", Value: 1}}).SetLimit(contextV1MaxBrowseCandidates + 1)
	cursor, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Find(l.ctx, filter, findOptions)
	if err != nil {
		return nil, nil, err
	}
	defer cursor.Close(l.ctx)
	var docs []activityCommentDocument
	if err := cursor.All(l.ctx, &docs); err != nil {
		return nil, nil, err
	}
	if len(docs) > contextV1MaxBrowseCandidates {
		return nil, nil, ErrAgentResponseTooLarge
	}
	return refs, docs, nil
}

func (l *ContextV1Logic) loadContextV1ActivityAttachmentCandidatesFromMongo(tree *contextV1ScopeTree, scope types.ContextV1InputRef, refs []contextV2ActivityObjectRef) ([]contextV1BrowseCandidate, error) {
	if len(refs) == 0 {
		return []contextV1BrowseCandidate{}, nil
	}
	filter := bson.M{
		"$or":        contextV2ActivityObjectClauses(refs),
		"item_type":  bson.M{"$in": bson.A{types.ActivityItemTypeComment, types.ActivityItemTypeReply}},
		"deleted_at": bson.M{"$exists": false},
	}
	cursor, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Find(l.ctx, filter, options.Find().
		SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "id", Value: 1}}).
		SetProjection(bson.M{"id": 1, "object_type": 1, "object_id": 1, "item_type": 1, "author": 1, "updated_at": 1}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(l.ctx)
	refByObject := make(map[string]contextV2ActivityObjectRef, len(refs))
	for _, ref := range refs {
		refByObject[contextV2ActivityObjectKey(ref.ObjectType, ref.ObjectID)] = ref
	}
	result := make([]contextV1BrowseCandidate, 0)
	batch := make([]activityCommentDocument, 0, 500)
	flush := func() error {
		rows, loadErr := l.loadContextV1ActivityAttachmentCandidatesWithRefs(tree, scope, refByObject, batch)
		if loadErr != nil {
			return loadErr
		}
		result = append(result, rows...)
		batch = batch[:0]
		if len(result) > contextV1MaxBrowseCandidates {
			return ErrAgentResponseTooLarge
		}
		return nil
	}
	for cursor.Next(l.ctx) {
		var doc activityCommentDocument
		if err := cursor.Decode(&doc); err != nil {
			return nil, err
		}
		batch = append(batch, doc)
		if len(batch) == cap(batch) {
			if err := flush(); err != nil {
				return nil, err
			}
		}
	}
	if err := cursor.Err(); err != nil {
		return nil, err
	}
	if len(batch) > 0 {
		if err := flush(); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (l *ContextV1Logic) loadContextV1ActivityAttachmentCandidates(tree *contextV1ScopeTree, scope types.ContextV1InputRef, refs []contextV2ActivityObjectRef, docs []activityCommentDocument) ([]contextV1BrowseCandidate, error) {
	if len(docs) == 0 {
		return []contextV1BrowseCandidate{}, nil
	}
	refByObject := make(map[string]contextV2ActivityObjectRef, len(refs))
	for _, ref := range refs {
		refByObject[contextV2ActivityObjectKey(ref.ObjectType, ref.ObjectID)] = ref
	}
	return l.loadContextV1ActivityAttachmentCandidatesWithRefs(tree, scope, refByObject, docs)
}

func (l *ContextV1Logic) loadContextV1ActivityAttachmentCandidatesWithRefs(tree *contextV1ScopeTree, scope types.ContextV1InputRef, refByObject map[string]contextV2ActivityObjectRef, docs []activityCommentDocument) ([]contextV1BrowseCandidate, error) {
	itemIDs := make([]string, 0, len(docs))
	docByItem := make(map[string]activityCommentDocument, len(docs))
	pathByItem := make(map[string][]types.ContextV1ObjectRef, len(docs))
	for _, doc := range docs {
		ref, ok := refByObject[contextV2ActivityObjectKey(doc.ObjectType, doc.ObjectID)]
		if !ok {
			continue
		}
		path := tree.contextV1ActivityObjectPath(ref)
		if len(path) == 0 || !contextV1PathInScope(path, scope) {
			continue
		}
		key := contextV2ActivityObjectKey(doc.ItemType, doc.ID)
		docByItem[key] = doc
		pathByItem[key] = path
		itemIDs = append(itemIDs, doc.ID)
	}
	result := make([]contextV1BrowseCandidate, 0)
	const parentBatchSize = 500
	for start := 0; start < len(itemIDs); start += parentBatchSize {
		end := start + parentBatchSize
		if end > len(itemIDs) {
			end = len(itemIDs)
		}
		var rows []contextV1ActivityAttachmentRow
		remaining := contextV1MaxBrowseCandidates - len(result) + 1
		err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("activity_attachments AS aa").
			Select("aa.id::text AS id, aa.item_type, aa.item_id::text AS item_id, aa.file_name, aa.content_type, aa.created_at, aa.storage_object_id::text AS storage_object_id").
			Joins("JOIN storage_objects so ON so.id = aa.storage_object_id AND so.status = 'ACTIVE' AND so.deleted_at IS NULL").
			Where("aa.item_id::text IN ? AND aa.item_type IN ? AND aa.deleted_at IS NULL", itemIDs[start:end], []string{types.ActivityItemTypeComment, types.ActivityItemTypeReply}).
			Order("aa.created_at DESC, aa.id ASC").Limit(remaining).Scan(&rows).Error
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			key := contextV2ActivityObjectKey(row.ItemType, row.ItemID)
			doc, ok := docByItem[key]
			if !ok {
				continue
			}
			path := append([]types.ContextV1ObjectRef(nil), pathByItem[key]...)
			_, commentTitle := contextV2ActivityCommentContent(doc)
			path = append(path, types.ContextV1ObjectRef{ObjectType: "comment", ObjectID: doc.ID, Title: commentTitle})
			title := contextV2FirstNonEmpty(row.FileName, "评论附件")
			result = append(result, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "external_file", ObjectID: "activity_attachment:" + row.ID, Title: title,
				Path: path, PathText: contextV1PathText(path, title), Status: "ACTIVE",
				Format: contextV1FormatFromMIME(row.ContentType), UpdatedAt: row.CreatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
		if len(result) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
	}
	return result, nil
}

func (l *ContextV1Logic) loadContextV1Assets(requirementIDs []string) ([]contextV1AssetRow, error) {
	var rows []contextV1AssetRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_assets").
		Select(`id, requirement_id, requirement_phase_id, requirement_node_id,
			requirement_task_id, document_id, asset_type, title, description, mime_type, updated_at`).
		Where("requirement_id IN ? AND is_latest = true AND deleted_at IS NULL", requirementIDs).
		Order("sort_order ASC, updated_at DESC, id ASC").Limit(contextV1MaxBrowseCandidates + 1).Scan(&rows).Error
	if err == nil && len(rows) > contextV1MaxBrowseCandidates {
		return nil, ErrAgentResponseTooLarge
	}
	return rows, err
}

func (l *ContextV1Logic) loadContextV1Documents(tree *contextV1ScopeTree, assets []contextV1AssetRow) ([]contextV1DocumentRow, error) {
	requirementIDs := make([]string, 0, len(tree.Requirements))
	phaseIDs := make([]string, 0, len(tree.Phases))
	nodeIDs := make([]string, 0, len(tree.Nodes))
	workItemIDs := make([]string, 0, len(tree.WorkItems))
	taskIDs := make([]string, 0, len(tree.Tasks))
	assetDocumentIDs := make([]string, 0)
	for _, row := range tree.Requirements {
		requirementIDs = append(requirementIDs, row.ID)
	}
	for _, row := range tree.Phases {
		phaseIDs = append(phaseIDs, row.ID)
	}
	for _, row := range tree.Nodes {
		nodeIDs = append(nodeIDs, row.ID)
	}
	for _, row := range tree.WorkItems {
		workItemIDs = append(workItemIDs, row.ID)
	}
	for _, row := range tree.Tasks {
		taskIDs = append(taskIDs, row.ID)
	}
	for _, row := range assets {
		if row.DocumentID.Valid && strings.TrimSpace(row.DocumentID.String) != "" {
			assetDocumentIDs = append(assetDocumentIDs, strings.TrimSpace(row.DocumentID.String))
		}
	}
	// Bind each ID set as one PostgreSQL array. Expanding every slice into an
	// IN list can exceed PostgreSQL's 65,535 bind-parameter limit for an otherwise
	// valid V1 scope (phase/node/task aliases intentionally reuse the same set).
	parts := []string{"(upper(d.biz_type) = 'REQUIREMENT' AND d.biz_id = ANY(?))"}
	args := []any{pq.Array(requirementIDs)}
	add := func(objectType string, ids []string) {
		if len(ids) > 0 {
			parts = append(parts, "(upper(d.biz_type) = '"+objectType+"' AND d.biz_id = ANY(?))")
			args = append(args, pq.Array(ids))
		}
	}
	add("REQUIREMENT_PHASE", phaseIDs)
	add("PHASE", phaseIDs)
	add("REQUIREMENT_NODE", nodeIDs)
	add("NODE", nodeIDs)
	if len(workItemIDs) > 0 {
		// work_items.id is VARCHAR in the released schema and legacy values are
		// not guaranteed to be UUIDs, while documents.biz_id is UUID. Compare as
		// text so an opaque legacy ID cannot make PostgreSQL coerce the entire
		// array to uuid[] and fail with 22P02.
		parts = append(parts, "(upper(d.biz_type) = 'WORK_ITEM' AND d.biz_id::text = ANY(?::text[]))")
		args = append(args, pq.Array(workItemIDs))
	}
	add("REQUIREMENT_TASK", taskIDs)
	add("TASK", taskIDs)
	if len(assetDocumentIDs) > 0 {
		parts = append(parts, "d.doc_key IN (SELECT source.doc_key FROM documents source WHERE source.id = ANY(?))")
		args = append(args, pq.Array(assetDocumentIDs))
	}
	base := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("documents AS d").
		Select(`DISTINCT ON (d.doc_key) d.id, d.doc_key, d.version_no, d.biz_type, d.biz_id,
			d.doc_type, d.title, d.format, d.summary, d.updated_at, d.deleted_at`).
		Where("("+strings.Join(parts, " OR ")+")", args...).
		Order("d.doc_key ASC, d.version_no DESC")
	var rows []contextV1DocumentRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("(?) AS latest", base).
		Where("latest.deleted_at IS NULL").Order("latest.updated_at DESC, latest.doc_key ASC").
		Limit(contextV1MaxBrowseCandidates + 1).Scan(&rows).Error
	if err == nil && len(rows) > contextV1MaxBrowseCandidates {
		return nil, ErrAgentResponseTooLarge
	}
	return rows, err
}

func (l *ContextV1Logic) loadContextV1Artifacts(requirementIDs []string) ([]contextV1ArtifactRow, error) {
	var rows []contextV1ArtifactRow
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("task_artifacts AS ta").
		Select(`ta.id, ta.task_id, ta.requirement_node_id, ta.work_item_id, ta.title,
			ta.file_name, ta.format, ta.mime_type, ta.status, ta.updated_at,
			coalesce(rt.requirement_id::text, wi.requirement_id::text, rn.requirement_id::text) AS requirement_id`).
		Joins("LEFT JOIN requirement_tasks rt ON rt.id = ta.task_id AND rt.deleted_at IS NULL").
		Joins("LEFT JOIN work_items wi ON wi.id::text = ta.work_item_id::text AND wi.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_nodes rn ON rn.id = ta.requirement_node_id AND rn.deleted_at IS NULL").
		Joins("JOIN storage_objects so ON so.id = ta.storage_object_id AND so.status = 'ACTIVE' AND so.deleted_at IS NULL").
		Where("coalesce(rt.requirement_id::text, wi.requirement_id::text, rn.requirement_id::text) IN ?", requirementIDs).
		Where("ta.status = 'ACTIVE' AND ta.deleted_at IS NULL").
		Order("ta.updated_at DESC, ta.id ASC").Limit(contextV1MaxBrowseCandidates + 1).Scan(&rows).Error
	if err == nil && len(rows) > contextV1MaxBrowseCandidates {
		return nil, ErrAgentResponseTooLarge
	}
	return rows, err
}

func (l *ContextV1Logic) contextV1AssetDocumentPaths(tree *contextV1ScopeTree, scope types.ContextV1InputRef, assets []contextV1AssetRow) (map[string][]types.ContextV1ObjectRef, error) {
	documentIDs := make([]string, 0)
	assetByDocumentID := make(map[string]contextV1AssetRow)
	for _, asset := range assets {
		if asset.DocumentID.Valid && strings.TrimSpace(asset.DocumentID.String) != "" {
			id := strings.TrimSpace(asset.DocumentID.String)
			documentIDs = append(documentIDs, id)
			assetByDocumentID[id] = asset
		}
	}
	result := map[string][]types.ContextV1ObjectRef{}
	if len(documentIDs) == 0 {
		return result, nil
	}
	var refs []struct {
		ID     string `gorm:"column:id"`
		DocKey string `gorm:"column:doc_key"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("documents").Select("id, doc_key").Where("id IN ?", documentIDs).Scan(&refs).Error; err != nil {
		return nil, err
	}
	for _, ref := range refs {
		path := tree.contextV1AssetPath(assetByDocumentID[ref.ID])
		if len(path) == 0 || !contextV1PathInScope(path, scope) {
			continue
		}
		if existing := result[ref.DocKey]; len(existing) == 0 || contextV1ComparePath(path, existing) < 0 {
			result[ref.DocKey] = path
		}
	}
	return result, nil
}

func (l *ContextV1Logic) loadContextV1BugBrowseCandidates(tree *contextV1ScopeTree, wanted map[string]struct{}) ([]contextV1BrowseCandidate, error) {
	path := []types.ContextV1ObjectRef{{ObjectType: "bug", ObjectID: tree.BugID, Title: tree.BugTitle}}
	candidates := make([]contextV1BrowseCandidate, 0)
	if _, ok := wanted["document"]; ok {
		base := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("documents AS d").
			Select(`DISTINCT ON (d.doc_key) d.id, d.doc_key, d.version_no, d.biz_type, d.biz_id,
				d.doc_type, d.title, d.format, d.summary, d.updated_at, d.deleted_at`).
			Where("upper(d.biz_type) = 'BUG' AND d.biz_id = ?", tree.BugID).
			Order("d.doc_key ASC, d.version_no DESC")
		var documents []contextV1DocumentRow
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("(?) AS latest", base).
			Where("latest.deleted_at IS NULL").Limit(contextV1MaxBrowseCandidates + 1).Scan(&documents).Error; err != nil {
			return nil, err
		}
		if len(documents) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
		for _, document := range documents {
			candidates = append(candidates, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "document", ObjectID: "document:" + document.DocKey, Title: document.Title,
				DescriptionPreview: contextV1Preview(document.Summary.String), Path: path,
				PathText: contextV1PathText(path, document.Title), Status: "ACTIVE",
				DocumentType: document.DocType, Format: strings.ToUpper(document.Format),
				UpdatedAt: document.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
	}
	if _, ok := wanted["artifact"]; ok {
		var artifacts []contextV1ArtifactRow
		err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("task_artifacts AS ta").
			Select("ta.id, ta.task_id, ta.requirement_node_id, ta.work_item_id, ta.title, ta.file_name, ta.format, ta.mime_type, ta.status, ta.updated_at").
			Joins("JOIN bug_work_items bwi ON bwi.work_item_id::text = ta.work_item_id::text AND bwi.bug_id = ?", tree.BugID).
			Joins("JOIN storage_objects so ON so.id = ta.storage_object_id AND so.status = 'ACTIVE' AND so.deleted_at IS NULL").
			Where("ta.status = 'ACTIVE' AND ta.deleted_at IS NULL").
			Limit(contextV1MaxBrowseCandidates + 1).Scan(&artifacts).Error
		if err != nil {
			return nil, err
		}
		if len(artifacts) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
		for _, artifact := range artifacts {
			title := strings.TrimSpace(artifact.Title.String)
			if title == "" {
				title = strings.TrimSpace(artifact.FileName.String)
			}
			if title == "" {
				title = "Artifact " + artifact.ID
			}
			candidates = append(candidates, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "artifact", ObjectID: "artifact:" + artifact.ID, Title: title,
				Path: path, PathText: contextV1PathText(path, title), Status: artifact.Status,
				Format: strings.ToUpper(artifact.Format), UpdatedAt: artifact.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
	}
	var activityDocs []activityCommentDocument
	var activityAttachments []contextV1BrowseCandidate
	wantsActivityComments := contextV2Wanted(wanted, "comment")
	if l.contextV1ActivityBrowseEnabled() && contextV1BugSupportsActivityContext(tree) && (contextV2Wanted(wanted, "comment") || contextV2Wanted(wanted, "external_file")) {
		if wantsActivityComments {
			filter := contextV1BugActivityFilter(tree.BugID)
			cursor, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Find(l.ctx, filter,
				options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "id", Value: 1}}).SetLimit(contextV1MaxBrowseCandidates+1))
			if err != nil {
				return nil, err
			}
			defer cursor.Close(l.ctx)
			if err := cursor.All(l.ctx, &activityDocs); err != nil {
				return nil, err
			}
			if len(activityDocs) > contextV1MaxBrowseCandidates {
				return nil, ErrAgentResponseTooLarge
			}
		} else {
			var err error
			activityAttachments, err = l.loadContextV1BugActivityAttachmentCandidatesFromMongo(tree.BugID, path)
			if err != nil {
				return nil, err
			}
		}
	}
	if _, ok := wanted["comment"]; ok {
		var legacy []contextV1CommentRow
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_comments").
			Select("id, entity_id, updated_at").Where("entity_type = 'bug' AND entity_id = ? AND deleted_at IS NULL", tree.BugID).
			Limit(contextV1MaxBrowseCandidates + 1).Scan(&legacy).Error; err != nil {
			return nil, err
		}
		for _, comment := range legacy {
			title := "Comment " + comment.ID
			candidates = append(candidates, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "comment", ObjectID: "comment:" + comment.ID, Title: title,
				Path: path, PathText: contextV1PathText(path, title), Status: "ACTIVE", Format: "TEXT",
				UpdatedAt: comment.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
		for _, doc := range activityDocs {
			_, title := contextV2ActivityCommentContent(doc)
			candidates = append(candidates, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "comment", ObjectID: "comment:" + doc.ID, Title: title,
				DescriptionPreview: nil, Path: path, PathText: contextV1PathText(path, title),
				Status: "ACTIVE", Format: "TEXT", UpdatedAt: doc.UpdatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
	}
	if _, ok := wanted["external_file"]; ok && len(activityDocs) > 0 {
		attachments, err := l.loadContextV1BugActivityAttachmentCandidates(path, activityDocs)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, attachments...)
	}
	if _, ok := wanted["external_file"]; ok && len(activityAttachments) > 0 {
		candidates = append(candidates, activityAttachments...)
	}
	if len(candidates) > contextV1MaxBrowseCandidates {
		return nil, ErrAgentResponseTooLarge
	}
	return contextV1DedupeCandidates(candidates), nil
}

func contextV1BugActivityFilter(bugID string) bson.M {
	return bson.M{
		"object_type": "bug", "object_id": bugID,
		"item_type":  bson.M{"$in": bson.A{types.ActivityItemTypeComment, types.ActivityItemTypeReply}},
		"deleted_at": bson.M{"$exists": false},
	}
}

func (l *ContextV1Logic) loadContextV1BugActivityAttachmentCandidatesFromMongo(bugID string, path []types.ContextV1ObjectRef) ([]contextV1BrowseCandidate, error) {
	cursor, err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).Find(l.ctx, contextV1BugActivityFilter(bugID), options.Find().
		SetSort(bson.D{{Key: "updated_at", Value: -1}, {Key: "id", Value: 1}}).
		SetProjection(bson.M{"id": 1, "item_type": 1, "author": 1, "updated_at": 1}))
	if err != nil {
		return nil, err
	}
	defer cursor.Close(l.ctx)
	result := make([]contextV1BrowseCandidate, 0)
	batch := make([]activityCommentDocument, 0, 500)
	flush := func() error {
		rows, loadErr := l.loadContextV1BugActivityAttachmentCandidates(path, batch)
		if loadErr != nil {
			return loadErr
		}
		result = append(result, rows...)
		batch = batch[:0]
		if len(result) > contextV1MaxBrowseCandidates {
			return ErrAgentResponseTooLarge
		}
		return nil
	}
	for cursor.Next(l.ctx) {
		var doc activityCommentDocument
		if err := cursor.Decode(&doc); err != nil {
			return nil, err
		}
		batch = append(batch, doc)
		if len(batch) == cap(batch) {
			if err := flush(); err != nil {
				return nil, err
			}
		}
	}
	if err := cursor.Err(); err != nil {
		return nil, err
	}
	if len(batch) > 0 {
		if err := flush(); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func (l *ContextV1Logic) loadContextV1BugActivityAttachmentCandidates(path []types.ContextV1ObjectRef, docs []activityCommentDocument) ([]contextV1BrowseCandidate, error) {
	itemIDs := make([]string, 0, len(docs))
	docByItem := make(map[string]activityCommentDocument, len(docs))
	for _, doc := range docs {
		itemIDs = append(itemIDs, doc.ID)
		docByItem[contextV2ActivityObjectKey(doc.ItemType, doc.ID)] = doc
	}
	result := make([]contextV1BrowseCandidate, 0)
	const parentBatchSize = 500
	for start := 0; start < len(itemIDs); start += parentBatchSize {
		end := start + parentBatchSize
		if end > len(itemIDs) {
			end = len(itemIDs)
		}
		var rows []contextV1ActivityAttachmentRow
		remaining := contextV1MaxBrowseCandidates - len(result) + 1
		if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("activity_attachments AS aa").
			Select("aa.id::text AS id, aa.item_type, aa.item_id::text AS item_id, aa.file_name, aa.content_type, aa.created_at, aa.storage_object_id::text AS storage_object_id").
			Joins("JOIN storage_objects so ON so.id = aa.storage_object_id AND so.status = 'ACTIVE' AND so.deleted_at IS NULL").
			Where("aa.item_id::text IN ? AND aa.item_type IN ? AND aa.deleted_at IS NULL", itemIDs[start:end], []string{types.ActivityItemTypeComment, types.ActivityItemTypeReply}).
			Order("aa.created_at DESC, aa.id ASC").Limit(remaining).Scan(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			doc, exists := docByItem[contextV2ActivityObjectKey(row.ItemType, row.ItemID)]
			if !exists {
				continue
			}
			_, commentTitle := contextV2ActivityCommentContent(doc)
			attachmentPath := append(append([]types.ContextV1ObjectRef(nil), path...), types.ContextV1ObjectRef{ObjectType: "comment", ObjectID: doc.ID, Title: commentTitle})
			title := contextV2FirstNonEmpty(row.FileName, "评论附件")
			result = append(result, contextV1NewBrowseCandidate(types.ContextV1BrowseItem{
				ObjectType: "external_file", ObjectID: "activity_attachment:" + row.ID, Title: title,
				Path: attachmentPath, PathText: contextV1PathText(attachmentPath, title), Status: "ACTIVE",
				Format: contextV1FormatFromMIME(row.ContentType), UpdatedAt: row.CreatedAt.UTC().Format(time.RFC3339Nano),
			}))
		}
		if len(result) > contextV1MaxBrowseCandidates {
			return nil, ErrAgentResponseTooLarge
		}
	}
	return result, nil
}

func (tree *contextV1ScopeTree) contextV1RequirementPath(requirementID string) []types.ContextV1ObjectRef {
	row, ok := tree.requirementsByID[requirementID]
	if !ok {
		return nil
	}
	path := make([]types.ContextV1ObjectRef, 0, 8)
	if row.SpaceID.Valid && strings.TrimSpace(row.SpaceID.String) != "" {
		path = append(path, types.ContextV1ObjectRef{ObjectType: "space", ObjectID: row.SpaceID.String, Title: row.SpaceName.String})
	}
	if row.BusinessID.Valid && strings.TrimSpace(row.BusinessID.String) != "" {
		path = append(path, types.ContextV1ObjectRef{ObjectType: "business", ObjectID: row.BusinessID.String, Title: row.BusinessName.String})
	}
	if row.ProjectID.Valid && strings.TrimSpace(row.ProjectID.String) != "" {
		path = append(path, types.ContextV1ObjectRef{ObjectType: "project", ObjectID: row.ProjectID.String, Title: row.ProjectName.String})
	}
	chain := make([]contextV1RequirementRow, 0, 4)
	seen := map[string]struct{}{}
	current := row
	for {
		if _, duplicate := seen[current.ID]; duplicate {
			return nil
		}
		seen[current.ID] = struct{}{}
		chain = append(chain, current)
		parentID := strings.TrimSpace(current.ParentRequirementID.String)
		if parentID == "" {
			break
		}
		if len(chain) >= contextV1MaxRequirementTreeDepth {
			return nil
		}
		parent, exists := tree.requirementsByID[parentID]
		if !exists {
			break
		}
		current = parent
	}
	for index := len(chain) - 1; index >= 0; index-- {
		path = append(path, types.ContextV1ObjectRef{ObjectType: "requirement", ObjectID: chain[index].ID, Title: chain[index].Title})
	}
	return contextV1CleanPath(path)
}

func (tree *contextV1ScopeTree) contextV1PhasePath(phaseID string) []types.ContextV1ObjectRef {
	phase, ok := tree.phasesByID[phaseID]
	if !ok {
		return nil
	}
	path := tree.contextV1RequirementPath(phase.RequirementID)
	return append(path, types.ContextV1ObjectRef{ObjectType: "phase", ObjectID: phase.ID, Title: phase.Name})
}

func (tree *contextV1ScopeTree) contextV1NodePath(nodeID string) []types.ContextV1ObjectRef {
	node, ok := tree.nodesByID[nodeID]
	if !ok {
		return nil
	}
	path := tree.contextV1PhasePath(node.PhaseID)
	if len(path) == 0 {
		return nil
	}
	return append(path, types.ContextV1ObjectRef{ObjectType: "node", ObjectID: node.ID, Title: node.Title})
}

func (tree *contextV1ScopeTree) contextV1WorkItemPath(workItemID string) []types.ContextV1ObjectRef {
	workItem, ok := tree.workItemsByID[workItemID]
	if !ok {
		return nil
	}
	path := tree.contextV1NodePath(workItem.NodeID)
	if len(path) == 0 {
		return nil
	}
	return append(path, types.ContextV1ObjectRef{ObjectType: "work_item", ObjectID: workItem.ID, Title: workItem.Title})
}

func (tree *contextV1ScopeTree) contextV1TaskPath(taskID string) []types.ContextV1ObjectRef {
	task, ok := tree.tasksByID[taskID]
	if !ok {
		return nil
	}
	var path []types.ContextV1ObjectRef
	if task.WorkItemID.Valid && strings.TrimSpace(task.WorkItemID.String) != "" {
		path = tree.contextV1WorkItemPath(task.WorkItemID.String)
	}
	if len(path) == 0 && task.NodeID.Valid {
		path = tree.contextV1NodePath(task.NodeID.String)
	}
	if len(path) == 0 && task.RequirementID.Valid {
		path = tree.contextV1RequirementPath(task.RequirementID.String)
	}
	if len(path) == 0 {
		return nil
	}
	return append(path, types.ContextV1ObjectRef{ObjectType: "requirement_task", ObjectID: task.ID, Title: task.TaskNo})
}

func (tree *contextV1ScopeTree) contextV1DocumentPath(bizType, bizID string) []types.ContextV1ObjectRef {
	switch strings.ToUpper(strings.TrimSpace(bizType)) {
	case "REQUIREMENT":
		return tree.contextV1RequirementPath(bizID)
	case "REQUIREMENT_PHASE", "PHASE":
		return tree.contextV1PhasePath(bizID)
	case "REQUIREMENT_NODE", "NODE":
		return tree.contextV1NodePath(bizID)
	case "WORK_ITEM":
		return tree.contextV1WorkItemPath(bizID)
	case "REQUIREMENT_TASK", "TASK":
		return tree.contextV1TaskPath(bizID)
	default:
		return nil
	}
}

func (tree *contextV1ScopeTree) contextV1AssetPath(asset contextV1AssetRow) []types.ContextV1ObjectRef {
	if asset.TaskID.Valid && strings.TrimSpace(asset.TaskID.String) != "" {
		if path := tree.contextV1TaskPath(asset.TaskID.String); contextV1PathHas(path, "requirement", asset.RequirementID) {
			return path
		}
		return nil
	}
	if asset.NodeID.Valid && strings.TrimSpace(asset.NodeID.String) != "" {
		if path := tree.contextV1NodePath(asset.NodeID.String); contextV1PathHas(path, "requirement", asset.RequirementID) {
			return path
		}
		return nil
	}
	if asset.PhaseID.Valid && strings.TrimSpace(asset.PhaseID.String) != "" {
		if path := tree.contextV1PhasePath(asset.PhaseID.String); contextV1PathHas(path, "requirement", asset.RequirementID) {
			return path
		}
		return nil
	}
	return tree.contextV1RequirementPath(asset.RequirementID)
}

func (tree *contextV1ScopeTree) contextV1ArtifactPath(artifact contextV1ArtifactRow) []types.ContextV1ObjectRef {
	if artifact.TaskID.Valid && strings.TrimSpace(artifact.TaskID.String) != "" {
		if path := tree.contextV1TaskPath(artifact.TaskID.String); len(path) > 0 {
			return path
		}
	}
	if artifact.WorkItemID.Valid && strings.TrimSpace(artifact.WorkItemID.String) != "" {
		if path := tree.contextV1WorkItemPath(artifact.WorkItemID.String); len(path) > 0 {
			return path
		}
	}
	if artifact.NodeID.Valid && strings.TrimSpace(artifact.NodeID.String) != "" {
		if path := tree.contextV1NodePath(artifact.NodeID.String); len(path) > 0 {
			return path
		}
	}
	return tree.contextV1RequirementPath(artifact.RequirementID)
}

func (tree *contextV1ScopeTree) contextV1ActivityObjectPath(ref contextV2ActivityObjectRef) []types.ContextV1ObjectRef {
	switch ref.ObjectType {
	case "requirement":
		return tree.contextV1RequirementPath(ref.ObjectID)
	case "task":
		if path := tree.contextV1WorkItemPath(ref.ObjectID); len(path) > 0 {
			return path
		}
		return tree.contextV1TaskPath(ref.ObjectID)
	case "bug":
		path := tree.contextV1RequirementPath(ref.RequirementID)
		if len(path) == 0 {
			return nil
		}
		title := contextV2FirstNonEmpty(ref.Title, "Bug "+ref.ObjectID)
		return append(path, types.ContextV1ObjectRef{ObjectType: "bug", ObjectID: ref.ObjectID, Title: title})
	default:
		return nil
	}
}

func contextV1NewBrowseCandidate(item types.ContextV1BrowseItem) contextV1BrowseCandidate {
	rank := map[string]int{"document": 10, "external_file": 20, "artifact": 30, "comment": 40}[item.ObjectType]
	keySource := fmt.Sprintf("%s\x00%03d\x00%s\x00%s", strings.ToLower(item.PathText), rank, strings.ToLower(item.Title), item.ObjectID)
	sum := sha256.Sum256([]byte(keySource))
	// Keep the readable ordering prefix and add a fixed digest as a final stable tie-breaker.
	sortKey := keySource + "\x00" + base64.RawURLEncoding.EncodeToString(sum[:])
	return contextV1BrowseCandidate{item: item, sortKey: sortKey}
}

func contextV1BrowseSnapshotHash(candidates []contextV1BrowseCandidate) string {
	hash := sha256.New()
	for _, candidate := range candidates {
		_, _ = hash.Write([]byte(candidate.sortKey))
		_, _ = hash.Write([]byte{0})
		// The continuation cursor represents the complete browse evidence set,
		// not only its ordering. Metadata changes must not silently mix pages
		// produced from two different snapshots.
		item, _ := json.Marshal(candidate.item)
		_, _ = hash.Write(item)
		_, _ = hash.Write([]byte{0})
	}
	return base64.RawURLEncoding.EncodeToString(hash.Sum(nil))
}

func contextV1DedupeCandidates(candidates []contextV1BrowseCandidate) []contextV1BrowseCandidate {
	byID := make(map[string]contextV1BrowseCandidate, len(candidates))
	for _, candidate := range candidates {
		key := candidate.item.ObjectType + "\x00" + candidate.item.ObjectID
		if existing, ok := byID[key]; !ok || candidate.sortKey < existing.sortKey {
			byID[key] = candidate
		}
	}
	result := make([]contextV1BrowseCandidate, 0, len(byID))
	for _, candidate := range byID {
		result = append(result, candidate)
	}
	return result
}

func contextV1PathInScope(path []types.ContextV1ObjectRef, scope types.ContextV1InputRef) bool {
	return scope.ObjectType == "workspace" || contextV1PathHas(path, scope.ObjectType, scope.ObjectID)
}

func contextV1PathHas(path []types.ContextV1ObjectRef, objectType, objectID string) bool {
	for _, node := range path {
		if node.ObjectType == objectType && node.ObjectID == objectID {
			return true
		}
	}
	return false
}

func contextV1CleanPath(path []types.ContextV1ObjectRef) []types.ContextV1ObjectRef {
	result := make([]types.ContextV1ObjectRef, 0, len(path))
	for _, node := range path {
		node.ObjectID, node.Title = strings.TrimSpace(node.ObjectID), strings.TrimSpace(node.Title)
		if node.ObjectID == "" || node.Title == "" {
			continue
		}
		result = append(result, node)
	}
	return result
}

func contextV1PathText(path []types.ContextV1ObjectRef, title string) string {
	parts := make([]string, 0, len(path)+1)
	for _, node := range path {
		if strings.TrimSpace(node.Title) != "" {
			parts = append(parts, strings.TrimSpace(node.Title))
		}
	}
	if strings.TrimSpace(title) != "" {
		parts = append(parts, strings.TrimSpace(title))
	}
	return contextV1TruncateRunes(strings.Join(parts, " > "), 1024)
}

func contextV1Preview(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	preview := contextV1TruncateRunes(value, 100)
	return &preview
}

func contextV1TruncateRunes(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	runes := []rune(value)
	return string(runes[:limit])
}

func contextV1FormatFromMIME(mime string) string {
	mime = strings.ToLower(strings.TrimSpace(strings.Split(mime, ";")[0]))
	switch mime {
	case "text/markdown":
		return "MARKDOWN"
	case "text/plain":
		return "TEXT"
	case "application/json":
		return "JSON"
	case "application/pdf":
		return "PDF"
	default:
		if mime == "" {
			return "UNKNOWN"
		}
		return strings.ToUpper(strings.TrimPrefix(mime, "application/"))
	}
}

func contextV1ComparePath(left, right []types.ContextV1ObjectRef) int {
	leftText, rightText := contextV1PathText(left, ""), contextV1PathText(right, "")
	return strings.Compare(leftText, rightText)
}

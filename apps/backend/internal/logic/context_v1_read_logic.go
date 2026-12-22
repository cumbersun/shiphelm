package logic

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gateai_aicp/apps/backend/internal/types"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
)

type contextV1ResolvedRead struct {
	target  types.ContextV1ReadTarget
	content string
	hash    string
}

func (l *ContextV1Logic) Read(req *types.ContextV1ReadRequest) (*types.ContextV1ReadResponse, error) {
	normalized, err := normalizeContextV1ReadRequest(req)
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
	offset := 0
	var expected *contextV1ReadCursor
	target := normalized.Target
	if normalized.Cursor != "" {
		var cursor contextV1ReadCursor
		if err := decodeContextV1Cursor(normalized.Cursor, contextV1ReadCursorPrefix, key, &cursor, l.now().UTC()); err != nil {
			return nil, err
		}
		if cursor.Purpose != "read" || cursor.UserID != userID || cursor.ObjectType == "" || cursor.ObjectID == "" || cursor.NextOffset < 0 {
			return nil, ErrContextCursorInvalid
		}
		if _, supported := contextV1ReadObjectTypes[cursor.ObjectType]; !supported {
			return nil, ErrContextCursorInvalid
		}
		canonicalID, canonicalErr := normalizeContextV1ObjectID(cursor.ObjectType, cursor.ObjectID)
		if canonicalErr != nil {
			return nil, ErrContextCursorInvalid
		}
		target = &types.ContextV1InputRef{ObjectType: cursor.ObjectType, ObjectID: canonicalID}
		offset = cursor.NextOffset
		expected = &cursor
	}
	resolved, err := l.resolveContextV1Read(*target)
	if err != nil {
		return nil, err
	}
	if expected != nil && (expected.Revision != resolved.target.Revision || expected.ContentHash != resolved.hash) {
		return nil, ErrContextStaleEvidence
	}
	contentBytes := []byte(resolved.content)
	if offset > len(contentBytes) {
		return nil, ErrContextCursorInvalid
	}
	end := contextV1UTF8PageEnd(contentBytes, offset, contextV1ReadPageBytes)
	content := string(contentBytes[offset:end])
	var nextCursor *string
	if end < len(contentBytes) {
		encoded, encodeErr := encodeContextV1Cursor(contextV1ReadCursorPrefix, contextV1ReadCursor{
			Purpose: "read", UserID: userID,
			ObjectType: resolved.target.ObjectType, ObjectID: resolved.target.ObjectID,
			Revision: resolved.target.Revision, ContentHash: resolved.hash,
			NextOffset: end, ExpiresAt: l.now().UTC().Add(contextV1CursorTTL).Unix(),
		}, key)
		if encodeErr != nil {
			return nil, encodeErr
		}
		nextCursor = &encoded
	}
	return &types.ContextV1ReadResponse{Target: resolved.target, Content: content, NextCursor: nextCursor}, nil
}

func (l *ContextV1Logic) resolveContextV1Read(target types.ContextV1InputRef) (*contextV1ResolvedRead, error) {
	if l == nil || l.svcCtx == nil || l.svcCtx.DefaultDB == nil {
		return nil, ErrContextSourceUnavailable
	}
	objectType := strings.ToLower(strings.TrimSpace(target.ObjectType))
	objectID := contextV1RawID(objectType, target.ObjectID)
	switch objectType {
	case "business":
		return l.resolveContextV1BusinessRead(objectID)
	case "space":
		return l.resolveContextV1SpaceRead(objectID)
	case "project":
		return l.resolveContextV1ProjectRead(objectID)
	case "requirement":
		return l.resolveContextV1RequirementRead(objectID)
	case "bug":
		return l.resolveContextV1BugRead(objectID)
	case "phase":
		return l.resolveContextV1PhaseRead(objectID)
	case "node":
		return l.resolveContextV1NodeRead(objectID)
	case "document":
		return l.resolveContextV1DocumentRead(objectID)
	case "comment":
		return l.resolveContextV1CommentRead(objectID)
	case "external_file":
		return nil, l.ensureContextV1ExternalFileReadable(target.ObjectID)
	case "artifact":
		return nil, l.ensureContextV1ArtifactReadable(objectID)
	default:
		return nil, fmt.Errorf("%w: target.object_type is not supported", ErrAgentValidation)
	}
}

func (l *ContextV1Logic) resolveContextV1BusinessRead(id string) (*contextV1ResolvedRead, error) {
	var row struct {
		Name        string         `gorm:"column:name"`
		Description sql.NullString `gorm:"column:description"`
		Status      string         `gorm:"column:status"`
		UpdatedAt   time.Time      `gorm:"column:updated_at"`
	}
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("business").
		Select("name, description, status, updated_at").Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error
	if err != nil {
		return nil, contextV1NotFound(err)
	}
	if !l.contextV1BusinessAllowed(id) {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	content := contextV1Markdown(row.Name, [][2]string{{"Status", row.Status}}, row.Description.String)
	return contextV1FinalizeRead("business", id, row.Name, row.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/markdown", content), nil
}

func (l *ContextV1Logic) resolveContextV1SpaceRead(id string) (*contextV1ResolvedRead, error) {
	var row struct {
		Name        string         `gorm:"column:name"`
		Description sql.NullString `gorm:"column:description"`
		Status      string         `gorm:"column:status"`
		UpdatedAt   time.Time      `gorm:"column:updated_at"`
	}
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("spaces").
		Select("name, description, status, updated_at").Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error
	if err != nil {
		return nil, contextV1NotFound(err)
	}
	if !l.contextV1SpaceAllowed(id) {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	content := contextV1Markdown(row.Name, [][2]string{{"Status", row.Status}}, row.Description.String)
	return contextV1FinalizeRead("space", id, row.Name, row.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/markdown", content), nil
}

func (l *ContextV1Logic) resolveContextV1ProjectRead(id string) (*contextV1ResolvedRead, error) {
	allowed, err := l.contextV1ProjectReadable(id)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	var row struct {
		Name        string         `gorm:"column:name"`
		Description sql.NullString `gorm:"column:description"`
		Status      string         `gorm:"column:status"`
		UpdatedAt   time.Time      `gorm:"column:updated_at"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("projects").
		Select("name, description, status, updated_at").Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error; err != nil {
		return nil, contextV1NotFound(err)
	}
	content := contextV1Markdown(row.Name, [][2]string{{"Status", row.Status}}, row.Description.String)
	return contextV1FinalizeRead("project", id, row.Name, row.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/markdown", content), nil
}

func (l *ContextV1Logic) resolveContextV1RequirementRead(id string) (*contextV1ResolvedRead, error) {
	allowed, err := l.contextV1RequirementReadable(id)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	var row struct {
		Title       string         `gorm:"column:title"`
		Description string         `gorm:"column:description"`
		Summary     sql.NullString `gorm:"column:summary"`
		Status      string         `gorm:"column:status"`
		Priority    string         `gorm:"column:priority"`
		UpdatedAt   time.Time      `gorm:"column:updated_at"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirements").
		Select("title, description, summary, status, priority, updated_at").Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error; err != nil {
		return nil, contextV1NotFound(err)
	}
	body := strings.TrimSpace(row.Description)
	if body == "" {
		body = strings.TrimSpace(row.Summary.String)
	}
	content := contextV1Markdown(row.Title, [][2]string{{"Status", row.Status}, {"Priority", row.Priority}}, body)
	return contextV1FinalizeRead("requirement", id, row.Title, row.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/markdown", content), nil
}

func (l *ContextV1Logic) resolveContextV1BugRead(id string) (*contextV1ResolvedRead, error) {
	allowed, err := l.contextV1BugReadable(id)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	var row struct {
		Title          string         `gorm:"column:title"`
		Description    string         `gorm:"column:description"`
		ExpectedResult string         `gorm:"column:expected_result"`
		ActualResult   string         `gorm:"column:actual_result"`
		Resolution     sql.NullString `gorm:"column:resolution"`
		Status         string         `gorm:"column:status"`
		Severity       string         `gorm:"column:severity"`
		UpdatedAt      time.Time      `gorm:"column:updated_at"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("bugs").
		Select("title, description, expected_result, actual_result, resolution, status, severity, updated_at").
		Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error; err != nil {
		return nil, contextV1NotFound(err)
	}
	sections := make([]string, 0, 4)
	for _, section := range [][2]string{{"Description", row.Description}, {"Expected result", row.ExpectedResult}, {"Actual result", row.ActualResult}, {"Resolution", row.Resolution.String}} {
		if strings.TrimSpace(section[1]) != "" {
			sections = append(sections, "## "+section[0]+"\n\n"+strings.TrimSpace(section[1]))
		}
	}
	content := contextV1Markdown(row.Title, [][2]string{{"Status", row.Status}, {"Severity", row.Severity}}, strings.Join(sections, "\n\n"))
	return contextV1FinalizeRead("bug", id, row.Title, row.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/markdown", content), nil
}

func (l *ContextV1Logic) resolveContextV1PhaseRead(id string) (*contextV1ResolvedRead, error) {
	var row struct {
		RequirementID string         `gorm:"column:requirement_id"`
		Name          string         `gorm:"column:phase_name"`
		Summary       sql.NullString `gorm:"column:summary"`
		Status        string         `gorm:"column:status"`
		UpdatedAt     time.Time      `gorm:"column:updated_at"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_phases").
		Select("requirement_id, phase_name, summary, status, updated_at").Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error; err != nil {
		return nil, contextV1NotFound(err)
	}
	allowed, err := l.contextV1RequirementReadable(row.RequirementID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	content := contextV1Markdown(row.Name, [][2]string{{"Status", row.Status}}, row.Summary.String)
	return contextV1FinalizeRead("phase", id, row.Name, row.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/markdown", content), nil
}

func (l *ContextV1Logic) resolveContextV1NodeRead(id string) (*contextV1ResolvedRead, error) {
	var row struct {
		RequirementID string         `gorm:"column:requirement_id"`
		Title         string         `gorm:"column:title"`
		Description   sql.NullString `gorm:"column:description"`
		Status        string         `gorm:"column:status"`
		NodeType      string         `gorm:"column:node_type"`
		UpdatedAt     time.Time      `gorm:"column:updated_at"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_nodes").
		Select("requirement_id, title, description, status, node_type, updated_at").Where("id = ? AND deleted_at IS NULL", id).Take(&row).Error; err != nil {
		return nil, contextV1NotFound(err)
	}
	allowed, err := l.contextV1RequirementReadable(row.RequirementID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	content := contextV1Markdown(row.Title, [][2]string{{"Status", row.Status}, {"Type", row.NodeType}}, row.Description.String)
	return contextV1FinalizeRead("node", id, row.Title, row.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/markdown", content), nil
}

func (l *ContextV1Logic) resolveContextV1DocumentRead(docKey string) (*contextV1ResolvedRead, error) {
	var row struct {
		ID        string         `gorm:"column:id"`
		DocKey    string         `gorm:"column:doc_key"`
		VersionNo int64          `gorm:"column:version_no"`
		BizType   string         `gorm:"column:biz_type"`
		BizID     string         `gorm:"column:biz_id"`
		Title     string         `gorm:"column:title"`
		Format    string         `gorm:"column:format"`
		Content   string         `gorm:"column:content"`
		PlainText sql.NullString `gorm:"column:plain_text"`
		FileURL   sql.NullString `gorm:"column:file_url"`
		Checksum  sql.NullString `gorm:"column:checksum"`
		UpdatedAt time.Time      `gorm:"column:updated_at"`
		DeletedAt sql.NullTime   `gorm:"column:deleted_at"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("documents").
		Select("id, doc_key, version_no, biz_type, biz_id, title, format, content, plain_text, file_url, checksum, updated_at, deleted_at").
		Where("doc_key = ?", docKey).Order("version_no DESC").Limit(1).Take(&row).Error; err != nil {
		return nil, contextV1NotFound(err)
	}
	if row.DeletedAt.Valid {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	if err := l.ensureContextV1DocumentParentReadable(row.ID, row.DocKey, row.BizType, row.BizID); err != nil {
		return nil, err
	}
	if !contextV1InlineDocumentFormatAllowed(row.Format) {
		return nil, ErrContextContentUnsupported
	}
	content, ok := contextV1InlineDocumentContent(row.Format, row.PlainText, row.Content)
	contentType := contextV1DocumentContentType(row.Format)
	if !ok {
		return nil, ErrContextContentUnsupported
	}
	revision := fmt.Sprintf("%d:%s:%s", row.VersionNo, strings.TrimSpace(row.Checksum.String), row.UpdatedAt.UTC().Format(time.RFC3339Nano))
	return contextV1FinalizeRead("document", "document:"+row.DocKey, row.Title, revision, contentType, content), nil
}

func (l *ContextV1Logic) resolveContextV1CommentRead(id string) (*contextV1ResolvedRead, error) {
	if l.svcCtx.MongoDB != nil {
		var doc activityCommentDocument
		err := l.svcCtx.MongoDB.Collection(activityCommentsCollection).FindOne(l.ctx, bson.M{
			"id": id, "item_type": bson.M{"$in": bson.A{types.ActivityItemTypeComment, types.ActivityItemTypeReply}},
			"deleted_at": bson.M{"$exists": false},
		}).Decode(&doc)
		if err == nil {
			requirementID, resolveErr := NewContextV2Logic(l.ctx, l.svcCtx).contextV2ActivityObjectRequirementID(l.ctx, doc.ObjectType, doc.ObjectID)
			if resolveErr != nil {
				return nil, resolveErr
			}
			if requirementID == "" {
				return nil, ErrContextObjectNotFoundOrForbidden
			}
			if err := l.requireContextV1RequirementReadable(requirementID); err != nil {
				return nil, err
			}
			content, title := contextV2ActivityCommentContent(doc)
			if content == "" {
				return nil, ErrContextContentUnsupported
			}
			return contextV1FinalizeRead("comment", "comment:"+id, title, doc.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/plain", content), nil
		}
		if !errors.Is(err, mongo.ErrNoDocuments) {
			return nil, err
		}
	}
	var row struct {
		RequirementID string    `gorm:"column:entity_id"`
		Content       string    `gorm:"column:content"`
		UpdatedAt     time.Time `gorm:"column:updated_at"`
	}
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_comments").
		Select("entity_id, content, updated_at").Where("id = ? AND entity_type = 'requirement' AND deleted_at IS NULL", id).Take(&row).Error; err != nil {
		return nil, contextV1NotFound(err)
	}
	allowed, err := l.contextV1RequirementReadable(row.RequirementID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, ErrContextObjectNotFoundOrForbidden
	}
	title := "Comment " + id
	return contextV1FinalizeRead("comment", "comment:"+id, title, row.UpdatedAt.UTC().Format(time.RFC3339Nano), "text/plain", row.Content), nil
}

func (l *ContextV1Logic) ensureContextV1DocumentParentReadable(documentID, docKey, bizType, bizID string) error {
	switch strings.ToUpper(strings.TrimSpace(bizType)) {
	case "REQUIREMENT":
		return l.requireContextV1RequirementReadable(bizID)
	case "REQUIREMENT_PHASE", "PHASE":
		return l.requireContextV1RelationRequirementReadable("requirement_phases", bizID)
	case "REQUIREMENT_NODE", "NODE":
		return l.requireContextV1RelationRequirementReadable("requirement_nodes", bizID)
	case "WORK_ITEM":
		return l.requireContextV1RelationRequirementReadable("work_items", bizID)
	case "REQUIREMENT_TASK", "TASK":
		return l.requireContextV1RelationRequirementReadable("requirement_tasks", bizID)
	case "PROJECT":
		allowed, err := l.contextV1ProjectReadable(bizID)
		if err != nil {
			return err
		}
		if allowed {
			return nil
		}
	case "BUG":
		allowed, err := l.contextV1BugReadable(bizID)
		if err != nil {
			return err
		}
		if allowed {
			return nil
		}
	}
	var requirementID string
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_assets AS ra").
		Select("ra.requirement_id").
		Joins("JOIN documents source ON source.id = ra.document_id AND source.doc_key = ?", docKey).
		Where("ra.is_latest = true AND ra.deleted_at IS NULL").Order("ra.updated_at DESC").Limit(1).Scan(&requirementID).Error
	if err != nil {
		return err
	}
	if strings.TrimSpace(requirementID) == "" {
		return ErrContextObjectNotFoundOrForbidden
	}
	_ = documentID
	return l.requireContextV1RequirementReadable(requirementID)
}

func (l *ContextV1Logic) ensureContextV1ExternalFileReadable(namespacedID string) error {
	id := contextV1RawID("external_file", namespacedID)
	if strings.HasPrefix(namespacedID, "activity_attachment:") {
		current, err := NewContextV2Logic(l.ctx, l.svcCtx).contextV2CurrentFileSource(l.ctx, "activity_attachment", id)
		if err != nil {
			return err
		}
		if !current.Eligible || current.RequirementID == "" {
			return ErrContextObjectNotFoundOrForbidden
		}
		if err := l.requireContextV1RequirementReadable(current.RequirementID); err != nil {
			return err
		}
		return ErrContextContentUnsupported
	}
	var requirementID string
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("requirement_assets").
		Select("requirement_id").Where("id = ? AND is_latest = true AND document_id IS NULL AND deleted_at IS NULL", id).
		Take(&requirementID).Error; err != nil {
		return contextV1NotFound(err)
	}
	if err := l.requireContextV1RequirementReadable(requirementID); err != nil {
		return err
	}
	return ErrContextContentUnsupported
}

func (l *ContextV1Logic) ensureContextV1ArtifactReadable(id string) error {
	var row struct {
		RequirementID string `gorm:"column:requirement_id"`
	}
	err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table("task_artifacts AS ta").
		Select("coalesce(rt.requirement_id::text, wi.requirement_id::text, rn.requirement_id::text) AS requirement_id").
		Joins("LEFT JOIN requirement_tasks rt ON rt.id = ta.task_id AND rt.deleted_at IS NULL").
		Joins("LEFT JOIN work_items wi ON wi.id::text = ta.work_item_id::text AND wi.deleted_at IS NULL").
		Joins("LEFT JOIN requirement_nodes rn ON rn.id = ta.requirement_node_id AND rn.deleted_at IS NULL").
		Joins("JOIN storage_objects so ON so.id = ta.storage_object_id AND so.status = 'ACTIVE' AND so.deleted_at IS NULL").
		Where("ta.id = ? AND ta.status = 'ACTIVE' AND ta.deleted_at IS NULL", id).Take(&row).Error
	if err != nil {
		return contextV1NotFound(err)
	}
	if strings.TrimSpace(row.RequirementID) == "" {
		return ErrContextObjectNotFoundOrForbidden
	}
	if err := l.requireContextV1RequirementReadable(row.RequirementID); err != nil {
		return err
	}
	return ErrContextContentUnsupported
}

func (l *ContextV1Logic) requireContextV1RelationRequirementReadable(table, id string) error {
	allowedTables := map[string]struct{}{"requirement_phases": {}, "requirement_nodes": {}, "work_items": {}, "requirement_tasks": {}}
	if _, ok := allowedTables[table]; !ok {
		return ErrContextObjectNotFoundOrForbidden
	}
	var requirementID sql.NullString
	if err := l.svcCtx.DefaultDB.WithContext(l.ctx).Table(table).Select("requirement_id").Where("id = ? AND deleted_at IS NULL", id).Take(&requirementID).Error; err != nil {
		return contextV1NotFound(err)
	}
	return l.requireContextV1RequirementReadable(strings.TrimSpace(requirementID.String))
}

func (l *ContextV1Logic) requireContextV1RequirementReadable(id string) error {
	if id == "" {
		return ErrContextObjectNotFoundOrForbidden
	}
	allowed, err := l.contextV1RequirementReadable(id)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrContextObjectNotFoundOrForbidden
	}
	return nil
}

func contextV1FinalizeRead(objectType, objectID, title, revision, contentType, content string) *contextV1ResolvedRead {
	if !utf8.ValidString(content) {
		content = strings.ToValidUTF8(content, "�")
	}
	sum := sha256.Sum256([]byte(content))
	return &contextV1ResolvedRead{
		target: types.ContextV1ReadTarget{
			ObjectType: objectType, ObjectID: objectID, Title: strings.TrimSpace(title),
			Revision: revision, ContentType: contentType,
		},
		content: content, hash: base64.RawURLEncoding.EncodeToString(sum[:]),
	}
}

func contextV1Markdown(title string, metadata [][2]string, body string) string {
	parts := []string{"# " + strings.TrimSpace(title)}
	for _, pair := range metadata {
		if strings.TrimSpace(pair[1]) != "" {
			parts = append(parts, "- "+pair[0]+": "+strings.TrimSpace(pair[1]))
		}
	}
	if strings.TrimSpace(body) != "" {
		parts = append(parts, strings.TrimSpace(body))
	}
	return strings.Join(parts, "\n\n")
}

func contextV1InlineDocumentFormatAllowed(format string) bool {
	switch strings.ToUpper(strings.TrimSpace(format)) {
	case "MARKDOWN", "MD", "TEXT", "TXT", "PLAIN_TEXT", "JSON":
		return true
	default:
		return false
	}
}

func contextV1InlineDocumentContent(format string, plainText sql.NullString, rawContent string) (string, bool) {
	isJSON := strings.EqualFold(strings.TrimSpace(format), "JSON")
	if content := plainText.String; plainText.Valid && strings.TrimSpace(content) != "" {
		if !isJSON {
			return content, true
		}
		// plain_text is usually a rendered human-readable copy and is not
		// necessarily valid JSON. Only use it for a JSON response when it still
		// satisfies the JSON content contract; otherwise fall back to content.
		if content, ok := contextV1JSONDocumentContent(content); ok {
			return content, true
		}
	}

	rawContent = strings.TrimSpace(rawContent)
	if rawContent == "" {
		return "", false
	}
	if isJSON {
		return contextV1JSONDocumentContent(rawContent)
	}

	var decoded any
	if err := json.Unmarshal([]byte(rawContent), &decoded); err != nil {
		return "", false
	}
	switch value := decoded.(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return "", false
		}
		return value, true
	}
	return "", false
}

func contextV1JSONDocumentContent(content string) (string, bool) {
	content = strings.TrimSpace(content)
	if content == "" || !json.Valid([]byte(content)) {
		return "", false
	}
	var decoded any
	if err := json.Unmarshal([]byte(content), &decoded); err != nil {
		return "", false
	}
	switch value := decoded.(type) {
	case nil:
		return "", false
	case string:
		if strings.TrimSpace(value) == "" {
			return "", false
		}
	case map[string]any:
		if len(value) == 0 {
			return "", false
		}
	case []any:
		if len(value) == 0 {
			return "", false
		}
	}
	return content, true
}

func contextV1DocumentContentType(format string) string {
	switch strings.ToUpper(strings.TrimSpace(format)) {
	case "MARKDOWN", "MD":
		return "text/markdown"
	case "JSON":
		return "application/json"
	default:
		return "text/plain"
	}
}

func contextV1UTF8PageEnd(content []byte, start, pageBytes int) int {
	if start < 0 {
		return 0
	}
	if start >= len(content) {
		return len(content)
	}
	end := start + pageBytes
	if end >= len(content) {
		return len(content)
	}
	for end > start && !utf8.RuneStart(content[end]) {
		end--
	}
	if end == start {
		_, size := utf8.DecodeRune(content[start:])
		end = start + size
	}
	return end
}

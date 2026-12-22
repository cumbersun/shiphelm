package logic

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"mime/multipart"
	"net/url"
	"path"
	"strings"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	bugDocumentKindFile      = "FILE"
	bugDocumentKindLink      = "LINK"
	maxBugDocumentBytes      = 100 << 20
	maxBugDocumentBytesLabel = "100MB"
)

var errBugDocumentNotFound = fmt.Errorf("document not found")

type bugDocumentRow struct {
	ID        string
	BugID     string
	Kind      string
	Title     string
	SourceURL string
	ObjectKey string
	Format    string
	MimeType  string
	FileName  string
	SizeBytes int64
	CreatedBy string
	CreatedAt time.Time
}

type bugDocumentStore interface {
	Insert(ctx context.Context, row *bugDocumentRow) error
	Find(ctx context.Context, id string) (*bugDocumentRow, error)
	ListByBug(ctx context.Context, bugID string) ([]bugDocumentRow, error)
	SoftDelete(ctx context.Context, id, actor string) error
}

func resolveBugDocumentStore(store bugDocumentStore, svcCtx *svc.ServiceContext) bugDocumentStore {
	if store != nil {
		return store
	}
	if svcCtx != nil && svcCtx.DefaultDB != nil {
		return gormBugDocumentStore{db: svcCtx.DefaultDB}
	}
	return nil
}

func listBugDocuments(ctx context.Context, svcCtx *svc.ServiceContext, store bugDocumentStore, bugID string) ([]types.BugDocument, error) {
	if _, err := loadBugForDocuments(ctx, svcCtx, bugID); err != nil {
		return nil, err
	}
	store = resolveBugDocumentStore(store, svcCtx)
	if store == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	rows, err := store.ListByBug(ctx, strings.TrimSpace(bugID))
	if err != nil {
		return nil, err
	}
	out := make([]types.BugDocument, 0, len(rows))
	for _, row := range rows {
		out = append(out, bugDocumentToData(row))
	}
	return out, nil
}

func uploadBugDocument(ctx context.Context, svcCtx *svc.ServiceContext, store bugDocumentStore, actorID, bugID, title, format string, header *multipart.FileHeader) (*types.BugDocument, error) {
	bug, err := loadBugForDocuments(ctx, svcCtx, bugID)
	if err != nil {
		return nil, err
	}
	if header == nil {
		return nil, fmt.Errorf("file is required")
	}
	if header.Size > maxBugDocumentBytes {
		return nil, fmt.Errorf("file size exceeds %s", maxBugDocumentBytesLabel)
	}
	if svcCtx == nil || svcCtx.StorageClient == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	store = resolveBugDocumentStore(store, svcCtx)
	if store == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maxBugDocumentBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxBugDocumentBytes {
		return nil, fmt.Errorf("file size exceeds %s", maxBugDocumentBytesLabel)
	}
	fileName := path.Base(strings.TrimSpace(header.Filename))
	if fileName == "." || fileName == "/" || fileName == "" {
		fileName = "document"
	}
	resolvedFormat, mimeType := detectBugDocumentFormat(fileName, format)
	title = strings.TrimSpace(title)
	if title == "" {
		title = fileName
	}
	if len(title) > 512 {
		return nil, fmt.Errorf("title exceeds 512 characters")
	}
	docID := uuid.NewString()
	spaceID := "unknown"
	if bug.SpaceId.Valid && strings.TrimSpace(bug.SpaceId.String) != "" {
		spaceID = strings.TrimSpace(bug.SpaceId.String)
	}
	objectKey := path.Join("bug-documents", sanitizeBugDocumentSegment(spaceID), sanitizeBugDocumentSegment(bug.Id), sanitizeBugDocumentSegment(docID), fileName)
	info, err := svcCtx.StorageClient.Put(ctx, storage.PutObjectInput{
		Key:         objectKey,
		ContentType: mimeType,
		Body:        body,
	})
	if err != nil {
		return nil, err
	}
	storedKey := strings.TrimSpace(info.Key)
	if storedKey == "" {
		storedKey = objectKey
	}
	row := &bugDocumentRow{
		ID:        docID,
		BugID:     bug.Id,
		Kind:      bugDocumentKindFile,
		Title:     title,
		ObjectKey: storedKey,
		Format:    resolvedFormat,
		MimeType:  mimeType,
		FileName:  fileName,
		SizeBytes: int64(len(body)),
		CreatedBy: strings.TrimSpace(actorID),
		CreatedAt: time.Now(),
	}
	if err := store.Insert(ctx, row); err != nil {
		return nil, err
	}
	out := bugDocumentToData(*row)
	return &out, nil
}

func createBugDocumentLink(ctx context.Context, svcCtx *svc.ServiceContext, store bugDocumentStore, actorID, bugID string, req types.CreateBugDocumentLinkRequest) (*types.BugDocument, error) {
	bug, err := loadBugForDocuments(ctx, svcCtx, bugID)
	if err != nil {
		return nil, err
	}
	store = resolveBugDocumentStore(store, svcCtx)
	if store == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	sourceURL, parsedURL, err := normalizeBugDocumentLinkURL(req.URL)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.Title)
	if len(title) > 512 {
		return nil, fmt.Errorf("title exceeds 512 characters")
	}
	if title == "" {
		title = parsedURL.Hostname()
	}
	row := &bugDocumentRow{
		ID:        uuid.NewString(),
		BugID:     bug.Id,
		Kind:      bugDocumentKindLink,
		Title:     title,
		SourceURL: sourceURL,
		CreatedBy: strings.TrimSpace(actorID),
		CreatedAt: time.Now(),
	}
	if err := store.Insert(ctx, row); err != nil {
		return nil, err
	}
	out := bugDocumentToData(*row)
	return &out, nil
}

func deleteBugDocument(ctx context.Context, svcCtx *svc.ServiceContext, store bugDocumentStore, actorID, bugID, documentID string) (*types.DeleteResponse, error) {
	if _, err := loadBugForDocuments(ctx, svcCtx, bugID); err != nil {
		return nil, err
	}
	documentID = strings.TrimSpace(documentID)
	if documentID == "" {
		return nil, fmt.Errorf("document id is required")
	}
	store = resolveBugDocumentStore(store, svcCtx)
	if store == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	row, err := store.Find(ctx, documentID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(row.BugID) != strings.TrimSpace(bugID) {
		return nil, fmt.Errorf("document outside bug")
	}
	if err := store.SoftDelete(ctx, documentID, strings.TrimSpace(actorID)); err != nil {
		return nil, err
	}
	return &types.DeleteResponse{ID: documentID, Message: "deleted successfully"}, nil
}

func getBugDocumentContent(ctx context.Context, svcCtx *svc.ServiceContext, store bugDocumentStore, bugID, documentID string) (*bugDocumentRow, []byte, error) {
	if _, err := loadBugForDocuments(ctx, svcCtx, bugID); err != nil {
		return nil, nil, err
	}
	store = resolveBugDocumentStore(store, svcCtx)
	if store == nil || svcCtx == nil || svcCtx.StorageClient == nil {
		return nil, nil, repo.ErrTaskRepositoryNotConfigured
	}
	row, err := store.Find(ctx, strings.TrimSpace(documentID))
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(row.BugID) != strings.TrimSpace(bugID) {
		return nil, nil, fmt.Errorf("document outside bug")
	}
	if !strings.EqualFold(row.Kind, bugDocumentKindFile) || strings.TrimSpace(row.ObjectKey) == "" {
		return nil, nil, fmt.Errorf("document is not a file")
	}
	body, err := svcCtx.StorageClient.Get(ctx, row.ObjectKey)
	if err != nil {
		return nil, nil, err
	}
	return row, body, nil
}

func loadBugForDocuments(ctx context.Context, svcCtx *svc.ServiceContext, bugID string) (*model.Bugs, error) {
	bugID = strings.TrimSpace(bugID)
	if bugID == "" {
		return nil, fmt.Errorf("bug id is required")
	}
	if svcCtx == nil || svcCtx.BugsModel == nil {
		return nil, repo.ErrTaskRepositoryNotConfigured
	}
	bug, err := svcCtx.BugsModel.FindOne(ctx, bugID)
	if err != nil {
		if err == model.ErrNotFound {
			return nil, fmt.Errorf("bug not found")
		}
		return nil, err
	}
	if bug == nil {
		return nil, fmt.Errorf("bug not found")
	}
	return bug, nil
}

func bugDocumentToData(row bugDocumentRow) types.BugDocument {
	createdAt := int64(0)
	if !row.CreatedAt.IsZero() {
		createdAt = row.CreatedAt.Unix()
	}
	return types.BugDocument{
		ID:        row.ID,
		Kind:      row.Kind,
		Title:     row.Title,
		SourceURL: row.SourceURL,
		FileName:  row.FileName,
		Format:    row.Format,
		MimeType:  row.MimeType,
		SizeBytes: row.SizeBytes,
		CreatedAt: createdAt,
		CreatedBy: row.CreatedBy,
	}
}

func detectBugDocumentFormat(fileName, requested string) (string, string) {
	requested = strings.ToLower(strings.TrimSpace(requested))
	switch requested {
	case "markdown":
		return "markdown", "text/markdown"
	case "html":
		return "html", "text/html"
	case "xmind":
		return "xmind", "application/octet-stream"
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(fileName), "."))
	switch ext {
	case "md", "markdown":
		return "markdown", "text/markdown"
	case "html", "htm":
		return "html", "text/html"
	case "xmind":
		return "xmind", "application/octet-stream"
	default:
		if ext == "" {
			ext = "binary"
		}
		return ext, "application/octet-stream"
	}
}

func normalizeBugDocumentLinkURL(raw string) (string, *url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil, fmt.Errorf("url is required")
	}
	if len(raw) > 2048 {
		return "", nil, fmt.Errorf("url exceeds 2048 characters")
	}
	// Document links may contain fragments; request URIs treat # as path data.
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil || parsed.Host == "" {
		return "", nil, fmt.Errorf("invalid url")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", nil, fmt.Errorf("url scheme must be http or https")
	}
	return parsed.String(), parsed, nil
}

func sanitizeBugDocumentSegment(value string) string {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\\", "/")
	value = path.Base(value)
	if value == "." || value == "/" || value == "" {
		return "unknown"
	}
	return value
}

type bugDocumentRecord struct {
	ID        string         `gorm:"column:id"`
	BugID     string         `gorm:"column:bug_id"`
	Kind      string         `gorm:"column:kind"`
	Title     string         `gorm:"column:title"`
	SourceURL sql.NullString `gorm:"column:source_url"`
	ObjectKey sql.NullString `gorm:"column:object_key"`
	Format    string         `gorm:"column:format"`
	MimeType  string         `gorm:"column:mime_type"`
	FileName  string         `gorm:"column:file_name"`
	SizeBytes int64          `gorm:"column:size_bytes"`
	CreatedBy sql.NullString `gorm:"column:created_by"`
	UpdatedBy sql.NullString `gorm:"column:updated_by"`
	CreatedAt time.Time      `gorm:"column:created_at"`
	UpdatedAt time.Time      `gorm:"column:updated_at"`
	DeletedAt sql.NullTime   `gorm:"column:deleted_at"`
}

func (bugDocumentRecord) TableName() string { return "bug_documents" }

type gormBugDocumentStore struct {
	db *gorm.DB
}

func (s gormBugDocumentStore) Insert(ctx context.Context, row *bugDocumentRow) error {
	now := time.Now()
	if row.CreatedAt.IsZero() {
		row.CreatedAt = now
	}
	return s.db.WithContext(ctx).Create(&bugDocumentRecord{
		ID:        row.ID,
		BugID:     row.BugID,
		Kind:      row.Kind,
		Title:     row.Title,
		SourceURL: bugDocNullString(row.SourceURL),
		ObjectKey: bugDocNullString(row.ObjectKey),
		Format:    row.Format,
		MimeType:  row.MimeType,
		FileName:  row.FileName,
		SizeBytes: row.SizeBytes,
		CreatedBy: bugDocNullString(row.CreatedBy),
		UpdatedBy: bugDocNullString(row.CreatedBy),
		CreatedAt: row.CreatedAt,
		UpdatedAt: now,
	}).Error
}

func (s gormBugDocumentStore) Find(ctx context.Context, id string) (*bugDocumentRow, error) {
	var rec bugDocumentRecord
	err := s.db.WithContext(ctx).Where("id = ? AND deleted_at IS NULL", id).Take(&rec).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, errBugDocumentNotFound
		}
		return nil, err
	}
	row := recordToBugDocument(rec)
	return &row, nil
}

func (s gormBugDocumentStore) ListByBug(ctx context.Context, bugID string) ([]bugDocumentRow, error) {
	var recs []bugDocumentRecord
	if err := s.db.WithContext(ctx).
		Where("bug_id = ? AND deleted_at IS NULL", bugID).
		Order("created_at DESC").
		Find(&recs).Error; err != nil {
		return nil, err
	}
	out := make([]bugDocumentRow, 0, len(recs))
	for _, rec := range recs {
		out = append(out, recordToBugDocument(rec))
	}
	return out, nil
}

func (s gormBugDocumentStore) SoftDelete(ctx context.Context, id, actor string) error {
	result := s.db.WithContext(ctx).Model(&bugDocumentRecord{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]any{
			"deleted_at": time.Now(),
			"updated_by": bugDocNullString(actor),
			"updated_at": time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errBugDocumentNotFound
	}
	return nil
}

func recordToBugDocument(rec bugDocumentRecord) bugDocumentRow {
	return bugDocumentRow{
		ID:        rec.ID,
		BugID:     rec.BugID,
		Kind:      rec.Kind,
		Title:     rec.Title,
		SourceURL: rec.SourceURL.String,
		ObjectKey: rec.ObjectKey.String,
		Format:    rec.Format,
		MimeType:  rec.MimeType,
		FileName:  rec.FileName,
		SizeBytes: rec.SizeBytes,
		CreatedBy: rec.CreatedBy.String,
		CreatedAt: rec.CreatedAt,
	}
}

func bugDocNullString(value string) sql.NullString {
	value = strings.TrimSpace(value)
	if value == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: value, Valid: true}
}

package logic

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"strings"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/pkg/tool"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
	"gorm.io/gorm"
)

var ErrFeedbackAttachmentQuery = errors.New("invalid feedback attachment query")
var ErrFeedbackAttachmentWriteUnavailable = errors.New("feedback attachment writes are not available")

type FeedbackAttachmentPage struct {
	List  []types.FeedbackAttachment `json:"list"`
	Total int64                      `json:"total"`
}
type FeedbackAttachmentDownload struct {
	URL       string `json:"url"`
	FileName  string `json:"fileName"`
	ExpiresIn int    `json:"expiresIn"`
}

func feedbackAttachmentModuleAllowed(kind, module string) bool {
	return module == "description" || module == "confirmation" || module == "review" ||
		(kind == "issue" && (module == "issueEvaluation" || module == "issueProcessing")) ||
		(kind == "suggestion" && module == "suggestionEvaluation")
}

func ListFeedbackAttachments(ctx context.Context, service *svc.ServiceContext, id, module string, page, size int) (*FeedbackAttachmentPage, error) {
	ticket, err := readAuthorizedFeedback(ctx, service, id)
	if err != nil {
		return nil, err
	}
	if module != "" && !feedbackAttachmentModuleAllowed(ticket.FeedbackType, module) {
		return nil, ErrFeedbackAttachmentQuery
	}
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	if size > 100 {
		size = 100
	}
	if page > int(^uint(0)>>1)/size {
		return nil, ErrFeedbackAttachmentQuery
	}
	rows, total, err := service.FeedbackRepo.ListAttachments(ctx, id, module, (page-1)*size, size)
	if err != nil {
		return nil, err
	}
	result := &FeedbackAttachmentPage{List: []types.FeedbackAttachment{}, Total: total}
	for _, row := range rows {
		result.List = append(result.List, types.FeedbackAttachment{ID: row.ID, StorageObjectID: row.StorageObjectID, ModuleKey: row.ModuleKey, FileName: row.FileName, SizeBytes: row.SizeBytes, ContentType: row.ContentType, CreatedAt: row.CreatedAt})
	}
	return result, nil
}

func readFeedbackAttachment(ctx context.Context, service *svc.ServiceContext, id, submissionID string) (*repo.FeedbackAttachmentObjectRecord, error) {
	if _, err := feedbackAuthorizedSpaceIDs(ctx, service); err != nil {
		return nil, err
	}
	if strings.TrimSpace(id) == "" {
		return nil, ErrFeedbackAttachmentQuery
	}
	if service == nil || service.FeedbackRepo == nil {
		return nil, ErrAttachmentStorageUnavailable
	}
	row, err := service.FeedbackRepo.FindAttachment(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, model.ErrNotFound) {
		return nil, ErrAttachmentNotFound
	}
	if err != nil {
		return nil, err
	}
	if row == nil || row.ID != id || row.FeedbackID == "" {
		return nil, ErrAttachmentNotFound
	}
	if _, err := readAuthorizedFeedback(ctx, service, row.FeedbackID); err != nil {
		return nil, err
	}
	if row.ObjectStatus != "ACTIVE" || row.ObjectDeletedAt != nil || strings.TrimSpace(row.ObjectKey) == "" || strings.TrimSpace(row.StorageObjectID) == "" {
		return nil, ErrAttachmentNotFound
	}
	if submissionID == "" {
		if row.DeletedAt != nil {
			return nil, ErrAttachmentNotFound
		}
		return row, nil
	}
	rows, err := service.FeedbackRepo.SubmissionsByIDs(ctx, row.FeedbackID, []string{submissionID})
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].ID != submissionID || rows[0].FeedbackID != row.FeedbackID {
		return nil, ErrAttachmentNotFound
	}
	var snapshot types.FeedbackSnapshot[json.RawMessage]
	if err := decodeFeedbackStored(rows[0].Snapshot, &snapshot); err != nil {
		return nil, err
	}
	for _, reference := range snapshot.AttachmentIDs {
		if reference == id {
			return row, nil
		}
	}
	return nil, ErrAttachmentNotFound
}

func feedbackAttachmentClient(service *svc.ServiceContext, row *repo.FeedbackAttachmentObjectRecord) (storage.Client, error) {
	if service.StorageClient == nil {
		return nil, ErrAttachmentStorageUnavailable
	}
	return resolveStoredObjectClient(service, &model.StorageObject{Id: row.StorageObjectID, Provider: row.Provider, Bucket: row.Bucket, Region: sql.NullString{String: row.Region, Valid: row.Region != ""}})
}

func feedbackPreviewMime(name string) (string, error) {
	switch strings.ToLower(path.Ext(name)) {
	case ".md", ".markdown":
		return "text/markdown; charset=utf-8", nil
	case ".html", ".htm":
		return "text/html; charset=utf-8", nil
	case ".txt":
		return "text/plain; charset=utf-8", nil
	case ".csv":
		return "text/csv; charset=utf-8", nil
	case ".png":
		return "image/png", nil
	case ".jpg", ".jpeg":
		return "image/jpeg", nil
	case ".gif":
		return "image/gif", nil
	case ".webp":
		return "image/webp", nil
	case ".bmp":
		return "image/bmp", nil
	case ".svg":
		return "image/svg+xml", nil
	case ".avif":
		return "image/avif", nil
	case ".mp4", ".m4v":
		return "video/mp4", nil
	case ".mov":
		return "video/quicktime", nil
	case ".webm":
		return "video/webm", nil
	case ".ogg":
		return "video/ogg", nil
	}
	return "", ErrAttachmentPreviewUnsupported
}

func GetFeedbackAttachmentContent(ctx context.Context, service *svc.ServiceContext, id, submissionID string) (*AttachmentContent, error) {
	row, err := readFeedbackAttachment(ctx, service, id, submissionID)
	if err != nil {
		return nil, err
	}
	mime, err := feedbackPreviewMime(row.FileName)
	if err != nil {
		return nil, err
	}
	limit := maxAttachmentPreviewBytes
	if strings.HasPrefix(mime, "image/") || strings.HasPrefix(mime, "video/") {
		limit = 20 * 1024 * 1024
	}
	if row.SizeBytes != nil && *row.SizeBytes > int64(limit) {
		return nil, ErrAttachmentPreviewTooLarge
	}
	client, err := feedbackAttachmentClient(service, row)
	if err != nil {
		return nil, err
	}
	body, err := client.Get(ctx, row.ObjectKey)
	if err != nil {
		return nil, err
	}
	if len(body) > limit {
		return nil, ErrAttachmentPreviewTooLarge
	}
	return &AttachmentContent{ID: row.ID, FileName: row.FileName, MimeType: mime, Body: body, Restricted: true}, nil
}

func GetFeedbackAttachmentDownloadURL(ctx context.Context, service *svc.ServiceContext, id, submissionID string) (*FeedbackAttachmentDownload, error) {
	row, err := readFeedbackAttachment(ctx, service, id, submissionID)
	if err != nil {
		return nil, err
	}
	client, err := feedbackAttachmentClient(service, row)
	if err != nil {
		return nil, err
	}
	ttl := service.Conf().ObjectStorage.SignURLTTLSeconds
	if ttl <= 0 {
		ttl = 300
	}
	mime := "application/octet-stream"
	if row.ContentType != nil && strings.TrimSpace(*row.ContentType) != "" {
		mime = *row.ContentType
	} else if previewMime, err := feedbackPreviewMime(row.FileName); err == nil {
		mime = previewMime
	}
	url, err := client.SignDownloadURL(ctx, row.ObjectKey, ttl, tool.BuildAttachmentContentDisposition(row.FileName, "attachment"), mime)
	if err != nil {
		return nil, err
	}
	return &FeedbackAttachmentDownload{URL: url, FileName: row.FileName, ExpiresIn: ttl}, nil
}

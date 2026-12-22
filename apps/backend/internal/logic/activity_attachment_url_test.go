package logic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

type activityAttachmentURLModel struct {
	rows             []*model.ActivityAttachment
	findByItemsCalls int
}

func (m *activityAttachmentURLModel) Insert(context.Context, *model.ActivityAttachment) error {
	return nil
}

func (m *activityAttachmentURLModel) FindByItem(context.Context, string, string) ([]*model.ActivityAttachment, error) {
	return m.rows, nil
}

func (m *activityAttachmentURLModel) FindByItems(_ context.Context, itemType string, itemIDs []string) ([]*model.ActivityAttachment, error) {
	m.findByItemsCalls++
	requested := make(map[string]struct{}, len(itemIDs))
	for _, itemID := range itemIDs {
		requested[itemID] = struct{}{}
	}
	rows := make([]*model.ActivityAttachment, 0, len(m.rows))
	for _, row := range m.rows {
		if row == nil || row.ItemType != itemType {
			continue
		}
		if _, ok := requested[row.ItemID]; ok {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (m *activityAttachmentURLModel) FindByID(context.Context, string) (*model.ActivityAttachment, error) {
	if len(m.rows) == 0 {
		return nil, nil
	}
	return m.rows[0], nil
}

type activityAttachmentURLStorageObjects struct {
	rows map[string]*model.StorageObject
}

func (m activityAttachmentURLStorageObjects) Insert(context.Context, *model.StorageObject) error {
	return nil
}

func (m activityAttachmentURLStorageObjects) FindOne(_ context.Context, id string) (*model.StorageObject, error) {
	if m.rows == nil {
		return nil, model.ErrNotFound
	}
	row, ok := m.rows[id]
	if !ok || row == nil {
		return nil, model.ErrNotFound
	}
	return row, nil
}

func (m activityAttachmentURLStorageObjects) FindOneByBucketKey(context.Context, string, string) (*model.StorageObject, error) {
	return nil, model.ErrNotFound
}

func (m activityAttachmentURLStorageObjects) FindActiveByBucketKeyPrefix(context.Context, string, string) ([]*model.StorageObject, error) {
	return nil, nil
}

func (m activityAttachmentURLStorageObjects) CountDraftsByCreatorAndExtraKey(context.Context, string, string, time.Time) (int, error) {
	return 0, nil
}

func (m activityAttachmentURLStorageObjects) FindDraftBefore(context.Context, time.Time, int) ([]*model.StorageObject, error) {
	return nil, nil
}

func (m activityAttachmentURLStorageObjects) MarkDeleted(context.Context, string) error {
	return nil
}

func (m activityAttachmentURLStorageObjects) UpdateStatus(context.Context, string, string) error {
	return nil
}

type activityAttachmentURLStorage struct {
	key                 string
	ttl                 int
	getKey              string
	body                []byte
	downloadKey         string
	downloadTTL         int
	downloadDisposition string
	downloadContentType string
	signErr             error
}

func (s *activityAttachmentURLStorage) Put(context.Context, storage.PutObjectInput) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{}, nil
}

func (s *activityAttachmentURLStorage) Get(_ context.Context, key string) ([]byte, error) {
	s.getKey = key
	return s.body, nil
}

func (s *activityAttachmentURLStorage) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, nil
}

func (s *activityAttachmentURLStorage) SignURL(_ context.Context, key string, ttlSeconds int) (string, error) {
	s.key = key
	s.ttl = ttlSeconds
	return fmt.Sprintf("https://fresh.example/%s?ttl=%d", key, ttlSeconds), nil
}

func (s *activityAttachmentURLStorage) SignDownloadURL(_ context.Context, key string, ttlSeconds int, contentDisposition, contentType string) (string, error) {
	s.downloadKey = key
	s.downloadTTL = ttlSeconds
	s.downloadDisposition = contentDisposition
	s.downloadContentType = contentType
	if s.signErr != nil {
		return "", s.signErr
	}
	return fmt.Sprintf("https://signed.example/%s?ttl=%d", key, ttlSeconds), nil
}

func TestHydrateActivityAttachmentsReturnsMetadataWithoutSigning(t *testing.T) {
	createdAt := time.Unix(10, 0).UTC()
	storageClient := &activityAttachmentURLStorage{}
	logic := &ActivityLogic{
		ctx: context.Background(),
		svcCtx: &svc.ServiceContext{
			Config:        config.Config{ObjectStorage: config.ObjectStorageConf{SignURLTTLSeconds: 300}},
			StorageClient: storageClient,
			ModelStores: svc.ModelStores{
				ActivityAttachmentsModel: &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{
					ID: "attachment-1", ItemType: types.ActivityItemTypeComment, ItemID: "comment-1",
					FileName: "report.html", FileURL: "https://expired.example/report.html?X-Amz-Expires=300",
					FileSize: 12728, ContentType: "text/html", ObjectKey: "artifact/dev/shared/report_20260817.html", CreatedAt: createdAt,
				}}},
			},
		},
	}
	doc := activityCommentDocument{ID: "comment-1", ItemType: types.ActivityItemTypeComment}

	if err := logic.hydrateActivityAttachments(&doc); err != nil {
		t.Fatalf("hydrateActivityAttachments() error = %v", err)
	}
	if len(doc.Attachments) != 1 {
		t.Fatalf("attachments = %#v, want one", doc.Attachments)
	}
	if got := doc.Attachments[0]; got.FileURL != "" || got.FileName != "report.html" || got.FileSize != 12728 {
		t.Fatalf("attachment metadata = %#v, want no URL", got)
	}
	if storageClient.key != "" || storageClient.ttl != 0 {
		t.Fatalf("timeline hydration must not sign URLs: key=%q ttl=%d", storageClient.key, storageClient.ttl)
	}
}

func TestHydrateAttachmentsBatchesRowsByItemType(t *testing.T) {
	createdAt := time.Unix(10, 0).UTC()
	attachmentsModel := &activityAttachmentURLModel{rows: []*model.ActivityAttachment{
		{ID: "attachment-1", ItemType: types.ActivityItemTypeComment, ItemID: "comment-1", FileName: "first.txt", FileSize: 12, ContentType: "text/plain", CreatedAt: createdAt},
		{ID: "attachment-2", ItemType: types.ActivityItemTypeComment, ItemID: "comment-2", FileName: "second.txt", FileSize: 34, ContentType: "text/plain", CreatedAt: createdAt},
		{ID: "attachment-3", ItemType: types.ActivityItemTypeTopic, ItemID: "topic-1", FileName: "third.txt", FileSize: 56, ContentType: "text/plain", CreatedAt: createdAt},
	}}
	logic := &ActivityLogic{ctx: context.Background(), svcCtx: &svc.ServiceContext{ModelStores: svc.ModelStores{
		ActivityAttachmentsModel: attachmentsModel,
	}}}
	docs := []activityCommentDocument{
		{ID: "comment-1", ItemType: types.ActivityItemTypeComment},
		{ID: "comment-2", ItemType: types.ActivityItemTypeComment},
		{ID: "topic-1", ItemType: types.ActivityItemTypeTopic},
	}

	if err := logic.hydrateAttachments(docs); err != nil {
		t.Fatalf("hydrateAttachments() error = %v", err)
	}
	if attachmentsModel.findByItemsCalls != 2 {
		t.Fatalf("FindByItems calls = %d, want one per item type", attachmentsModel.findByItemsCalls)
	}
	for i, want := range []string{"attachment-1", "attachment-2", "attachment-3"} {
		if len(docs[i].Attachments) != 1 || docs[i].Attachments[0].ID != want {
			t.Fatalf("doc %d attachments = %#v, want %q", i, docs[i].Attachments, want)
		}
	}
}

func TestGetAttachmentDownloadSignsDirectURLWithOriginalFileName(t *testing.T) {
	storageClient := &activityAttachmentURLStorage{}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := &ActivityLogic{
		ctx: ctx,
		svcCtx: &svc.ServiceContext{
			Config:        config.Config{ObjectStorage: config.ObjectStorageConf{SignURLTTLSeconds: 300}},
			StorageClient: storageClient,
			ModelStores: svc.ModelStores{
				ActivityAttachmentsModel: &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{
					ID:          "attachment-1",
					ItemType:    types.ActivityItemTypeComment,
					ItemID:      "comment-1",
					FileName:    "测试报告-信号机器人删除信号-20260908.html",
					ContentType: "text/html",
					ObjectKey:   "artifact/dev/shared/report_20260908.html",
				}}},
				StorageObjectsModel: activityAttachmentURLStorageObjects{},
			},
		},
		store: &fakeActivityStore{comments: []activityCommentDocument{{
			ID:         "comment-1",
			ItemType:   types.ActivityItemTypeComment,
			ObjectType: string(types.ActivityObjectTypeRequirement),
			ObjectID:   "req-1",
		}}},
	}

	downloadURL, err := logic.GetAttachmentDownload("attachment-1")
	if err != nil {
		t.Fatalf("GetAttachmentDownload() error = %v", err)
	}
	if downloadURL != "https://signed.example/artifact/dev/shared/report_20260908.html?ttl=300" {
		t.Fatalf("GetAttachmentDownload() = %q, want signed direct URL", downloadURL)
	}
	if storageClient.downloadKey != "artifact/dev/shared/report_20260908.html" || storageClient.downloadTTL != 300 {
		t.Fatalf("SignDownloadURL called with key=%q ttl=%d", storageClient.downloadKey, storageClient.downloadTTL)
	}
	if !strings.Contains(storageClient.downloadDisposition, "filename*=UTF-8''") || !strings.Contains(storageClient.downloadDisposition, "%E6%B5%8B%E8%AF%95") {
		t.Fatalf("SignDownloadURL disposition = %q, want RFC 5987 encoded Chinese filename", storageClient.downloadDisposition)
	}
	if storageClient.downloadContentType != "text/html" {
		t.Fatalf("SignDownloadURL content type = %q, want text/html", storageClient.downloadContentType)
	}
}

func TestGetAttachmentDownloadSignsCrossBucketStorageObject(t *testing.T) {
	storageClient := &activityAttachmentURLStorage{}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := &ActivityLogic{
		ctx: ctx,
		svcCtx: &svc.ServiceContext{
			Config: config.Config{ObjectStorage: config.ObjectStorageConf{
				Provider:          "cos",
				Bucket:            "prod-tg-meegle-1366406945",
				Region:            "ap-tokyo",
				Endpoint:          "https://cos.ap-tokyo.myqcloud.com",
				AccessKey:         "test-access-key",
				SecretKey:         "test-secret-key",
				SignURLTTLSeconds: 300,
			}},
			StorageClient: storageClient,
			ModelStores: svc.ModelStores{
				ActivityAttachmentsModel: &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{
					ID:              "attachment-1",
					ItemType:        types.ActivityItemTypeComment,
					ItemID:          "comment-1",
					StorageObjectID: sql.NullString{String: "storage-2", Valid: true},
					FileName:        "cross-bucket.md",
					ContentType:     "text/markdown",
					ObjectKey:       "artifact/test/shared/cross-bucket.md",
				}}},
				StorageObjectsModel: activityAttachmentURLStorageObjects{rows: map[string]*model.StorageObject{
					"storage-2": {
						Id:        "storage-2",
						Provider:  "cos",
						Bucket:    "legacy-cos-bucket",
						ObjectKey: "artifact/test/shared/cross-bucket.md",
						Region:    sql.NullString{String: "ap-tokyo", Valid: true},
						Status:    "ACTIVE",
					},
				}},
			},
		},
		store: &fakeActivityStore{comments: []activityCommentDocument{{
			ID:         "comment-1",
			ItemType:   types.ActivityItemTypeComment,
			ObjectType: string(types.ActivityObjectTypeRequirement),
			ObjectID:   "req-1",
		}}},
	}

	downloadURL, err := logic.GetAttachmentDownload("attachment-1")
	if err != nil {
		t.Fatalf("GetAttachmentDownload() error = %v", err)
	}
	if !strings.Contains(downloadURL, "legacy-cos-bucket.cos.ap-tokyo.myqcloud.com") {
		t.Fatalf("GetAttachmentDownload() = %q, want cross-bucket signed host", downloadURL)
	}
	if !strings.Contains(downloadURL, "X-Amz-Algorithm=AWS4-HMAC-SHA256") {
		t.Fatalf("GetAttachmentDownload() = %q, want presigned query", downloadURL)
	}
	if storageClient.downloadKey != "" {
		t.Fatalf("default storage signer must not be used, got key=%q", storageClient.downloadKey)
	}
}

func TestGetAttachmentDownloadFallsBackToLegacyFileURLWithoutObjectKey(t *testing.T) {
	storageClient := &activityAttachmentURLStorage{}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := &ActivityLogic{
		ctx: ctx,
		svcCtx: &svc.ServiceContext{
			StorageClient: storageClient,
			ModelStores: svc.ModelStores{
				ActivityAttachmentsModel: &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{
					ID:       "attachment-1",
					ItemType: types.ActivityItemTypeComment,
					ItemID:   "comment-1",
					FileName: "legacy.pdf",
					FileURL:  "https://legacy.example/legacy.pdf",
				}}},
				StorageObjectsModel: activityAttachmentURLStorageObjects{},
			},
		},
		store: &fakeActivityStore{comments: []activityCommentDocument{{
			ID:         "comment-1",
			ItemType:   types.ActivityItemTypeComment,
			ObjectType: string(types.ActivityObjectTypeBug),
			ObjectID:   "bug-1",
		}}},
	}

	downloadURL, err := logic.GetAttachmentDownload("attachment-1")
	if err != nil {
		t.Fatalf("GetAttachmentDownload() error = %v", err)
	}
	if downloadURL != "https://legacy.example/legacy.pdf" {
		t.Fatalf("GetAttachmentDownload() = %q, want legacy FileURL", downloadURL)
	}
	if storageClient.downloadKey != "" {
		t.Fatalf("SignDownloadURL must not be called for legacy rows, got key=%q", storageClient.downloadKey)
	}
}

func TestGetAttachmentDownloadWithoutObjectKeyOrFileURLReturnsNotFound(t *testing.T) {
	storageClient := &activityAttachmentURLStorage{}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := &ActivityLogic{
		ctx: ctx,
		svcCtx: &svc.ServiceContext{
			StorageClient: storageClient,
			ModelStores: svc.ModelStores{
				ActivityAttachmentsModel: &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{
					ID:       "attachment-1",
					ItemType: types.ActivityItemTypeComment,
					ItemID:   "comment-1",
					FileName: "lost.pdf",
				}}},
				StorageObjectsModel: activityAttachmentURLStorageObjects{},
			},
		},
		store: &fakeActivityStore{comments: []activityCommentDocument{{
			ID:         "comment-1",
			ItemType:   types.ActivityItemTypeComment,
			ObjectType: string(types.ActivityObjectTypeBug),
			ObjectID:   "bug-1",
		}}},
	}

	if _, err := logic.GetAttachmentDownload("attachment-1"); !errors.Is(err, ErrActivityNotFound) {
		t.Fatalf("GetAttachmentDownload() error = %v, want ErrActivityNotFound", err)
	}
}

func TestGetAttachmentDownloadPropagatesSignFailure(t *testing.T) {
	storageClient := &activityAttachmentURLStorage{signErr: errors.New("presign boom")}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := &ActivityLogic{
		ctx: ctx,
		svcCtx: &svc.ServiceContext{
			StorageClient: storageClient,
			ModelStores: svc.ModelStores{
				ActivityAttachmentsModel: &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{
					ID:        "attachment-1",
					ItemType:  types.ActivityItemTypeComment,
					ItemID:    "comment-1",
					FileName:  "report.html",
					ObjectKey: "artifact/dev/shared/report.html",
				}}},
				StorageObjectsModel: activityAttachmentURLStorageObjects{},
			},
		},
		store: &fakeActivityStore{comments: []activityCommentDocument{{
			ID:         "comment-1",
			ItemType:   types.ActivityItemTypeComment,
			ObjectType: string(types.ActivityObjectTypeRequirement),
			ObjectID:   "req-1",
		}}},
	}

	if _, err := logic.GetAttachmentDownload("attachment-1"); err == nil || !strings.Contains(err.Error(), "presign boom") {
		t.Fatalf("GetAttachmentDownload() error = %v, want wrapped presign failure", err)
	}
}

func TestGetAttachmentContentReadsObjectBytes(t *testing.T) {
	storageClient := &activityAttachmentURLStorage{body: []byte("xls-bytes")}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := &ActivityLogic{
		ctx: ctx,
		svcCtx: &svc.ServiceContext{
			StorageClient: storageClient,
			ModelStores: svc.ModelStores{
				ActivityAttachmentsModel: &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{
					ID:          "attachment-1",
					ItemType:    types.ActivityItemTypeComment,
					ItemID:      "comment-1",
					FileName:    "bugs.xls",
					ContentType: "application/vnd.ms-excel",
					ObjectKey:   "artifact/dev/shared/bugs.xls",
				}}},
				StorageObjectsModel: activityAttachmentURLStorageObjects{},
			},
		},
		store: &fakeActivityStore{comments: []activityCommentDocument{{
			ID:         "comment-1",
			ItemType:   types.ActivityItemTypeComment,
			ObjectType: string(types.ActivityObjectTypeBug),
			ObjectID:   "bug-1",
		}}},
	}

	content, err := logic.GetAttachmentContent("attachment-1")
	if err != nil {
		t.Fatalf("GetAttachmentContent() error = %v", err)
	}
	if content.ID != "attachment-1" || content.FileName != "bugs.xls" || content.ContentType != "application/vnd.ms-excel" {
		t.Fatalf("GetAttachmentContent() metadata = %+v", content)
	}
	if string(content.Body) != "xls-bytes" {
		t.Fatalf("GetAttachmentContent() body = %q", content.Body)
	}
	if storageClient.getKey != "artifact/dev/shared/bugs.xls" {
		t.Fatalf("storage Get key = %q", storageClient.getKey)
	}
	if storageClient.downloadKey != "" {
		t.Fatalf("SignDownloadURL must not be called for content proxy, got key=%q", storageClient.downloadKey)
	}
}

func TestGetAttachmentContentRejectsLegacyFileURLOnlyRows(t *testing.T) {
	storageClient := &activityAttachmentURLStorage{body: []byte("nope")}
	ctx := context.WithValue(context.Background(), ctxkey.PermissionDataKey, map[string]interface{}{"is_system_admin": true})
	logic := &ActivityLogic{
		ctx: ctx,
		svcCtx: &svc.ServiceContext{
			StorageClient: storageClient,
			ModelStores: svc.ModelStores{
				ActivityAttachmentsModel: &activityAttachmentURLModel{rows: []*model.ActivityAttachment{{
					ID:       "attachment-1",
					ItemType: types.ActivityItemTypeComment,
					ItemID:   "comment-1",
					FileName: "legacy.txt",
					FileURL:  "https://cdn.example/legacy.txt",
				}}},
				StorageObjectsModel: activityAttachmentURLStorageObjects{},
			},
		},
		store: &fakeActivityStore{comments: []activityCommentDocument{{
			ID:         "comment-1",
			ItemType:   types.ActivityItemTypeComment,
			ObjectType: string(types.ActivityObjectTypeBug),
			ObjectID:   "bug-1",
		}}},
	}

	if _, err := logic.GetAttachmentContent("attachment-1"); !errors.Is(err, ErrActivityNotFound) {
		t.Fatalf("GetAttachmentContent() error = %v, want ErrActivityNotFound", err)
	}
	if storageClient.getKey != "" {
		t.Fatalf("storage Get must not be called for legacy rows, got key=%q", storageClient.getKey)
	}
}

func TestGetOwnedStorageObjectStatus(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "user-1")
	objects := activityAttachmentURLStorageObjects{rows: map[string]*model.StorageObject{
		"so-draft": {
			Id:        "so-draft",
			Status:    "DRAFT",
			CreatedBy: sql.NullString{String: "user-1", Valid: true},
		},
		"so-active": {
			Id:        "so-active",
			Status:    "ACTIVE",
			CreatedBy: sql.NullString{String: "user-1", Valid: true},
		},
		"so-other": {
			Id:        "so-other",
			Status:    "draft",
			CreatedBy: sql.NullString{String: "other", Valid: true},
		},
	}}
	logic := &ActivityLogic{
		ctx: ctx,
		svcCtx: &svc.ServiceContext{
			ModelStores: svc.ModelStores{StorageObjectsModel: objects},
		},
	}

	draft, err := logic.GetOwnedStorageObjectStatus("so-draft")
	if err != nil {
		t.Fatalf("draft status error = %v", err)
	}
	if draft.ID != "so-draft" || draft.Status != "DRAFT" {
		t.Fatalf("draft status = %+v", draft)
	}

	active, err := logic.GetOwnedStorageObjectStatus("so-active")
	if err != nil {
		t.Fatalf("active status error = %v", err)
	}
	if active.Status != "ACTIVE" {
		t.Fatalf("active status = %q", active.Status)
	}

	if _, err := logic.GetOwnedStorageObjectStatus("so-other"); !errors.Is(err, ErrActivityForbidden) {
		t.Fatalf("other owner error = %v, want ErrActivityForbidden", err)
	}
	if _, err := logic.GetOwnedStorageObjectStatus("missing"); !errors.Is(err, ErrActivityNotFound) {
		t.Fatalf("missing error = %v, want ErrActivityNotFound", err)
	}
}

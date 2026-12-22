package logic

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
)

type feedbackFileStore struct {
	repo.FeedbackRepository
	file        *repo.FeedbackAttachmentObjectRecord
	submissions []repo.FeedbackSubmissionRecord
	space       string
}

func (s *feedbackFileStore) FindOne(_ context.Context, id string) (*repo.FeedbackTicketRecord, error) {
	return &repo.FeedbackTicketRecord{ID: id, SpaceID: s.space, CreatedBy: "reader", FeedbackType: "issue"}, nil
}
func (s *feedbackFileStore) FindAttachment(context.Context, string) (*repo.FeedbackAttachmentObjectRecord, error) {
	return s.file, nil
}
func (s *feedbackFileStore) SubmissionsByIDs(context.Context, string, []string) ([]repo.FeedbackSubmissionRecord, error) {
	return s.submissions, nil
}

type feedbackFileStorage struct {
	storage.Client
	key, disposition, mime string
	ttl                    int
	body                   []byte
	err                    error
	reads, signs           int
}

func (s *feedbackFileStorage) Get(_ context.Context, key string) ([]byte, error) {
	s.reads++
	s.key = key
	return s.body, s.err
}
func (s *feedbackFileStorage) SignDownloadURL(_ context.Context, key string, ttl int, disposition, contentType string) (string, error) {
	s.signs++
	s.key, s.ttl, s.disposition, s.mime = key, ttl, disposition, contentType
	return "https://objects.example.test/signed", s.err
}
func feedbackFileFixture() (*svc.ServiceContext, *feedbackFileStore, *feedbackFileStorage, context.Context) {
	files := &feedbackFileStore{space: "space-a", file: &repo.FeedbackAttachmentObjectRecord{FeedbackAttachmentRecord: repo.FeedbackAttachmentRecord{ID: "file-a", StorageObjectID: "object-a", ModuleKey: "issueProcessing", FileName: "原始文件名.md"}, FeedbackID: "feedback-a", ObjectKey: "feedback/object.md", Provider: "s3", Bucket: "feedback-tests", Region: "test-region", ObjectStatus: "ACTIVE"}}
	objects := &feedbackFileStorage{body: []byte("# 反馈内容")}
	service := &svc.ServiceContext{FeedbackRepo: files, StorageClient: objects, Config: config.Config{ObjectStorage: config.ObjectStorageConf{Provider: "s3", Bucket: "feedback-tests", Region: "test-region", SignURLTTLSeconds: 180}}}
	ctx := context.WithValue(context.Background(), ctxkey.UserIDKey, "reader")
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{"space-a"}})
	return service, files, objects, ctx
}
func TestFeedbackAttachmentReadUsesAuthorizedManagedObject(t *testing.T) {
	service, _, objects, ctx := feedbackFileFixture()
	content, err := GetFeedbackAttachmentContent(ctx, service, "file-a", "")
	if err != nil || content.FileName != "原始文件名.md" || string(content.Body) != "# 反馈内容" || objects.key != "feedback/object.md" {
		t.Fatal(content, err, objects)
	}
	download, err := GetFeedbackAttachmentDownloadURL(ctx, service, "file-a", "")
	if err != nil || download.URL != "https://objects.example.test/signed" || objects.ttl != 180 || !strings.Contains(objects.disposition, "filename*") || objects.mime != "text/markdown; charset=utf-8" {
		t.Fatal(download, err, objects)
	}
}
func TestFeedbackAttachmentReadRequiresActualHistoricalReference(t *testing.T) {
	service, files, objects, ctx := feedbackFileFixture()
	now := time.Now()
	files.file.DeletedAt = &now
	if _, err := GetFeedbackAttachmentContent(ctx, service, "file-a", ""); !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatal(err)
	}
	files.submissions = []repo.FeedbackSubmissionRecord{{ID: "submitted", FeedbackID: "foreign", ModuleKey: "issueProcessing", Snapshot: repo.JSONBytes(`{"data":{},"attachmentIds":["file-a"]}`)}}
	if _, err := GetFeedbackAttachmentDownloadURL(ctx, service, "file-a", "submitted"); !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatal(err)
	}
	files.submissions[0].FeedbackID = "feedback-a"
	files.submissions[0].Snapshot = repo.JSONBytes(`{"data":{},"attachmentIds":["another-file"]}`)
	if _, err := GetFeedbackAttachmentDownloadURL(ctx, service, "file-a", "submitted"); !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatal(err)
	}
	files.submissions[0].Snapshot = repo.JSONBytes(`{"data":{},"attachmentIds":["file-a"]}`)
	if _, err := GetFeedbackAttachmentDownloadURL(ctx, service, "file-a", "submitted"); err != nil {
		t.Fatal(err)
	}
	if objects.reads != 0 || objects.signs != 1 {
		t.Fatal("unauthorized reference reached storage", objects)
	}
}
func TestFeedbackAttachmentReadDeniesForeignScopeAndInactiveObjects(t *testing.T) {
	for _, test := range []struct {
		name     string
		change   func(*feedbackFileStore)
		expected error
	}{
		{"foreign space", func(s *feedbackFileStore) { s.space = "space-b" }, ErrFeedbackReadDenied},
		{"draft", func(s *feedbackFileStore) { s.file.ObjectStatus = "DRAFT" }, ErrAttachmentNotFound},
		{"deleted object", func(s *feedbackFileStore) { now := time.Now(); s.file.ObjectDeletedAt = &now }, ErrAttachmentNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			service, files, objects, ctx := feedbackFileFixture()
			test.change(files)
			_, err := GetFeedbackAttachmentDownloadURL(ctx, service, "file-a", "")
			if !errors.Is(err, test.expected) || objects.signs != 0 {
				t.Fatal(err, objects)
			}
		})
	}
	service, _, objects, _ := feedbackFileFixture()
	if _, err := GetFeedbackAttachmentContent(context.Background(), service, "file-a", ""); !errors.Is(err, ErrFeedbackAuthenticationRequired) || objects.reads != 0 {
		t.Fatal(err)
	}
}
func TestFeedbackAttachmentReadSizeTypeAndStorageFailures(t *testing.T) {
	service, files, objects, ctx := feedbackFileFixture()
	size := int64(maxAttachmentPreviewBytes + 1)
	files.file.SizeBytes = &size
	if _, err := GetFeedbackAttachmentContent(ctx, service, "file-a", ""); !errors.Is(err, ErrAttachmentPreviewTooLarge) || objects.reads != 0 {
		t.Fatal(err)
	}
	files.file.SizeBytes = nil
	files.file.FileName = "file.pdf"
	if _, err := GetFeedbackAttachmentContent(ctx, service, "file-a", ""); !errors.Is(err, ErrAttachmentPreviewUnsupported) {
		t.Fatal(err)
	}
	files.file.FileName = "file.md"
	objects.err = sql.ErrConnDone
	if _, err := GetFeedbackAttachmentContent(ctx, service, "file-a", ""); !errors.Is(err, sql.ErrConnDone) {
		t.Fatal(err)
	}
}

func TestFeedbackAttachmentMediaPreviewUsesAuthorizedObjectAndBoundedBody(t *testing.T) {
	for _, file := range []struct{ name, mime string }{{"截图.png", "image/png"}, {"录屏.mp4", "video/mp4"}, {"录屏.mov", "video/quicktime"}, {"动画.svg", "image/svg+xml"}} {
		service, files, objects, ctx := feedbackFileFixture()
		files.file.FileName = file.name
		objects.body = []byte("media-body")
		content, err := GetFeedbackAttachmentContent(ctx, service, "file-a", "")
		if err != nil || content.MimeType != file.mime || string(content.Body) != "media-body" || !content.Restricted || objects.key != "feedback/object.md" {
			t.Fatalf("%s: %+v %v", file.name, content, err)
		}
		size := int64(20*1024*1024 + 1)
		files.file.SizeBytes = &size
		if _, err := GetFeedbackAttachmentContent(ctx, service, "file-a", ""); !errors.Is(err, ErrAttachmentPreviewTooLarge) || objects.reads != 1 {
			t.Fatalf("oversized media reached storage: %v", err)
		}
		files.file.SizeBytes = nil
		objects.body = make([]byte, 20*1024*1024+1)
		if _, err := GetFeedbackAttachmentContent(ctx, service, "file-a", ""); !errors.Is(err, ErrAttachmentPreviewTooLarge) {
			t.Fatal(err)
		}
	}
}

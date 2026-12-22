package logic

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
)

type attachmentContentModel struct {
	record *model.Attachments
	err    error
}

func (m *attachmentContentModel) Insert(context.Context, *model.Attachments) (sql.Result, error) {
	return nil, errors.New("not implemented")
}

func (m *attachmentContentModel) FindOne(context.Context, string) (*model.Attachments, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.record, nil
}

func (m *attachmentContentModel) Delete(context.Context, string) error {
	return errors.New("not implemented")
}

func (m *attachmentContentModel) FindByEntity(context.Context, string, string, int, int) ([]*model.Attachments, int64, error) {
	return nil, 0, errors.New("not implemented")
}

func (m *attachmentContentModel) CountByEntity(context.Context, string, string) (int64, error) {
	return 0, errors.New("not implemented")
}

type attachmentContentStorage struct {
	body   []byte
	getKey string
}

func (s *attachmentContentStorage) Put(context.Context, storage.PutObjectInput) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{}, errors.New("not implemented")
}

func (s *attachmentContentStorage) Get(_ context.Context, key string) ([]byte, error) {
	s.getKey = key
	return s.body, nil
}

func (s *attachmentContentStorage) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, errors.New("not implemented")
}

func (s *attachmentContentStorage) SignURL(context.Context, string, int) (string, error) {
	return "", errors.New("not implemented")
}

func (s *attachmentContentStorage) SignDownloadURL(context.Context, string, int, string, string) (string, error) {
	return "", errors.New("not implemented")
}

func newAttachmentContentLogic(fileURL string, body []byte) (*AttachmentLogic, *attachmentContentStorage) {
	storageClient := &attachmentContentStorage{body: body}
	svcCtx := &svc.ServiceContext{
		Config: config.Config{
			ObjectStorage: config.ObjectStorageConf{
				BaseURL: "https://cdn.example.com/assets",
			},
		},
		ModelStores: svc.ModelStores{
			AttachmentsModel: &attachmentContentModel{record: &model.Attachments{
				Id:         "attachment-1",
				EntityType: "requirement",
				EntityId:   "requirement-1",
				FileUrl:    fileURL,
				CreatedAt:  time.Now(),
			}},
		},
		StorageClient: storageClient,
	}
	return NewAttachmentLogic(context.Background(), svcCtx), storageClient
}

func TestAttachmentLogicGetContentReadsManagedMarkdown(t *testing.T) {
	logic, storageClient := newAttachmentContentLogic(
		"https://cdn.example.com/assets/artifact/dev/shared/spec.md",
		[]byte("# Spec\n"),
	)

	content, err := logic.GetContent("attachment-1")
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}
	if content.FileName != "spec.md" || content.MimeType != "text/markdown; charset=utf-8" {
		t.Fatalf("unexpected content metadata: %+v", content)
	}
	if string(content.Body) != "# Spec\n" {
		t.Fatalf("unexpected body %q", string(content.Body))
	}
	if storageClient.getKey != "artifact/dev/shared/spec.md" {
		t.Fatalf("storage key = %q", storageClient.getKey)
	}
}

func TestAttachmentLogicGetContentReadsProjectHTML(t *testing.T) {
	logic, storageClient := newAttachmentContentLogic(
		"https://cdn.example.com/assets/artifact/dev/shared/progress.html",
		[]byte("<h1>项目进展</h1>"),
	)
	logic.svcCtx.AttachmentsModel.(*attachmentContentModel).record.EntityType = "project-document"

	content, err := logic.GetContent("attachment-1")
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}
	if content.FileName != "progress.html" || content.MimeType != "text/html; charset=utf-8" {
		t.Fatalf("unexpected content metadata: %+v", content)
	}
	if string(content.Body) != "<h1>项目进展</h1>" {
		t.Fatalf("unexpected body %q", string(content.Body))
	}
	if storageClient.getKey != "artifact/dev/shared/progress.html" {
		t.Fatalf("storage key = %q", storageClient.getKey)
	}
}

func TestAttachmentLogicGetContentReadsCSV(t *testing.T) {
	logic, _ := newAttachmentContentLogic(
		"https://cdn.example.com/assets/artifact/dev/shared/records.csv",
		[]byte("name,status\nproject,normal\n"),
	)

	content, err := logic.GetContent("attachment-1")
	if err != nil {
		t.Fatalf("GetContent() error = %v", err)
	}
	if content.MimeType != "text/csv; charset=utf-8" {
		t.Fatalf("mime type = %q", content.MimeType)
	}
}

func TestAttachmentLogicGetContentRejectsUnsupportedAndForeignFiles(t *testing.T) {
	t.Run("unsupported extension", func(t *testing.T) {
		logic, _ := newAttachmentContentLogic("https://cdn.example.com/assets/artifact/dev/shared/spec.pdf", nil)
		_, err := logic.GetContent("attachment-1")
		if !errors.Is(err, ErrAttachmentPreviewUnsupported) {
			t.Fatalf("error = %v, want ErrAttachmentPreviewUnsupported", err)
		}
	})

	t.Run("foreign storage host", func(t *testing.T) {
		logic, _ := newAttachmentContentLogic("https://untrusted.example.com/spec.txt", []byte("notes"))
		_, err := logic.GetContent("attachment-1")
		if !errors.Is(err, ErrAttachmentSourceNotAllowed) {
			t.Fatalf("error = %v, want ErrAttachmentSourceNotAllowed", err)
		}
	})
}

func TestAttachmentLogicGetContentRejectsOversizedPreview(t *testing.T) {
	logic, _ := newAttachmentContentLogic(
		"https://cdn.example.com/assets/artifact/dev/shared/large.txt",
		[]byte(strings.Repeat("x", maxAttachmentPreviewBytes+1)),
	)
	_, err := logic.GetContent("attachment-1")
	if !errors.Is(err, ErrAttachmentPreviewTooLarge) {
		t.Fatalf("error = %v, want ErrAttachmentPreviewTooLarge", err)
	}
}

func TestAttachmentLogicGetContentMapsMissingAttachment(t *testing.T) {
	svcCtx := &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			AttachmentsModel: &attachmentContentModel{err: model.ErrNotFound},
		},
	}
	_, err := NewAttachmentLogic(context.Background(), svcCtx).GetContent("missing")
	if !errors.Is(err, ErrAttachmentNotFound) {
		t.Fatalf("error = %v, want ErrAttachmentNotFound", err)
	}
}

func TestProjectStakeholderReadsUploadedCOSObjectAndLegacyURL(t *testing.T) {
	for _, host := range []string{"documents.cos.test.example", "documents.s3.ap-tokyo.amazonaws.com"} {
		t.Run(host, func(t *testing.T) {
			const key = "artifact/test/shared/fixture.md"
			const source = "项目协作业务线是测试业务线。"
			attachments, client := newAttachmentContentLogic("https://"+host+"/"+key, []byte(source))
			attachments.svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
				Provider: "cos", Endpoint: "https://cos.test.example", Bucket: "documents",
				Region: "ap-tokyo", BaseURL: "gate-codrive",
			}
			doc := attachments.svcCtx.AttachmentsModel.(*attachmentContentModel).record
			doc.EntityType = stakeholderDocumentEntityType
			doc.FileName = "项目验收.md"
			got, err := NewLifecycleAPILogic(context.Background(), attachments.svcCtx).readProjectStakeholderUpload(context.Background(), doc)
			if err != nil || got != source || client.getKey != key {
				t.Fatalf("analysis read content=%q, key=%q, error=%v", got, client.getKey, err)
			}
		})
	}
}

func TestProjectDocumentReadPrefersObjectStorageForSharedURL(t *testing.T) {
	const key = "artifact/test/shared/upload.md"
	const source = "测试业务线参与项目。"
	imageBed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("<Error><Code>InvalidAccessKeyId</Code></Error>"))
	}))
	defer imageBed.Close()
	attachments, client := newAttachmentContentLogic("https://cdn.example.com/assets/"+key, []byte(source))
	var err error
	attachments.svcCtx.ImageBed, err = storage.NewImageBedClient(
		config.ImageBedConf{Endpoint: imageBed.URL}, "image-assets", "us-east-1",
		"test-key", "test-secret", "https://cdn.example.com/assets/{key}",
	)
	if err != nil {
		t.Fatal(err)
	}
	attachments.svcCtx.Config.ImageBed.PublicURLTemplate = "https://cdn.example.com/assets/{key}"
	doc := attachments.svcCtx.AttachmentsModel.(*attachmentContentModel).record
	doc.EntityType = stakeholderDocumentEntityType
	doc.FileName = "验收.md"
	content, err := attachments.GetContent(doc.Id)
	if err != nil || string(content.Body) != source || client.getKey != key {
		t.Fatalf("preview content=%+v, key=%q, error=%v", content, client.getKey, err)
	}
	text, err := NewLifecycleAPILogic(context.Background(), attachments.svcCtx).readProjectStakeholderUpload(context.Background(), doc)
	if err != nil || text != source {
		t.Fatalf("analysis content=%q, error=%v", text, err)
	}
}

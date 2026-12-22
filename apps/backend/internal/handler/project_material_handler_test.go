package handler

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"

	"github.com/zeromicro/go-zero/rest/pathvar"
)

func TestUploadProjectMaterialHandler(t *testing.T) {
	t.Parallel()
	now := time.Unix(1775000000, 0).UTC()
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52}
	pdfBytes := []byte("%PDF-1.4\n%%EOF\n")
	svcCtx, projectRepo, _, _, _ := newProjectTestServiceContext()
	storageObjects := newFakeStorageObjectsModel()
	fakeStorage := newFakeStorageClient()
	svcCtx.StorageClient = fakeStorage
	svcCtx.StorageObjectsModel = storageObjects
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled:   true,
		Provider:  "s3",
		Bucket:    "test-gateio-admin",
		Region:    "ap-northeast-1",
		BaseURL:   "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com",
		UploadEnv: "",
	}
	svcCtx.Config.Mode = "dev"
	projectRepo.seedProject(repo.ProjectRecord{ID: "proj-1", ProjectKey: "AICP-DEMO", Name: "演示项目", SpaceID: "space-1", BusinessID: "biz-1", Status: "TODO", OwnerUserID: "u-1", CreatedAt: now, UpdatedAt: now, Extra: json.RawMessage(`{"knowledgeBaseId":"kb-1"}`)})

	t.Run("happy path uploads and returns public url", func(t *testing.T) {
		body, contentType := buildMultipartBody(t, "file", "image.png", pngBytes)
		req := httptest.NewRequest(http.MethodPost, "/api/projects/proj-1/materials", body)
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("x-user-id", "u-1")
		req = pathvar.WithVars(req, map[string]string{"id": "proj-1"})
		rec := httptest.NewRecorder()
		UploadProjectMaterialHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		var resp struct {
			Data struct {
				URL             string `json:"url"`
				ObjectKey       string `json:"object_key"`
				Bucket          string `json:"bucket"`
				FileName        string `json:"file_name"`
				ContentType     string `json:"content_type"`
				SizeBytes       int64  `json:"size_bytes"`
				Checksum        string `json:"checksum"`
				StorageObjectID string `json:"storage_object_id"`
				ProjectID       string `json:"project_id"`
			} `json:"data"`
		}
		decodeLifecycleBody(t, rec, &resp)
		if !strings.HasPrefix(resp.Data.URL, "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/artifact/dev/proj-1/") {
			t.Fatalf("expected URL to start with bucket base /artifact/dev/proj-1/, got %q", resp.Data.URL)
		}
		if !strings.HasSuffix(resp.Data.URL, ".png") {
			t.Fatalf("expected URL to retain .png extension, got %q", resp.Data.URL)
		}
		if resp.Data.Bucket != "test-gateio-admin" {
			t.Fatalf("expected bucket test-gateio-admin, got %q", resp.Data.Bucket)
		}
		if resp.Data.ProjectID != "proj-1" {
			t.Fatalf("expected project_id proj-1, got %q", resp.Data.ProjectID)
		}
		if !strings.HasPrefix(resp.Data.Checksum, "sha256:") || len(resp.Data.Checksum) <= len("sha256:") {
			t.Fatalf("expected sha256 checksum, got %q", resp.Data.Checksum)
		}
		if !strings.HasPrefix(resp.Data.ObjectKey, "artifact/dev/proj-1/") {
			t.Fatalf("expected object key with env+project prefix, got %q", resp.Data.ObjectKey)
		}
		if resp.Data.SizeBytes != int64(len(pngBytes)) {
			t.Fatalf("expected size %d, got %d", len(pngBytes), resp.Data.SizeBytes)
		}
		if len(fakeStorage.puts) != 1 {
			t.Fatalf("expected one S3 put, got %d", len(fakeStorage.puts))
		}
		if !strings.HasPrefix(fakeStorage.puts[0].Key, "artifact/dev/proj-1/") {
			t.Fatalf("expected S3 key with env+project prefix, got %q", fakeStorage.puts[0].Key)
		}
		if len(storageObjects.inserted) != 1 {
			t.Fatalf("expected one storage_object row inserted, got %d", len(storageObjects.inserted))
		}
		row := storageObjects.inserted[0]
		if row.Status != "ACTIVE" {
			t.Fatalf("expected legacy material status ACTIVE, got %q", row.Status)
		}
		if !strings.Contains(row.Extra, `"projectId":"proj-1"`) {
			t.Fatalf("expected extra to include projectId, got %q", row.Extra)
		}
		if !strings.Contains(row.Extra, `"env":"dev"`) {
			t.Fatalf("expected extra to include env=dev, got %q", row.Extra)
		}
		if !strings.Contains(row.Extra, `"category":"rich-text"`) {
			t.Fatalf("expected extra to include category=rich-text, got %q", row.Extra)
		}
	})

	t.Run("category override flows into extra", func(t *testing.T) {
		storageObjects.reset()
		fakeStorage.reset()
		body, contentType := buildMultipartBody(t, "file", "doc.pdf", pdfBytes)
		req := httptest.NewRequest(http.MethodPost, "/api/projects/proj-1/materials", body)
		req.Header.Set("Content-Type", contentType)
		req.Header.Set("x-user-id", "u-1")
		req = pathvar.WithVars(req, map[string]string{"id": "proj-1"})
		req.MultipartForm = nil
		// 重新走一遍解析：在测试里 httptest.NewRequest 已包含 multipart body，正常。
		rec := httptest.NewRecorder()
		UploadProjectMaterialHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		if len(storageObjects.inserted) != 1 {
			t.Fatalf("expected one storage_object row, got %d", len(storageObjects.inserted))
		}
		// 缺省 category 应回退 rich-text
		if !strings.Contains(storageObjects.inserted[0].Extra, `"category":"rich-text"`) {
			t.Fatalf("expected default category rich-text, got %q", storageObjects.inserted[0].Extra)
		}
	})

	t.Run("missing file returns 400", func(t *testing.T) {
		body, contentType := buildMultipartBody(t, "notfile", "x.txt", []byte("x"))
		req := httptest.NewRequest(http.MethodPost, "/api/projects/proj-1/materials", body)
		req.Header.Set("Content-Type", contentType)
		req = pathvar.WithVars(req, map[string]string{"id": "proj-1"})
		rec := httptest.NewRecorder()
		UploadProjectMaterialHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleError(t, rec, http.StatusBadRequest, logic.ErrProjectMaterialFileRequired.Error())
	})

	t.Run("missing project id returns 400", func(t *testing.T) {
		body, contentType := buildMultipartBody(t, "file", "x.txt", []byte("x"))
		req := httptest.NewRequest(http.MethodPost, "/api/projects//materials", body)
		req.Header.Set("Content-Type", contentType)
		rec := httptest.NewRecorder()
		UploadProjectMaterialHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleError(t, rec, http.StatusBadRequest, "project id is required")
	})

	t.Run("project not found returns 404", func(t *testing.T) {
		body, contentType := buildMultipartBody(t, "file", "x.txt", []byte("x"))
		req := httptest.NewRequest(http.MethodPost, "/api/projects/missing/materials", body)
		req.Header.Set("Content-Type", contentType)
		req = pathvar.WithVars(req, map[string]string{"id": "missing"})
		rec := httptest.NewRecorder()
		UploadProjectMaterialHandler(svcCtx).ServeHTTP(rec, req)
		assertLifecycleError(t, rec, http.StatusNotFound, "project not found")
	})

	t.Run("base url not configured returns 503", func(t *testing.T) {
		noBaseCtx := *svcCtx
		noBaseCtx.Config.ObjectStorage.BaseURL = ""
		noBaseCtx.Config.ObjectStorage.S3BaseUrl = ""
		noBaseCtx.Config.ObjectStorage.Bucket = ""
		noBaseCtx.Config.ObjectStorage.Region = ""
		noBaseCtx.StorageClient = newFakeStorageClient()
		noBaseCtx.StorageObjectsModel = newFakeStorageObjectsModel()
		// 复用同一个 project 记录
		body, contentType := buildMultipartBody(t, "file", "x.txt", []byte("x"))
		req := httptest.NewRequest(http.MethodPost, "/api/projects/proj-1/materials", body)
		req.Header.Set("Content-Type", contentType)
		req = pathvar.WithVars(req, map[string]string{"id": "proj-1"})
		rec := httptest.NewRecorder()
		UploadProjectMaterialHandler(&noBaseCtx).ServeHTTP(rec, req)
		assertLifecycleError(t, rec, http.StatusServiceUnavailable, "object storage public base url not configured")
	})

	t.Run("storage client not configured returns 503", func(t *testing.T) {
		noStorageCtx := *svcCtx
		noStorageCtx.StorageClient = nil
		body, contentType := buildMultipartBody(t, "file", "x.txt", []byte("x"))
		req := httptest.NewRequest(http.MethodPost, "/api/projects/proj-1/materials", body)
		req.Header.Set("Content-Type", contentType)
		req = pathvar.WithVars(req, map[string]string{"id": "proj-1"})
		rec := httptest.NewRecorder()
		UploadProjectMaterialHandler(&noStorageCtx).ServeHTTP(rec, req)
		assertLifecycleError(t, rec, http.StatusServiceUnavailable, "object storage not configured")
	})

	t.Run("S3BaseUrl overrides BaseURL for response url", func(t *testing.T) {
		// 验证 ObjectStorage.S3BaseUrl 比 BaseURL 优先级高：响应 URL 走 S3BaseUrl，
		// BaseURL（被 SDK 当 endpoint 兜底的那条）不影响拼 URL。
		overrideCtx := *svcCtx
		overrideCtx.Config.ObjectStorage.S3BaseUrl = "https://cdn.example.com/aicp"
		body, contentType := buildMultipartBody(t, "file", "x.txt", []byte("x"))
		req := httptest.NewRequest(http.MethodPost, "/api/projects/proj-1/materials", body)
		req.Header.Set("Content-Type", contentType)
		req = pathvar.WithVars(req, map[string]string{"id": "proj-1"})
		rec := httptest.NewRecorder()
		UploadProjectMaterialHandler(&overrideCtx).ServeHTTP(rec, req)
		assertLifecycleStatus(t, rec, http.StatusOK)
		var resp struct {
			Data struct {
				URL string `json:"url"`
			} `json:"data"`
		}
		decodeLifecycleBody(t, rec, &resp)
		if !strings.HasPrefix(resp.Data.URL, "https://cdn.example.com/aicp/artifact/dev/proj-1/") {
			t.Fatalf("expected S3BaseUrl override, got %q", resp.Data.URL)
		}
		if strings.HasPrefix(resp.Data.URL, "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com") {
			t.Fatalf("expected BaseURL to be ignored when S3BaseUrl set, got %q", resp.Data.URL)
		}
	})
}

func TestUploadProjectMaterialStandaloneDraftHandler(t *testing.T) {
	svcCtx, _, _, _, _ := newProjectTestServiceContext()
	storageObjects := newFakeStorageObjectsModel()
	svcCtx.StorageClient = newFakeStorageClient()
	svcCtx.StorageObjectsModel = storageObjects
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled: true, Provider: "s3", Bucket: "test-gateio-admin", Region: "ap-northeast-1",
		BaseURL: "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com",
	}

	body, contentType := buildMultipartBody(t, "file", "attachment.txt", []byte("attachment"))
	req := httptest.NewRequest(http.MethodPost, "/api/activity/attachments:pre-upload", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-user-id", "u-1")
	rec := httptest.NewRecorder()
	UploadProjectMaterialStandaloneDraftHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			FileName  string `json:"file_name"`
			ObjectKey string `json:"object_key"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if got := resp.Data.FileName; got != "attachment.txt" {
		t.Fatalf("draft pre-upload file_name = %q, want original filename %q", got, "attachment.txt")
	}
	if !strings.HasPrefix(resp.Data.ObjectKey, "artifact/dev/shared/attachment_") {
		t.Fatalf("draft pre-upload object_key = %q, want timestamped storage name", resp.Data.ObjectKey)
	}
	if len(storageObjects.inserted) != 1 {
		t.Fatalf("expected one storage object, got %d", len(storageObjects.inserted))
	}
	if got := storageObjects.inserted[0].Status; got != "DRAFT" {
		t.Fatalf("pre-upload status = %q, want DRAFT", got)
	}
}

func TestUploadProjectMaterialStandaloneDraftHandlerRejectsOversizedRequestBeforeUpload(t *testing.T) {
	svcCtx, _, _, _, _ := newProjectTestServiceContext()
	storageObjects := newFakeStorageObjectsModel()
	storageClient := newFakeStorageClient()
	svcCtx.StorageClient = storageClient
	svcCtx.StorageObjectsModel = storageObjects
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled: true, Provider: "s3", Bucket: "test-gateio-admin", Region: "ap-northeast-1",
		BaseURL: "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com",
	}

	body, contentType := buildMultipartBody(t, "file", "too-large.txt", []byte("x"))
	req := httptest.NewRequest(http.MethodPost, "/api/activity/attachments:pre-upload", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-user-id", "u-1")
	req.ContentLength = logic.ProjectMaterialMaxUploadBytes() + (1 << 20) + 1
	rec := httptest.NewRecorder()

	UploadProjectMaterialStandaloneDraftHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleError(t, rec, http.StatusBadRequest, logic.ErrProjectMaterialFileTooLarge.Error())
	if len(storageClient.puts) != 0 {
		t.Fatalf("oversized pre-upload should not put object, got %#v", storageClient.puts)
	}
	if len(storageObjects.inserted) != 0 {
		t.Fatalf("oversized pre-upload should not persist storage object, got %#v", storageObjects.inserted)
	}
}

func TestUploadProjectMaterialStandaloneHandlerKeepsLegacyOversizedParseBehavior(t *testing.T) {
	svcCtx, _, _, _, _ := newProjectTestServiceContext()
	svcCtx.StorageClient = newFakeStorageClient()
	svcCtx.StorageObjectsModel = newFakeStorageObjectsModel()
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled: true, Provider: "s3", Bucket: "test-gateio-admin", Region: "ap-northeast-1",
		BaseURL: "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com",
	}

	body, contentType := buildMultipartBody(t, "file", "too-large.txt", []byte("x"))
	req := httptest.NewRequest(http.MethodPost, "/api/projects/materials", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-user-id", "u-1")
	req.ContentLength = logic.ProjectMaterialMaxUploadBytes() + (1 << 20) + 1
	rec := httptest.NewRecorder()

	UploadProjectMaterialStandaloneHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
}

func TestUploadProjectMaterialStandaloneDraftHandlerAllowsSVGAttachment(t *testing.T) {
	svcCtx, _, _, _, _ := newProjectTestServiceContext()
	storageObjects := newFakeStorageObjectsModel()
	fakeStorage := newFakeStorageClient()
	svcCtx.StorageClient = fakeStorage
	svcCtx.StorageObjectsModel = storageObjects
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled: true, Provider: "s3", Bucket: "test-gateio-admin", Region: "ap-northeast-1",
		BaseURL: "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com",
	}

	svgBody := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path d="M0 0h1v1H0z"/></svg>`)
	body, contentType := buildMultipartBody(t, "file", "diagram.svg", svgBody)
	req := httptest.NewRequest(http.MethodPost, "/api/activity/attachments:pre-upload", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-user-id", "u-1")
	rec := httptest.NewRecorder()

	UploadProjectMaterialStandaloneDraftHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			FileName    string `json:"file_name"`
			ContentType string `json:"content_type"`
			ObjectKey   string `json:"object_key"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Data.FileName != "diagram.svg" {
		t.Fatalf("file_name = %q, want diagram.svg", resp.Data.FileName)
	}
	if resp.Data.ContentType != "image/svg+xml" {
		t.Fatalf("content_type = %q, want image/svg+xml", resp.Data.ContentType)
	}
	if len(storageObjects.inserted) != 1 || storageObjects.inserted[0].Status != "DRAFT" {
		t.Fatalf("expected one DRAFT storage object, got %#v", storageObjects.inserted)
	}
	if len(fakeStorage.puts) != 1 || fakeStorage.puts[0].ContentType != "image/svg+xml" {
		t.Fatalf("expected SVG object upload, got %#v", fakeStorage.puts)
	}
	if !strings.HasPrefix(resp.Data.ObjectKey, "artifact/dev/shared/diagram_") {
		t.Fatalf("object_key = %q, want timestamped SVG key", resp.Data.ObjectKey)
	}
}

func TestUploadProjectMaterialStandaloneDraftHandlerAllowsSVGWithXMLDoctype(t *testing.T) {
	svcCtx, _, _, _, _ := newProjectTestServiceContext()
	storageObjects := newFakeStorageObjectsModel()
	fakeStorage := newFakeStorageClient()
	svcCtx.StorageClient = fakeStorage
	svcCtx.StorageObjectsModel = storageObjects
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled: true, Provider: "s3", Bucket: "test-gateio-admin", Region: "ap-northeast-1",
		BaseURL: "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com",
	}

	svgBody := []byte(`<?xml version="1.0" encoding="utf-8" standalone="no"?>
<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN"
  "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path d="M0 0h1v1H0z"/></svg>`)
	body, contentType := buildMultipartBodyWithFields(t, "file", "diagram.svg", svgBody, map[string]string{
		"category": "activity-inline-media",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/activity/attachments:pre-upload", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-user-id", "u-1")
	rec := httptest.NewRecorder()

	UploadProjectMaterialStandaloneDraftHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			ContentType string `json:"content_type"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if resp.Data.ContentType != "image/svg+xml" {
		t.Fatalf("content_type = %q, want image/svg+xml", resp.Data.ContentType)
	}
	if len(storageObjects.inserted) != 1 || storageObjects.inserted[0].Status != "ACTIVE" {
		t.Fatalf("expected one ACTIVE storage object, got %#v", storageObjects.inserted)
	}
	if len(fakeStorage.puts) != 1 || fakeStorage.puts[0].ContentType != "image/svg+xml" {
		t.Fatalf("expected SVG object upload, got %#v", fakeStorage.puts)
	}
}

func TestUploadProjectMaterialStandaloneDraftHandlerRoutesInlineMediaAsActive(t *testing.T) {
	svcCtx, _, _, _, _ := newProjectTestServiceContext()
	storageObjects := newFakeStorageObjectsModel()
	svcCtx.StorageClient = newFakeStorageClient()
	svcCtx.StorageObjectsModel = storageObjects
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled: true, Provider: "s3", Bucket: "test-gateio-admin", Region: "ap-northeast-1",
		BaseURL: "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com",
	}
	pngBytes := []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52}
	body, contentType := buildMultipartBodyWithFields(t, "file", "photo.png", pngBytes, map[string]string{
		"category": "activity-inline-media",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/activity/attachments:pre-upload", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-user-id", "u-1")
	rec := httptest.NewRecorder()
	UploadProjectMaterialStandaloneDraftHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)

	if len(storageObjects.inserted) != 1 {
		t.Fatalf("expected one storage object, got %d", len(storageObjects.inserted))
	}
	if got := storageObjects.inserted[0].Status; got != "ACTIVE" {
		t.Fatalf("inline media status = %q, want ACTIVE", got)
	}
	if !strings.Contains(storageObjects.inserted[0].Extra, `"category":"activity-inline-media"`) {
		t.Fatalf("expected extra to include inline media category, got %q", storageObjects.inserted[0].Extra)
	}
}

func TestUploadProjectMaterialStandaloneDraftUsesObjectStorageWhenImageBedPresent(t *testing.T) {
	svcCtx, _, _, _, _ := newProjectTestServiceContext()
	storageObjects := newFakeStorageObjectsModel()
	fakeStorage := newFakeStorageClient()
	svcCtx.StorageClient = fakeStorage
	svcCtx.StorageObjectsModel = storageObjects
	svcCtx.ImageBed = &storage.ImageBedClient{}
	svcCtx.Config.Mode = "test"
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled:  true,
		Provider: "cos",
		Bucket:   "prod-tg-meegle-1366406945",
		Region:   "ap-tokyo",
		BaseURL:  "gate-codrive",
		Endpoint: "https://cos.ap-tokyo.myqcloud.com",
	}
	svcCtx.Config.ImageBed = config.ImageBedConf{
		Enabled:           true,
		Bucket:            "test-gateio-admin",
		PublicURLTemplate: "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com/{key}",
	}

	body, contentType := buildMultipartBody(t, "file", "attachment.md", []byte("# note"))
	req := httptest.NewRequest(http.MethodPost, "/api/activity/attachments:pre-upload", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-user-id", "u-1")
	rec := httptest.NewRecorder()
	UploadProjectMaterialStandaloneDraftHandler(svcCtx).ServeHTTP(rec, req)
	assertLifecycleStatus(t, rec, http.StatusOK)

	var resp struct {
		Data struct {
			URL    string `json:"url"`
			Bucket string `json:"bucket"`
		} `json:"data"`
	}
	decodeLifecycleBody(t, rec, &resp)
	if len(fakeStorage.puts) != 1 {
		t.Fatalf("expected ObjectStorage put, got %d", len(fakeStorage.puts))
	}
	if !strings.HasPrefix(resp.Data.URL, "https://prod-tg-meegle-1366406945.cos.ap-tokyo.myqcloud.com/artifact/test/shared/") {
		t.Fatalf("url = %q, want COS ObjectStorage host", resp.Data.URL)
	}
	if strings.Contains(resp.Data.URL, "test-gateio-admin") {
		t.Fatalf("url still used ImageBed host: %q", resp.Data.URL)
	}
}

func TestUploadProjectMaterialStandaloneDraftHandlerFailsWhenMetadataCannotPersist(t *testing.T) {
	svcCtx, _, _, _, _ := newProjectTestServiceContext()
	storageObjects := newFakeStorageObjectsModel()
	storageObjects.insertErr = errors.New("storage_objects unavailable")
	storageClient := newFakeStorageClient()
	svcCtx.StorageClient = storageClient
	svcCtx.StorageObjectsModel = storageObjects
	svcCtx.Config.ObjectStorage = config.ObjectStorageConf{
		Enabled: true, Provider: "s3", Bucket: "test-gateio-admin", Region: "ap-northeast-1",
		BaseURL: "https://test-gateio-admin.s3.ap-northeast-1.amazonaws.com",
	}

	body, contentType := buildMultipartBody(t, "file", "attachment.txt", []byte("attachment"))
	req := httptest.NewRequest(http.MethodPost, "/api/activity/attachments:pre-upload", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-user-id", "u-1")
	rec := httptest.NewRecorder()
	UploadProjectMaterialStandaloneDraftHandler(svcCtx).ServeHTTP(rec, req)

	assertLifecycleError(t, rec, http.StatusInternalServerError, "persist storage object: storage_objects unavailable")
	if len(storageClient.deleted) != 1 || len(storageClient.puts) != 1 || storageClient.deleted[0] != storageClient.puts[0].Key {
		t.Fatalf("uploaded object was not cleaned up: puts=%#v deletes=%#v", storageClient.puts, storageClient.deleted)
	}
}

func TestNormalizeUploadEnvSegment(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"":        "dev",
		"dev":     "dev",
		"pro":     "prod",
		"prod":    "prod",
		"PRE":     "pre",
		"staging": "pre",
		"test":    "test",
		"qa":      "test",
		"local":   "dev",
		"unknown": "unknown",
	}
	for in, want := range cases {
		if got := config.NormalizeUploadEnvSegment(in); got != want {
			t.Fatalf("NormalizeUploadEnvSegment(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestProjectMaterialObjectKeySanitizesSegments(t *testing.T) {
	t.Parallel()
	// 路径穿越与可疑段位都会被 cleanSegment / cleanFilename 收口。
	key := storage.ProjectMaterialObjectKey("dev", "../../proj-1", "../etc/passwd")
	if strings.Contains(key, "..") {
		t.Fatalf("expected .. segments to be sanitized, got %q", key)
	}
	if !strings.HasPrefix(key, "artifact/") {
		t.Fatalf("expected artifact/ prefix, got %q", key)
	}
	if strings.Contains(key, "/..") {
		t.Fatalf("expected no /.. segments, got %q", key)
	}
}

func buildMultipartBody(t *testing.T, field, fileName string, content []byte) (*bytes.Buffer, string) {
	return buildMultipartBodyWithFields(t, field, fileName, content, nil)
}

func buildMultipartBodyWithFields(t *testing.T, field, fileName string, content []byte, fields map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatalf("write form field %s: %v", key, err)
		}
	}
	fw, err := writer.CreateFormFile(field, fileName)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := fw.Write(content); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	return body, writer.FormDataContentType()
}

// fakeStorageClient 模拟 storage.Client，记录每次 Put；不落盘。
type fakeStorageClient struct {
	puts    []storage.PutObjectInput
	deleted []string
}

func newFakeStorageClient() *fakeStorageClient { return &fakeStorageClient{} }

func (f *fakeStorageClient) reset() { f.puts = nil }

func (f *fakeStorageClient) Put(_ context.Context, input storage.PutObjectInput) (storage.ObjectInfo, error) {
	f.puts = append(f.puts, input)
	// 模拟 withBasePath 不引入 prefix：直接回写 key；S3Client 才有 basePath 行为。
	sum := sha256Sum(input.Body)
	return storage.ObjectInfo{
		Provider:    "s3",
		Bucket:      "test-gateio-admin",
		Key:         input.Key,
		ContentType: input.ContentType,
		SizeBytes:   int64(len(input.Body)),
		Checksum:    "sha256:" + sum,
	}, nil
}

func (f *fakeStorageClient) Get(context.Context, string) ([]byte, error) { return nil, nil }
func (f *fakeStorageClient) Delete(_ context.Context, key string) error {
	f.deleted = append(f.deleted, key)
	return nil
}
func (f *fakeStorageClient) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, nil
}
func (f *fakeStorageClient) SignURL(context.Context, string, int) (string, error) { return "", nil }
func (f *fakeStorageClient) SignDownloadURL(context.Context, string, int, string, string) (string, error) {
	return "", nil
}

func sha256Sum(body []byte) string {
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// fakeStorageObjectsModel 记录每次 Insert；其它方法返回 ErrNotFound。
type fakeStorageObjectsModel struct {
	inserted  []*model.StorageObject
	insertErr error
}

func newFakeStorageObjectsModel() *fakeStorageObjectsModel { return &fakeStorageObjectsModel{} }
func (f *fakeStorageObjectsModel) reset()                  { f.inserted = nil }

func (f *fakeStorageObjectsModel) Insert(_ context.Context, data *model.StorageObject) error {
	f.inserted = append(f.inserted, data)
	return f.insertErr
}

func (f *fakeStorageObjectsModel) FindOne(context.Context, string) (*model.StorageObject, error) {
	return nil, model.ErrNotFound
}
func (f *fakeStorageObjectsModel) FindOneByBucketKey(context.Context, string, string) (*model.StorageObject, error) {
	return nil, model.ErrNotFound
}
func (f *fakeStorageObjectsModel) FindActiveByBucketKeyPrefix(context.Context, string, string) ([]*model.StorageObject, error) {
	return nil, nil
}
func (f *fakeStorageObjectsModel) CountDraftsByCreatorAndExtraKey(context.Context, string, string, time.Time) (int, error) {
	return 0, nil
}

func (f *fakeStorageObjectsModel) FindDraftBefore(context.Context, time.Time, int) ([]*model.StorageObject, error) {
	return nil, nil
}
func (f *fakeStorageObjectsModel) MarkDeleted(context.Context, string) error          { return nil }
func (f *fakeStorageObjectsModel) UpdateStatus(context.Context, string, string) error { return nil }

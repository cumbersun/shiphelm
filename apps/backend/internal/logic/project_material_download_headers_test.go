package logic

import (
	"bytes"
	"context"
	"mime"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/storage"
)

func TestMaterialContentDispositionForRequirementText(t *testing.T) {
	for _, tc := range []struct {
		category    string
		contentType string
		fileName    string
		attachment  bool
	}{
		{"requirement-attachment", "text/csv", "原名.csv", true},
		{"requirement-attachment", "text/plain", "原名.txt", true},
		{"requirement-attachment", "text/markdown", "原名.md", true},
		{"rich-text", "text/csv", "原名.csv", false},
		{"requirement-attachment", "image/png", "photo.png", false},
	} {
		got := materialContentDisposition(tc.category, tc.contentType, tc.fileName)
		if !tc.attachment {
			if got != "" {
				t.Fatalf("category=%q type=%q: unexpected disposition %q", tc.category, tc.contentType, got)
			}
			continue
		}
		kind, params, err := mime.ParseMediaType(got)
		if err != nil || kind != "attachment" || params["filename"] != tc.fileName {
			t.Fatalf("category=%q type=%q: disposition=%q err=%v", tc.category, tc.contentType, got, err)
		}
	}
}

func TestMaterialUploadPersistsTextDownloadDisposition(t *testing.T) {
	for _, tc := range []struct {
		category, name, mime string
		attachment           bool
	}{
		{"requirement-attachment", "原名.csv", "text/csv", true},
		{"requirement-attachment", "原名.md", "text/markdown", true},
		{"requirement-attachment", "原名.txt", "text/plain", true},
		{"rich-text", "原名.csv", "text/csv", false},
		{"requirement-attachment", "photo.png", "image/png", false},
	} {
		t.Run(tc.category+"/"+tc.name, func(t *testing.T) {
			s, store, _ := bridgeTestService()
			body := []byte("name,value\r\n普通,42\r\n")
			if tc.mime == "image/png" {
				body = tinyPNG(t)
			}
			header, err := agentMultipartFileHeader(tc.name, tc.mime, body)
			if err != nil {
				t.Fatal(err)
			}
			_, err = NewLifecycleAPILogic(context.Background(), s).UploadProjectMaterialStandalone(tc.category, header)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(body, store.input.Body) {
				t.Fatal("normal content changed")
			}
			if tc.attachment {
				kind, params, err := mime.ParseMediaType(store.input.ContentDisposition)
				if err != nil || kind != "attachment" || params["filename"] != tc.name {
					t.Fatalf("missing download headers: %q", store.input.ContentDisposition)
				}
			} else if store.input.ContentDisposition != "" {
				t.Fatal("unrelated upload changed")
			}
		})
	}
}

func TestProjectDocumentUploadUsesObjectStorageWithImageBedEnabled(t *testing.T) {
	imageBed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("<Error><Code>InvalidAccessKeyId</Code></Error>"))
	}))
	defer imageBed.Close()

	service, objects, records := bridgeTestService()
	service.Config.ObjectStorage = config.ObjectStorageConf{
		Provider: "cos", Endpoint: "https://cos.test.example", Bucket: "project-documents",
		Region: "ap-tokyo", BaseURL: "gate-codrive",
	}
	var err error
	service.ImageBed, err = storage.NewImageBedClient(
		config.ImageBedConf{Endpoint: imageBed.URL}, "image-assets", "us-east-1",
		"test-key", "test-secret", "https://images.example/{key}",
	)
	if err != nil {
		t.Fatal(err)
	}
	body := []byte("# 项目负责团队\n测试业务线负责后端。")
	header, err := agentMultipartFileHeader("协作范围.md", "application/octet-stream", body)
	if err != nil {
		t.Fatal(err)
	}

	got, err := NewLifecycleAPILogic(context.Background(), service).UploadProjectMaterialStandalone(stakeholderDocumentEntityType, header)
	if err != nil {
		t.Fatalf("project document upload: %v", err)
	}
	if objects.puts != 1 || !bytes.Equal(objects.input.Body, body) || len(records.rows) != 1 ||
		got.FileName != "协作范围.md" || !strings.HasPrefix(got.URL, "https://project-documents.cos.test.example/") {
		t.Fatalf("incorrect storage record: %+v, objects=%d, records=%d", got, objects.puts, len(records.rows))
	}
	kind, params, err := mime.ParseMediaType(objects.input.ContentDisposition)
	if err != nil || kind != "attachment" || params["filename"] != "协作范围.md" {
		t.Fatalf("project document disposition=%q, err=%v", objects.input.ContentDisposition, err)
	}
}

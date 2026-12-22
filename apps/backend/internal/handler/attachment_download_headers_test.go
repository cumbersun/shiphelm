package handler

import (
	"bytes"
	"context"
	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"mime"
	"net/http"
	"net/http/httptest"
	"testing"
)

type headerAttachmentModel struct {
	model.AttachmentsModel
	row *model.Attachments
}

func (m *headerAttachmentModel) FindOne(context.Context, string) (*model.Attachments, error) {
	return m.row, nil
}

type headerAttachmentStorage struct {
	storage.Client
	body []byte
}

func (s *headerAttachmentStorage) Get(context.Context, string) ([]byte, error) { return s.body, nil }
func TestTextAttachmentDownloadHeadersAndUnchangedBytes(t *testing.T) {
	for _, ext := range []string{"csv", "txt", "md"} {
		t.Run(ext, func(t *testing.T) {
			body := []byte("name,value\r\n普通,42\r\n")
			s := &svc.ServiceContext{Config: config.Config{ObjectStorage: config.ObjectStorageConf{BaseURL: "https://cdn.example/assets"}}, StorageClient: &headerAttachmentStorage{body: body}, ModelStores: svc.ModelStores{AttachmentsModel: &headerAttachmentModel{row: &model.Attachments{Id: "a", EntityType: "requirement", FileUrl: "https://cdn.example/assets/report." + ext, FileName: "需求材料." + ext}}}}
			req := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/api/attachments/a/content", nil), map[string]string{"id": "a"})
			rec := httptest.NewRecorder()
			GetAttachmentContentHandler(s).ServeHTTP(rec, req)
			if rec.Code != 200 {
				t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
			}
			kind, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
			if err != nil || kind != "attachment" || params["filename"] != "需求材料."+ext {
				t.Fatalf("disposition=%s err=%v", rec.Header().Get("Content-Disposition"), err)
			}
			if rec.Header().Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(rec.Body.Bytes(), body) {
				t.Fatal("unsafe headers or altered bytes")
			}
		})
	}
}

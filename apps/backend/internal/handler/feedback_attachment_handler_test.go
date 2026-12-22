package handler

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/repo"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"github.com/zeromicro/go-zero/rest/pathvar"
)

type feedbackAttachmentHTTPRepo struct {
	repo.FeedbackRepository
	file         *repo.FeedbackAttachmentObjectRecord
	size, offset int
}

func (s *feedbackAttachmentHTTPRepo) FindOne(_ context.Context, id string) (*repo.FeedbackTicketRecord, error) {
	return &repo.FeedbackTicketRecord{ID: id, SpaceID: "space-a", CreatedBy: "reader", FeedbackType: "issue"}, nil
}
func (s *feedbackAttachmentHTTPRepo) FindAttachment(context.Context, string) (*repo.FeedbackAttachmentObjectRecord, error) {
	return s.file, nil
}
func (s *feedbackAttachmentHTTPRepo) ListAttachments(_ context.Context, id, module string, offset, size int) ([]repo.FeedbackAttachmentRecord, int64, error) {
	s.size, s.offset = size, offset
	return []repo.FeedbackAttachmentRecord{s.file.FeedbackAttachmentRecord}, 1, nil
}

type feedbackAttachmentHTTPModel struct{ model.AttachmentsModel }

func (*feedbackAttachmentHTTPModel) FindOne(context.Context, string) (*model.Attachments, error) {
	return &model.Attachments{Id: "file-a", EntityType: "feedback", EntityId: "feedback-a", FileUrl: "https://untrusted.example.test/must-not-fetch"}, nil
}

type feedbackAttachmentHTTPStorage struct {
	storage.Client
	calls int
}

func (s *feedbackAttachmentHTTPStorage) Get(context.Context, string) ([]byte, error) {
	s.calls++
	return []byte("<h1>反馈附件</h1>"), nil
}
func (s *feedbackAttachmentHTTPStorage) SignDownloadURL(context.Context, string, int, string, string) (string, error) {
	s.calls++
	return "https://objects.example.test/signed", nil
}
func feedbackAttachmentHTTPFixture() (*svc.ServiceContext, *feedbackAttachmentHTTPRepo, *feedbackAttachmentHTTPStorage) {
	r := &feedbackAttachmentHTTPRepo{file: &repo.FeedbackAttachmentObjectRecord{FeedbackAttachmentRecord: repo.FeedbackAttachmentRecord{ID: "file-a", StorageObjectID: "object-a", FileName: "原始名称.html", ModuleKey: "description"}, FeedbackID: "feedback-a", ObjectKey: "feedback/object.html", ObjectStatus: "ACTIVE"}}
	s := &feedbackAttachmentHTTPStorage{}
	return &svc.ServiceContext{FeedbackRepo: r, StorageClient: s, ModelStores: svc.ModelStores{AttachmentsModel: &feedbackAttachmentHTTPModel{}}, Config: config.Config{ObjectStorage: config.ObjectStorageConf{SignURLTTLSeconds: 180}}}, r, s
}
func feedbackAttachmentHTTPRequest(url, user, scope string) *http.Request {
	r := pathvar.WithVars(httptest.NewRequest(http.MethodGet, url, nil), map[string]string{"id": "file-a"})
	ctx := context.WithValue(r.Context(), ctxkey.UserIDKey, user)
	ctx = context.WithValue(ctx, ctxkey.PermissionDataKey, map[string]any{"authorized_space_ids": []string{scope}})
	return r.WithContext(ctx)
}
func TestFeedbackAttachmentHTTPContentAndDownloadContracts(t *testing.T) {
	service, _, storage := feedbackAttachmentHTTPFixture()
	w := httptest.NewRecorder()
	GetAttachmentContentHandler(service)(w, feedbackAttachmentHTTPRequest("/api/attachments/file-a/content", "reader", "space-a"))
	if w.Code != 200 || w.Body.String() != "<h1>反馈附件</h1>" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") || w.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatal(w.Code, w.Body.String(), w.Header())
	}
	w = httptest.NewRecorder()
	GetAttachmentDownloadURLHandler(service)(w, feedbackAttachmentHTTPRequest("/api/attachments/file-a/download-url", "reader", "space-a"))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"url":"https://objects.example.test/signed"`) || w.Header().Get("Cache-Control") != "private, no-store" || storage.calls != 2 {
		t.Fatal(w.Code, w.Body.String(), storage.calls)
	}
}
func TestFeedbackAttachmentHTTPListUsesFeedbackPermissionAndModulePagination(t *testing.T) {
	service, repo, _ := feedbackAttachmentHTTPFixture()
	w := httptest.NewRecorder()
	ListAttachmentsHandler(service)(w, feedbackAttachmentHTTPRequest("/api/attachments?entityType=feedback&entityId=feedback-a&moduleKey=description&page=2&pageSize=1", "reader", "space-a"))
	if w.Code != 200 || repo.size != 1 || repo.offset != 1 || strings.Contains(w.Body.String(), "fileUrl") || !strings.Contains(w.Body.String(), `"storageObjectId":"object-a"`) {
		t.Fatal(w.Code, w.Body.String(), repo)
	}
}
func TestFeedbackAttachmentHTTPReadDenialsDoNotReachStorage(t *testing.T) {
	for _, tc := range []struct {
		user, scope string
		status      int
	}{{"", "space-a", 401}, {"reader", "space-b", 403}} {
		service, _, storage := feedbackAttachmentHTTPFixture()
		for _, handler := range []http.HandlerFunc{GetAttachmentContentHandler(service), GetAttachmentDownloadURLHandler(service), ListAttachmentsHandler(service)} {
			w := httptest.NewRecorder()
			handler(w, feedbackAttachmentHTTPRequest("/api/attachments/file-a/content?entityType=feedback&entityId=feedback-a", tc.user, tc.scope))
			if w.Code != tc.status || storage.calls != 0 {
				t.Fatal(w.Code, w.Body.String(), storage.calls)
			}
		}
	}
}

func TestFeedbackAttachmentHTTPInvalidQueryAndLegacyWriteBypass(t *testing.T) {
	service, _, storage := feedbackAttachmentHTTPFixture()
	for _, query := range []string{"moduleKey=suggestionEvaluation", "page=not-a-number", "pageSize=999999999999999999999999"} {
		w := httptest.NewRecorder()
		ListAttachmentsHandler(service)(w, feedbackAttachmentHTTPRequest("/api/attachments?entityType=feedback&entityId=feedback-a&"+query, "reader", "space-a"))
		if w.Code != 400 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	r := feedbackAttachmentHTTPRequest("/api/attachments", "reader", "space-a")
	r.Method = http.MethodPost
	body := `{"entityType":"feedback","entityId":"feedback-a","fileUrl":"https://private.example.test/old-path"}`
	r.Body = io.NopCloser(strings.NewReader(body))
	r.ContentLength = int64(len(body))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	CreateAttachmentHandler(service)(w, r)
	if w.Code != 400 {
		t.Fatal("feedback used URL-based insert", w.Code, w.Body.String())
	}
	r = feedbackAttachmentHTTPRequest("/api/attachments/file-a", "reader", "space-a")
	r.Method = http.MethodDelete
	w = httptest.NewRecorder()
	DeleteAttachmentHandler(service)(w, r)
	if w.Code != 400 || storage.calls != 0 {
		t.Fatal("feedback used physical deletion", w.Code, w.Body.String())
	}
}

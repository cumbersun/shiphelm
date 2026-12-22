package logic

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/storage"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/types"
)

func TestUploadBugDocumentWritesIndependentTable(t *testing.T) {
	header := newBugDocumentFileHeader(t, "repro.md", "steps")
	store := &fakeBugDocumentStore{}

	got, err := uploadBugDocument(context.Background(), newBugDocumentServiceContext(), store, "user-1", "bug-1", "复现说明", "markdown", header)
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if got.ID == "" || got.Kind != "FILE" || got.Title != "复现说明" || got.FileName != "repro.md" {
		t.Fatalf("document = %+v", got)
	}
	if len(store.rows) != 1 || store.rows[0].BugID != "bug-1" || store.rows[0].ObjectKey == "" {
		t.Fatalf("store = %+v", store.rows)
	}
	if strings.Contains(store.rows[0].ObjectKey, "artifacts/") {
		t.Fatalf("object key reused requirement artifact path: %s", store.rows[0].ObjectKey)
	}
}

func TestCreateBugDocumentLinkStoresOnBug(t *testing.T) {
	store := &fakeBugDocumentStore{}
	got, err := createBugDocumentLink(context.Background(), newBugDocumentServiceContext(), store, "user-1", "bug-1", types.CreateBugDocumentLinkRequest{
		Title: "飞书文档",
		URL:   "https://example.com/doc",
	})
	if err != nil {
		t.Fatalf("create link: %v", err)
	}
	if got.Kind != "LINK" || got.SourceURL != "https://example.com/doc" || got.Title != "飞书文档" {
		t.Fatalf("link = %+v", got)
	}
	if len(store.rows) != 1 || store.rows[0].BugID != "bug-1" {
		t.Fatalf("store = %+v", store.rows)
	}
}

func TestBugDocumentLinkFragmentRoundTrip(t *testing.T) {
	for _, link := range []string{
		"https://gtglobal.jp.larksuite.com/mindnotes/D6a1bhBYBmen7Dnnx7Gj87pgpyd#mindmap",
		"https://example.com/doc?view=map#section",
		"https://example.com/doc%23name?value=%23#section",
	} {
		t.Run(link, func(t *testing.T) {
			store := &fakeBugDocumentStore{}
			service := newBugDocumentServiceContext()
			got, err := createBugDocumentLink(context.Background(), service, store, "user-1", "bug-1", types.CreateBugDocumentLinkRequest{Title: "锚点回归", URL: link})
			if err != nil {
				t.Fatal(err)
			}
			if got.SourceURL != link || len(store.rows) != 1 || store.rows[0].SourceURL != link {
				t.Fatalf("created URL = %q, stored = %+v, want %q", got.SourceURL, store.rows, link)
			}
			listed, err := listBugDocuments(context.Background(), service, store, "bug-1")
			if err != nil {
				t.Fatal(err)
			}
			if len(listed) != 1 || listed[0].SourceURL != link {
				t.Fatalf("reloaded documents = %+v, want URL %q", listed, link)
			}
		})
	}
}

func TestDeleteBugDocumentRejectsRecordOutsideBug(t *testing.T) {
	store := &fakeBugDocumentStore{rows: []bugDocumentRow{{
		ID:    "doc-2",
		BugID: "other-bug",
	}}}
	_, err := deleteBugDocument(context.Background(), newBugDocumentServiceContext(), store, "user-1", "bug-1", "doc-2")
	if err == nil || err.Error() != "document outside bug" {
		t.Fatalf("err = %v, want document outside bug", err)
	}
}

func TestListBugDocumentsReturnsOnlyCurrentBug(t *testing.T) {
	store := &fakeBugDocumentStore{rows: []bugDocumentRow{
		{ID: "doc-1", BugID: "bug-1", Kind: "LINK", Title: "飞书文档", CreatedAt: time.Unix(20, 0)},
	}}
	got, err := listBugDocuments(context.Background(), newBugDocumentServiceContext(), store, "bug-1")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(got) != 1 || got[0].ID != "doc-1" || got[0].Kind != "LINK" {
		t.Fatalf("list = %+v", got)
	}
}

func TestBugDocumentsMigrationIsIndependentTable(t *testing.T) {
	required := []string{
		"create table if not exists public.bug_documents",
		"bug_id uuid not null references public.bugs (id)",
		"kind varchar(16) not null",
		"constraint bug_documents_kind_check check (kind in ('file', 'link'))",
	}
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	dir := filepath.Dir(thisFile)
	var canonical []byte
	for _, rel := range []string{
		filepath.Join(dir, "..", "..", "sql", "migrations", "bug_documents.sql"),
		filepath.Join(dir, "..", "..", "..", "..", "scripts", "sql", "V035__bug_documents.sql"),
	} {
		raw, path := readFirstExisting(t, rel)
		if canonical == nil {
			canonical = raw
		} else if string(canonical) != string(raw) {
			t.Errorf("migration %s differs from canonical script", path)
		}
		sqlText := strings.ToLower(string(raw))
		for _, fragment := range required {
			if !strings.Contains(sqlText, fragment) {
				t.Errorf("migration %s missing %q", path, fragment)
			}
		}
		if strings.Contains(sqlText, "task_artifacts") || strings.Contains(sqlText, "requirement_node_id") {
			t.Errorf("migration %s must not touch requirement artifacts", path)
		}
	}
}

func readFirstExisting(t *testing.T, candidates ...string) ([]byte, string) {
	t.Helper()
	var errs []string
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err == nil {
			return raw, path
		}
		errs = append(errs, err.Error())
	}
	t.Fatalf("read migrations: %s", strings.Join(errs, "; "))
	return nil, ""
}

func newBugDocumentServiceContext() *svc.ServiceContext {
	return &svc.ServiceContext{
		ModelStores: svc.ModelStores{
			BugsModel: &bugDocumentBugsModel{bug: &model.Bugs{
				Id:      "bug-1",
				Title:   "示例缺陷",
				SpaceId: sql.NullString{String: "space-1", Valid: true},
			}},
		},
		StorageClient: bugDocumentStorageClient{},
	}
}

func newBugDocumentFileHeader(t *testing.T, fileName, content string) *multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", fileName)
	if err != nil {
		t.Fatalf("create multipart file: %v", err)
	}
	if _, err := io.Copy(part, strings.NewReader(content)); err != nil {
		t.Fatalf("write multipart file: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, "/", &body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	if err := req.ParseMultipartForm(1024); err != nil {
		t.Fatalf("parse multipart form: %v", err)
	}
	_, header, err := req.FormFile("file")
	if err != nil {
		t.Fatalf("form file: %v", err)
	}
	return header
}

type bugDocumentBugsModel struct {
	model.BugsModel
	bug *model.Bugs
}

func (m *bugDocumentBugsModel) FindOne(context.Context, string) (*model.Bugs, error) {
	return m.bug, nil
}

type bugDocumentStorageClient struct{}

func (bugDocumentStorageClient) Put(_ context.Context, input storage.PutObjectInput) (storage.ObjectInfo, error) {
	return storage.ObjectInfo{Key: input.Key, SizeBytes: int64(len(input.Body))}, nil
}

func (bugDocumentStorageClient) Get(context.Context, string) ([]byte, error) { return nil, nil }

func (bugDocumentStorageClient) List(context.Context, string) ([]storage.ListedObject, error) {
	return nil, nil
}

func (bugDocumentStorageClient) SignURL(_ context.Context, key string, _ int) (string, error) {
	return key, nil
}

func (bugDocumentStorageClient) SignDownloadURL(_ context.Context, key string, _ int, _, _ string) (string, error) {
	return key, nil
}

type fakeBugDocumentStore struct {
	rows []bugDocumentRow
}

func (s *fakeBugDocumentStore) Insert(_ context.Context, row *bugDocumentRow) error {
	cp := *row
	s.rows = append(s.rows, cp)
	return nil
}

func (s *fakeBugDocumentStore) Find(_ context.Context, id string) (*bugDocumentRow, error) {
	for i := range s.rows {
		if s.rows[i].ID == id {
			row := s.rows[i]
			return &row, nil
		}
	}
	return nil, errBugDocumentNotFound
}

func (s *fakeBugDocumentStore) ListByBug(_ context.Context, bugID string) ([]bugDocumentRow, error) {
	out := make([]bugDocumentRow, 0)
	for _, row := range s.rows {
		if row.BugID == bugID {
			out = append(out, row)
		}
	}
	return out, nil
}

func (s *fakeBugDocumentStore) SoftDelete(_ context.Context, id, _ string) error {
	for i := range s.rows {
		if s.rows[i].ID == id {
			s.rows = append(s.rows[:i], s.rows[i+1:]...)
			return nil
		}
	}
	return errBugDocumentNotFound
}

package console

import (
	"bytes"
	"context"
	"encoding/json"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/aws/smithy-go"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeFiles struct {
	key       string
	body      []byte
	overwrite bool
	metadata  UploadMetadata
	deleted   bool
}

func (f *fakeFiles) List(context.Context, string, string) (FilePage, error) {
	return FilePage{Items: []StoredFile{{Key: "test/codriver-gateway/install/a.zip", Size: 3, UploadMetadata: f.metadata}}}, nil
}
func (f *fakeFiles) Put(_ context.Context, key string, body io.ReadSeeker, size int64, overwrite bool, metadata UploadMetadata) error {
	f.metadata = metadata
	f.key = key
	f.body, _ = io.ReadAll(body)
	f.overwrite = overwrite
	return nil
}
func (f *fakeFiles) Get(_ context.Context, key string) (io.ReadCloser, int64, error) {
	f.key = key
	return io.NopCloser(bytes.NewReader([]byte("zip"))), 3, nil
}
func (f *fakeFiles) Delete(_ context.Context, key string) error {
	f.key = key
	f.deleted = true
	return nil
}
func TestStorageKeys(t *testing.T) {
	for _, name := range []string{"../prod/x", "/install/x", "install/../x", "install//x", "install/", "a\\b", ".", "a\nb"} {
		if _, err := gatewayFileKey("test", name); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if _, err := gatewayFileKey("dev", "a.zip"); err == nil {
		t.Fatal("accepted env")
	}
	if key, err := gatewayFileKey("prod", "install/a.zip"); err != nil || key != "prod/codriver-gateway/install/a.zip" {
		t.Fatalf("%s %v", key, err)
	}
}
func TestStorageOperations(t *testing.T) {
	f := &fakeFiles{}
	for _, tc := range []struct {
		method, url, body string
		status            int
	}{
		{"GET", "/files?environment=test", "", 200},
		{"PUT", "/files?environment=test&path=install/a.zip", "zip", 400},
		{"PUT", "/files?environment=test&path=install/a.zip&version=1.2", "zip", 200},
		{"PUT", "/files?environment=prod&path=install/a.zip&overwrite=true&version=1.3", "new", 200},
		{"GET", "/api/console/storage/download?environment=test&path=install/a.zip", "", 200},
		{"DELETE", "/files?environment=test&path=install/a.zip", "", 200},
		{"PUT", "/files?environment=test&path=../prod/a.zip", "zip", 400},
		{"PUT", "/files?environment=test&path=a.zip", "", 400},
		{"GET", "/files?environment=dev", "", 400},
	} {
		r := httptest.NewRequest(tc.method, tc.url, strings.NewReader(tc.body))
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "trusted-user"))
		w := httptest.NewRecorder()
		(&Store{}).serveStorage(w, r, f, "bucket")
		if w.Code != tc.status {
			t.Fatalf("%s %s: %d %s", tc.method, tc.url, w.Code, w.Body.String())
		}
		if strings.Contains(tc.url, "/download") && (w.Body.String() != "zip" || !strings.Contains(w.Header().Get("Content-Disposition"), "a.zip")) {
			t.Fatal("download not proxied")
		}
	}
	if f.metadata.OperatorID != "trusted-user" || f.metadata.Version != "1.3" || !f.deleted || f.key != "test/codriver-gateway/install/a.zip" || string(f.body) != "new" || !f.overwrite {
		t.Fatalf("%+v", f)
	}
}
func TestStorageGuardBeforeFactory(t *testing.T) {
	called := false
	h := (&Store{}).StorageHandler(func() (GatewayFiles, string, error) { called = true; return &fakeFiles{}, "bucket", nil })
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest("GET", "/files?environment=test", nil))
	if w.Code != 401 || called {
		t.Fatalf("status=%d factory=%v", w.Code, called)
	}
}

func TestStorageAdminAuthorization(t *testing.T) {
	s, ids := fixture(t)
	if _, err := s.Bootstrap(context.Background(), ids[0], false, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(context.Background(), ids[0], ids[2], Mutation{Role: "member", Status: "active", ModuleKeys: []string{"help"}}, true, ""); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id     string
		status int
	}{{ids[0], 200}, {ids[1], 403}, {ids[2], 403}} {
		called := false
		h := s.StorageHandler(func() (GatewayFiles, string, error) { called = true; return &fakeFiles{}, "bucket", nil })
		r := httptest.NewRequest("GET", "/files?environment=test", nil)
		r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, tc.id))
		w := httptest.NewRecorder()
		h(w, r)
		if w.Code != tc.status || called != (tc.status == 200) {
			t.Fatalf("status %d factory %v", w.Code, called)
		}
	}
}
func TestStorageFailureMappingAndLimit(t *testing.T) {
	for _, tc := range []struct {
		code   string
		status int
	}{{"PreconditionFailed", 409}, {"NoSuchKey", 404}, {"AccessDenied", 500}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("PUT", "/files", nil)
		storageError(w, r, &smithy.GenericAPIError{Code: tc.code, Message: "internal"})
		if w.Code != tc.status || strings.Contains(w.Body.String(), "internal") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	r := httptest.NewRequest("PUT", "/files?environment=test&path=a.zip", nil)
	r.ContentLength = GatewayFileMaxBytes + 1
	w := httptest.NewRecorder()
	(&Store{}).serveStorage(w, r, &fakeFiles{}, "bucket")
	if w.Code != 413 {
		t.Fatalf("%d", w.Code)
	}
}

// Exercise the real membership guard without requiring a live PostgreSQL service.
func TestStorageMembershipGuard(t *testing.T) {
	for _, role := range []string{"admin", "member"} {
		t.Run(role, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			mock.ExpectQuery(`SELECT .*console_members.*`).WithArgs("actor", 1).WillReturnRows(sqlmock.NewRows([]string{"user_id", "role", "status"}).AddRow("actor", role, "active"))
			mock.ExpectQuery(`SELECT .*users u.*`).WithArgs("actor", 1).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "account_available"}).AddRow("actor", "Admin", true))
			mock.ExpectQuery(`SELECT .*console_member_modules.*`).WithArgs("actor").WillReturnRows(sqlmock.NewRows([]string{"module_key"}).AddRow("help"))
			called := false
			h := (&Store{DB: gdb}).StorageHandler(func() (GatewayFiles, string, error) { called = true; return &fakeFiles{}, "bucket", nil })
			r := httptest.NewRequest("GET", "/files?environment=test", nil)
			r = r.WithContext(context.WithValue(r.Context(), ctxkey.UserIDKey, "actor"))
			w := httptest.NewRecorder()
			h(w, r)
			want := 403
			if role == "admin" {
				want = 200
			}
			if w.Code != want || called != (role == "admin") {
				t.Fatalf("got %d %s factory=%v", w.Code, w.Body.String(), called)
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestStorageListReturnsUploadOperator(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	gdb, err := gorm.Open(postgres.New(postgres.Config{Conn: db}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("SELECT .* FROM .users.").WithArgs("member-1").WillReturnRows(sqlmock.NewRows([]string{"id", "name", "avatar_url"}).AddRow("member-1", "上传者", "avatar.png"))
	req := httptest.NewRequest("GET", "/files?environment=test", nil)
	w := httptest.NewRecorder()
	(&Store{DB: gdb}).serveStorage(w, req, &fakeFiles{metadata: UploadMetadata{Version: "1.2", OperatorID: "member-1"}}, "bucket")
	var response struct{ Data FilePage }
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if w.Code != 200 || len(response.Data.Items) != 1 {
		t.Fatalf("unexpected response: %s", w.Body.String())
	}
	item := response.Data.Items[0]
	if item.Version != "1.2" || item.Operator == nil || item.Operator.Name != "上传者" || item.Operator.AvatarURL != "avatar.png" {
		t.Fatalf("missing upload details: %+v", item)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

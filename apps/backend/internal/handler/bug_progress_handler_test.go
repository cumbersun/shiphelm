package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/middleware"
	"gateai_aicp/apps/backend/internal/svc"
	"gateai_aicp/apps/backend/internal/taskprogress"
	bugv1 "gateai_aicp/packages/data-platform-contract/bugprogress/v1"
	"github.com/DATA-DOG/go-sqlmock"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBugProgressContextHTTPContract(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s := &svc.ServiceContext{TaskProgress: taskprogress.NewService(db, nil), Config: config.Config{TaskProgress: config.TaskProgressConf{ServiceToken: "service-token"}}}
	h := middleware.NewTaskProgressServiceAuthMiddleware(s)(GetBugProgressContextHandler(s))
	req := pathvar.WithVars(httptest.NewRequest(http.MethodGet, "/internal/v1/task-progress/bugs/bug-1/context", nil), map[string]string{"bugId": "bug-1"})
	r := httptest.NewRecorder()
	h(r, req)
	if r.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status=%d", r.Code)
	}
	mock.ExpectQuery("SELECT.*FROM bugs b").WithArgs("bug-1").WillReturnRows(sqlmock.NewRows([]string{"bug_id", "workspace_id", "status", "severity", "discovery_phase", "created_at", "progress_revision", "assignees"}).AddRow("bug-1", "canonical-space", "resolved", "minor", "canary", time.Now(), 4, []byte(`[]`)))
	req.Header.Set("X-Service-Token", "service-token")
	r = httptest.NewRecorder()
	h(r, req)
	if r.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", r.Code, r.Body.String())
	}
	var c bugv1.Context
	if err := json.Unmarshal(r.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	if c.WorkItemType != "bug" || c.Priority != "P3" || !c.IsOnline || c.AssigneeUserIDs == nil || c.ProgressRevision != 4 {
		t.Fatalf("context=%+v", c)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestBugProgressHTTPRejectsInvalidBodies(t *testing.T) {
	s := &svc.ServiceContext{TaskProgress: taskprogress.NewService(nil, nil)}
	for _, route := range bugProgressRoutes(s) {
		if strings.Contains(route.Path, "/context") {
			continue
		}
		req := pathvar.WithVars(httptest.NewRequest(route.Method, route.Path, strings.NewReader(`{"broken":`)), map[string]string{"bugId": "bug-1"})
		r := httptest.NewRecorder()
		route.Handler(r, req)
		if r.Code != http.StatusBadRequest {
			t.Fatalf("%s status=%d", route.Path, r.Code)
		}
	}
	if len(bugProgressRoutes(s)) != 3 {
		t.Fatal("expected context/result/scan only")
	}
}

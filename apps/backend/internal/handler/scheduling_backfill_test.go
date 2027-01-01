package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gateai_aicp/apps/backend/internal/config"
	"gateai_aicp/apps/backend/internal/ctxkey"
	"gateai_aicp/apps/backend/internal/logic"
	"gateai_aicp/apps/backend/internal/model"
	"gateai_aicp/apps/backend/internal/svc"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/google/uuid"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type schedulingBackfillRolesStub struct {
	model.RoleAssignmentsModel
	isSystemAdmin bool
}

func (s schedulingBackfillRolesStub) IsSystemAdmin(context.Context, string) (bool, error) {
	return s.isSystemAdmin, nil
}

func TestSchedulingBackfillRequiresAdministrator(t *testing.T) {
	for _, method := range []string{"POST", "GET"} {
		w := httptest.NewRecorder()
		schedulingBackfillHandler(&svc.ServiceContext{})(w, httptest.NewRequest(method, "/api/admin/requirements/scheduling-backfill-jobs", nil))
		if w.Code != 401 && w.Code != 403 {
			t.Fatalf("%s: %d", method, w.Code)
		}
	}
}

func TestSchedulingBackfillDisabledInOSSProfile(t *testing.T) {
	jobID := uuid.NewString()
	adminSC := &svc.ServiceContext{
		Config:               config.Config{Profile: config.ProfileOSS},
		RoleAssignmentsModel: schedulingBackfillRolesStub{isSystemAdmin: true},
		// DefaultDB intentionally nil: OSS disabled path must never touch the database.
	}
	nonAdminSC := &svc.ServiceContext{
		Config:               config.Config{Profile: config.ProfileOSS},
		RoleAssignmentsModel: schedulingBackfillRolesStub{isSystemAdmin: false},
	}

	withUser := func(req *http.Request) *http.Request {
		return req.WithContext(context.WithValue(req.Context(), ctxkey.UserIDKey, "user-1"))
	}

	t.Run("admin preview apply and query receive explicit 503 disabled response", func(t *testing.T) {
		requests := []struct {
			name string
			req  *http.Request
		}{
			{
				name: "POST preview",
				req: func() *http.Request {
					r := withUser(httptest.NewRequest(http.MethodPost, schedulingBackfillPath, strings.NewReader(`{"mode":"preview"}`)))
					r.Header.Set("Content-Type", "application/json")
					r.Header.Set("Idempotency-Key", "oss-preview-1")
					return r
				}(),
			},
			{
				name: "POST apply",
				req: func() *http.Request {
					r := withUser(httptest.NewRequest(http.MethodPost, schedulingBackfillPath, strings.NewReader(`{"mode":"apply"}`)))
					r.Header.Set("Content-Type", "application/json")
					r.Header.Set("Idempotency-Key", "oss-apply-1")
					return r
				}(),
			},
			{
				name: "GET query",
				req: pathvar.WithVars(
					withUser(httptest.NewRequest(http.MethodGet, schedulingBackfillPath+"/"+jobID, nil)),
					map[string]string{"id": jobID},
				),
			},
		}

		for _, tc := range requests {
			t.Run(tc.name, func(t *testing.T) {
				w := httptest.NewRecorder()
				schedulingBackfillHandler(adminSC)(w, tc.req)
				if w.Code != http.StatusServiceUnavailable {
					t.Fatalf("status=%d, want 503: %s", w.Code, w.Body.String())
				}
				var resp struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
					t.Fatalf("decode body %q: %v", w.Body.String(), err)
				}
				if resp.Code != http.StatusServiceUnavailable || resp.Message != logic.ErrSchedulingBackfillDisabled.Error() {
					t.Fatalf("unexpected disabled response: %+v", resp)
				}
			})
		}
	})

	t.Run("admin parameter validation boundaries remain enforced in OSS profile", func(t *testing.T) {
		badMode := withUser(httptest.NewRequest(http.MethodPost, schedulingBackfillPath, strings.NewReader(`{"mode":"unknown"}`)))
		badMode.Header.Set("Idempotency-Key", "oss-bad-mode")
		w := httptest.NewRecorder()
		schedulingBackfillHandler(adminSC)(w, badMode)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("bad mode status=%d, want 400: %s", w.Code, w.Body.String())
		}

		missingKey := withUser(httptest.NewRequest(http.MethodPost, schedulingBackfillPath, strings.NewReader(`{"mode":"preview"}`)))
		w = httptest.NewRecorder()
		schedulingBackfillHandler(adminSC)(w, missingKey)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("missing key status=%d, want 400: %s", w.Code, w.Body.String())
		}

		badID := pathvar.WithVars(
			withUser(httptest.NewRequest(http.MethodGet, schedulingBackfillPath+"/not-a-uuid", nil)),
			map[string]string{"id": "not-a-uuid"},
		)
		w = httptest.NewRecorder()
		schedulingBackfillHandler(adminSC)(w, badID)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("bad id status=%d, want 400: %s", w.Code, w.Body.String())
		}
	})

	t.Run("non-admin still rejected with 403 in OSS profile", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			req  *http.Request
		}{
			{
				name: "POST preview",
				req: func() *http.Request {
					r := withUser(httptest.NewRequest(http.MethodPost, schedulingBackfillPath, strings.NewReader(`{"mode":"preview"}`)))
					r.Header.Set("Idempotency-Key", "non-admin-preview")
					return r
				}(),
			},
			{
				name: "GET query",
				req: pathvar.WithVars(
					withUser(httptest.NewRequest(http.MethodGet, schedulingBackfillPath+"/"+jobID, nil)),
					map[string]string{"id": jobID},
				),
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				w := httptest.NewRecorder()
				schedulingBackfillHandler(nonAdminSC)(w, tc.req)
				if w.Code != http.StatusForbidden {
					t.Fatalf("non-admin %s status=%d, want 403: %s", tc.name, w.Code, w.Body.String())
				}
			})
		}
	})
}

func TestSchedulingBackfillEnabledInNonOSSProfile(t *testing.T) {
	sqlDB, mock, err := sqlmock.New()
	if err != nil {
		t.Fatalf("sqlmock.New: %v", err)
	}
	defer sqlDB.Close()

	gormDB, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{})
	if err != nil {
		t.Fatalf("gorm.Open: %v", err)
	}

	sc := &svc.ServiceContext{
		DefaultDB:            gormDB,
		RoleAssignmentsModel: schedulingBackfillRolesStub{isSystemAdmin: true},
	}

	jobID := uuid.NewString()
	now := time.Now().UTC()
	cols := []string{"id", "mode", "status", "scanned", "matched", "tasks", "closed", "failures", "cursor_id", "requested_by", "created_at", "updated_at"}

	// POST preview
	mock.ExpectBegin()
	mock.ExpectExec(`INSERT INTO requirement_scheduling_backfill_jobs`).
		WithArgs(sqlmock.AnyArg(), "preview", "non-oss-key-1", "admin-1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery(`SELECT \* FROM "requirement_scheduling_backfill_jobs" WHERE idempotency_key=\$1 LIMIT \$2`).
		WithArgs("non-oss-key-1", 1).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(jobID, "preview", "queued", 0, 0, 0, 0, []byte(`[]`), nil, "admin-1", now, now))
	mock.ExpectCommit()

	postReq := httptest.NewRequest(http.MethodPost, schedulingBackfillPath, strings.NewReader(`{"mode":"preview"}`)).
		WithContext(context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1"))
	postReq.Header.Set("Idempotency-Key", "non-oss-key-1")
	postRec := httptest.NewRecorder()
	schedulingBackfillHandler(sc)(postRec, postReq)
	if postRec.Code != http.StatusAccepted {
		t.Fatalf("non-OSS POST status=%d, want 202: %s", postRec.Code, postRec.Body.String())
	}
	if got := postRec.Header().Get("Location"); got != schedulingBackfillPath+"/"+jobID {
		t.Fatalf("Location=%q, want %q", got, schedulingBackfillPath+"/"+jobID)
	}

	// GET query
	mock.ExpectQuery(`SELECT \* FROM "requirement_scheduling_backfill_jobs" WHERE id=\$1 LIMIT \$2`).
		WithArgs(jobID, 1).
		WillReturnRows(sqlmock.NewRows(cols).AddRow(jobID, "preview", "completed", 3, 2, 4, 1, []byte(`[]`), nil, "admin-1", now, now))

	getReq := pathvar.WithVars(
		httptest.NewRequest(http.MethodGet, schedulingBackfillPath+"/"+jobID, nil).
			WithContext(context.WithValue(context.Background(), ctxkey.UserIDKey, "admin-1")),
		map[string]string{"id": jobID},
	)
	getRec := httptest.NewRecorder()
	schedulingBackfillHandler(sc)(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("non-OSS GET status=%d, want 200: %s", getRec.Code, getRec.Body.String())
	}

	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatalf("unmet sqlmock expectations: %v", err)
	}
}
